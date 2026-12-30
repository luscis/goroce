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

//go:embed ifcfg.py
var ifcfgScript string

var linuxInventory = dscpScript + "\n" + ifcfgScript + "\n" + inventoryScript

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

func (d device) inventory(ctx context.Context, read func() ([]byte, error), supplementNetwork bool) (model.Snapshot, error) {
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
	if supplementNetwork {
		d.completeNetworkMetadata(ctx, &s)
	}
	for _, iface := range s.Interfaces {
		if iface.RDMA != nil {
			iface.RDMA.Model = probe.Model(iface.RDMA.PCIID)
		}
	}
	return s, nil
}

// Use at most one optional SSH read for older Join collectors. Keep the
// original addresses and MTU, and match VLANs only by unique parent/tag.
func (d device) completeNetworkMetadata(ctx context.Context, s *model.Snapshot) {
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
	missing := unique(s.Networks)
	for k, n := range missing {
		if n == nil || (n.VLANDevice != "" && n.ConnectedRoutes != nil) {
			delete(missing, k)
		}
	}
	var fields []string
	if len(missing) > 0 {
		fields = append(fields, "Networks")
	}
	svc := s.NetworkServices
	needNetwork := svc == nil || svc.Network == nil || (svc.Network.LoadState == "loaded" && svc.Ifcfg == nil)
	// Older Join collectors can return an empty lossless unit on systemd 219.
	needLossless := svc == nil || svc.Lossless == nil || svc.Lossless.Name == "" || svc.Lossless.LoadState == ""
	if (needNetwork || needLossless) && s.LLDP != "simulated" {
		fields = append(fields, "NetworkServices")
	}
	if len(fields) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	request, _ := json.Marshal(fields)
	raw, err := d.shell.Run(ctx, d.shell.Target, pythonCommand("network_metadata = "+string(request)+"\n"+linuxInventory))
	var extra model.Snapshot
	if err != nil || json.Unmarshal(raw, &extra) != nil {
		return
	}
	if s.NetworkServices == nil {
		s.NetworkServices = extra.NetworkServices
	} else if extra.NetworkServices != nil {
		if needLossless && extra.NetworkServices.Lossless != nil {
			svc.Lossless = extra.NetworkServices.Lossless
		}
		if needNetwork {
			if svc.Network == nil || extra.NetworkServices.Network != nil && extra.NetworkServices.Network.LoadState != "" {
				svc.Network = extra.NetworkServices.Network
			}
			svc.Ifcfg = extra.NetworkServices.Ifcfg
		}
	}
	for _, n := range extra.Interfaces {
		for i := range s.Interfaces {
			if s.Interfaces[i].Name == n.Name && s.Interfaces[i].MTU == 0 {
				s.Interfaces[i].MTU = n.MTU
			}
		}
	}
	for _, b := range extra.Bonds {
		for i := range s.Bonds {
			if s.Bonds[i].Name == b.Name {
				s.Bonds[i].UpDelay, s.Bonds[i].DownDelay = b.UpDelay, b.DownDelay
			}
		}
	}
	for k, row := range unique(extra.Networks) {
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
