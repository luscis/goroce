package onyx

import (
	"context"
	"errors"
	"fmt"
	"strconv"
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
		case "lldp is disabled", "lldp: disabled":
			return plan, nil
		case "lldp is enabled", "lldp: enabled":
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
	return switchportTable(raw, onyxPort.MatchString)
}

func switchportTable(raw string, valid func(string) bool) (model.PortPlan, error) {
	plan := model.PortPlan{Global: true, Ports: map[string]model.PortSettings{}}
	header := false
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if strings.ToLower(strings.Join(f, " ")) == "interface mode access vlan allowed vlans" {
			header = true
			continue
		}
		if !header || len(f) < 3 || !valid(f[0]) {
			continue
		}
		mode := strings.ToLower(f[1])
		tags := f[2]
		if mode == "trunk" {
			allowed := f[2:]
			if allowed[0] == "-" || strings.EqualFold(allowed[0], "N/A") {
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
	if to.LACP != "" {
		lines = portcfg.ChannelGroup(from, to)
	} else if to.LLDP != "" {
		lines, err = portcfg.LLDPDirections(from.LLDP, to.LLDP)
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
	groups := map[int]string{}
	return (portcfg.Session{Aggregate: "port-channel ", JoinVLAN: joinVLAN(cli), EnableLACP: "lacp", LACP: true, PrepareGroup: func(group int, _ string) ([]string, error) {
		switch groups[group] {
		case "":
			return []string{"interface port-channel " + strconv.Itoa(group), "exit"}, nil
		case "lacp", "unknown":
			return nil, nil
		default:
			return nil, errors.New("不能将端口加入现有静态聚合组")
		}
	}, EnableLLDP: "lldp", Platform: cli.ProductModel, Address: d.address, Host: cli.Hostname, Valid: onyxPort.MatchString,
		Enter: "configure terminal", Leave: "exit", Changes: onyxChanges,
		Read: func(feature string, ports []string) (model.PortPlan, error) {
			if feature == "lacp" {
				plan, err := readChannels(cli, ports, groups)
				if err != nil {
					return plan, err
				}
				raw, err := cli.Run("show lacp")
				if err != nil {
					return plan, err
				}
				switch {
				case strings.Contains(raw, "Port-channel Module Admin Status: enabled"):
					plan.Global = true
				case strings.Contains(raw, "Port-channel Module Admin Status: disabled"):
					plan.Global = false
				default:
					return plan, errors.New("无法确认 Onyx 全局 LACP 状态")
				}
				vlans, e := readVLANPorts(cli)
				if e != nil {
					return plan, e
				}
				portcfg.MemberVLANs(&plan, vlans.Ports)
				return plan, nil
			}
			if feature == "lldp" {
				return readLLDPPorts(cli)
			}
			plan, err := readVLANPorts(cli)
			if err != nil {
				return plan, err
			}
			ag, err := readAggregation(cli, ports)
			if err != nil {
				return plan, err
			}
			for name, v := range ag.Ports {
				if v.LACP != "off" {
					plan.Ports[name] = model.PortSettings{Mode: "member", ReadOnly: true}
				}
			}
			return plan, nil
		},
		Apply: func(lines []string) error { return applyPortCommands(cli, lines) },
	}).Run(req)
}

// The summary's Group column is a row number. The configured ID comes
// from Po<N>. Suspended and down members still belong to the channel.
func channelSummary(raw string) (map[string]model.PortSettings, error) {
	return parseChannels(raw, nil)
}

func parseChannels(raw string, groups map[int]string) (map[string]model.PortSettings, error) {
	members := map[string]model.PortSettings{}
	header := false
	var current model.PortSettings
	bad := errors.New("无法核实 Onyx 端口聚合表")
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(strings.ToLower(strings.ReplaceAll(line, "|", " ")))
		if len(f) == 0 || strings.Trim(strings.Join(f, ""), "-+") == "" {
			continue
		}
		if strings.Join(f, " ") == "group port-channel type member ports" {
			header = true
			continue
		}
		if !header {
			continue
		}
		if len(f) >= 3 && strings.HasPrefix(f[1], "po") {
			name, _, _ := strings.Cut(f[1], "(")
			group, err := strconv.Atoi(strings.TrimPrefix(name, "po"))
			if err != nil || group < 1 || group > 4096 {
				return nil, bad
			}
			current = model.PortSettings{Group: group}
			switch f[2] {
			case "lacp":
				current.LACP = "lacp"
			case "unknown":
				// A newly created or empty channel has no protocol yet.
				current.LACP = "unknown"
			case "static", "on":
				current.LACP = "static"
			default:
				return nil, bad
			}
			if groups != nil {
				groups[group] = current.LACP
			}
			f = f[3:]
		}
		for _, field := range f {
			if current.Group == 0 {
				return nil, bad
			}
			if field == "-" {
				continue
			}
			port, _, _ := strings.Cut(field, "(")
			port = "Eth" + strings.TrimPrefix(port, "eth")
			if current.LACP == "unknown" || !onyxPort.MatchString(port) || members[port].Group != 0 {
				return nil, bad
			}
			members[port] = current
		}
	}
	if !header {
		return nil, bad
	}
	return members, nil
}

func readAggregation(cli *transport.CLI, ports []string) (model.PortPlan, error) {
	return readChannels(cli, ports, nil)
}

func readChannels(cli *transport.CLI, ports []string, groups map[int]string) (model.PortPlan, error) {
	plan := model.PortPlan{Ports: map[string]model.PortSettings{}}
	raw, err := cli.Run("show interfaces port-channel summary")
	if err != nil {
		return plan, errors.New("无法读取 Onyx 端口聚合表")
	}
	members, err := parseChannels(raw, groups)
	if err != nil {
		return plan, err
	}
	for _, port := range ports {
		v, ok := members[port]
		if !ok {
			v.LACP = "off"
		}
		if v.LACP == "lacp" {
			id := strings.TrimPrefix(port, "Eth")
			detail, err := cli.Run("show lacp interfaces ethernet " + id)
			if err != nil {
				return plan, fmt.Errorf("%s 无法读取 LACP 模式", port)
			}
			fields := map[string]string{}
			for _, line := range strings.Split(detail, "\n") {
				key, value, ok := strings.Cut(strings.ToLower(line), ":")
				if ok {
					fields[strings.TrimSpace(key)] = strings.TrimSpace(value)
				}
			}
			v.LACP = fields["lacp activity"]
			if fields["port"] != id || fields["channel group"] != strconv.Itoa(v.Group) || (v.LACP != "active" && v.LACP != "passive") {
				return plan, fmt.Errorf("%s 的 LACP 配置与端口聚合表不一致", port)
			}
		}
		plan.Ports[port] = v
	}
	return plan, nil
}

func joinVLAN(cli *transport.CLI) *portcfg.JoinVLAN {
	return &portcfg.JoinVLAN{
		CheckDown: portcfg.DownPorts(func() ([]model.Interface, error) { return readStatus(cli) }),
		ReadGroup: func(id int) (model.PortSettings, error) {
			raw, err := cli.Run("show interfaces switchport")
			if err != nil {
				return model.PortSettings{}, err
			}
			name := "Po" + strconv.Itoa(id)
			plan, err := switchportTable(raw, func(n string) bool { return n == name })
			return plan.Ports[name], err
		},
		NewGroup: func(name string, v model.PortSettings) ([]string, error) {
			lines, err := portcfg.Switchport(model.PortSettings{Mode: "access", VLANs: "1"}, v, "switchport trunk allowed-vlan ")
			if err != nil {
				return nil, err
			}
			return append(append([]string{"interface " + name}, lines...), "exit"), nil
		},
		Member: func(name string, v, to model.PortSettings) ([]string, error) {
			lines := []string{"interface ethernet " + strings.TrimPrefix(name, "Eth")}
			if v.Mode == "trunk" {
				lines = append(lines, "switchport mode access")
			}
			if v.Mode != "access" || v.VLANs != "1" {
				lines = append(lines, "switchport access vlan 1")
			}
			lines = append(lines, portcfg.ChannelGroup(model.PortSettings{}, to)...)
			return append(lines, "exit"), nil
		},
	}
}
