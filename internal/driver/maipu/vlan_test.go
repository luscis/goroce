package maipu

import (
	"slices"
	"testing"

	"github.com/luscis/goroce/internal/driver/internal/portcfg"
	"github.com/luscis/goroce/internal/driver/model"
)

const briefTable = `Interface            Status     Link                 ActSpeed   ActDuplex  VSL      Type     Pvid  Desc
te0/1                Enabled    Up                   10000      Full                Nni      1
te0/20               Enabled    Down                 Unknown    Unknown             Nni      1     500
te0/48               Enabled    Up                   10000      Full                Nni      500
40ge0/49             Enabled    Down                 Unknown    Unknown             Nni            1
100ge0/51            Enabled    Down                 Unknown    Unknown             Nni      1`

const switchportTable = `show running-config interface switchport
Building Configuration...
interface tengigabitethernet0/1
 switchport mode trunk
 switchport trunk allowed vlan all
 switchport trunk pvid vlan 1
exit
interface tengigabitethernet0/48
 switchport mode trunk
 switchport trunk allowed vlan add 1,500
 switchport trunk pvid vlan 500
exit
`

func TestVLANInventory(t *testing.T) {
	ports := []model.Interface{{Name: "te0/1"}, {Name: "te0/20"}, {Name: "te0/48"}, {Name: "40ge0/49"}, {Name: "100ge0/51"}, {Name: "te0/9"}}
	portcfg.Record(ports, inventorySettings(ports, briefTable, switchportTable, nil), nil)
	for i, want := range map[int]model.PortSettings{
		0: {Mode: "trunk", VLANs: "1-4094"}, 1: {Mode: "access", VLANs: "1"}, 2: {Mode: "trunk", VLANs: "1,500", PVID: 500}, 4: {Mode: "access", VLANs: "1"},
	} {
		if v := ports[i].Switch; v == nil || v.LACP != "off" || v.Mode != want.Mode || v.VLANs != want.VLANs || v.PVID != want.PVID {
			t.Fatal(ports[i].Name, v)
		}
	}
	if ports[3].Switch != nil || ports[5].Switch != nil {
		t.Fatal("missing PVID or absent port inferred as default")
	}
	for _, target := range []model.PortSettings{{Mode: "access", VLANs: "1"}, {Mode: "trunk", VLANs: "1-20"}} {
		if _, err := portChanges(*ports[2].Switch, target); err == nil {
			t.Fatal("would discard PVID", target)
		}
	}
}

func TestVLANRejectUnconfirmedDefaults(t *testing.T) {
	for _, cfg := range []string{"", "Building Configuration...", "You may not be authorized to perform this operation", switchportTable + "% Invalid input", switchportTable + "interface tengigabitethernet0/1\nexit", switchportTable + "interface te0/2\n switchport mode trunk"} {
		ports := []model.Interface{{Name: "te0/20"}}
		portcfg.Record(ports, inventorySettings(ports, briefTable, cfg, nil), nil)
		if ports[0].Switch != nil {
			t.Fatal("invalid table became Access 1", cfg)
		}
	}
	for _, lines := range [][]string{nil, {"switchport access vlan 20"}, {"switchport mode trunk", "switchport trunk pvid vlan 11"}} {
		if _, err := portVLAN(lines, 30); err == nil {
			t.Fatal("accepted inconsistent PVID", lines)
		}
	}
}

func TestReadDefaultSwitchport(t *testing.T) {
	for _, feature := range []string{"lldp", "lacp", "vlan"} {
		const name = "100ge0/51"
		got, err := selectedPorts(feature, []string{name}, briefTable, switchportTable)
		want := map[string]model.PortSettings{
			"lldp": {LLDP: "off"}, "lacp": {LACP: "off"}, "vlan": {Mode: "access", VLANs: "1"},
		}
		if err != nil || got[name] != want[feature] {
			t.Fatal(feature, got, err)
		}
		if _, err := selectedPorts(feature, []string{name}, "", switchportTable); err == nil {
			t.Fatal(feature, "accepted unknown port")
		}
		if _, err := selectedPorts(feature, []string{name}, briefTable, ""); err == nil {
			t.Fatal(feature, "accepted missing config")
		}
	}
}

func TestMigrateTrunkPVID(t *testing.T) {
	s := portcfg.Session{}
	joinVLAN(nil, &s)
	v := model.PortSettings{Mode: "trunk", VLANs: "99,500", PVID: 500}
	got, err := s.JoinVLAN.NewGroup("link-aggregation 12", v)
	want := []string{"interface link-aggregation 12", "switchport mode trunk", "switchport trunk allowed vlan add 99,500", "switchport trunk pvid vlan 500", "switchport trunk allowed vlan remove 1", "exit"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatal(got, err)
	}
	got, err = s.JoinVLAN.Member("te0/3", v, model.PortSettings{LACP: "active", Group: 12})
	want = []string{"interface tengigabitethernet0/3", "switchport trunk allowed vlan add 1", "no switchport trunk pvid vlan", "switchport trunk allowed vlan remove 99,500", "switchport mode access", "link-aggregation 12 active", "exit"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatal(got, err)
	}
}
