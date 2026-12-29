package driver

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestDrivers(t *testing.T) {
	for mode, kind := range map[string]string{
		LinuxSSH:          "server",
		NetworkOSE550:     "switch",
		H3CComware:        "switch",
		MaipuNSS5820:      "switch",
		Cisco93180:        "switch",
		NvidiaSN2010:      "switch",
		"linux-inventory": "server",
		"sonic-ssh":       "switch",
		"nxos-ssh":        "switch",
		"onyx-ssh":        "switch",
	} {
		d, err := Open(mode, "device-01")
		if err != nil || d.Capabilities() != (Capabilities{Kind: kind, Transport: "ssh"}) {
			t.Fatal(mode, d, err)
		}
		if _, err := Open(mode, "-unsafe"); err == nil {
			t.Fatal(mode, "accepted invalid alias")
		}
	}
	if _, err := Open("linux-managed", "device-01"); err == nil {
		t.Fatal("accepted Join state as driver")
	}
}

// Check the authenticated factory without needing a network connection.
func TestSSHDrivers(t *testing.T) {
	if _, err := WithTelnet(H3CComware, "leaf:23", "reader", "test"); err == nil {
		t.Fatal("H3C must use SSH")
	}
	known := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(known, nil, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOROCE_SSH_KNOWN_HOSTS", known)
	for _, mode := range []string{LinuxSSH, NetworkOSE550, H3CComware, MaipuNSS5820, Cisco93180, NvidiaSN2010, "sonic-ssh", "nxos-ssh", "onyx-ssh", "fakenos"} {
		t.Run(mode, func(t *testing.T) {
			d, err := WithSSH(mode, "device-01:22", "reader")
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := d.(interface {
				OpenInterfaceSampler(context.Context) (func() (Snapshot, error), error)
			}); !ok {
				t.Fatal("missing persistent sampler")
			}
			_, qos := d.(interface {
				ReadQoS(context.Context) (Snapshot, error)
			})
			if qos != (ModelDriver(mode) == NvidiaSN2010 || ModelDriver(mode) == Cisco93180 || mode == MaipuNSS5820) {
				t.Fatal("unexpected QoS capability")
			}
			if mode != LinuxSSH {
				if _, err := ApplyBond(context.Background(), d, BondRequest{}); err == nil {
					t.Fatal("switch accepted a Linux bond operation")
				}
			}
		})
	}
}
