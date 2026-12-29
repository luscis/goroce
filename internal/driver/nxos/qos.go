package nxos

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/luscis/goroce/internal/driver/internal/ethernet"
	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
)

func addNXQoS(ports []model.Interface, pfc, raw string) {
	byPort := map[string]nxRow{}
	for _, r := range nxRows(nxObject(pfc), "pfc_interface") {
		byPort[ethernet.Short(nxValue(r, "if_name_str"))] = r
	}
	policies, bindings := nxPolicies(raw)
	for i := range ports {
		p := &ports[i]
		var d model.NXQoS
		var q model.QoS
		name, ok := bindings[p.Name]
		if !ok {
			name = bindings["system"]
			d.System = name != ""
		}
		d.Policy = name
		if rule, ok := policies[name]; ok {
			d.Class = rule.class
			q.Marking = rule.ecn
			if q.Marking != nil && *q.Marking {
				d.Minimum, d.Maximum = rule.min, rule.max
				d.Weight = rule.weight
				if a, b := nxKiB(rule.min), nxKiB(rule.max); a >= 0 && b >= a {
					q.MinKiB, q.MaxKiB = a, b
				}
				q.Probability = rule.prob
			}
		}
		if r := byPort[p.Name]; r != nil {
			d.PFCAdmin, d.PFCOper = nxValue(r, "admin"), nxValue(r, "oper")
			switch strings.ToLower(d.PFCOper) {
			case "off", "disabled":
				off := false
				q.PFC = &off
			case "on", "enabled":
				if v, ok := nxPriority3(nxValue(r, "cos-list", "cos_list")); ok {
					q.PFC = &v
				}
			}
		}
		if d != (model.NXQoS{}) {
			p.NXQoS = &d
		}
		if q != (model.QoS{}) {
			p.QoS = &q
		}
	}
}

func nxPriority3(list string) (bool, bool) {
	parts := strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ' ' })
	found := false
	for _, p := range parts {
		a, b, span := strings.Cut(p, "-")
		if !span {
			b = a
		}
		lo, e1 := strconv.Atoi(a)
		hi, e2 := strconv.Atoi(b)
		if e1 != nil || e2 != nil || lo < 0 || hi > 7 || hi < lo {
			return false, false
		}
		found = found || lo <= 3 && hi >= 3
	}
	return found, len(parts) > 0
}

type nxRule struct {
	class, min, max string
	ecn             *bool
	weight          *int
	prob            int
}

var nxClass3 = regexp.MustCompile(`^c-out-(?:8q-)?q3$`)

// Only resolve system and per-Ethernet output policies with the standard
// queue-3 class. Never apply an unattached or ambiguous WRED profile.
func nxPolicies(raw string) (map[string]nxRule, map[string]string) {
	policies := map[string]nxRule{}
	bindings := map[string]string{}
	var policy, scope, class string
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || f[0] == "!" {
			continue
		}
		if line[0] != ' ' && line[0] != '\t' {
			policy, scope, class = "", "", ""
		}
		switch {
		case len(f) == 4 && strings.Join(f[:3], " ") == "policy-map type queuing":
			policy, scope, class = f[3], "", ""
		case len(f) == 2 && f[0] == "interface":
			scope = ethernet.Short(f[1])
			policy, class = "", ""
			if !ethernet.Valid(scope) {
				scope = ""
			}
		case len(f) == 2 && f[0] == "system" && f[1] == "qos":
			scope = "system"
			policy, class = "", ""
		case scope != "" && len(f) == 5 && strings.Join(f[:4], " ") == "service-policy type queuing output":
			bindings[scope] = f[4]
		case policy != "" && f[0] == "class":
			class = ""
			if len(f) == 4 && f[1] == "type" && f[2] == "queuing" && nxClass3.MatchString(f[3]) {
				class = f[3]
				off := false
				policies[policy] = nxRule{class: class, ecn: &off}
			}
		case class != "" && f[0] == "random-detect":
			rule := nxRule{class: class}
			on := slices.Contains(f, "ecn")
			rule.ecn = &on
			for k := 1; k < len(f)-1; k++ {
				v, err := strconv.Atoi(f[k+1])
				if err != nil || v < 0 {
					continue
				}
				switch f[k] {
				case "minimum-threshold", "maximum-threshold":
					if k+2 >= len(f) {
						continue
					}
					val := strings.Join(f[k+1:k+3], " ")
					if f[k] == "minimum-threshold" {
						rule.min = val
					} else {
						rule.max = val
					}
				case "drop-probability":
					if v <= 100 {
						rule.prob = v
					}
				case "weight":
					rule.weight = &v
				}
			}
			policies[policy] = rule
		}
	}
	return policies, bindings
}

func nxKiB(raw string) int {
	n, unit, _ := strings.Cut(raw, " ")
	v, err := strconv.Atoi(n)
	if err != nil || v < 0 || v > 1<<40 {
		return -1
	}
	switch unit {
	case "bytes":
		if v%1024 == 0 {
			return v / 1024
		}
	case "kbytes":
		return v
	case "mbytes":
		return v * 1024
	}
	return -1
}

func (d device) CheckQoS(ctx context.Context, ports []string) ([]model.CommandResult, error) {
	commands := []string{"show interface priority-flow-control", "show running-config ipqos"}
	if len(ports) == 1 {
		if !ethernet.Valid(ports[0]) {
			return nil, errors.New("invalid NX-OS port")
		}
		commands = append(commands, "show queuing interface ethernet "+strings.TrimPrefix(ethernet.Short(ports[0]), "Eth"))
	}
	return transport.CheckSwitch(ctx, d.address, d.config, startCLI, commands)
}
