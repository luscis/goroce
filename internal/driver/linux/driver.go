package linux

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
	"github.com/luscis/goroce/internal/probe"
)

//go:embed hardware.py
var linuxHardware string

//go:embed linux.py
var inventoryScript string

//go:embed dscp.py
var dscpScript string

var linuxInventory = dscpScript + "\n" + inventoryScript

func pythonCommand(script string) string {
	return "python3 -c '" + strings.ReplaceAll(script, "'", "'\\''") + "'"
}

type device struct {
	shell     transport.Shell
	installed bool
}

func New(shell transport.Shell) model.Driver { return device{shell: shell} }

func (d device) Capabilities() model.Capabilities {
	return model.Capabilities{Kind: "server", Transport: "ssh"}
}

func (d device) Snapshot(ctx context.Context) (model.Snapshot, error) {
	return d.inventory(ctx, func() ([]byte, error) {
		if d.installed {
			return d.shell.Run(ctx, d.shell.Target, `"$HOME/.local/bin/goroce" collect`)
		}
		return d.shell.Run(ctx, d.shell.Target, pythonCommand(linuxHardware+"\n"+linuxInventory))
	}, d.installed)
}

func sampleCommand() string { return pythonCommand("interfaces_only = True\n" + linuxInventory) }

func (d device) SampleInterfaces(ctx context.Context) (model.Snapshot, error) {
	return d.inventory(ctx, func() ([]byte, error) {
		return d.shell.Run(ctx, d.shell.Target, sampleCommand())
	}, false)
}

func (d device) OpenInterfaceSampler(ctx context.Context) (func() (model.Snapshot, error), error) {
	read, err := d.shell.OpenSampler(ctx, sampleCommand())
	if err != nil {
		return nil, err
	}
	return func() (model.Snapshot, error) { return d.inventory(ctx, read, false) }, nil
}

func (d device) inventory(ctx context.Context, read func() ([]byte, error), supplementVLAN bool) (model.Snapshot, error) {
	s := model.Snapshot{Target: d.shell.Target, Time: time.Now().UTC()}
	if err := ctx.Err(); err != nil {
		return s, err
	}
	data, err := read()
	if err != nil {
		return s, fmt.Errorf("linux SSH inventory: %w", err)
	}
	if err = json.Unmarshal(data, &s); err != nil {
		return s, err
	}
	if s.Interfaces == nil {
		return s, fmt.Errorf("missing Linux interfaces")
	}
	if supplementVLAN {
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
func (d device) completeVLANMetadata(ctx context.Context, links []model.Network) {
	type key struct {
		parent string
		tag    int
	}
	unique := func(rows []model.Network) map[key]*model.Network {
		index := make(map[key]*model.Network)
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
	raw, err := d.shell.Run(ctx, d.shell.Target, pythonCommand("vlan_metadata_only = True\n"+linuxInventory))
	var rows []model.Network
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
