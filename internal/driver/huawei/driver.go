// Package huawei reads VRP user-view output from the S5720S-28P-SI-AC.
package huawei

import (
	"bytes"
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
)

const chassis = "S5720S-28P-SI-AC"

type device struct{ address, user, password string }

func New(address, user, password string) model.Driver { return device{address, user, password} }
func (device) Capabilities() model.Capabilities {
	return model.Capabilities{Kind: "switch", Transport: "telnet"}
}

type session struct {
	*transport.Telnet
	prompt, version string
}

var userView = regexp.MustCompile(`^<[^<>\r\n]{1,128}>$`)
var product = regexp.MustCompile(`(?m)^HUAWEI (\S+) Routing Switch uptime is `)
var release = regexp.MustCompile(`(?m)^VRP \(R\) software, Version ([^\n]+)`)

func (d device) connect(ctx context.Context) (*session, error) {
	t, err := transport.DialTelnet(ctx, d.address)
	if err != nil {
		return nil, err
	}
	s := &session{Telnet: t}
	if err = s.login(d); err != nil {
		t.Close()
		return nil, err
	}
	return s, nil
}

func (s *session) login(d device) error {
	if err := s.SetDeadline(time.Now().Add(12 * time.Second)); err != nil {
		return err
	}
	for _, step := range []struct{ prompt, value string }{{"Username:", d.user}, {"Password:", d.password}, {"", ""}} {
		_, line, err := s.ReadUntil(func(b []byte) bool {
			return b[len(b)-1] == '>' && userView.Match(b) || b[len(b)-1] == ':' && (bytes.Equal(b, []byte("Username:")) || bytes.Equal(b, []byte("Password:")))
		})
		if err != nil {
			return err
		}
		if step.prompt == "" && userView.MatchString(line) {
			s.prompt = line
			break
		}
		if line != step.prompt {
			return errors.New("Telnet login failed")
		}
		if err = s.WriteLine(step.value); err != nil {
			return err
		}
	}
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
	if err := s.WriteLine(cmd); err != nil {
		return "", err
	}
	raw, _, err := s.ReadUntil(func(b []byte) bool { return string(b) == s.prompt })
	return raw, err
}

func (s *session) collect(address string, full bool) (model.Snapshot, error) {
	snap := model.Snapshot{Target: address, Time: time.Now().UTC(), Hostname: strings.Trim(s.prompt, "<>"), ProductModel: chassis, ProductVersion: s.version, LLDP: "unavailable"}
	if err := s.SetDeadline(time.Now().Add(model.ReadTimeout(full))); err != nil {
		return snap, err
	}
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
	return func() (model.Snapshot, error) { return s.collect(d.address, false) }, nil
}
