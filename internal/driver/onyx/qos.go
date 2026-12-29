package onyx

import (
	"bufio"
	"context"
	"errors"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
)

// ReadQoS skips counters and LLDP, which are expensive on the serial CLI.
func (o device) ReadQoS(ctx context.Context) (model.Snapshot, error) {
	return o.snapshot(ctx, transport.ReadQoS)
}

// Onyx shows configured thresholds in "show interfaces", but exposes the
// allowed maximum only in contextual help. Prefer a TC already using ECN.
// https://docs.nvidia.com/onyx-eth-v3-10-4504-um.pdf#page=494
func readKmaxLimit(cli *transport.CLI, ports []model.Interface) {
	var port *model.Interface
	for i := range ports {
		p := &ports[i]
		if !onyxPort.MatchString(p.Name) || p.OnyxQoS == nil || p.OnyxQoS.TrafficClass == nil {
			continue
		}
		port = p
		if p.QoS != nil && p.QoS.Marking != nil && *p.QoS.Marking {
			break
		}
	}
	if port == nil {
		return
	}
	tc := strconv.Itoa(*port.OnyxQoS.TrafficClass)
	// 12 KB is the example minimum in the Onyx reference. No value is
	// supplied for maximum-absolute and the line is never executed.
	help, err := cli.ConfigHelp("interface ethernet " + strings.TrimPrefix(port.Name, "Eth") +
		" traffic-class " + tc + " congestion-control ecn minimum-absolute 12 maximum-absolute")
	if err == nil {
		port.OnyxQoS.KmaxLimitKiB = parseKmaxLimit(help)
	}
}

var kmaxRange = regexp.MustCompile(`(?i)^\s*<?12\s*-\s*([0-9]+)>?(?:\s+Ki?Bs?(?:\s+value)?)?\s*$`)

func parseKmaxLimit(help io.Reader) int {
	lines := bufio.NewScanner(help)
	for lines.Scan() {
		if m := kmaxRange.FindStringSubmatch(lines.Text()); m != nil {
			if limit, err := strconv.Atoi(m[1]); err == nil && limit >= 12 {
				return limit
			}
			return 0
		}
	}
	return 0
}

func readOnyxQoS(cli *transport.CLI, ports []model.Interface) error {
	pfc, err := cli.Run("show dcb priority-flow-control")
	if err != nil {
		return err
	}
	mapping, err := cli.Run("show qos")
	if err != nil {
		return err
	}
	var congestion strings.Builder
	for _, r := range onyxRanges(ports) {
		raw, err := cli.Run("show interfaces ethernet " + r + " congestion-control")
		if err != nil {
			return err
		}
		congestion.WriteString(raw)
		congestion.WriteByte('\n')
	}
	addOnyxQoS(ports, pfc, mapping, congestion.String())
	return nil
}

// Only numeric port IDs parsed from the status table reach the CLI. Onyx
// accepts 1/1-1/22 but not a comma-separated port list.
func onyxRanges(ports []model.Interface) []string {
	var ranges []string
	var last string
	var prev int
	for _, p := range ports {
		if !onyxPort.MatchString(p.Name) {
			continue
		}
		id := strings.TrimPrefix(p.Name, "Eth")
		k := strings.LastIndexByte(id, '/') + 1
		n, err := strconv.Atoi(id[k:])
		if err != nil {
			continue
		}
		if id[:k] == last && n == prev+1 {
			j := len(ranges) - 1
			start, _, _ := strings.Cut(ranges[j], "-")
			ranges[j] = start + "-" + id
		} else {
			ranges = append(ranges, id)
		}
		last, prev = id[:k], n
	}
	return ranges
}

func addOnyxQoS(ports []model.Interface, pfc, mapping, congestion string) {
	byName := map[string]*model.Interface{}
	for i := range ports {
		p := &ports[i]
		byName[p.Name] = p
		p.QoS = &model.QoS{}
		p.OnyxQoS = &model.OnyxQoS{}
	}
	parseOnyxPFC(byName, pfc)
	parseOnyxMapping(byName, mapping)
	parseOnyxECN(byName, congestion)
	for i := range ports {
		if *ports[i].OnyxQoS == (model.OnyxQoS{}) {
			ports[i].OnyxQoS = nil
		}
		if *ports[i].QoS == (model.QoS{}) {
			ports[i].QoS = nil
		}
	}
}

func parseOnyxPFC(byName map[string]*model.Interface, pfc string) {
	var global, priority string
	for _, line := range strings.Split(pfc, "\n") {
		key, v, ok := strings.Cut(line, ":")
		if ok {
			switch strings.TrimSpace(key) {
			case "PFC":
				global = strings.ToLower(strings.TrimSpace(v))
			case "Priority Enabled List", "Priority Disabled List":
				if slices.Contains(strings.Fields(v), "3") {
					priority = strings.Fields(key)[1]
				}
			}
			continue
		}
		f := strings.Fields(line)
		if len(f) != 3 {
			continue
		}
		if p := byName[f[0]]; p != nil {
			p.OnyxQoS.PFCAdmin, p.OnyxQoS.PFCOper = f[1], f[2]
			on := global == "enabled" && priority == "Enabled" && f[2] == "Enabled"
			if on || global == "disabled" || priority == "Disabled" || f[2] == "Disabled" {
				p.QoS.PFC = &on
			}
		}
	}
}

func parseOnyxMapping(byName map[string]*model.Interface, mapping string) {
	// Follow the egress switch-priority to TC mapping for priority 3.
	// The ingress DSCP table also contains rows of numbers.
	var port *model.Interface
	egress := false
	for _, raw := range strings.Split(mapping, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasSuffix(line, ":") && onyxPort.MatchString(strings.TrimSuffix(line, ":")) {
			port = byName[strings.TrimSuffix(line, ":")]
			egress = false
			continue
		}
		if port == nil {
			continue
		}
		k, v, _ := strings.Cut(line, ":")
		switch strings.TrimSpace(k) {
		case "Trust mode":
			port.OnyxQoS.Trust = strings.TrimSpace(v)
		case "Egress Interface":
			egress = strings.TrimSpace(v) == port.Name
		}
		if f := strings.Fields(line); egress && len(f) == 4 && f[0] == "3" {
			if n, err := strconv.Atoi(f[3]); err == nil && n >= 0 && n < 8 {
				port.OnyxQoS.TrafficClass = &n
			}
		}
	}
}

func parseOnyxECN(byName map[string]*model.Interface, congestion string) {
	var port *model.Interface
	match := false
	for _, line := range strings.Split(congestion, "\n") {
		k, v, _ := strings.Cut(line, ":")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if strings.HasPrefix(k, "Interface ") {
			port = nil
			if k == "Interface ethernet" {
				port = byName["Eth"+strings.TrimSuffix(v, ":")]
			}
			match = false
		}
		if port == nil || port.OnyxQoS.TrafficClass == nil {
			continue
		}
		detail, q := port.OnyxQoS, port.QoS
		if strings.HasPrefix(k, "TC-") {
			match = k == "TC-"+strconv.Itoa(*detail.TrafficClass)
		}
		if !match {
			continue
		}
		switch k {
		case "Mode":
			switch strings.ToLower(v) {
			case "ecn", "both", "red", "none":
				on := strings.EqualFold(v, "ecn") || strings.EqualFold(v, "both")
				q.Marking = &on
				detail.Mode = strings.ToLower(v)
			}
		case "Minimum threshold":
			detail.Minimum = v
		case "Maximum threshold":
			detail.Maximum = v
		}
	}
	for _, p := range byName {
		q, d := p.QoS, p.OnyxQoS
		if q.Marking != nil && *q.Marking && strings.HasSuffix(d.Minimum, " KB") && strings.HasSuffix(d.Maximum, " KB") {
			min, e1 := strconv.Atoi(strings.TrimSuffix(d.Minimum, " KB"))
			max, e2 := strconv.Atoi(strings.TrimSuffix(d.Maximum, " KB"))
			if e1 == nil && e2 == nil && min >= 0 && max >= min {
				q.MinKiB, q.MaxKiB = min, max
			}
		}
	}
}

func (d device) CheckQoS(ctx context.Context, ports []string) ([]model.CommandResult, error) {
	commands := []string{"show dcb priority-flow-control", "show qos"}
	for _, port := range ports {
		if !onyxPort.MatchString(port) {
			return nil, errors.New("invalid Onyx port")
		}
		commands = append(commands, "show interfaces ethernet "+strings.TrimPrefix(port, "Eth")+" congestion-control")
	}
	return transport.CheckSwitch(ctx, d.address, d.config, startCLI, commands)
}
