package nxos

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/luscis/goroce/internal/driver/internal/ethernet"
	"github.com/luscis/goroce/internal/driver/internal/portcfg"
	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
)

func nxInterfaceBlocks(raw string) map[string][]string {
	blocks, err := portcfg.InterfaceBlocks(raw)
	if err != nil {
		return nil
	}
	ports := map[string][]string{}
	for name, lines := range blocks {
		if ethernet.Valid(name) {
			ports[ethernet.Short(name)] = lines
		}
	}
	return ports
}

func globalLLDP(cli *transport.CLI) (bool, error) {
	raw, err := cli.Run("show feature | include lldp")
	if err == nil {
		for _, line := range strings.Split(raw, "\n") {
			f := strings.Fields(strings.ToLower(line))
			if len(f) >= 3 && f[0] == "lldp" && (f[2] == "enabled" || f[2] == "disabled") {
				return f[2] == "enabled", nil
			}
		}
	}
	return false, errors.New("无法确认 NX-OS 全局 LLDP 状态")
}

func portSettings(feature string, lines []string) (model.PortSettings, error) {
	if feature == "lacp" {
		return portcfg.Aggregation(lines)
	}
	if feature == "vlan" {
		v, err := portcfg.ParseSwitchport(lines, "all")
		if err != nil {
			return v, err
		}
		if v.Mode == "trunk" {
			for _, line := range lines {
				if id, ok := strings.CutPrefix(line, "switchport trunk native vlan "); ok {
					if _, e := portcfg.VLAN("access", id); e != nil {
						return v, e
					}
					v.PVID, _ = strconv.Atoi(id)
					if v.PVID == 1 {
						v.PVID = 0
					}
				}
			}
		}
		return v, nil
	}
	// NX-OS enables both directions by default with feature lldp.
	rx, tx := true, true
	for _, line := range lines {
		switch line {
		case "no lldp transmit":
			tx = false
		case "no lldp receive":
			rx = false
		case "lldp transmit":
			tx = true
		case "lldp receive":
			rx = true
		}
	}
	state := "off"
	switch {
	case rx && tx:
		state = "on"
	case rx:
		state = "rx"
	case tx:
		state = "tx"
	}
	return model.PortSettings{LLDP: state}, nil
}

func (d device) SwitchPorts(ctx context.Context, req model.PortRequest) (model.PortPlan, error) {
	profile := portcfg.SSHProfile{Join: joinVLAN, EnableLLDP: "feature lldp", Start: startCLI, Valid: ethernet.Valid, Global: globalLLDP, Parse: portSettings,
		Interface: func(name string) string { return "Ethernet" + strings.TrimPrefix(ethernet.Short(name), "Eth") },
		Prompt:    func(string) string { return "(config-if)#" },
		Changes: func(from, to model.PortSettings) ([]string, error) {
			if to.LACP != "" {
				return portcfg.ChannelGroup(from, to), nil
			}
			if to.LLDP != "" {
				return portcfg.LLDPDirections(from.LLDP, to.LLDP)
			}
			pvid, err := portcfg.PVIDCommands(from, to, "switchport trunk native vlan ", "no switchport trunk native vlan")
			if err != nil {
				return nil, err
			}
			lines, err := portcfg.Switchport(from, to, "switchport trunk allowed vlan ")
			if err != nil {
				return nil, err
			}
			if len(pvid) > 0 && from.Mode == "trunk" {
				add, _, err := portcfg.Difference(from.VLANs, to.VLANs)
				if err != nil {
					return nil, err
				}
				if add != "" {
					pvid = append([]string{"switchport trunk allowed vlan add " + add}, pvid...)
				}
				return append(pvid, lines...), nil
			}
			return append(lines, pvid...), nil
		}}
	return profile.Run(ctx, d.address, d.config, req)
}

// NX-OS checks the VLAN of the joining port against the port-channel.
// Keep the physical VLAN compatible until membership takes effect.
func joinVLAN(cli *transport.CLI, s *portcfg.Session) {
	s.Aggregate = "port-channel"
	s.PrepareGroup = func(id int, _ string) ([]string, error) {
		raw, err := cli.Run("show interface | json")
		if err != nil {
			return nil, err
		}
		if _, err = nxPorts(raw); err != nil {
			return nil, err
		}
		name := s.Aggregate + strconv.Itoa(id)
		for _, row := range nxRows(nxObject(raw), "interface") {
			if strings.EqualFold(nxValue(row, "interface"), name) {
				return nil, nil
			}
		}
		return []string{"interface " + name, "switchport", "exit"}, nil
	}
	check := portcfg.DownPorts(func() ([]model.Interface, error) {
		raw, err := cli.Run("show interface | json")
		if err != nil {
			return nil, err
		}
		return nxPorts(raw)
	})
	s.JoinVLAN = &portcfg.JoinVLAN{
		CheckDown: func(name string) error { return check(ethernet.Short(name)) },
		ReadGroup: func(id int) (model.PortSettings, error) {
			name := s.Aggregate + strconv.Itoa(id)
			raw, err := cli.Run("show running-config interface " + name)
			if err != nil {
				return model.PortSettings{}, err
			}
			lines, err := portcfg.InterfaceLines(raw, name)
			if err != nil {
				return model.PortSettings{}, err
			}
			return portSettings("vlan", lines)
		},
		NewGroup: func(name string, v model.PortSettings) ([]string, error) {
			lines, err := portcfg.Switchport(model.PortSettings{Mode: "access", VLANs: "1"}, v, "switchport trunk allowed vlan ")
			if err != nil {
				return nil, err
			}
			if v.PVID != 0 {
				lines = append(lines, "switchport trunk native vlan "+strconv.Itoa(v.PVID))
			}
			return append(append([]string{"interface " + name}, lines...), "exit"), nil
		},
	}
}
