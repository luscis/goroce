// Package h3c implements the Comware 7 SSH driver. The chassis is
// identified on every connection before any model-specific operations.
package h3c

import (
	"context"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/luscis/goroce/internal/driver/internal/portcfg"
	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
	"golang.org/x/crypto/ssh"
)

const (
	WX2510H = "WX2510H"
	MSR3640 = "MSR36-40"
	S5560   = "S5560X-54C-EI"
	S6520   = "S6520-24S-SI"
	S7503   = "S7503E-M"
)

// ReadOnly limits non-switch chassis to inventory and live port reads.
func ReadOnly(chassis string) bool { return chassis == MSR3640 || chassis == WX2510H }

type device struct {
	address string
	config  *ssh.ClientConfig
}

type session struct {
	in                       io.Writer
	out                      io.Reader
	close                    func()
	prompt, chassis, version string
}

func New(address string, config *ssh.ClientConfig) model.Driver {
	return device{address: address, config: config}
}

func (device) Capabilities() model.Capabilities {
	return model.Capabilities{Kind: "switch", Transport: "ssh"}
}

var product = regexp.MustCompile(`(?m)^H3C (\S+) uptime is `)
var release = regexp.MustCompile(`(?m)^H3C Comware Software, Version ([0-9]+\.[^\n]+)`)
var cliFailure = regexp.MustCompile(`(?mi)^\s*(?:% |Error:|The operation is not supported)`)

func (d device) connect(ctx context.Context) (*session, error) {
	in, out, closeStream, err := transport.OpenSwitchTerminal(ctx, d.address, d.config)
	if err != nil {
		return nil, err
	}
	s := &session{in: in, out: out, close: closeStream}
	if err = s.start(); err != nil {
		closeStream()
		return nil, err
	}
	return s, nil
}

func (s *session) start() error {
	if _, err := s.receive(""); err != nil {
		return err
	}
	// Modular chassis can page even the version output.
	if _, err := s.read("screen-length disable"); err != nil {
		return err
	}
	raw, err := s.read("display version")
	if err != nil {
		return err
	}
	m, v := product.FindStringSubmatch(raw), release.FindStringSubmatch(raw)
	if v == nil {
		return model.UnsupportedModel("H3C Comware 7")
	}
	s.version = strings.TrimSpace(v[1])
	if m == nil {
		return model.UnsupportedModel("H3C Comware 7").Detected("", s.version)
	}
	if !strings.HasPrefix(s.version, "7.") {
		return model.UnsupportedModel("H3C Comware 7").Detected(m[1], s.version)
	}
	switch m[1] {
	case S6520, S7503, S5560, MSR3640, WX2510H:
		s.chassis = m[1]
	default:
		return model.UnsupportedModel("H3C S6520-24S-SI、S7503E-M、S5560X-54C-EI、MSR36-40 或 WX2510H").Detected(m[1], s.version)
	}
	return nil
}

func (s *session) read(cmd string) (string, error) {
	raw, err := s.command(cmd, s.prompt)
	if err != nil {
		return "", err
	}
	if cliFailure.MatchString(raw) {
		return "", errors.New("Comware 拒绝读取，请核对命令权限")
	}
	return raw, nil
}

func (s *session) collect(address string, full bool) (model.Snapshot, error) {
	snap := model.Snapshot{Target: address, Time: time.Now().UTC(), Hostname: strings.Trim(s.prompt, "<>"), ProductModel: s.chassis, ProductVersion: s.version, LLDP: "unavailable"}
	cmd := "display interface"
	if s.chassis == S6520 {
		cmd += " Ten-GigabitEthernet"
	}
	// Limit the diagnostic response size on high-density chassis. Keep
	// interface headers and current state together so virtual ports reset
	// the parser. A full scan still reads all interface details.
	if !full && s.chassis != MSR3640 {
		cmd += ` | include (^GigabitE|^Ten-Gig|GigE[0-9]|^Current.state|bps-speed|total|pauses|.errors,|.CRC,)`
	}
	snap.CounterTime = time.Now().UTC()
	raw, err := s.read(cmd)
	snap.CounterEnd = time.Now().UTC()
	if err != nil {
		return snap, err
	}
	snap.Interfaces, err = ports(raw, s.chassis)
	if err != nil || !full {
		return snap, err
	}
	raw, err = s.read("display lldp neighbor-information verbose")
	if err != nil {
		return snap, err
	}
	snap.Neighbors, snap.LLDP = neighbors(raw, s.chassis)
	var lldp *model.PortPlan
	if raw, err := s.read("display lldp status"); err == nil {
		if plan, err := lldpPorts(raw, s.chassis); err == nil {
			lldp = &plan
			if !plan.Global {
				snap.LLDP = "disabled"
			} else if snap.LLDP == "unavailable" {
				snap.LLDP = "h3c"
			}
		}
	}
	states := map[string]model.PortSettings{}
	if s.chassis != MSR3640 {
		names := make([]string, len(snap.Interfaces))
		for i, p := range snap.Interfaces {
			names[i] = p.Name
		}
		blocks, _ := s.interfaceConfigs(names)
		groups := map[string]bool{}
		for _, name := range names {
			lines, ok := blocks[name]
			if !ok {
				continue
			}
			v, _ := vlan(lines)
			if ag, err := s.aggregation(lines, groups); err == nil {
				v.LACP, v.Group, v.Aggregate = ag.LACP, ag.Group, ag.Aggregate
			}
			states[name] = v
			if lldp != nil && lldp.Global && slices.Contains(lines, "undo lldp enable") {
				lldp.Ports[name] = model.PortSettings{LLDP: "off"}
			}
		}
	}
	portcfg.Record(snap.Interfaces, states, lldp)
	return snap, nil
}

func (d device) snapshot(ctx context.Context, full bool) (model.Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, model.ReadTimeout(full))
	defer cancel()
	s, err := d.connect(ctx)
	if err != nil {
		return model.Snapshot{}, err
	}
	defer s.close()
	return s.collect(d.address, full)
}

func (d device) Snapshot(ctx context.Context) (model.Snapshot, error) { return d.snapshot(ctx, true) }

func (d device) SampleInterfaces(ctx context.Context) (model.Snapshot, error) {
	return d.snapshot(ctx, false)
}

func (d device) OpenInterfaceSampler(ctx context.Context) (func() (model.Snapshot, error), error) {
	s, err := d.connect(ctx)
	if err != nil {
		return nil, err
	}
	context.AfterFunc(ctx, s.close)
	return func() (model.Snapshot, error) { return s.collect(d.address, false) }, nil
}
