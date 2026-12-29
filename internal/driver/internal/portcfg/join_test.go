package portcfg

import (
	"errors"
	"slices"
	"testing"

	"github.com/luscis/goroce/internal/driver/model"
)

func TestMigrateMemberVLAN(t *testing.T) {
	v := model.PortSettings{Mode: "trunk", VLANs: "1,99,888", PVID: 888}
	other := model.PortSettings{Mode: "access", VLANs: "99"}
	initial := model.PortPlan{MemberVLANs: map[string]model.PortSettings{"a": v, "b": v}, Ports: map[string]model.PortSettings{"a": {LACP: "off"}, "b": {LACP: "off"}}}
	req := model.PortRequest{MigrateVLAN: true, Feature: "lacp", Ports: []string{"b", "a"}, Targets: map[string]model.PortSettings{"a": {LACP: "active", Group: 9}, "b": {LACP: "active", Group: 9}}}
	down, exists := true, false
	group := other
	writes := 0
	s := Session{Valid: func(string) bool { return true }, LACP: true, Aggregate: "Bridge-Aggregation",
		Read: func(string, []string) (model.PortPlan, error) { return initial, nil },
		PrepareGroup: func(int, string) ([]string, error) {
			if exists {
				return nil, nil
			}
			return []string{"create"}, nil
		},
		JoinVLAN: &JoinVLAN{
			CheckDown: func(string) error {
				if !down {
					return errors.New("up")
				}
				return nil
			},
			NewGroup: func(name string, cfg model.PortSettings) ([]string, error) {
				if name != "Bridge-Aggregation9" || cfg != v {
					t.Fatal(name, cfg)
				}
				return []string{"configure"}, nil
			},
			ReadGroup: func(int) (model.PortSettings, error) { return group, nil },
		},
		Changes: func(name string, _, _ model.PortSettings) ([]string, error) { return []string{"join " + name}, nil },
		Apply: func(lines []string) error {
			writes++
			group = v
			for p, target := range req.Targets {
				target.Aggregate = "Bridge-Aggregation"
				initial.Ports[p] = target
			}
			return nil
		},
	}
	preview, err := s.Run(req)
	if err != nil || !slices.Equal(preview.Commands, []string{"", "create", "configure", "join a", "join b", ""}) || preview.GroupVLAN == nil || *preview.GroupVLAN != v {
		t.Fatal(preview, err)
	}
	req.Digest = preview.Digest
	reject := func() {
		t.Helper()
		if _, err := s.Run(req); err == nil || writes != 0 {
			t.Fatal(err, writes)
		}
	}
	initial.MemberVLANs["a"] = other
	reject()
	initial.MemberVLANs["a"] = v
	exists = true
	reject()
	exists = false
	down = false
	reject()
	down = true
	req.MigrateVLAN = false
	reject()
	req.MigrateVLAN = true
	if got, err := s.Run(req); err != nil || writes != 1 || got.GroupVLAN == nil || *got.GroupVLAN != v {
		t.Fatal(got, err, writes)
	}
}

func TestExplicitGlobalLACP(t *testing.T) {
	req := model.PortRequest{Feature: "lacp", Ports: []string{"a"}, Targets: map[string]model.PortSettings{"a": {LACP: "active", Group: 9}}}
	plan := model.PortPlan{Ports: map[string]model.PortSettings{"a": {LACP: "off"}}}
	writes := 0
	s := Session{Valid: func(string) bool { return true }, LACP: true, EnableLACP: "lacp", Read: func(string, []string) (model.PortPlan, error) { return plan, nil }, Changes: func(string, model.PortSettings, model.PortSettings) ([]string, error) { return []string{"join"}, nil }, Apply: func(c []string) error { writes++; plan.Ports = req.Targets; return nil }}
	ports, err := s.Run(req)
	if err != nil || slices.Contains(ports.Commands, "lacp") {
		t.Fatal(ports, err)
	}
	req.EnableLACP = true
	preview, err := s.Run(req)
	if err != nil || preview.Commands[1] != "lacp" {
		t.Fatal(preview, err)
	}
	req.Digest = ports.Digest
	if _, err = s.Run(req); err == nil || writes != 0 {
		t.Fatal("reused preview")
	}
	req.Digest = preview.Digest
	if _, err = s.Run(req); err == nil || writes != 1 {
		t.Fatal("accepted disabled global LACP")
	}
}
