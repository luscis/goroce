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
	if to.LLDP != "" {
		return []string{"lldp enable"}, nil
	}
	if from.PVID != 0 {
		missing, _, err := portcfg.Difference(to.VLANs, strconv.Itoa(from.PVID))
		if to.Mode != "trunk" || err != nil || missing != "" {
			return nil, errors.New("请保留当前 Trunk 模式和自定义 PVID")
		}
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
	if remove != "" {
		lines = append(lines, "switchport trunk allowed vlan remove "+remove)
	}
	return lines, nil
}

func (d device) SwitchPorts(ctx context.Context, req model.PortRequest) (model.PortPlan, error) {
	profile := portcfg.SSHProfile{ReadVLANs: readVLANs, EnableLLDP: "lldp run", Start: startCLI, Valid: physical.MatchString, Global: globalLLDP, Parse: portSettings, Changes: portChanges,
		Interface: func(name string) string { return strings.Replace(name, "te0/", "tengigabitethernet0/", 1) },
		Prompt:    func(name string) string { return "(config-if-" + name + ")#" }}
	return profile.Run(ctx, d.address, d.config, req)
}
