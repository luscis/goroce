package maipu

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/luscis/goroce/internal/driver/internal/portcfg"
	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
)

func globalLLDP(cli *transport.CLI) (bool, error) {
	raw, err := cli.Run("show lldp")
	if err == nil {
		switch strings.ToLower(field(raw, "Global status of LLDP")) {
		case "enable", "enabled":
			return true, nil
		case "disable", "disabled":
			return false, nil
		}
	}
	return false, errors.New("无法确认 MyPower 全局 LLDP 状态")
}

func portSettings(feature string, lines []string) (model.PortSettings, error) {
	if feature == "lacp" {
		return portcfg.Aggregation(lines)
	}
	state := "off"
	for _, line := range lines {
		switch line {
		case "lldp enable":
			state = "on"
		case "no lldp enable":
			state = "off"
		default:
			if strings.HasPrefix(line, "lldp admin-status ") {
				return model.PortSettings{}, errors.New("请先核对端口 LLDP 方向")
			}
		}
	}
	return model.PortSettings{LLDP: state}, nil
}

func portChanges(from, to model.PortSettings) ([]string, error) {
	if to.LACP != "" {
		return portcfg.ChannelGroup(from, to), nil
	}
	if to.LLDP == "off" {
		return []string{"no lldp enable"}, nil
	}
	if to.LLDP == "on" {
		return []string{"lldp enable"}, nil
	}
	pvid, err := portcfg.PVIDCommands(from, to, "switchport trunk pvid vlan ", "no switchport trunk pvid vlan")
	if err != nil {
		return nil, err
	}
	if to.Mode == "access" {
		return portcfg.Switchport(from, to, "")
	}
	var lines []string
	before := from.VLANs
	if from.Mode != "trunk" {
		lines = append(lines, "switchport mode trunk")
		before = "1"
	}
	add, remove, err := portcfg.Difference(before, to.VLANs)
	if err != nil {
		return nil, err
	}
	if add != "" {
		lines = append(lines, "switchport trunk allowed vlan add "+add)
	}
	lines = append(lines, pvid...)
	if remove != "" {
		lines = append(lines, "switchport trunk allowed vlan remove "+remove)
	}
	return lines, nil
}

func (d device) SwitchPorts(ctx context.Context, req model.PortRequest) (model.PortPlan, error) {
	profile := portcfg.SSHProfile{Join: joinVLAN, ReadPorts: readPorts, EnableLLDP: "lldp run", Start: startCLI, Valid: physical.MatchString, Global: globalLLDP, Changes: portChanges,
		Interface: func(name string) string { return strings.Replace(name, "te0/", "tengigabitethernet0/", 1) },
		Prompt: func(name string) string {
			if strings.HasPrefix(name, "link-aggregation ") {
				return "(config-" + strings.ReplaceAll(name, " ", "") + ")#"
			}
			return "(config-if-" + name + ")#"
		}}
	return profile.Run(ctx, d.address, d.config, req)
}

func joinVLAN(cli *transport.CLI, s *portcfg.Session) {
	s.Aggregate = "link-aggregation "
	s.PrepareGroup = func(id int, _ string) ([]string, error) {
		n := strconv.Itoa(id)
		cmd := "show link-aggregation group " + n
		raw, err := cli.Run(cmd)
		if err != nil {
			return nil, err
		}
		reply := strings.TrimSpace(strings.TrimPrefix(raw, cmd))
		if reply == "Link Aggregation "+n+" does not exist." {
			return []string{"link-aggregation " + n + " mode lacp"}, nil
		}
		if strings.TrimSpace(strings.Split(reply, "\n")[0]) != "Link Aggregation "+n || field(reply, "Type") != "switchport" || field(reply, "Mode") != "LACP" {
			return nil, model.PortConflict("无法确认迈普二层 LACP 聚合组，已停止下发")
		}
		return nil, nil
	}
	s.JoinVLAN = &portcfg.JoinVLAN{
		CheckDown: portcfg.DownPorts(func() ([]model.Interface, error) {
			raw, err := cli.Run("show interface switchport brief")
			if err != nil {
				return nil, err
			}
			return ports(raw)
		}),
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
			v, err := portcfg.ParseSwitchport(lines, "1")
			if err != nil {
				return v, err
			}
			pvid := "1"
			if v.Mode == "access" {
				pvid = v.VLANs
			}
			for _, line := range lines {
				if n, ok := strings.CutPrefix(line, "switchport trunk pvid vlan "); ok {
					pvid = n
				}
			}
			n, _ := strconv.Atoi(pvid)
			return portVLAN(lines, n)
		},
		NewGroup: func(name string, v model.PortSettings) ([]string, error) {
			lines, err := portChanges(model.PortSettings{Mode: "access", VLANs: "1"}, v)
			if err != nil {
				return nil, err
			}
			return append(append([]string{"interface " + name}, lines...), "exit"), nil
		},
		Member: func(name string, v, to model.PortSettings) ([]string, error) {
			cmds := []string{"interface " + strings.Replace(name, "te0/", "tengigabitethernet0/", 1)}
			if v.Mode == "trunk" {
				reset, err := portChanges(v, model.PortSettings{Mode: "trunk", VLANs: "1", PVID: 1})
				if err != nil {
					return nil, err
				}
				cmds = append(cmds, reset...)
				cmds = append(cmds, "switchport mode access")
			}
			if v.Mode == "access" && v.VLANs != "1" {
				cmds = append(cmds, "switchport access vlan 1")
			}
			return append(cmds, "link-aggregation "+strconv.Itoa(to.Group)+" "+to.LACP, "exit"), nil
		},
	}
}
