// Package probe reads Linux RDMA sysfs without changing device state.
package probe

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Port struct {
	Device    string
	Port      string
	PCI       string
	PCIID     string
	Model     string
	LinkLayer string
	State     string
	Netdevs   []string
	Counters  map[string]*uint64
}
type Sample struct {
	Time  time.Time
	Ports []Port
}

func read(dir, name string) string {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func Model(id string) string {
	switch id {
	case "0x15b3:0x1013":
		return "ConnectX-4"
	case "0x15b3:0x1015":
		return "ConnectX-4 Lx"
	case "0x15b3:0x1016":
		return "ConnectX-4 Lx VF"
	case "0x15b3:0x1017":
		return "ConnectX-5"
	default:
		return "UNKNOWN"
	}
}

// Collect returns raw counters. A nil value indicates unavailable evidence.
func Collect(root string) (Sample, error) {
	s := Sample{Time: time.Now().UTC(), Ports: []Port{}}
	base := filepath.Join(root, "class", "infiniband")
	devices, err := os.ReadDir(base)
	if err != nil {
		return s, err
	}
	for _, dev := range devices {
		d := filepath.Join(base, dev.Name())
		pci := filepath.Join(d, "device")
		id := read(pci, "vendor") + ":" + read(pci, "device")
		model := Model(id)
		addr := ""
		if path, e := filepath.EvalSymlinks(pci); e == nil && filepath.Base(path) != "device" {
			addr = filepath.Base(path)
		}
		ports, e := os.ReadDir(filepath.Join(d, "ports"))
		if e != nil {
			return s, e
		}
		for _, entry := range ports {
			p := filepath.Join(d, "ports", entry.Name())
			row := Port{Device: dev.Name(), Port: entry.Name(), PCI: addr, PCIID: id, Model: model, LinkLayer: read(p, "link_layer"), State: read(p, "state"), Netdevs: []string{}, Counters: map[string]*uint64{}}
			n := filepath.Join(p, "gid_attrs", "ndevs")
			names, _ := os.ReadDir(n)
			seen := map[string]bool{}
			for _, f := range names {
				v := read(n, f.Name())
				if v != "" && !seen[v] {
					seen[v] = true
					row.Netdevs = append(row.Netdevs, v)
				}
			}
			sort.Strings(row.Netdevs)
			for _, k := range []string{"np_ecn_marked_roce_packets", "np_cnp_sent", "rp_cnp_handled", "roce_adp_retrans", "local_ack_timeout_err", "out_of_sequence"} {
				row.Counters[k] = nil
				if v, e := strconv.ParseUint(read(p, "hw_counters/"+k), 10, 64); e == nil {
					row.Counters[k] = &v
				}
			}
			s.Ports = append(s.Ports, row)
		}
	}
	return s, nil
}
