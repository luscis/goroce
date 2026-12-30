package onyx

import (
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/luscis/goroce/internal/driver/internal/ethernet"
	"github.com/luscis/goroce/internal/driver/internal/portcfg"
	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
	"golang.org/x/crypto/ssh"
)

type device struct {
	address string
	config  transport.SwitchConfig
}

func New(address string, config transport.SwitchConfig) model.Driver { return device{address, config} }

func (d device) SampleInterfaces(ctx context.Context) (model.Snapshot, error) {
	return d.snapshot(ctx, transport.Sample)
}

// OpenScheduledSampler exposes two serialized operations on one terminal.
// The scheduler can publish counters before using spare time to refresh ports.
func (d device) OpenScheduledSampler(ctx context.Context) (func() (model.Snapshot, error), func() error, error) {
	cli, closeCLI, err := transport.ConnectSwitch(ctx, d.address, d.config)
	if err != nil {
		return nil, nil, err
	}
	context.AfterFunc(ctx, closeCLI)
	if err := startCLI(cli); err != nil {
		return nil, nil, err
	}
	var ports []model.Interface
	refresh := func() error {
		next, err := readStatus(cli)
		if err == nil {
			ports = next
		}
		return err
	}
	if err := refresh(); err != nil {
		return nil, nil, err
	}
	read := func() (model.Snapshot, error) {
		s := model.Snapshot{Target: d.address, Hostname: cli.Hostname, ProductModel: cli.ProductModel,
			Time: time.Now().UTC(), LLDP: "unavailable", Interfaces: slices.Clone(ports)}
		err := readCounters(cli, &s, true)
		return s, err
	}
	return read, refresh, nil
}

func (d device) OpenInterfaceSampler(ctx context.Context) (func() (model.Snapshot, error), error) {
	// Reading the full status table before every counters command pushes
	// a one-second poll over its deadline on older Onyx switches. Cache only
	// port metadata in this session. Never carry a missing counter forward.
	var ports []model.Interface
	var refresh time.Time
	return transport.OpenSwitchSampler(ctx, d.address, d.config, func(cli *transport.CLI, address string, mode transport.ReadMode) (model.Snapshot, error) {
		if time.Now().Before(refresh) {
			s := model.Snapshot{Target: address, Hostname: cli.Hostname, ProductModel: cli.ProductModel, Time: time.Now().UTC(), LLDP: "unavailable", Interfaces: slices.Clone(ports)}
			err := readCounters(cli, &s, true)
			return s, err
		}
		s, err := collect(cli, address, mode)
		if err == nil {
			ports = slices.Clone(s.Interfaces)
			for k := range ports {
				ports[k].Counters = nil
			}
			refresh = time.Now().Add(15 * time.Second)
		}
		return s, err
	})
}

func (o device) Capabilities() model.Capabilities {
	return model.Capabilities{Kind: "switch", Transport: o.config.Protocol()}
}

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

func (o device) Snapshot(ctx context.Context) (model.Snapshot, error) {
	return o.snapshot(ctx, transport.Full)
}

func (o device) snapshot(ctx context.Context, readMode transport.ReadMode) (model.Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, model.ReadTimeout(readMode == transport.Full))
	defer cancel()
	cli, closeCLI, err := transport.ConnectSwitch(ctx, o.address, o.config)
	if err != nil {
		return model.Snapshot{}, err
	}
	defer closeCLI()
	s, err := collect(cli, o.address, readMode)
	if err == nil && readMode == transport.ReadQoS {
		// Optional help is the last interaction in this one-shot session.
		// A missing help response must not lose the completed QoS read.
		timer := time.AfterFunc(2*time.Second, cancel)
		defer timer.Stop()
		readKmaxLimit(cli, s.Interfaces)
	}
	return s, err
}

func inventoryChassis(raw string) string {
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && f[0] == "CHASSIS" {
			return f[1]
		}
	}
	return ""
}

func sn2010Inventory(raw string) bool { return inventoryChassis(raw) == "MSN2010-CB2F" }

func productRelease(raw string) string {
	for _, line := range strings.Split(raw, "\n") {
		key, v, _ := strings.Cut(line, ":")
		if strings.TrimSpace(key) == "Product release" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func startCLI(cli *transport.CLI) error {
	if cli.ProductModel == "" {
		_, mode, err := cli.Read()
		if err != nil {
			return err
		}

		if mode == ">" {
			if _, err = cli.Run("enable"); err != nil {
				return err
			}
		}
		if _, err = cli.Run("no cli session paging enable"); err != nil {
			return err
		}
		// Product model in show version is the generic x86onie platform.
		raw, err := cli.Run("show inventory")
		if err != nil {
			return err
		}
		if !sn2010Inventory(raw) {
			return model.UnsupportedModel("NVIDIA MSN2010-CB2F").Detected(inventoryChassis(raw), "")
		}
		cli.ProductModel = "MSN2010-CB2F"
	}
	return nil
}

func collect(cli *transport.CLI, address string, readMode transport.ReadMode) (model.Snapshot, error) {
	s := model.Snapshot{Target: address, Time: time.Now().UTC(), LLDP: "unavailable"}
	if err := startCLI(cli); err != nil {
		var mismatch *model.ModelMismatch
		if readMode == transport.Full && errors.As(err, &mismatch) {
			if raw, e := cli.Run("show version"); e == nil {
				mismatch.ProductVersion = productRelease(raw)
			}
		}
		return s, err
	}
	s.Hostname, s.ProductModel = cli.Hostname, cli.ProductModel
	if readMode == transport.Full {
		version, err := cli.Run("show version")
		if err != nil {
			return s, err
		}
		s.ProductVersion = productRelease(version)
	}
	if readMode == transport.Sample {
		err := readCounters(cli, &s, true)
		return s, err
	}
	var err error
	s.Interfaces, err = readStatus(cli)
	if err != nil {
		return s, err
	}
	if readMode == transport.ReadQoS {
		return s, readOnyxQoS(cli, s.Interfaces)
	}
	if err := readCounters(cli, &s, false); err != nil {
		return s, err
	}
	remote, err := cli.Run("show lldp remote")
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
		reply, err := cli.Run("show lldp interfaces ethernet " + strings.TrimPrefix(n.Local, "Eth") + " remote")
		if err != nil {
			return s, err
		}
		s.Neighbors[j].Port = onyxRemotePort(reply, n)
	}
	if err := readOnyxQoS(cli, s.Interfaces); err != nil {
		return s, err
	}
	if raw, err := cli.Run("show interfaces ethernet"); err == nil {
		ethernet.AddMACs(s.Interfaces, raw, onyxMACHeader, ethernet.Short)
	}
	vlans, _ := readVLANPorts(cli)
	lldp, err := readLLDPPorts(cli)
	if err == nil {
		portcfg.Record(s.Interfaces, vlans.Ports, &lldp)
	} else {
		portcfg.Record(s.Interfaces, vlans.Ports, nil)
	}
	names := make([]string, len(s.Interfaces))
	for i, p := range s.Interfaces {
		names[i] = p.Name
	}
	if groups, e := readAggregation(cli, names); e == nil {
		for i := range s.Interfaces {
			p := &s.Interfaces[i]
			ag, ok := groups.Ports[p.Name]
			if !ok {
				continue
			}
			if p.Switch == nil {
				p.Switch = &model.PortSettings{}
			}
			if ag.LACP != "off" {
				p.Switch = &model.PortSettings{LLDP: p.Switch.LLDP, Mode: "member", ReadOnly: true}
			}
			p.Switch.LACP, p.Switch.Group = ag.LACP, ag.Group
		}
	}
	return s, nil
}

var onyxMACHeader = regexp.MustCompile(`^([A-Za-z][\w/-]*\d):$`)

var (
	onyxPort   = regexp.MustCompile(`^Eth[0-9]+/[0-9]+(?:/[0-9]+)?$`)
	onyxSpeed  = regexp.MustCompile(`(?i)^[0-9]+(?:\.[0-9]+)?[GMT](?:bps|x[0-9]+)?$`)
	onyxNetdev = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,14}$`)
)

func onyxStatus(raw string) ([]model.Interface, error) {
	var ports []model.Interface
	seen := map[string]bool{}
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || !onyxPort.MatchString(fields[0]) {
			continue
		}
		nic := model.Interface{Name: fields[0], State: strings.ToLower(fields[1])}
		if nic.State == "inherited" && len(fields) > 2 {
			nic.State = strings.ToLower(fields[2])
		}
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

func readStatus(cli *transport.CLI) ([]model.Interface, error) {
	status, err := cli.Run("show interfaces ethernet status")
	if err != nil {
		return nil, err
	}
	return onyxStatus(status)
}

func readCounters(cli *transport.CLI, s *model.Snapshot, required bool) error {
	// Request counters first on every sampling tick. Running the periodic
	// status refresh first stretches one interval and shortens the next.
	// Onyx does not timestamp the underlying hardware counter update.
	s.CounterTime = time.Now()
	counters, err := cli.Run("show interfaces ethernet counters")
	s.CounterEnd = time.Now()
	if err != nil {
		return err
	}
	if s.Interfaces == nil {
		s.Interfaces, err = readStatus(cli)
		if err != nil {
			return err
		}
	}
	ports := s.Interfaces
	addOnyxCounters(ports, counters)
	if required && !slices.ContainsFunc(ports, func(n model.Interface) bool { return len(n.Counters) > 0 }) {
		return errors.New("missing Onyx Ethernet counters")
	}
	// One priority-specific read for the whole switch. Ordinary Pause
	// packets in the general Ethernet table cannot identify PFC.
	s.PFCTime = time.Now()
	pfc, err := cli.Run("show interfaces ethernet counters pfc prio 3")
	s.PFCEnd = time.Now()
	if err != nil {
		return err
	}
	addOnyxPFCCounters(ports, pfc)
	return nil
}

func addOnyxPFCCounters(ports []model.Interface, raw string) {
	byName := make(map[string]*model.Interface, len(ports))
	for i := range ports {
		byName[ports[i].Name] = &ports[i]
	}
	var port *model.Interface
	var priority bool
	var dir string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Eth") {
			name, tail, _ := strings.Cut(line, ":")
			port, priority, dir = byName[name], false, ""
			line = strings.TrimSpace(tail)
		}
		if port == nil {
			continue
		}
		label := strings.ToLower(strings.Join(strings.Fields(line), " "))
		if strings.HasPrefix(label, "pfc ") {
			priority, dir = label == "pfc 3:", ""
			continue
		}
		if !priority {
			continue
		}
		if label == "rx:" || label == "tx:" {
			dir = label[:2]
			continue
		}
		if dir == "" {
			continue
		}
		value, field, _ := strings.Cut(label, " ")
		n, err := strconv.ParseUint(strings.ReplaceAll(value, ",", ""), 10, 64)
		if err != nil {
			continue
		}
		var key string
		switch field {
		case "pause packets":
			key = "_prio3_pause"
		case "pause duration":
			key = "_prio3_pause_duration_raw"
		case "pause duration (us)", "pause duration (µs)", "pause duration (usec)":
			key = "_prio3_pause_duration"
		default:
			continue
		}
		if port.Counters == nil {
			port.Counters = map[string]*uint64{}
		}
		port.Counters[dir+key] = &n
	}
}

func addOnyxCounters(ports []model.Interface, raw string) {
	byPort := make(map[string]*model.Interface, len(ports))
	for i := range ports {
		byPort[ports[i].Name] = &ports[i]
	}
	var port *model.Interface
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
func onyxNeighbors(raw string) ([]model.Neighbor, bool) {
	var peers []model.Neighbor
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
		peers = append(peers, model.Neighbor{Local: fields[0], Remote: remote, Port: port})
	}
	return peers, available
}

func onyxRemotePort(raw string, n model.Neighbor) string {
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
