package driver

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// Nexus 93180YC-FX3, standalone NX-OS. All CLI commands are fixed and
// read-only. The lab's FakeNOS telemetry protocol is never used here.
type nxos struct {
	address string
	config  *ssh.ClientConfig
}

func (n nxos) Capabilities() Capabilities                     { return Capabilities{Kind: "switch", Transport: "ssh"} }
func (n nxos) Snapshot(ctx context.Context) (Snapshot, error) { return n.snapshot(ctx, switchFull) }
func (n nxos) ReadQoS(ctx context.Context) (Snapshot, error)  { return n.snapshot(ctx, switchReadQoS) }
func (n nxos) snapshot(ctx context.Context, mode switchReadMode) (Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cli, closeCLI, err := connectSwitch(ctx, n.address, n.config)
	if err != nil {
		return Snapshot{}, err
	}
	defer closeCLI()
	return cli.collectNXOS(n.address, mode)
}

func (cli *switchCLI) collectNXOS(address string, mode switchReadMode) (Snapshot, error) {
	s := Snapshot{Time: time.Now().UTC(), Target: address, LLDP: "unavailable"}
	if cli.hostname == "" {
		_, prompt, err := cli.read()
		if err != nil {
			return s, err
		}
		if prompt != "#" {
			return s, errors.New("NX-OS requires a privileged read-only session")
		}
		if _, err = cli.run("terminal length 0"); err != nil {
			return s, err
		}
	}
	s.Hostname = cli.hostname
	if mode == switchFull {
		raw, err := cli.run("show version | json")
		if err != nil {
			return s, err
		}
		v := nxObject(raw)
		s.ProductVersion = nxValue(v, "kickstart_ver_str", "sys_ver_str")
		s.ProductModel = nxValue(v, "chassis_id", "chassis_name")
		if host := nxValue(v, "host_name"); host != "" {
			s.Hostname = host
		}
	}
	raw, err := cli.run("show interface | json")
	if err != nil {
		return s, err
	}
	s.Interfaces, err = nxPorts(raw)
	if err != nil || mode == switchSample {
		return s, err
	}
	if mode == switchFull {
		raw, err = cli.run("show lldp neighbors detail | json")
		if err != nil {
			return s, err
		}
		if neighbors, ok := nxPeers(raw); ok {
			s.Neighbors = neighbors
			s.LLDP = "nxos"
		}
	}
	pfc, err := cli.run("show interface priority-flow-control | json")
	if err != nil {
		return s, err
	}
	// Only fetch QoS policy definitions and bindings, never the full config.
	policies, err := cli.run("show running-config ipqos")
	if err != nil {
		return s, err
	}
	addNXQoS(s.Interfaces, pfc, policies)
	return s, nil
}

type nxRow = map[string]any

// Skip the terminal command echo. Keep counters above 2^53 exact.
func nxObject(raw string) nxRow {
	start := strings.IndexByte(raw, '{')
	if start < 0 {
		return nil
	}
	var obj nxRow
	dec := json.NewDecoder(strings.NewReader(raw[start:]))
	dec.UseNumber()
	if dec.Decode(&obj) != nil {
		return nil
	}
	return obj
}
func nxValue(row nxRow, keys ...string) string {
	for _, k := range keys {
		switch v := row[k].(type) {
		case string:
			if s := strings.TrimSpace(v); s != "" {
				return s
			}
		case json.Number:
			return v.String()
		}
	}
	return ""
}

// NX-OS returns an object instead of an array for a single row.
func nxRows(data nxRow, key string) []nxRow {
	table, _ := data["TABLE_"+key].(nxRow)
	switch rows := table["ROW_"+key].(type) {
	case nxRow:
		return []nxRow{rows}
	case []any:
		out := make([]nxRow, 0, len(rows))
		for _, item := range rows {
			r, ok := item.(nxRow)
			if !ok {
				return nil
			}
			out = append(out, r)
		}
		return out
	}
	return nil
}

var nxCounters = map[string]string{
	"eth_inbytes": "rx_bytes", "eth_outbytes": "tx_bytes",
	"eth_inpkts": "rx_packets", "eth_outpkts": "tx_packets",
	"eth_inerr": "rx_errors", "eth_outerr": "tx_errors",
	"eth_indiscard": "rx_dropped", "eth_outdiscard": "tx_dropped",
	"eth_inpause": "rx_pause_packets", "eth_outpause": "tx_pause_packets",
	"eth_crc": "rx_crc_errors",
}

func nxPorts(raw string) ([]Interface, error) {
	var ports []Interface
	seen := map[string]bool{}
	for _, r := range nxRows(nxObject(raw), "interface") {
		name := short(nxValue(r, "interface"))
		if !ethernet.MatchString(name) {
			continue
		}
		state := strings.ToLower(nxValue(r, "state"))
		if seen[name] || state == "" {
			return nil, errors.New("invalid or duplicate NX-OS interface")
		}
		seen[name] = true
		p := Interface{Name: name, State: state, Speed: nxValue(r, "eth_speed"), MAC: nxValue(r, "eth_hw_addr")}
		for key, label := range nxCounters {
			v, err := strconv.ParseUint(nxValue(r, key), 10, 64)
			if err != nil {
				continue
			}
			if p.Counters == nil {
				p.Counters = map[string]*uint64{}
			}
			p.Counters[label] = &v
		}
		ports = append(ports, p)
	}
	if len(ports) == 0 {
		return nil, errors.New("missing NX-OS Ethernet interfaces")
	}
	return ports, nil
}

var nxNetdev = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,14}$`)

func nxPeers(raw string) ([]Neighbor, bool) {
	data := nxObject(raw)
	rows := nxRows(data, "nbor_detail")
	if count := nxValue(data, "neigh_count"); count != "" {
		n, err := strconv.Atoi(count)
		if err != nil || n != len(rows) {
			return nil, false
		}
	} else if rows == nil {
		return nil, false
	}
	var peers []Neighbor
	for _, r := range rows {
		local := short(nxValue(r, "l_port_id"))
		if !ethernet.MatchString(local) {
			continue
		}
		name, port := nxValue(r, "sys_name", "chassis_id"), nxValue(r, "port_id")
		if name == "" || port == "" {
			continue
		}
		if _, err := net.ParseMAC(port); err == nil {
			if desc := nxValue(r, "port_desc"); nxNetdev.MatchString(desc) && !strings.EqualFold(desc, "unknown") {
				port = desc
			}
		}
		if ethernet.MatchString(port) {
			port = short(port)
		}
		peers = append(peers, Neighbor{Local: local, Remote: name, Port: port})
	}
	return peers, true
}
