package huawei

import (
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/luscis/goroce/internal/driver/internal/ethernet"
	"github.com/luscis/goroce/internal/driver/model"
)

var (
	physical        = regexp.MustCompile(`^GigabitEthernet0/0/([1-9]|1[0-9]|2[0-8])$`)
	state           = regexp.MustCompile(`^(\S+) current state\s*:\s*(.+)$`)
	hardwareAddress = regexp.MustCompile(`(?i)^(?:IP Sending Frames[^,]*,\s*)?Hardware address is\s+(\S+)`)
	speed           = regexp.MustCompile(`^Speed\s*:\s*([0-9]+),`)
	totals          = regexp.MustCompile(`^(Input|Output):\s+([0-9]+) packets,\s+([0-9]+) bytes$`)
	detail          = regexp.MustCompile(`(Discard|Pause|Total Error|CRC):\s+([0-9]+)`)
	peerHeader      = regexp.MustCompile(`^(\S+) has [0-9]+ neighbor\(s\):$`)
	interfaceName   = regexp.MustCompile(`^[a-zA-Z0-9_./:-]{1,64}$`)
)

func ports(raw string) ([]model.Interface, error) {
	var out []model.Interface
	var port *model.Interface
	var direction string
	seen := map[string]bool{}
	add := func(key, value string) {
		if n, err := strconv.ParseUint(value, 10, 64); err == nil {
			port.Counters[direction+key] = &n
		}
	}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if m := state.FindStringSubmatch(line); m != nil {
			port = nil
			direction = ""
			if !physical.MatchString(m[1]) {
				continue
			}
			if seen[m[1]] {
				return nil, errors.New("duplicate VRP interface")
			}
			seen[m[1]] = true
			link := "down"
			if strings.EqualFold(m[2], "UP") {
				link = "up"
			}
			out = append(out, model.Interface{Name: m[1], State: link, Counters: map[string]*uint64{}})
			port = &out[len(out)-1]
			continue
		}
		if port == nil {
			continue
		}
		if ethernet.ReadDescription(port, line) {
			continue
		}
		if m := hardwareAddress.FindStringSubmatch(line); m != nil {
			port.MAC = ethernet.MAC(m[1])
		} else if m := speed.FindStringSubmatch(line); m != nil {
			port.Speed = m[1] + "M"
		} else if m := totals.FindStringSubmatch(line); m != nil {
			direction = "rx_"
			if m[1] == "Output" {
				direction = "tx_"
			}
			add("packets", m[2])
			add("bytes", m[3])
		} else if direction != "" {
			for _, m := range detail.FindAllStringSubmatch(line, -1) {
				switch m[1] {
				case "Discard":
					add("dropped", m[2])
				case "Pause":
					add("pause_packets", m[2])
				case "Total Error":
					add("errors", m[2])
				case "CRC":
					add("crc_errors", m[2])
				}
			}
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no VRP physical ports")
	}
	for _, p := range out {
		if p.Counters["rx_bytes"] == nil || p.Counters["tx_bytes"] == nil {
			return nil, errors.New("incomplete VRP interface counters")
		}
	}
	return out, nil
}

func neighbors(raw string) ([]model.Neighbor, string) {
	var peers []model.Neighbor
	var local, remote, id, kind, description string
	status := "unavailable"
	flush := func() {
		if physical.MatchString(local) && remote != "" && id != "" {
			// Linux LLDP often uses a MAC as Port ID and the netdev as description.
			if kind == "MAC address" && interfaceName.MatchString(description) {
				id = description
			}
			peers = append(peers, model.Neighbor{Local: local, Remote: remote, Port: id})
		}
		remote, id, kind, description = "", "", "", ""
	}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if m := peerHeader.FindStringSubmatch(line); m != nil {
			flush()
			local = m[1]
			status = "huawei"
			continue
		}
		key, value, _ := strings.Cut(line, ":")
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "Neighbor index":
			flush()
		case "System name":
			remote = value
		case "Port ID":
			id = value
		case "Port ID type":
			kind = value
		case "Port description":
			description = value
		}
	}
	flush()
	if status == "unavailable" && strings.Contains(strings.ToLower(raw), "lldp is not enabled") {
		status = "disabled"
	}
	return peers, status
}
