package huawei

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/luscis/goroce/internal/driver/internal/portcfg"
	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
)

func portSettings(feature string, lines []string) (model.PortSettings, error) {
	if feature == "lldp" {
		enabled, state := true, "on"
		for _, line := range lines {
			switch line {
			case "undo lldp enable":
				enabled = false
			case "lldp enable":
				enabled = true
			case "lldp admin-status txrx":
				state = "on"
			case "lldp admin-status tx":
				state = "tx"
			case "lldp admin-status rx":
				state = "rx"
			default:
				if strings.HasPrefix(line, "lldp admin-status ") {
					return model.PortSettings{}, errors.New("端口 LLDP 方向未知")
				}
			}
		}
		if !enabled {
			state = "off"
		}
		return model.PortSettings{LLDP: state}, nil
	}
	mode, access, pvid := "hybrid", "1", ""
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "port link-type "):
			mode = strings.TrimPrefix(line, "port link-type ")
		case strings.HasPrefix(line, "port default vlan "):
			access = strings.TrimPrefix(line, "port default vlan ")
		case strings.HasPrefix(line, "port trunk pvid vlan "):
			pvid = strings.TrimPrefix(line, "port trunk pvid vlan ")
		case line == "undo portswitch", strings.HasPrefix(line, "eth-trunk "), strings.HasPrefix(line, "port hybrid "), strings.HasPrefix(line, "port vlan-stacking "):
			return model.PortSettings{}, errors.New("请先核对三层、聚合、Hybrid 或自定义 PVID 端口")
		}
	}
	if pvid != "" && mode != "trunk" {
		return model.PortSettings{}, errors.New("无法核实 Trunk PVID")
	}
	if mode == "trunk" {
		tags, err := portcfg.Allowed(lines, "port trunk allow-pass vlan ", "1", true)
		if err != nil {
			return model.PortSettings{}, err
		}
		v, err := portcfg.VLAN(mode, tags)
		if err == nil && pvid != "" {
			if _, err = portcfg.VLAN("access", pvid); err != nil {
				return model.PortSettings{}, err
			}
			v.PVID, _ = strconv.Atoi(pvid)
			if v.PVID == 1 {
				v.PVID = 0
			}
		}
		return v, err
	}
	if mode == "hybrid" && access == "1" {
		return model.PortSettings{Mode: "hybrid", VLANs: "1"}, nil
	}
	return portcfg.VLAN(mode, access)
}

// VRP omits default-on LLDP from the running configuration. The
// operational global field is distinct from each "LLDP Enable Status".
func (s *session) globalLLDP() (bool, error) {
	raw, err := s.run("display lldp local")
	if err != nil {
		return false, err
	}
	for _, line := range strings.Split(raw, "\n") {
		key, value, _ := strings.Cut(line, ":")
		fields := strings.Fields(value)
		if strings.TrimSpace(key) == "LLDP Status" && len(fields) > 0 {
			switch strings.ToLower(fields[0]) {
			case "enabled":
				return true, nil
			case "disabled":
				return false, nil
			}
		}
	}
	return false, errors.New("无法确认全局 LLDP 状态")
}

func (s *session) interfaceConfigs() (map[string][]string, error) {
	raw, err := s.run("display current-configuration interface GigabitEthernet")
	if err != nil {
		return nil, err
	}
	return portcfg.InterfaceBlocks(raw)
}

func (s *session) inventoryPorts(ports []model.Interface) {
	var lldp *model.PortPlan
	if on, err := s.globalLLDP(); err == nil {
		lldp = &model.PortPlan{Global: on, Ports: map[string]model.PortSettings{}}
	}
	vlans := map[string]model.PortSettings{}
	blocks, _ := s.interfaceConfigs()
	groups := map[int]string{}
	for name, lines := range blocks {
		if v, err := portSettings("vlan", lines); err == nil {
			vlans[name] = v
		}
		if ag, err := s.readAggregation(lines, groups); err == nil {
			v := vlans[name]
			if ag.LACP != "off" {
				v = model.PortSettings{Mode: "member", ReadOnly: true}
			}
			v.LACP, v.Group = ag.LACP, ag.Group
			vlans[name] = v
		}
		if lldp != nil && lldp.Global {
			if v, err := portSettings("lldp", lines); err == nil {
				lldp.Ports[name] = v
			}
		}
	}
	portcfg.Record(ports, vlans, lldp)
}

func (s *session) readPorts(feature string, ports []string) (model.PortPlan, error) {
	plan := model.PortPlan{Global: true, Ports: map[string]model.PortSettings{}}
	if feature == "lacp" {
		plan.MemberVLANs = map[string]model.PortSettings{}
	}
	if feature == "lldp" {
		on, err := s.globalLLDP()
		plan.Global = on
		if err != nil || !on {
			return plan, err
		}
	}
	var blocks map[string][]string
	if len(ports) > 1 && feature != "lacp" {
		var err error
		blocks, err = s.interfaceConfigs()
		if err != nil {
			return plan, err
		}
	}
	trunks := map[int]string{}
	for _, name := range ports {
		lines, ok := blocks[name]
		var err error
		if blocks == nil {
			raw, e := s.run("display current-configuration interface " + name)
			if e != nil {
				return plan, errors.New("无法读取 VRP 端口配置")
			}
			lines, err = portcfg.InterfaceLines(raw, name)
			if err != nil {
				return plan, err
			}
		} else if !ok {
			return plan, fmt.Errorf("%s 未返回接口配置", name)
		}
		var v model.PortSettings
		if feature == "lacp" {
			v, err = s.readAggregation(lines, trunks)
			if err == nil {
				if v.LACP != "off" {
					plan.MemberVLANs[name] = model.PortSettings{Mode: "member", ReadOnly: true}
				} else if cfg, e := portSettings("vlan", lines); e == nil {
					plan.MemberVLANs[name] = cfg
				}
			}
		} else {
			v, err = portSettings(feature, lines)
		}
		if err != nil {
			return plan, fmt.Errorf("%s: %w", name, err)
		}
		plan.Ports[name] = v
	}
	return plan, nil
}

// VRP accepts ranges separated by spaces, with at most ten per command.
func vlanCommands(prefix, list string) []string {
	if list == "" {
		return nil
	}
	parts := strings.Split(list, ",")
	var result []string
	for len(parts) > 0 {
		n := min(10, len(parts))
		result = append(result, prefix+strings.ReplaceAll(strings.Join(parts[:n], " "), "-", " to "))
		parts = parts[n:]
	}
	return result
}

func trunkChanges(before, after string) ([]string, error) {
	add, remove, err := portcfg.Difference(before, after)
	if err != nil {
		return nil, err
	}
	const prefix = "port trunk allow-pass vlan "
	return append(vlanCommands(prefix, add), vlanCommands("undo "+prefix, remove)...), nil
}

func portChanges(name string, from, to model.PortSettings) ([]string, error) {
	lines := []string{"interface " + name}
	if to.LACP != "" {
		if from.LACP != "off" {
			lines = append(lines, "undo eth-trunk")
		}
		if to.Group != 0 {
			lines = append(lines, "eth-trunk "+strconv.Itoa(to.Group))
		}
	} else if to.LLDP == "off" {
		lines = append(lines, "undo lldp enable")
	} else if to.LLDP == "on" {
		if from.LLDP == "off" {
			lines = append(lines, "lldp enable")
		}
		lines = append(lines, "lldp admin-status txrx")
	} else {
		// VRP requires the old link type to have default VLAN settings before
		// switching modes. Include every reset in the operator's preview.
		pvid, err := portcfg.PVIDCommands(from, to, "port trunk pvid vlan ", "undo port trunk pvid vlan")
		if err != nil {
			return nil, err
		}
		before := from.VLANs
		if from.Mode != to.Mode {
			if from.Mode == "access" && before != "1" {
				lines = append(lines, "undo port default vlan")
			}
			if from.Mode == "trunk" {
				reset, err := trunkChanges(before, "1")
				if err != nil {
					return nil, err
				}
				lines = append(lines, reset...)
			}
			lines = append(lines, "port link-type "+to.Mode)
			before = "1"
		}
		if to.Mode == "access" && before != to.VLANs {
			lines = append(lines, "port default vlan "+to.VLANs)
		}
		if to.Mode == "trunk" {
			add, remove, err := portcfg.Difference(before, to.VLANs)
			if err != nil {
				return nil, err
			}
			const prefix = "port trunk allow-pass vlan "
			lines = append(lines, vlanCommands(prefix, add)...)
			lines = append(lines, pvid...)
			lines = append(lines, vlanCommands("undo "+prefix, remove)...)
		}
	}
	return append(lines, "quit"), nil
}

func (s *session) configure(commands []string) error {
	host := strings.Trim(s.prompt, "<>")
	system := "[" + host + "]"
	want := system
	for _, line := range append(append([]string{"system-view"}, commands...), "return") {
		if name, ok := strings.CutPrefix(line, "interface "); ok {
			want = "[" + host + "-" + name + "]"
		}
		if line == "quit" {
			want = system
		}
		if line == "return" {
			want = s.prompt
		}
		if err := s.writeLine(line); err != nil {
			return errors.New("配置连接已断开，请回读核对")
		}
		short := strings.Replace(want, "-GigabitEthernet", "-GE", 1)
		raw, got, err := transport.ReadUntil(s.out, func(b []byte) bool {
			return string(b) == want || string(b) == short || strings.HasSuffix(strings.ToLower(string(b)), "[y/n]")
		})
		if err != nil || got != want && got != short {
			return fmt.Errorf("已停止于 %s，未确认设备响应，请回读核对", line)
		}
		for _, reply := range strings.Split(raw, "\n") {
			reply = strings.TrimSpace(reply)
			if reply != "" && reply != line && !strings.HasPrefix(reply, "Info:") && !strings.HasPrefix(reply, "Enter system view") {
				return fmt.Errorf("设备拒绝或无法确认 %s，请回读核对", line)
			}
		}
	}
	return nil
}

func (d device) SwitchPorts(ctx context.Context, req model.PortRequest) (model.PortPlan, error) {
	s, err := d.connect(ctx)
	if err != nil {
		return model.PortPlan{}, errors.New("无法连接交换机或确认华为 S5720S 型号")
	}
	defer s.Close()
	timer := time.AfterFunc(40*time.Second, s.Close)
	defer timer.Stop()
	return d.portSession(s).Run(req)
}

func (d device) portSession(s *session) portcfg.Session {
	join := &portcfg.JoinVLAN{
		CheckDown: func(name string) error { return portcfg.CheckDown(s.run, name) },
		ReadGroup: func(id int) (model.PortSettings, error) {
			lines, err := s.vlanLines("Eth-Trunk" + strconv.Itoa(id))
			if err != nil {
				return model.PortSettings{}, err
			}
			return portSettings("vlan", lines)
		},
		NewGroup: func(name string, v model.PortSettings) ([]string, error) {
			return portChanges(name, model.PortSettings{Mode: "hybrid", VLANs: "1"}, v)
		},
		Member: s.migrateMember,
	}
	return portcfg.Session{JoinVLAN: join, PVID: true, LACP: true, Aggregate: "Eth-Trunk", PrepareGroup: s.prepareGroup, EnableLLDP: "lldp enable", Address: d.address, Host: s.prompt, Platform: chassis, Enter: "system-view", Leave: "return", Valid: physical.MatchString, Read: s.readPorts, Changes: s.checkedChanges, Apply: s.configure}
}

func (s *session) vlanLines(name string) ([]string, error) {
	raw, err := s.run("display current-configuration interface " + name)
	if err != nil || !strings.HasSuffix(strings.TrimSpace(raw), "return") {
		return nil, fmt.Errorf("%s 无法确认接口配置", name)
	}
	return portcfg.InterfaceLines(raw, name)
}

func (s *session) migrateMember(name string, v, to model.PortSettings) ([]string, error) {
	lines, err := s.vlanLines(name)
	if err != nil {
		return nil, err
	}
	current, err := portSettings("vlan", lines)
	if err != nil || current != v {
		return nil, model.PortConflict(fmt.Sprintf("%s 的 VLAN 已变化，请重新预览", name))
	}
	for _, l := range lines {
		switch {
		case l == "#", l == "return", l == "undo negotiation auto",
			l == "port link-type trunk", l == "port link-type access",
			strings.HasPrefix(l, "port default vlan "), strings.HasPrefix(l, "port trunk pvid vlan "),
			strings.HasPrefix(strings.TrimPrefix(l, "undo "), "port trunk allow-pass vlan "):
		default:
			return nil, model.PortConflict(fmt.Sprintf("%s 包含额外的接口配置，不能自动清理", name))
		}
	}
	cmds := []string{"interface " + name}
	if v.Mode == "access" && v.VLANs != "1" {
		cmds = append(cmds, "undo port default vlan")
	}
	if v.Mode == "trunk" {
		if v.PVID != 0 {
			cmds = append(cmds, "undo port trunk pvid vlan")
		}
		reset, err := trunkChanges(v.VLANs, "1")
		if err != nil {
			return nil, err
		}
		cmds = append(cmds, reset...)
	}
	return append(cmds, "undo port link-type", "eth-trunk "+strconv.Itoa(to.Group), "quit"), nil
}

// VRP rejects non-default members. Check before sending any group commands.
func (s *session) checkedChanges(name string, from, to model.PortSettings) ([]string, error) {
	if to.LACP == "lacp" && from.LACP == "off" {
		lines, err := s.vlanLines(name)
		if err != nil {
			return nil, err
		}
		for _, line := range lines {
			if line != "#" && line != "return" {
				return nil, model.PortConflict(fmt.Sprintf("%s 已有配置。若要保留 Access 或 Trunk 配置，请勾选将 VLAN 迁移到聚合口并重新预览", name))
			}
		}
	}
	return portChanges(name, from, to)
}

// Membership changes must not alter the mode of other Eth-Trunk members.
func (s *session) prepareGroup(group int, mode string) ([]string, error) {
	if mode != "lacp" {
		return nil, errors.New("该型号仅支持 mode lacp，请重新选择 LACP 并预览")
	}
	id := strconv.Itoa(group)
	name := "Eth-Trunk" + id
	// VRP rejects the entire interface type if no Eth-Trunk exists.
	// Only the explicit missing-group response permits creation.
	query := "display eth-trunk " + id
	raw, err := s.run(query)
	if err != nil {
		return nil, errors.New("无法确认 Eth-Trunk 配置")
	}
	reply := strings.TrimSpace(strings.TrimPrefix(raw, query+"\n"))
	if reply == "Error: The trunk port does not exist." {
		return []string{"interface " + name, "mode " + mode, "quit"}, nil
	}
	if !strings.HasPrefix(reply, name+"'s state information is:") {
		return nil, errors.New("无法确认 Eth-Trunk 配置")
	}
	raw, err = s.run("display current-configuration interface " + name)
	if err != nil {
		return nil, errors.New("无法读取 Eth-Trunk 配置")
	}
	lines, err := portcfg.InterfaceLines(raw, name)
	if err != nil {
		return nil, err
	}
	for _, line := range lines {
		if line == "mode "+mode {
			return nil, nil
		}
	}
	return nil, model.PortConflict("目标 Eth-Trunk 模式不匹配，不能更改现有聚合组")
}

// VRP stores membership on the physical port and the protocol on Eth-Trunk.
// Read each distinct trunk once per request, including Eth-Trunk0.
func (s *session) readAggregation(lines []string, cache map[int]string) (model.PortSettings, error) {
	var zero model.PortSettings
	group := -1
	for _, line := range lines {
		if line != "eth-trunk" && !strings.HasPrefix(line, "eth-trunk ") {
			continue
		}
		n, err := strconv.Atoi(strings.TrimPrefix(line, "eth-trunk "))
		if err != nil || n < 0 || n > 4096 || group != -1 {
			return zero, errors.New("无法核实 Eth-Trunk 编号")
		}
		group = n
	}
	if group < 0 {
		return model.PortSettings{LACP: "off"}, nil
	}
	mode, ok := cache[group]
	if !ok {
		name := "Eth-Trunk" + strconv.Itoa(group)
		raw, err := s.run("display current-configuration interface " + name)
		if err != nil {
			return zero, errors.New("无法读取 Eth-Trunk 配置")
		}
		config, err := portcfg.InterfaceLines(raw, name)
		if err != nil {
			return zero, err
		}
		mode = "manual"
		for _, line := range config {
			if !strings.HasPrefix(line, "mode ") {
				continue
			}
			switch line {
			case "mode lacp", "mode lacp-static", "mode lacp-dynamic":
				mode = strings.TrimPrefix(line, "mode ")
			case "mode manual", "mode manual load-balance":
				mode = "manual"
			default:
				return zero, errors.New("无法核实 Eth-Trunk 聚合模式")
			}
		}
		cache[group] = mode
	}
	return model.PortSettings{LACP: mode, Group: group}, nil
}
