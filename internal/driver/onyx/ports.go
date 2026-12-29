package onyx

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/luscis/goroce/internal/driver/internal/portcfg"
	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
)

func parseLLDPPorts(raw string) (map[string]string, error) {
	ports := map[string]string{}
	header := false
	for _, line := range strings.Split(strings.ToLower(raw), "\n") {
		f := strings.Fields(line)
		if len(f) >= 3 && f[0] == "interface" && f[1] == "receive" && f[2] == "transmit" {
			header = true
			continue
		}
		if !header || len(f) < 3 || !strings.HasPrefix(f[0], "eth") {
			continue
		}
		port := "Eth" + f[0][3:]
		if !onyxPort.MatchString(port) || ports[port] != "" {
			return nil, errors.New("LLDP 端口表存在无效端口或重复记录")
		}
		switch f[1] + "/" + f[2] {
		case "enabled/enabled":
			ports[port] = "on"
		case "disabled/disabled":
			ports[port] = "off"
		case "enabled/disabled":
			ports[port] = "rx"
		case "disabled/enabled":
			ports[port] = "tx"
		default:
			return nil, fmt.Errorf("%s 的 LLDP 收发状态未知", port)
		}
	}
	if len(ports) == 0 {
		return nil, errors.New("未读取到 LLDP 端口收发状态")
	}
	return ports, nil
}

func readLLDPPorts(cli *transport.CLI) (model.PortPlan, error) {
	var plan model.PortPlan
	raw, err := cli.Run("show lldp local")
	if err != nil {
		return plan, errors.New("无法回读全局 LLDP 状态")
	}
	for _, line := range strings.Split(raw, "\n") {
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "lldp is disabled":
			return plan, nil
		case "lldp is enabled":
			plan.Global = true
		}
	}
	if !plan.Global {
		return plan, errors.New("全局 LLDP 状态未知，请核对 show lldp local")
	}
	raw, err = cli.Run("show lldp interfaces")
	if err != nil {
		return plan, errors.New("无法回读端口 LLDP 状态")
	}
	states, err := parseLLDPPorts(raw)
	plan.Ports = map[string]model.PortSettings{}
	for k, v := range states {
		plan.Ports[k] = model.PortSettings{LLDP: v}
	}
	return plan, err
}

func readVLANPorts(cli *transport.CLI) (model.PortPlan, error) {
	plan := model.PortPlan{Global: true, Ports: map[string]model.PortSettings{}}
	raw, err := cli.Run("show interfaces switchport")
	if err != nil {
		return plan, errors.New("无法读取 Onyx 端口 VLAN")
	}
	return parseSwitchports(raw)
}

func parseSwitchports(raw string) (model.PortPlan, error) {
	plan := model.PortPlan{Global: true, Ports: map[string]model.PortSettings{}}
	header := false
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if strings.ToLower(strings.Join(f, " ")) == "interface mode access vlan allowed vlans" {
			header = true
			continue
		}
		if !header || len(f) < 3 || !onyxPort.MatchString(f[0]) {
			continue
		}
		mode := strings.ToLower(f[1])
		tags := f[2]
		if mode == "trunk" {
			allowed := f[2:]
			if allowed[0] == "-" {
				allowed = allowed[1:]
			}
			tags = strings.Join(allowed, " ")
		}
		value, err := portcfg.VLAN(mode, tags)
		if err != nil {
			continue
		}
		if _, ok := plan.Ports[f[0]]; ok {
			return plan, errors.New("端口表存在重复记录")
		}
		plan.Ports[f[0]] = value
	}
	if len(plan.Ports) == 0 {
		return plan, errors.New("未识别到 Onyx 二层端口")
	}
	return plan, nil
}

func onyxChanges(name string, from, to model.PortSettings) ([]string, error) {
	var lines []string
	var err error
	if to.LLDP != "" {
		lines, err = portcfg.LLDPDirections(from.LLDP)
	} else {
		lines, err = portcfg.Switchport(from, to, "switchport trunk allowed-vlan ")
	}
	if err != nil {
		return nil, err
	}
	return append(append([]string{"interface ethernet " + strings.TrimPrefix(name, "Eth")}, lines...), "exit"), nil
}

func (d device) SwitchPorts(ctx context.Context, req model.PortRequest) (model.PortPlan, error) {
	cli, closeCLI, err := transport.ConnectSwitch(ctx, d.address, d.config)
	if err != nil {
		return model.PortPlan{}, errors.New("交换机连接失败")
	}
	defer closeCLI()
	if err := startCLI(cli); err != nil {
		return model.PortPlan{}, errors.New("无法核实 Onyx 型号或命令权限")
	}
	return (portcfg.Session{Platform: cli.ProductModel, Address: d.address, Host: cli.Hostname, Valid: onyxPort.MatchString,
		Enter: "configure terminal", Leave: "exit", Changes: onyxChanges,
		Read: func(feature string, _ []string) (model.PortPlan, error) {
			if feature == "lldp" {
				return readLLDPPorts(cli)
			}
			return readVLANPorts(cli)
		},
		Apply: func(lines []string) error { return applyPortCommands(cli, lines) },
	}).Run(req)
}
