// Package huawei reads VRP user-view output from the S5720S-28P-SI-AC.
package huawei

import (
	"bufio"
	"context"
	"errors"
	"io"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
)

const chassis = "S5720S-28P-SI-AC"

type device struct {
	address string
	config  transport.SwitchConfig
}

func New(address string, config transport.SwitchConfig) model.Driver { return device{address, config} }
func (d device) Capabilities() model.Capabilities {
	return model.Capabilities{Kind: "switch", Transport: d.config.Protocol()}
}

type session struct {
	in              io.Writer
	out             *bufio.Reader
	Close           func()
	prompt, version string
}

func (s *session) writeLine(line string) error {
	_, err := io.WriteString(s.in, line+"\n")
	return err
}

var userView = regexp.MustCompile(`^<[^<>\r\n]{1,128}>$`)
var product = regexp.MustCompile(`(?m)^HUAWEI (\S+) Routing Switch uptime is `)
var release = regexp.MustCompile(`(?m)^VRP \(R\) software, Version ([^\n]+)`)

func (d device) connect(ctx context.Context) (*session, error) {
	in, out, closeStream, err := transport.OpenSwitchTerminal(ctx, d.address, d.config)
	if err != nil {
		return nil, err
	}
	s := &session{in: in, out: bufio.NewReader(out), Close: sync.OnceFunc(closeStream)}
	timer := time.AfterFunc(12*time.Second, s.Close)
	defer timer.Stop()
	if err = s.start(); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *session) start() error {
	_, line, err := transport.ReadUntil(s.out, func(b []byte) bool {
		return b[len(b)-1] == '>' && userView.Match(b) || b[len(b)-1] == ':' && (strings.EqualFold(string(b), "Username:") || strings.EqualFold(string(b), "Password:"))
	})
	if err != nil {
		return err
	}
	if !userView.MatchString(line) {
		return errors.New("VRP login failed")
	}
	s.prompt = line
	raw, err := s.run("display version")
	if err != nil {
		return err
	}
	if v := release.FindStringSubmatch(raw); v != nil {
		s.version = strings.TrimSpace(v[1])
	}
	var name string
	if m := product.FindStringSubmatch(raw); m != nil {
		name = m[1]
	}
	if name != chassis {
		return model.UnsupportedModel(chassis).Detected(name, s.version)
	}
	raw, err = s.run("screen-length 0 temporary")
	if err == nil && strings.Contains(raw, "Error:") {
		return errors.New("cannot disable VRP paging")
	}
	return err
}

func (s *session) run(cmd string) (string, error) {
	if err := s.writeLine(cmd); err != nil {
		return "", err
	}
	raw, _, err := transport.ReadUntil(s.out, func(b []byte) bool { return string(b) == s.prompt })
	return raw, err
}

func (s *session) collect(address string, full bool) (model.Snapshot, error) {
	snap := model.Snapshot{Target: address, Time: time.Now().UTC(), Hostname: strings.Trim(s.prompt, "<>"), ProductModel: chassis, ProductVersion: s.version, LLDP: "unavailable"}
	timer := time.AfterFunc(model.ReadTimeout(full), s.Close)
	defer timer.Stop()
	snap.CounterTime = time.Now().UTC()
	raw, err := s.run("display interface")
	snap.CounterEnd = time.Now().UTC()
	if err != nil {
		return snap, err
	}
	snap.Interfaces, err = ports(raw)
	if err != nil || !full {
		return snap, err
	}
	raw, err = s.run("display lldp neighbor")
	if err != nil {
		return snap, err
	}
	snap.Neighbors, snap.LLDP = neighbors(raw)
	s.inventoryPorts(snap.Interfaces)
	return snap, nil
}

func (d device) snapshot(ctx context.Context, full bool) (model.Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, model.ReadTimeout(full))
	defer cancel()
	s, err := d.connect(ctx)
	if err != nil {
		return model.Snapshot{}, err
	}
	defer s.Close()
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
	context.AfterFunc(ctx, s.Close)
	return func() (model.Snapshot, error) { return s.collect(d.address, false) }, nil
}
