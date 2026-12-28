package driver

import (
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

type onyx struct {
	address string
	config  *ssh.ClientConfig
}

func (o onyx) Capabilities() Capabilities { return Capabilities{Kind: "switch", Transport: "ssh"} }

var onyxPasswordPrompt = regexp.MustCompile(`(?i)^(?:\([^()]+\)\s*)?password:\s*$`)

// Onyx can advertise only publickey and keyboard-interactive. Never send
// a stored password in response to an echoing prompt, OTP or password reset.
func OnyxPassword(password string) ssh.AuthMethod {
	return ssh.KeyboardInteractive(func(_, _ string, questions []string, echo []bool) ([]string, error) {
		if len(questions) == 0 {
			return nil, nil
		}
		if len(questions) != 1 || len(echo) != 1 || echo[0] || !onyxPasswordPrompt.MatchString(strings.TrimSpace(questions[0])) {
			return nil, errors.New("unexpected Onyx authentication challenge")
		}
		return []string{password}, nil
	})
}

func (o onyx) Snapshot(ctx context.Context) (Snapshot, error) { return o.snapshot(ctx, switchFull) }

func (o onyx) snapshot(ctx context.Context, readMode switchReadMode) (Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cli, closeCLI, err := connectSwitch(ctx, o.address, o.config)
	if err != nil {
		return Snapshot{}, err
	}
	defer closeCLI()
	return cli.collectOnyx(o.address, readMode)
}

func (cli *switchCLI) collectOnyx(address string, readMode switchReadMode) (Snapshot, error) {
	s := Snapshot{Target: address, Time: time.Now().UTC(), LLDP: "unavailable"}
	if cli.hostname == "" {
		_, mode, err := cli.read()
		if err != nil {
			return s, err
		}

		if mode == ">" {
			if _, err = cli.run("enable"); err != nil {
				return s, err
			}
		}
		if _, err = cli.run("no cli session paging enable"); err != nil {
			return s, err
		}
	}
	s.Hostname = cli.hostname
	if readMode == switchFull {
		version, err := cli.run("show version")
		if err != nil {
			return s, err
		}
		for _, line := range strings.Split(version, "\n") {
			key, v, _ := strings.Cut(line, ":")
			switch strings.TrimSpace(key) {
			case "Product release":
				s.ProductVersion = strings.TrimSpace(v)
			case "Product model":
				s.ProductModel = strings.TrimSpace(v)
			}
		}
	}
	status, err := cli.run("show interfaces ethernet status")
	if err != nil {
		return s, err
	}
	s.Interfaces, err = onyxStatus(status)
	if err != nil {
		return s, err
	}
	if readMode == switchReadQoS {
		return s, cli.readOnyxQoS(s.Interfaces)
	}
	counters, err := cli.run("show interfaces ethernet counters")
	if err != nil {
		return s, err
	}
	addOnyxCounters(s.Interfaces, counters)
	if readMode == switchSample {
		for _, nic := range s.Interfaces {
			if len(nic.Counters) > 0 {
				return s, nil
			}
		}
		return s, errors.New("missing Onyx Ethernet counters")
	}
	remote, err := cli.run("show lldp remote")
	if err != nil {
		return s, err
	}
	neighbors, available := onyxNeighbors(remote)
	if available {
		s.LLDP = "onyx"
		s.Neighbors = neighbors
	}
	// lldpd normally advertises the MAC as its port ID. The description
	// carries the netdev name, even for a standby member of a bond.
	for j, n := range s.Neighbors {
		if _, err := net.ParseMAC(n.Port); err != nil {
			continue
		}
		reply, err := cli.run("show lldp interfaces ethernet " + strings.TrimPrefix(n.Local, "Eth") + " remote")
		if err != nil {
			return s, err
		}
		s.Neighbors[j].Port = onyxRemotePort(reply, n)
	}
	return s, cli.readOnyxQoS(s.Interfaces)
}

var (
	onyxPort   = regexp.MustCompile(`^Eth[0-9]+/[0-9]+(?:/[0-9]+)?$`)
	onyxSpeed  = regexp.MustCompile(`(?i)^[0-9]+(?:\.[0-9]+)?[GMT](?:bps|x[0-9]+)?$`)
	onyxNetdev = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,14}$`)
)

func onyxStatus(raw string) ([]Interface, error) {
	var ports []Interface
	seen := map[string]bool{}
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || !onyxPort.MatchString(fields[0]) {
			continue
		}
		nic := Interface{Name: fields[0], State: strings.ToLower(fields[1])}
		if seen[nic.Name] {
			return nil, fmt.Errorf("duplicate Onyx port %s", nic.Name)
		}
		seen[nic.Name] = true
		for j := 2; j < len(fields); j++ {
			speed := fields[j]
			if j+1 < len(fields) && fields[j+1] == "Gbps" {
				speed += "Gbps"
			}
			if onyxSpeed.MatchString(speed) {
				nic.Speed = speed
				break
			}
		}
		ports = append(ports, nic)
	}
	if len(ports) == 0 {
		return nil, errors.New("missing Onyx Ethernet status")
	}
	return ports, nil
}

var onyxFields = map[string]string{
	"packets": "packets", "bytes": "bytes", "unicast packets": "unicast_packets",
	"multicast packets": "multicast_packets", "broadcast packets": "broadcast_packets",
	"discard packets": "dropped", "error packets": "errors", "pause packets": "pause_packets",
	"fcs errors": "fcs_errors", "symbol errors": "symbol_errors", "hoq discard packets": "hoq_dropped",
	"undersize packets": "undersize_packets", "oversize packets": "oversize_packets",
	"ecn marked packets": "ecn_marks",
}

func addOnyxCounters(ports []Interface, raw string) {
	byPort := make(map[string]*Interface, len(ports))
	for i := range ports {
		byPort[ports[i].Name] = &ports[i]
	}
	var port *Interface
	var direction string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Eth") {
			name, tail, ok := strings.Cut(line, ":")
			port, direction = byPort[name], ""
			if !ok {
				port = nil
			}
			line = strings.TrimSpace(tail)
		}
		if port == nil {
			continue
		}
		switch strings.ToLower(line) {
		case "rx:":
			direction = "rx_"
			continue
		case "tx:":
			direction = "tx_"
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 || direction == "" {
			continue
		}
		field := onyxFields[strings.ToLower(strings.Join(fields[1:], " "))]
		if field == "" {
			continue
		}
		value, err := strconv.ParseUint(strings.ReplaceAll(fields[0], ",", ""), 10, 64)
		if err != nil {
			continue
		}
		if port.Counters == nil {
			port.Counters = map[string]*uint64{}
		}
		port.Counters[direction+field] = &value
	}
}

// Accept only a recognized LLDP table. A denied command is different
// from a successful scan with no neighbors.
func onyxNeighbors(raw string) ([]Neighbor, bool) {
	var peers []Neighbor
	available := false
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if strings.Join(fields, " ") == "Local Interface Device ID Port ID System Name" {
			available = true
			continue
		}
		if !available || len(fields) < 3 || !onyxPort.MatchString(fields[0]) {
			continue
		}
		port := fields[2]
		rest := fields[3:]
		if strings.EqualFold(port, "ethernet") && len(rest) > 0 && onyxPort.MatchString("Eth"+rest[0]) {
			port = "Eth" + rest[0]
			rest = rest[1:]
		}
		remote := strings.Join(rest, " ")
		if remote == "" || remote == "-" || strings.EqualFold(remote, "not advertised") {
			remote = fields[1]
		}
		peers = append(peers, Neighbor{Local: fields[0], Remote: remote, Port: port})
	}
	return peers, available
}

func onyxRemotePort(raw string, n Neighbor) string {
	var port, desc, sys, found string
	check := func() bool {
		if strings.EqualFold(port, n.Port) && strings.EqualFold(sys, n.Remote) && onyxNetdev.MatchString(desc) && !strings.EqualFold(desc, "unknown") {
			if found != "" && found != desc {
				return false
			}
			found = desc
		}
		return true
	}
	for _, line := range strings.Split(raw, "\n") {
		key, val, _ := strings.Cut(line, ":")
		val = strings.TrimSpace(val)
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "remote index":
			if !check() {
				return n.Port
			}
			port, desc, sys = "", "", ""
		case "remote port-id":
			port, _, _ = strings.Cut(val, ";")
			port = strings.TrimSpace(port)
		case "remote port description":
			desc = val
		case "remote system name":
			sys = val
		}
	}
	if check() && found != "" {
		return found
	}
	return n.Port
}
