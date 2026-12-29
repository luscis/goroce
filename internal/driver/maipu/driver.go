// Package maipu implements the read-only MyPower CLI for NSS5820-54XQFP(V1).
package maipu

import (
	"context"
	"errors"
	"fmt"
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

const chassis = "NSS5820-54XQFP(V1)"

type device struct {
	address string
	config  *ssh.ClientConfig
}

func New(address string, config *ssh.ClientConfig) model.Driver { return device{address, config} }

func (device) Capabilities() model.Capabilities {
	return model.Capabilities{Kind: "switch", Transport: "ssh"}
}

func (d device) Snapshot(ctx context.Context) (model.Snapshot, error) {
	return d.snapshot(ctx, transport.Full)
}

func (d device) SampleInterfaces(ctx context.Context) (model.Snapshot, error) {
	return d.snapshot(ctx, transport.Sample)
}

func (d device) ReadQoS(ctx context.Context) (model.Snapshot, error) {
	return d.snapshot(ctx, transport.ReadQoS)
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

func startCLI(cli *transport.CLI) error {
	if cli.ProductModel == chassis {
		return nil
	}
	_, prompt, err := cli.Read()
	if err != nil {
		return err
	}
	if prompt != "#" {
		return errors.New("MyPower requires a privileged read-only session")
	}
	raw, err := cli.Run("show version")
	if err != nil {
		return err
	}
	product, version := field(raw, "Hardware Model"), field(raw, "Software Version")
	if product != chassis {
		return model.UnsupportedModel(chassis).Detected(product, version)
	}
	cli.ProductModel, cli.ProductVersion = product, version
	return nil
}

func field(raw, key string) string {
	for _, line := range strings.Split(raw, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if ok && strings.TrimSpace(k) == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func collect(cli *transport.CLI, address string, mode transport.ReadMode) (model.Snapshot, error) {
	s := model.Snapshot{Target: address, Time: time.Now().UTC(), LLDP: "unavailable"}
	if err := startCLI(cli); err != nil {
		return s, err
	}
	s.Hostname, s.ProductModel, s.ProductVersion = cli.Hostname, cli.ProductModel, cli.ProductVersion
	brief, err := cli.Run("show interface switchport brief")
	if err != nil {
		return s, err
	}
	s.Interfaces, err = ports(brief)
	if err != nil {
		return s, err
	}
	if mode != transport.ReadQoS {
		s.CounterTime = time.Now().UTC()
		raw, err := cli.RunMyPowerTable("show interface switchport statistics")
		s.CounterEnd = time.Now().UTC()
		if err != nil {
			return s, err
		}
		if err = addCounters(s.Interfaces, raw); err != nil {
			return s, err
		}
	}
	if mode == transport.Sample {
		return s, nil
	}
	var lldp *model.PortPlan
	if mode == transport.Full {
		raw, err := cli.Run("show lldp")
		if err != nil {
			return s, err
		}
		switch strings.ToLower(field(raw, "Global status of LLDP")) {
		case "disable", "disabled":
			s.LLDP = "disabled"
			lldp = &model.PortPlan{}
		case "enable", "enabled":
			lldp = &model.PortPlan{Global: true, Ports: map[string]model.PortSettings{}}
			raw, err = cli.Run("show lldp neighbors")
			if err != nil {
				return s, err
			}
			if peers, ok := neighbors(raw); ok {
				s.Neighbors, s.LLDP = peers, "maipu"
			}
		}
	}
	pfc, err := cli.Run("show priority-flow-control")
	if err != nil {
		return s, err
	}
	ecn, err := cli.Run("show ecn")
	if err != nil {
		return s, err
	}
	addQoS(s.Interfaces, pfc, ecn)
	if mode == transport.Full {
		if raw, err := cli.RunMyPowerTable("show interface switchport"); err == nil {
			ethernet.AddMACs(s.Interfaces, raw, myPowerMACHeader, short)
		}
		cfg, _ := cli.Run(vlanCommand)
		vlans := inventorySettings(s.Interfaces, brief, cfg, lldp)
		portcfg.Record(s.Interfaces, vlans, lldp)
	}
	return s, nil
}

var myPowerMACHeader = regexp.MustCompile(`(?i)^(?:interface\s*:?\s*)?([a-z0-9-]+ *\d+(?:/\d+)*)(?:\s+is\s|(?:\s+.*information)?\s*:?$)`)

var physical = regexp.MustCompile(`^(?:te|40ge|100ge)0/[1-9][0-9]?(?:/[1-9][0-9]?)?$`)

func short(name string) string {
	return strings.Replace(strings.ToLower(name), "tengigabitethernet", "te", 1)
}

func ports(raw string) ([]model.Interface, error) {
	desc := -1
	var out []model.Interface
	seen := map[string]bool{}
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if f[0] == "Interface" {
			desc = strings.Index(line, "Desc")
			continue
		}
		name := short(f[0])
		if !physical.MatchString(name) {
			continue
		}
		if len(f) < 4 || seen[name] {
			return nil, errors.New("invalid or duplicate MyPower interface")
		}
		seen[name] = true
		p := model.Interface{Name: name, State: strings.ToLower(f[2])}
		if desc > 0 && desc < len(line) {
			p.Description = ethernet.Description(name, line[desc:])
		}
		if mbps, err := strconv.Atoi(f[3]); err == nil && mbps > 0 {
			p.Speed = fmt.Sprintf("%dM", mbps)
			if mbps%1000 == 0 {
				p.Speed = fmt.Sprintf("%dG", mbps/1000)
			}
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, errors.New("missing MyPower switchport table")
	}
	return out, nil
}

var counters = map[string]string{
	"RxOctets": "rx_bytes", "TxOctets": "tx_bytes",
	"RxErrorPkts": "rx_errors", "TxErrorPkts": "tx_errors",
	"RxDiscardPkts": "rx_dropped", "TxDiscardPkts": "tx_dropped",
	"TotalCRCErrors": "rx_crc_errors",
}

// Each port has its own block. A missing component leaves the directional
// packet count unknown. Never substitute the bidirectional TotalPkts.
func addCounters(ports []model.Interface, raw string) error {
	byName := map[string]*model.Interface{}
	for k := range ports {
		byName[ports[k].Name] = &ports[k]
	}
	var p *model.Interface
	values := map[string]uint64{}
	finish := func() {
		if p == nil {
			return
		}
		for _, dir := range []string{"Rx", "Tx"} {
			u, ok1 := values[dir+"UcastPkts"]
			m, ok2 := values[dir+"MulticastPkts"]
			b, ok3 := values[dir+"BroadcastPkts"]
			if ok1 && ok2 && ok3 && u+m >= u && u+m+b >= u+m {
				total := u + m + b
				p.Counters[strings.ToLower(dir)+"_packets"] = &total
			}
		}
	}
	for _, line := range strings.Split(raw, "\n") {
		key, v, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			continue
		}
		if name, header := strings.CutSuffix(key, " statistics information"); header {
			finish()
			clear(values)
			p = byName[short(name)]
			if p != nil {
				if p.Counters != nil {
					return errors.New("duplicate MyPower counter block")
				}
				p.Counters = map[string]*uint64{}
			}
			continue
		}
		if p == nil {
			continue
		}
		n, err := strconv.ParseUint(strings.TrimSpace(v), 10, 64)
		if err != nil {
			continue
		}
		key = strings.TrimSpace(key)
		values[key] = n
		if label := counters[key]; label != "" {
			p.Counters[label] = &n
		}
	}
	finish()
	for _, p := range ports {
		if p.Counters["rx_bytes"] == nil || p.Counters["tx_bytes"] == nil {
			return fmt.Errorf("missing MyPower byte counters for %s", p.Name)
		}
	}
	return nil
}

// Use the header's column positions since capability flags may be empty
// or contain spaces. Reject incomplete tables instead of inventing links.
func neighbors(raw string) ([]model.Neighbor, bool) {
	var peers []model.Neighbor
	local, hold, port, device := -1, -1, -1, -1
	for _, line := range strings.Split(raw, "\n") {
		if strings.HasPrefix(line, "Index") {
			local, hold = strings.Index(line, "Local Intf"), strings.Index(line, "Hold-time")
			port, device = strings.Index(line, "Peer Intf"), strings.Index(line, "Device ID")
			if local < 0 || hold <= local || port <= hold || device <= port {
				return nil, false
			}
			continue
		}
		if tail, ok := strings.CutPrefix(strings.TrimSpace(line), "Total entries displayed:"); ok {
			n, err := strconv.Atoi(strings.TrimSpace(tail))
			if local >= 0 && err == nil && n == len(peers) {
				return peers, true
			}
			return nil, false
		}
		if local < 0 || len(line) <= device {
			continue
		}
		name := short(strings.TrimSpace(line[local:hold]))
		peer := strings.TrimSpace(line[port:device])
		remote := strings.TrimSpace(line[device:])
		if !physical.MatchString(name) || peer == "" || remote == "" {
			continue
		}
		if physical.MatchString(short(peer)) {
			peer = short(peer)
		}
		if strings.HasPrefix(peer, "Ethernet1/") {
			peer = "Eth" + strings.TrimPrefix(peer, "Ethernet")
		}
		peers = append(peers, model.Neighbor{Local: name, Remote: remote, Port: peer})
	}
	return nil, false
}
