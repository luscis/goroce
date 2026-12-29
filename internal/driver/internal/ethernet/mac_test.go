package ethernet

import (
	"regexp"
	"testing"

	"github.com/luscis/goroce/internal/driver/model"
)

func TestLocalMAC(t *testing.T) {
	for _, raw := range []string{"0211.2233.AABB", "0211-2233-aabb", "02:11:22:33:aa:bb", "02-11-22-33-AA-BB"} {
		if got := MAC(raw); got != "02:11:22:33:aa:bb" {
			t.Errorf("MAC(%q) = %q", raw, got)
		}
	}
	for _, raw := range []string{"", "unknown", "00:00:00:00:00:00", "ff:ff:ff:ff:ff:ff", "01:11:22:33:44:55", "02:11:22:33:44:55:66:77"} {
		if got := MAC(raw); got != "" {
			t.Errorf("unexpected MAC(%q) = %q", raw, got)
		}
	}
}

func TestMACBlockBoundaries(t *testing.T) {
	ports := []model.Interface{{Name: "Eth1/1"}, {Name: "Eth1/2"}}
	AddMACs(ports, `Eth1/1:
   Description: MAC address: 00:11:22:33:44:55
Mgmt0:
   MAC address: 00:11:22:33:44:66
Ethernet1/2:
   MAC address: 00:11:22:33:44:77`, regexp.MustCompile(`^(\S+):$`), Short)
	if ports[0].Description != "MAC address: 00:11:22:33:44:55" || ports[0].MAC != "" || ports[1].MAC != "00:11:22:33:44:77" {
		t.Fatal(ports)
	}
}
