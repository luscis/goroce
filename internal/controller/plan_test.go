package controller

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/luscis/goroce/internal/fabric"
)

const example = "../../examples/pilot.yaml"

func TestPlan(t *testing.T) {
	db := filepath.Join(t.TempDir(), "test.db")
	if _, e := load(db, example); e != nil {
		t.Fatal(e)
	}
	f := filepath.Join(t.TempDir(), "bad.yml")
	if e := os.WriteFile(f, []byte("name: bad"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := load(db, f); e == nil {
		t.Fatal("bad import accepted")
	}
	p, e := load(db, "")
	if e != nil || len(p.Hosts) != 3 || len(p.Uplinks) != 4 || len(p.Switches) != 6 {
		t.Fatal(p, e)
	}
	h := handler(p)
	for path, word := range map[string]string{"/": "sender-01", "/servers": "#000", "/switches": "dashboard.js", "/topology": "pilot-01", "/dashboard.js": "function cableMap", "/api/v1/topology": "planned"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || !strings.Contains(w.Body.String(), word) {
			t.Fatal(w.Body.String())
		}
	}
}
func TestReject(t *testing.T) {
	raw, e := os.ReadFile(example)
	if e != nil {
		t.Fatal(e)
	}
	for old, bad := range map[string]string{"enp129s0f0": "enp65s0f0", "cx4-b": "cx4-a", "spine: spine-a": "spine: spine-b", "leafport: 2": "leafport: 1", "leafport: 33": "leafport: 65", "ports: 64": "typo: 64", "sender-01": "sender-02", "uplinks:": "---\nuplinks:"} {
		if _, e := fabric.Parse(strings.NewReader(strings.Replace(string(raw), old, bad, 1))); e == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestScaleInventory(t *testing.T) {
	p, err := load(filepath.Join(t.TempDir(), "scale.db"), "../../examples/hca-512.yaml")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, h := range p.Hosts {
		n += len(h.Connections)
	}
	if len(p.Switches) != 48 || len(p.Hosts) != 256 || len(p.Uplinks) != 512 || n != 512 {
		t.Fatal("unexpected 512 HCA inventory")
	}
}

func TestSwitchNaming(t *testing.T) {
	p, err := load(filepath.Join(t.TempDir(), "demo.db"), example)
	if err != nil {
		t.Fatal(err)
	}
	if p.Switches[0].PortPrefix != "Eth1/" {
		t.Fatal(p.Switches[0])
	}
	p.Switches[0].Naming = "generic"
	if err := p.Validate(); err != nil || p.Switches[0].PortPrefix != "P" || p.Switches[1].PortPrefix != "Eth1/" {
		t.Fatal(p.Switches, err)
	}
	p.Switches[0].Naming = "bad"
	if p.Validate() == nil {
		t.Fatal("invalid naming profile accepted")
	}
}
