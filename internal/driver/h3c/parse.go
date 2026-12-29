package h3c

import (
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/luscis/goroce/internal/driver/internal/ethernet"
	"github.com/luscis/goroce/internal/driver/model"
)

var (
	router     = regexp.MustCompile(`^(?:GigabitEthernet|Ten-GigabitEthernet)[0-9]{1,2}/(?:[0-9]{1,2}/)?[0-9]{1,3}$`)
	fixed      = regexp.MustCompile(`^Ten-GigabitEthernet1/0/(?:[1-9]|1[0-9]|2[0-4])$`)
	modular    = regexp.MustCompile(`^(?:GigabitEthernet|Ten-GigabitEthernet|Twenty-FiveGigE|FortyGigE|HundredGigE)[0-9]{1,2}/[0-9]{1,2}/[1-9][0-9]{0,2}(?:/[1-9][0-9]?)?$`)
	speed      = regexp.MustCompile(`(?i)^([0-9]+)([GM])bps-speed mode`)
	totals     = regexp.MustCompile(`^(Input|Output) \(total\):\s+([0-9]+) packets,\s+([0-9]+) bytes`)
	pauses     = regexp.MustCompile(`([0-9]+) pauses\b`)
	errCount   = regexp.MustCompile(`^(Input|Output):\s+([0-9]+) (?:input|output) errors`)
	crc        = regexp.MustCompile(`^([0-9]+) CRC,`)
	peerHeader = regexp.MustCompile(`^LLDP neighbor-information of port [0-9]+\s*\[([^]]+)\]:`)
	netdev     = regexp.MustCompile(`^[a-zA-Z0-9_./:-]{1,64}$`)
)

func physical(chassis, name string) bool {
	return chassis == MSR3640 && router.MatchString(name) || chassis == S6520 && fixed.MatchString(name) || (chassis == S7503 || chassis == S5560 || chassis == WX2510H) && modular.MatchString(name)
}

func ports(raw, chassis string) ([]model.Interface, error) {
	var out []model.Interface
	seen := map[string]bool{}
	var p *model.Interface
	var previous, direction string
	add := func(key, val string) {
		if n, err := strconv.ParseUint(val, 10, 64); err == nil {
			p.Counters[key] = &n
		}
	}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		name := previous
		previous = line
		if state, ok := strings.CutPrefix(line, "Current state:"); ok {
			p = nil
			direction = ""
			if !physical(chassis, name) {
				continue
			}
			if seen[name] {
				return nil, errors.New("duplicate Comware port")
			}
			seen[name] = true
			link := "down"
			if strings.TrimSpace(state) == "UP" {
				link = "up"
			}
			out = append(out, model.Interface{Name: name, State: link, Counters: map[string]*uint64{}})
			p = &out[len(out)-1]
			continue
		}
		if p == nil {
			continue
		}
		if ethernet.ReadDescription(p, line) {
			continue
		}
		if _, addr, ok := strings.Cut(line, "hardware address:"); ok {
			p.MAC = ethernet.MAC(addr)
		} else if m := speed.FindStringSubmatch(line); m != nil {
			p.Speed = m[1] + strings.ToUpper(m[2])
		} else if m := totals.FindStringSubmatch(line); m != nil {
			direction = "rx_"
			if m[1] == "Output" {
				direction = "tx_"
			}
			add(direction+"packets", m[2])
			add(direction+"bytes", m[3])
		} else if m := errCount.FindStringSubmatch(line); m != nil {
			if m[1] == "Input" {
				add("rx_errors", m[2])
			} else {
				add("tx_errors", m[2])
			}
		} else if m := crc.FindStringSubmatch(line); m != nil {
			add("rx_crc_errors", m[1])
		} else if direction != "" {
			if m := pauses.FindStringSubmatch(line); m != nil {
				add(direction+"pause_packets", m[1])
				direction = ""
			}
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no Comware physical ports")
	}
	for _, port := range out {
		if port.Counters["rx_bytes"] == nil || port.Counters["tx_bytes"] == nil {
			return nil, errors.New("incomplete Comware counters")
		}
	}
	return out, nil
}

func neighbors(raw, chassis string) ([]model.Neighbor, string) {
	var peers []model.Neighbor
	var local, remote, kind, id, desc string
	state := "unavailable"
	flush := func() {
		if physical(chassis, local) && remote != "" && remote != "-" && id != "" && id != "-" {
			if kind == "MAC address" && netdev.MatchString(desc) && desc != "-" {
				id = desc
			}
			peers = append(peers, model.Neighbor{Local: local, Remote: remote, Port: id})
		}
		remote, kind, id, desc = "", "", "", ""
	}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if m := peerHeader.FindStringSubmatch(line); m != nil {
			flush()
			local = m[1]
			state = "h3c"
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "LLDP neighbor index":
			flush()
		case "System name":
			remote = v
		case "Port ID type":
			kind = v
		case "Port ID":
			id = v
		case "Port description":
			desc = v
		}
	}
	flush()
	return peers, state
}
