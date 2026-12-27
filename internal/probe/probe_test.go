package probe

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRead(t *testing.T) {
	root := t.TempDir()
	if _, err := Collect(root); err == nil {
		t.Fatal("missing sysfs")
	}
	for id, model := range map[string]string{"0x1013": "ConnectX-4", "0x1017": "ConnectX-5", "0x9999": "UNKNOWN"} {
		for path, content := range map[string]string{"device/vendor": "0x15b3", "device/device": id, "ports/1/link_layer": "Ethernet", "ports/1/gid_attrs/ndevs/0": "eth0", "ports/1/gid_attrs/ndevs/1": "eth0", "ports/1/hw_counters/rp_cnp_handled": "0\n"} {
			f := filepath.Join(root, "class/infiniband/mlx5_0", path)
			if err := os.MkdirAll(filepath.Dir(f), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(f, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
		}
		s, err := Collect(root)
		if err != nil || len(s.Ports) != 1 {
			t.Fatal(s, err)
		}
		p := s.Ports[0]
		if p.Model != model || len(p.Netdevs) != 1 || p.Netdevs[0] != "eth0" || p.Counters["np_cnp_sent"] != nil || *p.Counters["rp_cnp_handled"] != 0 {
			t.Fatal(p)
		}
	}
}
