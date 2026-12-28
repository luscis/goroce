package driver

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"github.com/luscis/goroce/internal/probe"
	"strings"
	"time"
)

//go:embed hardware.py
var linuxHardware string

//go:embed linux.py
var linuxInventory string

func pythonCommand(script string) string {
	return "python3 -c '" + strings.ReplaceAll(script, "'", "'\\''") + "'"
}

func (d device) hardware(ctx context.Context) *Hardware {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	data, err := d.ssh(ctx, d.target, pythonCommand(linuxHardware+"\nprint(json.dumps(hardware()))"))
	var hw Hardware
	if err != nil || json.Unmarshal(data, &hw) != nil || hw.CPUs == 0 {
		return nil
	}
	return &hw
}

func (d device) inventory(ctx context.Context, interfacesOnly bool) (Snapshot, error) {
	s := Snapshot{Target: d.target, Time: time.Now().UTC()}
	command := pythonCommand(linuxHardware + "\n" + linuxInventory)
	if interfacesOnly {
		command = pythonCommand("interfaces_only = True\n" + linuxInventory)
	} else if d.mode == "linux-managed" {
		command = `"$HOME/.local/bin/goroce" collect`
	}
	data, err := d.ssh(ctx, d.target, command)
	if err != nil {
		return s, fmt.Errorf("linux SSH inventory: %w", err)
	}
	if err = json.Unmarshal(data, &s); err != nil {
		return s, err
	}
	if s.Interfaces == nil {
		return s, fmt.Errorf("missing Linux interfaces")
	}
	if d.mode == "linux-managed" && !interfacesOnly {
		d.completeVLANMetadata(ctx, s.Networks)
	}
	for _, iface := range s.Interfaces {
		if iface.RDMA != nil {
			iface.RDMA.Model = probe.Model(iface.RDMA.PCIID)
		}
	}
	return s, nil
}

// Supplement older managed inventories only when both scans identify one
// device for the parent/tag pair. Preserve the original addresses and MTU.
func (d device) completeVLANMetadata(ctx context.Context, links []Network) {
	type key struct {
		parent string
		tag    int
	}
	unique := func(rows []Network) map[key]*Network {
		index := make(map[key]*Network)
		for i := range rows {
			row := &rows[i]
			if row.VLAN == 0 {
				continue
			}
			k := key{row.Interface, row.VLAN}
			if _, exists := index[k]; exists {
				index[k] = nil
			} else {
				index[k] = row
			}
		}
		return index
	}
	missing := unique(links)
	for k, n := range missing {
		if n == nil || (n.VLANDevice != "" && n.ConnectedRoutes != nil) {
			delete(missing, k)
		}
	}
	if len(missing) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	raw, err := d.ssh(ctx, d.target, pythonCommand("vlan_metadata_only = True\n"+linuxInventory))
	var rows []Network
	if err != nil || json.Unmarshal(raw, &rows) != nil {
		return
	}
	for k, row := range unique(rows) {
		n := missing[k]
		if n == nil || row == nil || row.VLANDevice == "" || (n.VLANDevice != "" && n.VLANDevice != row.VLANDevice) {
			continue
		}
		n.VLANDevice = row.VLANDevice
		if n.Alias == "" {
			n.Alias = row.Alias
		}
		if n.ConnectedRoutes == nil {
			n.ConnectedRoutes = row.ConnectedRoutes
		}
	}
}
