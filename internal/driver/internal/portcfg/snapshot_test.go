package portcfg

import (
	"testing"

	"github.com/luscis/goroce/internal/driver/model"
)

func TestRecordPortSettings(t *testing.T) {
	vlans := map[string]model.PortSettings{"p1": {Mode: "access", VLANs: "10"}}
	for _, tc := range []struct {
		plan  *model.PortPlan
		state string
	}{
		{nil, ""},
		{&model.PortPlan{}, "off"},
		{&model.PortPlan{Global: true, Ports: map[string]model.PortSettings{"p2": {LLDP: "rx"}}}, "rx"},
	} {
		ports := []model.Interface{{Name: "p1"}, {Name: "p2"}}
		Record(ports, vlans, tc.plan)
		if v := ports[0].Switch; v == nil || v.VLANs != "10" || v.LLDP == "rx" {
			t.Fatal(v)
		}
		if v := ports[1].Switch; tc.state == "" && v != nil || tc.state != "" && (v == nil || v.LLDP != tc.state || v.Mode != "") {
			t.Fatal(v)
		}
	}
}

func TestInterfaceBlocks(t *testing.T) {
	raw := "interface GigabitEthernet 0/0/1\r\n#\ninterface GigabitEthernet0/0/2\n port access vlan 9\n#\nreturn"
	blocks, err := InterfaceBlocks(raw)
	if _, ok := blocks["GigabitEthernet0/0/1"]; !ok || err != nil || len(blocks) != 2 || len(blocks["GigabitEthernet0/0/2"]) != 1 {
		t.Fatal(blocks, err)
	}
	for _, bad := range []string{raw + "\ninterface GigabitEthernet0/0/1", raw + "\nError: access denied"} {
		if _, err := InterfaceBlocks(bad); err == nil {
			t.Fatal("invalid block accepted")
		}
	}
}
