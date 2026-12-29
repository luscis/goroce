package h3c

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/luscis/goroce/internal/driver/internal/portcfg"
	"github.com/luscis/goroce/internal/driver/model"
)

func globalLLDP(raw string) (bool, bool) {
	for _, line := range strings.Split(raw, "\n") {
		key, v, _ := strings.Cut(line, ":")
		if strings.TrimSpace(key) == "Global status of LLDP" {
			switch strings.ToLower(strings.TrimSpace(v)) {
			case "enable", "enabled":
				return true, true
			case "disable", "disabled":
				return false, true
			}
		}
	}
	return false, false
}

var statusHeader = regexp.MustCompile(`^LLDP status information of port [0-9]+\s*\[([^]]+)\]:`)

// Only the nearest-bridge agent describes ordinary LLDP. The other two
// agents commonly report Disable on an enabled port.
func lldpPorts(raw, chassis string) (model.PortPlan, error) {
	on, ok := globalLLDP(raw)
	plan := model.PortPlan{Global: on, Ports: map[string]model.PortSettings{}}
	if !ok {
		return plan, errors.New("无法确认 Comware 全局 LLDP 状态")
	}
	if !on {
		return plan, nil
	}
	var name, status string
	var nearest bool
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if m := statusHeader.FindStringSubmatch(line); m != nil {
			name = m[1]
			nearest = false
			continue
		}
		if strings.HasPrefix(line, "LLDP agent ") {
			nearest = strings.Join(strings.Fields(line), " ") == "LLDP agent nearest-bridge:" && physical(chassis, name)
			status = ""
			continue
		}
		if !nearest {
			continue
		}
		k, v, _ := strings.Cut(line, ":")
		v = strings.ToLower(strings.TrimSpace(v))
		switch strings.TrimSpace(k) {
		case "Port status of LLDP":
			status = v
			if v == "disable" {
				plan.Ports[name] = model.PortSettings{LLDP: "off"}
			}
		case "Admin status":
			if status != "enable" {
				continue
			}
			mode := map[string]string{"tx_rx": "on", "txrx": "on", "rx": "rx", "rx_only": "rx", "tx": "tx", "tx_only": "tx", "disable": "off"}[v]
			if mode != "" {
				plan.Ports[name] = model.PortSettings{LLDP: mode}
			}
		}
	}
	return plan, nil
}

func vlan(lines []string) (model.PortSettings, error) {
	mode, access, pvid := "access", "1", "1"
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "port link-type "):
			mode = strings.TrimPrefix(line, "port link-type ")
		case strings.HasPrefix(line, "port access vlan "):
			access = strings.TrimPrefix(line, "port access vlan ")
		case strings.HasPrefix(line, "port trunk pvid vlan "):
			pvid = strings.TrimPrefix(line, "port trunk pvid vlan ")
		case strings.HasPrefix(line, "port hybrid pvid vlan "):
			pvid = strings.TrimPrefix(line, "port hybrid pvid vlan ")
		case line == "port link-mode route":
			return model.PortSettings{Mode: "routed", ReadOnly: true}, nil
		case strings.HasPrefix(line, "port link-aggregation group "):
			return model.PortSettings{Mode: "member", ReadOnly: true}, nil
		case strings.HasPrefix(line, "port vlan-mapping "):
			return model.PortSettings{}, errors.New("VLAN 映射端口需单独核对")
		}
	}
	if mode == "hybrid" {
		return hybrid(lines, pvid)
	}
	if mode != "trunk" {
		return portcfg.VLAN(mode, access)
	}
	tags, err := portcfg.Allowed(lines, "port trunk permit vlan ", "1", true)
	if err != nil {
		return model.PortSettings{}, err
	}
	v, err := portcfg.VLAN(mode, tags)
	if err != nil {
		return v, err
	}
	if _, err = portcfg.VLAN("access", pvid); err != nil {
		return v, err
	}
	if pvid != "1" {
		v.PVID, _ = strconv.Atoi(pvid)
	}
	return v, nil
}

// Hybrid ports have two independent VLAN lists. Access and trunk
// targets cannot express that, so never use them to rewrite these ports.
func hybrid(lines []string, pvid string) (model.PortSettings, error) {
	v := model.PortSettings{Mode: "hybrid", ReadOnly: true}
	if _, err := portcfg.VLAN("access", pvid); err != nil {
		return v, err
	}
	v.PVID, _ = strconv.Atoi(pvid)
	var tagged, untagged []string
	for _, line := range lines {
		if !strings.HasPrefix(strings.TrimPrefix(line, "undo "), "port hybrid vlan ") {
			continue
		}
		switch {
		case strings.HasSuffix(line, " tagged"):
			tagged = append(tagged, strings.TrimSuffix(line, " tagged"))
		case strings.HasSuffix(line, " untagged"):
			untagged = append(untagged, strings.TrimSuffix(line, " untagged"))
		case strings.HasPrefix(line, "undo "):
			tagged = append(tagged, line)
			untagged = append(untagged, line)
		default:
			return v, errors.New("无法核实 Hybrid 端口 VLAN")
		}
	}
	var err error
	v.Tagged, err = portcfg.Allowed(tagged, "port hybrid vlan ", "none", true)
	if err != nil {
		return v, err
	}
	v.Untagged, err = portcfg.Allowed(untagged, "port hybrid vlan ", "1", true)
	return v, err
}

func (s *session) aggregation(lines []string, cache map[string]bool) (model.PortSettings, error) {
	var group int
	kind := "Bridge-Aggregation"
	mode := "active"
	for _, line := range lines {
		switch {
		case line == "port link-mode route":
			kind = "Route-Aggregation"
		case line == "lacp mode passive":
			mode = "passive"
		case strings.HasPrefix(line, "port link-aggregation group "):
			n, err := strconv.Atoi(strings.TrimPrefix(line, "port link-aggregation group "))
			if err != nil || n < 1 || n > 65535 || group != 0 {
				return model.PortSettings{}, errors.New("无法核实 Comware 聚合组")
			}
			group = n
		}
	}
	if group == 0 {
		return model.PortSettings{LACP: "off"}, nil
	}
	name := kind + strconv.Itoa(group)
	dynamic, ok := cache[name]
	if !ok {
		raw, err := s.read("display current-configuration interface " + kind + " " + strconv.Itoa(group))
		if err != nil {
			return model.PortSettings{}, err
		}
		cfg, err := portcfg.InterfaceLines(raw, name)
		if err != nil {
			return model.PortSettings{}, err
		}
		dynamic = slices.Contains(cfg, "link-aggregation mode dynamic")
		cache[name] = dynamic
	}
	if !dynamic {
		mode = "static"
	}
	return model.PortSettings{LACP: mode, Group: group, Aggregate: kind}, nil
}

// Read one type at a time so selecting a whole line card needs one query,
// and never fetch the rest of the device's running configuration.
func (s *session) readPorts(feature string, names []string) (model.PortPlan, error) {
	plan := model.PortPlan{Ports: map[string]model.PortSettings{}}
	if feature == "lldp" {
		raw, err := s.read("display lldp status")
		if err != nil {
			return plan, err
		}
		all, err := lldpPorts(raw, s.chassis)
		if err != nil {
			return plan, err
		}
		plan.Global = all.Global
		for _, name := range names {
			if v, ok := all.Ports[name]; ok {
				plan.Ports[name] = v
			} else if plan.Global {
				// Comware omits disabled ports from the global LLDP table.
				// Require positive evidence rather than interpreting omissions.
				i := strings.IndexAny(name, "0123456789")
				detail, e := s.read("display lldp status interface " + name[:i] + " " + name[i:])
				if e != nil {
					return plan, e
				}
				for _, line := range strings.Split(detail, "\n") {
					if strings.EqualFold(strings.TrimSpace(line), "Port status of LLDP: Disable") {
						plan.Ports[name] = model.PortSettings{LLDP: "off"}
					}
				}
			}
		}
		return plan, nil
	}
	blocks, err := s.interfaceConfigs(names)
	if err != nil {
		return plan, err
	}
	cache := map[string]bool{}
	if feature == "lacp" {
		plan.MemberVLANs = map[string]model.PortSettings{}
	}
	for _, name := range names {
		lines, ok := blocks[name]
		if !ok {
			return plan, fmt.Errorf("%s 未返回接口配置", name)
		}
		var v model.PortSettings
		var err error
		if feature == "vlan" {
			v, err = vlan(lines)
		} else {
			v, err = s.aggregation(lines, cache)
			if cfg, e := vlan(lines); e == nil {
				plan.MemberVLANs[name] = cfg
			}
		}
		if err != nil {
			return plan, fmt.Errorf("%s: %w", name, err)
		}
		plan.Ports[name] = v
	}
	return plan, nil
}

func (d device) SwitchPorts(ctx context.Context, req model.PortRequest) (model.PortPlan, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	s, err := d.connect(ctx)
	if err != nil {
		return model.PortPlan{}, errors.New("无法连接交换机或确认 H3C Comware 7 型号")
	}
	defer s.close()
	if ReadOnly(s.chassis) && (req.Targets != nil || req.Digest != "") {
		return model.PortPlan{}, fmt.Errorf("%s 仅支持读取", s.chassis)
	}
	if s.chassis == MSR3640 && req.Feature != "lldp" {
		return model.PortPlan{}, errors.New("MSR36-40 路由器仅支持读取 LLDP")
	}
	return d.portSession(s).Run(req)
}

func (d device) portSession(s *session) portcfg.Session {
	join := &portcfg.JoinVLAN{
		Member:    migrateMember,
		CheckDown: func(name string) error { return portcfg.CheckDown(s.read, name) },
		ReadGroup: func(id int) (model.PortSettings, error) {
			n := strconv.Itoa(id)
			raw, err := s.read("display current-configuration interface Bridge-Aggregation " + n)
			if err != nil {
				return model.PortSettings{}, err
			}
			lines, err := portcfg.InterfaceLines(raw, "Bridge-Aggregation"+n)
			if err != nil {
				return model.PortSettings{}, err
			}
			return vlan(lines)
		},
		NewGroup: func(name string, v model.PortSettings) ([]string, error) {
			if v.Mode == "access" && v.VLANs == "1" {
				return nil, nil
			}
			return changes(name, model.PortSettings{Mode: "access", VLANs: "1"}, v)
		},
	}
	return portcfg.Session{JoinVLAN: join, LACP: true, Aggregate: "Bridge-Aggregation", PrepareGroup: s.prepareGroup, PVID: true, Address: d.address, Host: s.prompt, Platform: s.chassis, Enter: "system-view", Leave: "return", EnableLLDP: "lldp global enable",
		Valid: func(name string) bool { return physical(s.chassis, name) }, Read: s.readPorts, Changes: changes, Apply: s.configure}
}

// A dynamic bridge group can be shared. Never convert an existing
// static group or delete an aggregate when removing a member.
func (s *session) prepareGroup(group int, mode string) ([]string, error) {
	name := "Bridge-Aggregation" + strconv.Itoa(group)
	summary, err := s.read("display link-aggregation summary")
	if err != nil {
		return nil, err
	}
	if !strings.Contains(summary, "No link aggregation group exists.") {
		raw, err := s.read("display current-configuration interface Bridge-Aggregation")
		if err != nil {
			return nil, err
		}
		table, err := portcfg.InterfaceBlocks(raw)
		if err != nil {
			return nil, err
		}
		if lines, ok := table[name]; ok {
			if !slices.Contains(lines, "link-aggregation mode dynamic") {
				return nil, errors.New("目标聚合组为静态聚合，不能自动转换")
			}
			return nil, nil
		}
		if len(table) == 0 {
			return nil, errors.New("无法确认聚合组是否存在")
		}
	}
	return []string{"interface " + name, "link-aggregation mode dynamic", "quit"}, nil
}

// Comware accepts up to ten VLAN IDs or ranges per command. Add the new
// VLANs first to preserve forwarding on the ones common to both lists.
func permit(prefix, list string) []string {
	if list == "" {
		return nil
	}
	var commands []string
	for chunk := range slices.Chunk(strings.Split(list, ","), 10) {
		commands = append(commands, prefix+"port trunk permit vlan "+strings.ReplaceAll(strings.Join(chunk, " "), "-", " to "))
	}
	return commands
}

func changes(name string, from, to model.PortSettings) ([]string, error) {
	if from.ReadOnly {
		return nil, errors.New("该端口仅支持读取，请核对聚合、路由或 Hybrid 配置")
	}
	lines := []string{"interface " + name}
	switch {
	case to.LACP != "":
		if from.Group != 0 && from.Group != to.Group {
			lines = append(lines, "undo port link-aggregation group")
		}
		if from.LACP == "passive" && to.LACP != "passive" {
			lines = append(lines, "undo lacp mode")
		}
		if to.Group != 0 && to.Group != from.Group {
			lines = append(lines, "port link-aggregation group "+strconv.Itoa(to.Group))
		}
		if to.LACP == "passive" && from.LACP != "passive" {
			lines = append(lines, "lacp mode passive")
		}
	case to.LLDP == "off":
		lines = append(lines, "undo lldp enable")
	case to.LLDP == "on":
		if from.LLDP == "off" {
			lines = append(lines, "lldp enable")
		}
		lines = append(lines, "lldp admin-status txrx")
	case to.Mode == "access":
		if from.PVID != 0 {
			return nil, errors.New("更改模式会移除自定义 PVID，请先在设备上核对")
		}
		if from.Mode != "access" {
			lines = append(lines, "port link-type access")
		}
		if to.VLANs == "1" {
			if from.Mode == "access" {
				lines = append(lines, "undo port access vlan")
			}
		} else {
			lines = append(lines, "port access vlan "+to.VLANs)
		}
	case to.Mode == "trunk":
		before := from.VLANs
		if from.Mode != "trunk" {
			if before != "1" {
				lines = append(lines, "undo port access vlan")
			}
			lines = append(lines, "port link-type trunk")
			before = "1"
		}
		add, remove, err := portcfg.Difference(before, to.VLANs)
		if err != nil {
			return nil, err
		}
		pvid, err := portcfg.PVIDCommands(from, to, "port trunk pvid vlan ", "port trunk pvid vlan 1")
		if err != nil {
			return nil, err
		}
		if to.VLANs == "1-4094" && add != "" {
			lines = append(lines, "port trunk permit vlan all")
		} else {
			lines = append(lines, permit("", add)...)
		}
		lines = append(lines, pvid...)
		lines = append(lines, permit("undo ", remove)...)
	default:
		return nil, errors.New("不支持的端口变更")
	}
	return append(lines, "quit"), nil
}

func (s *session) interfaceConfigs(names []string) (map[string][]string, error) {
	blocks := map[string][]string{}
	loaded := map[string]bool{}
	for _, name := range names {
		kind := name[:strings.IndexAny(name, "0123456789")]
		if loaded[kind] {
			continue
		}
		raw, err := s.read("display current-configuration interface " + kind)
		if err != nil {
			return blocks, err
		}
		table, err := portcfg.InterfaceBlocks(raw)
		if err != nil {
			return blocks, err
		}
		for port, lines := range table {
			blocks[port] = lines
		}
		loaded[kind] = true
	}
	return blocks, nil
}

func migrateMember(name string, v, to model.PortSettings) ([]string, error) {
	lines := []string{"interface " + name}
	if v.Mode == "access" && v.VLANs != "1" {
		lines = append(lines, "undo port access vlan")
	}
	if v.Mode == "trunk" {
		reset, err := changes(name, v, model.PortSettings{Mode: "trunk", VLANs: "1", PVID: 1})
		if err != nil {
			return nil, err
		}
		lines = append(lines, reset[1:len(reset)-1]...)
		lines = append(lines, "port link-type access")
	}
	join, err := changes(name, model.PortSettings{LACP: "off"}, to)
	if err != nil {
		return nil, err
	}
	return append(lines, join[1:]...), nil
}
