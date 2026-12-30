// Package networkos reads NetworkOS E550 24T16X switches over SSH or Telnet.
package networkos

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/luscis/goroce/internal/driver/internal/ethernet"
	"github.com/luscis/goroce/internal/driver/internal/portcfg"
	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
)

const chassis = "E550 24T16X"

type device struct {
	address string
	config  transport.SwitchConfig
}

func New(address string, config transport.SwitchConfig) model.Driver { return device{address, config} }

func (d device) Capabilities() model.Capabilities {
	return model.Capabilities{Kind: "switch", Transport: d.config.Protocol()}
}

func (d device) Snapshot(ctx context.Context) (model.Snapshot, error) {
	return d.snapshot(ctx, transport.Full)
}

func (d device) SampleInterfaces(ctx context.Context) (model.Snapshot, error) {
	return d.snapshot(ctx, transport.Sample)
}

func (d device) OpenInterfaceSampler(ctx context.Context) (func() (model.Snapshot, error), error) {
	return transport.OpenSwitchSampler(ctx, d.address, d.config, collect)
}

func (d device) snapshot(ctx context.Context, mode transport.ReadMode) (model.Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, model.ReadTimeout(mode == transport.Full))
	defer cancel()
	cli, closeCLI, err := transport.ConnectSwitch(ctx, d.address, d.config)
	if err != nil {
		return model.Snapshot{}, err
	}
	defer closeCLI()
	return collect(cli, d.address, mode)
}

var version = regexp.MustCompile(`(?m)^NetworkOS Software, ([^,\s]+), Version ([0-9]+\.[^\s]+)\s*$`)
var hardware = regexp.MustCompile(`(?m)^Hardware Type is (\S+)\s*$`)

func start(cli *transport.CLI) error {
	if cli.ProductModel == chassis {
		return nil
	}
	_, prompt, err := cli.Read()
	if err != nil {
		return err
	}
	if prompt != "#" {
		return errors.New("NetworkOS requires a privileged read-only session")
	}
	if _, err = cli.Run("terminal length 0"); err != nil {
		return err
	}
	raw, err := cli.Run("show version")
	if err != nil {
		return err
	}
	m, hw := version.FindStringSubmatch(raw), hardware.FindStringSubmatch(raw)
	const expected = model.UnsupportedModel("NetworkOS " + chassis + " 7.x")
	if m == nil {
		return expected
	}
	if hw == nil {
		return expected.Detected("", m[2])
	}
	product := m[1] + " " + hw[1]
	if product != chassis || !strings.HasPrefix(m[2], "7.") {
		return expected.Detected(product, m[2])
	}
	cli.ProductModel, cli.ProductVersion = chassis, m[2]
	return nil
}

func collect(cli *transport.CLI, address string, mode transport.ReadMode) (model.Snapshot, error) {
	s := model.Snapshot{Target: address, Time: time.Now().UTC(), LLDP: "unavailable"}
	if err := start(cli); err != nil {
		return s, err
	}
	s.Hostname, s.ProductModel, s.ProductVersion = cli.Hostname, cli.ProductModel, cli.ProductVersion
	s.CounterTime = time.Now().UTC()
	raw, err := cli.Run("show interface")
	s.CounterEnd = time.Now().UTC()
	if err != nil {
		return s, err
	}
	s.Interfaces, err = ports(raw)
	if err != nil || mode == transport.Sample {
		return s, err
	}
	names := make([]string, len(s.Interfaces))
	for i, p := range s.Interfaces {
		names[i] = p.Name
	}
	reader := portReader{cli}
	vlans, _ := reader.read("vlan", names)
	lldp, err := reader.read("lldp", names)
	if err != nil && !lldp.Global {
		portcfg.Record(s.Interfaces, vlans.Ports, nil)
		return s, nil
	}
	portcfg.Record(s.Interfaces, vlans.Ports, &lldp)
	if !lldp.Global {
		s.LLDP = "disabled"
		return s, nil
	}
	raw, err = cli.Run("show lldp neighbor")
	if err != nil {
		return s, err
	}
	s.Neighbors, s.LLDP = neighbors(raw)
	return s, nil
}

var (
	physical     = regexp.MustCompile(`^eth-0-([1-9]|[1-3][0-9]|40)$`)
	speed        = regexp.MustCompile(`^Speed - ([0-9]+)([MG])b/s`)
	counters     = regexp.MustCompile(`([0-9]+) (packets input|packets output|input errors|output errors|CRC|pause input|pause output|output discard)\b(?:, ([0-9]+) bytes)?`)
	counterNames = map[string]string{"input errors": "rx_errors", "output errors": "tx_errors", "CRC": "rx_crc_errors", "pause input": "rx_pause_packets", "pause output": "tx_pause_packets", "output discard": "tx_dropped"}
)

func ports(raw string) ([]model.Interface, error) {
	out := make([]model.Interface, 40)
	var p *model.Interface
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if state, ok := strings.CutPrefix(line, "Interface current state:"); ok {
			if p != nil {
				p.State = strings.ToLower(strings.TrimSpace(state))
			}
			continue
		}
		if name, ok := strings.CutPrefix(line, "Interface "); ok {
			p = nil
			if m := physical.FindStringSubmatch(name); m != nil {
				n, _ := strconv.Atoi(m[1])
				p = &out[n-1]
				if p.Name != "" {
					return nil, errors.New("duplicate E550 interface")
				}
				*p = model.Interface{Name: name, Counters: map[string]*uint64{}}
			}
			continue
		}
		if p == nil {
			continue
		}
		if ethernet.ReadDescription(p, line) {
			continue
		}
		if addr, ok := strings.CutPrefix(line, "Hardware is Ethernet, address is "); ok {
			mac, _, _ := strings.Cut(addr, " ")
			p.MAC = ethernet.MAC(mac)
		} else if m := speed.FindStringSubmatch(line); m != nil {
			p.Speed = m[1] + m[2]
		} else if len(line) > 0 && line[0] >= '0' && line[0] <= '9' {
			for _, m := range counters.FindAllStringSubmatch(line, -1) {
				count, err := strconv.ParseUint(m[1], 10, 64)
				if err != nil {
					return nil, err
				}
				if key := counterNames[m[2]]; key != "" {
					p.Counters[key] = &count
					continue
				}
				bytes, err := strconv.ParseUint(m[3], 10, 64)
				if err != nil {
					return nil, err
				}
				dir := "rx_"
				if m[2] == "packets output" {
					dir = "tx_"
				}
				p.Counters[dir+"packets"], p.Counters[dir+"bytes"] = &count, &bytes
			}
		}
	}
	for _, p := range out {
		if p.State == "" || p.Counters["rx_bytes"] == nil || p.Counters["tx_bytes"] == nil {
			return nil, errors.New("incomplete E550 interface table")
		}
	}
	return out, nil
}

var neighborHeader = regexp.MustCompile(`^Local Port (eth-0-\d+) has (\d+) neighbor\(s\)`)

func neighbors(raw string) ([]model.Neighbor, string) {
	var peers []model.Neighbor
	var peer model.Neighbor
	expected := 0
	found := false
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if m := neighborHeader.FindStringSubmatch(line); m != nil {
			peer = model.Neighbor{}
			if physical.MatchString(m[1]) {
				found = true
				peer.Local = m[1]
				n, _ := strconv.Atoi(m[2])
				expected += n
			}
			continue
		}
		if peer.Local == "" {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "system name":
			peer.Remote = value
		case "port id":
			peer.Port = value
		}
		if peer.Remote != "" && peer.Port != "" {
			peers = append(peers, peer)
			peer = model.Neighbor{Local: peer.Local}
		}
	}
	if !found || len(peers) != expected {
		return nil, "unavailable"
	}
	return peers, "networkos"
}
