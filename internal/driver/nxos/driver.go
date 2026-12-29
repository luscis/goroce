package nxos

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/luscis/goroce/internal/driver/internal/ethernet"
	"github.com/luscis/goroce/internal/driver/internal/portcfg"
	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
	"golang.org/x/crypto/ssh"
)

// Nexus 93180YC-FX3, standalone NX-OS. All CLI commands are fixed and
// read-only. The lab's FakeNOS telemetry protocol is never used here.
type device struct {
	address string
	config  *ssh.ClientConfig
}

func New(address string, config *ssh.ClientConfig) model.Driver { return device{address, config} }

func (d device) SampleInterfaces(ctx context.Context) (model.Snapshot, error) {
	return d.snapshot(ctx, transport.Sample)
}

func (d device) OpenInterfaceSampler(ctx context.Context) (func() (model.Snapshot, error), error) {
	return transport.OpenSwitchSampler(ctx, d.address, d.config, collect)
}

func (n device) Capabilities() model.Capabilities {
	return model.Capabilities{Kind: "switch", Transport: "ssh"}
}

func (n device) Snapshot(ctx context.Context) (model.Snapshot, error) {
	return n.snapshot(ctx, transport.Full)
}

func (n device) ReadQoS(ctx context.Context) (model.Snapshot, error) {
	return n.snapshot(ctx, transport.ReadQoS)
}

func (n device) snapshot(ctx context.Context, mode transport.ReadMode) (model.Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, model.ReadTimeout(mode == transport.Full))
	defer cancel()
	cli, closeCLI, err := transport.ConnectSwitch(ctx, n.address, n.config)
	if err != nil {
		return model.Snapshot{}, err
	}
	defer closeCLI()
	return collect(cli, n.address, mode)
}

var nexus93180 = regexp.MustCompile(`(?i)(?:^|[[:space:]])(?:N9K-)?C?93180YC-FX3(?:$|[[:space:]])`)

func startCLI(cli *transport.CLI) error {
	if cli.ProductModel == "" {
		_, prompt, err := cli.Read()
		if err != nil {
			return err
		}
		if prompt != "#" {
			return errors.New("NX-OS requires a privileged read-only session")
		}
		if _, err = cli.Run("terminal length 0"); err != nil {
			return err
		}
		raw, err := cli.Run("show version | json")
		if err != nil {
			return err
		}
		v := nxObject(raw)
		chassis := nxValue(v, "chassis_id", "chassis_id_str")
		version := nxValue(v, "kickstart_ver_str", "sys_ver_str")
		if !nexus93180.MatchString(chassis) {
			return model.UnsupportedModel("Cisco Nexus 93180YC-FX3").Detected(chassis, version)
		}
		cli.ProductModel, cli.ProductVersion = chassis, version
		if host := nxValue(v, "host_name"); host != "" {
			cli.ReportedHostname = host
		}
	}
	return nil
}

func collect(cli *transport.CLI, address string, mode transport.ReadMode) (model.Snapshot, error) {
	s := model.Snapshot{Time: time.Now().UTC(), Target: address, LLDP: "unavailable"}
	if err := startCLI(cli); err != nil {
		return s, err
	}
	s.Hostname = cli.Hostname
	if cli.ReportedHostname != "" {
		s.Hostname = cli.ReportedHostname
	}
	s.ProductModel, s.ProductVersion = cli.ProductModel, cli.ProductVersion
	raw, err := cli.Run("show interface | json")
	if err != nil {
		return s, err
	}
	s.Interfaces, err = nxPorts(raw)
	if err != nil {
		return s, err
	}
	if mode == transport.Full {
		raw, err = cli.Run("show lldp neighbors detail | json")
		if err != nil {
			return s, err
		}
		if neighbors, ok := nxPeers(raw); ok {
			s.Neighbors = neighbors
			s.LLDP = "nxos"
		}
	}
	pfc, err := cli.Run("show interface priority-flow-control detail | json")
	if err != nil {
		return s, err
	}
	addNXPFCCounters(s.Interfaces, pfc)
	if mode == transport.Sample {
		return s, nil
	}
	// Only fetch QoS policy definitions and bindings, never the full config.
	policies, err := cli.Run("show running-config ipqos")
	if err != nil {
		return s, err
	}
	addNXQoS(s.Interfaces, pfc, policies)
	if mode == transport.Full {
		var lldp *model.PortPlan
		if on, err := globalLLDP(cli); err == nil {
			lldp = &model.PortPlan{Global: on, Ports: map[string]model.PortSettings{}}
		}
		vlans := map[string]model.PortSettings{}
		if raw, err := cli.Run("show running-config interface"); err == nil {
			for name, lines := range nxInterfaceBlocks(raw) {
				if v, err := portSettings("vlan", lines); err == nil {
					vlans[name] = v
				}
				if ag, err := portSettings("lacp", lines); err == nil {
					v := vlans[name]
					v.LACP, v.Group = ag.LACP, ag.Group
					vlans[name] = v
				}
				if lldp != nil && lldp.Global {
					lldp.Ports[name], _ = portSettings("lldp", lines)
				}
			}
		}
		portcfg.Record(s.Interfaces, vlans, lldp)
	}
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

func nxPorts(raw string) ([]model.Interface, error) {
	var ports []model.Interface
	seen := map[string]bool{}
	for _, r := range nxRows(nxObject(raw), "interface") {
		name := ethernet.Short(nxValue(r, "interface"))
		if !ethernet.Valid(name) {
			continue
		}
		state := strings.ToLower(nxValue(r, "state"))
		if seen[name] || state == "" {
			return nil, errors.New("invalid or duplicate NX-OS interface")
		}
		seen[name] = true
		p := model.Interface{Name: name, State: state, Description: ethernet.Description(name, nxValue(r, "desc", "description", "eth_desc")), Speed: nxValue(r, "eth_speed"), MAC: ethernet.MAC(nxValue(r, "eth_hw_addr"))}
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

func addNXPFCCounters(ports []model.Interface, raw string) {
	byName := map[string]nxRow{}
	for _, row := range nxRows(nxObject(raw), "pfc_interface") {
		byName[ethernet.Short(nxValue(row, "if_name_str"))] = row
	}
	for i := range ports {
		p := &ports[i]
		for _, dir := range []string{"rx", "tx"} {
			v := nxValue(byName[p.Name], dir+"_ppp_cos_3")
			n, err := strconv.ParseUint(strings.ReplaceAll(v, ",", ""), 10, 64)
			if err != nil {
				continue
			}
			if p.Counters == nil {
				p.Counters = map[string]*uint64{}
			}
			p.Counters[dir+"_prio3_pause"] = &n
		}
	}
}

var nxNetdev = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,14}$`)

func nxPeers(raw string) ([]model.Neighbor, bool) {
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
	var peers []model.Neighbor
	for _, r := range rows {
		local := ethernet.Short(nxValue(r, "l_port_id"))
		if !ethernet.Valid(local) {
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
		if ethernet.Valid(port) {
			port = ethernet.Short(port)
		}
		peers = append(peers, model.Neighbor{Local: local, Remote: name, Port: port})
	}
	return peers, true
}
