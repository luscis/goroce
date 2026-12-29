package nxos

import (
	"context"
	"errors"
	"strings"

	"github.com/luscis/goroce/internal/driver/internal/ethernet"
	"github.com/luscis/goroce/internal/driver/internal/portcfg"
	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
)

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
		return portcfg.ParseSwitchport(lines, "all")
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
	profile := portcfg.SSHProfile{EnableLLDP: "feature lldp", Start: startCLI, Valid: ethernet.Valid, Global: globalLLDP, Parse: portSettings,
		Interface: func(name string) string { return "Ethernet" + strings.TrimPrefix(ethernet.Short(name), "Eth") },
		Prompt:    func(string) string { return "(config-if)#" },
		Changes: func(from, to model.PortSettings) ([]string, error) {
			if to.LLDP != "" {
				return portcfg.LLDPDirections(from.LLDP)
			}
			return portcfg.Switchport(from, to, "switchport trunk allowed vlan ")
		}}
	return profile.Run(ctx, d.address, d.config, req)
}
