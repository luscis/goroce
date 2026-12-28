package driver

import (
	"context"
	"slices"
	"strconv"
	"strings"
)

// OnyxQoS preserves observations which don't fit a writable QoS target.
// Thresholds keep their units (KB or %). Onyx does not report probability.
type OnyxQoS struct {
	Mode         string `json:",omitempty"`
	Trust        string `json:",omitempty"`
	TrafficClass *int   `json:",omitempty"`
	PFCAdmin     string `json:",omitempty"`
	PFCOper      string `json:",omitempty"`
	Minimum      string `json:",omitempty"`
	Maximum      string `json:",omitempty"`
}

// ReadQoS skips counters and LLDP, which are expensive on the serial CLI.
func (o onyx) ReadQoS(ctx context.Context) (Snapshot, error) {
	return o.snapshot(ctx, switchReadQoS)
}

func (cli *switchCLI) readOnyxQoS(ports []Interface) error {
	pfc, err := cli.run("show dcb priority-flow-control")
	if err != nil {
		return err
	}
	mapping, err := cli.run("show qos")
	if err != nil {
		return err
	}
	var congestion strings.Builder
	for _, r := range onyxRanges(ports) {
		raw, err := cli.run("show interfaces ethernet " + r + " congestion-control")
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
func onyxRanges(ports []Interface) []string {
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

func addOnyxQoS(ports []Interface, pfc, mapping, congestion string) {
	byName := map[string]*Interface{}
	for i := range ports {
		p := &ports[i]
		byName[p.Name] = p
		p.QoS = &QoS{}
		p.OnyxQoS = &OnyxQoS{}
	}
	parseOnyxPFC(byName, pfc)
	parseOnyxMapping(byName, mapping)
	parseOnyxECN(byName, congestion)
	for i := range ports {
		if *ports[i].OnyxQoS == (OnyxQoS{}) {
			ports[i].OnyxQoS = nil
		}
		if *ports[i].QoS == (QoS{}) {
			ports[i].QoS = nil
		}
	}
}

func parseOnyxPFC(byName map[string]*Interface, pfc string) {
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

func parseOnyxMapping(byName map[string]*Interface, mapping string) {
	// Follow the egress switch-priority to TC mapping for priority 3.
	// The ingress DSCP table also contains rows of numbers.
	var port *Interface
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

func parseOnyxECN(byName map[string]*Interface, congestion string) {
	var port *Interface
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
