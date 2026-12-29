// Package portcfg shares validation, preview binding and post-write verification
// across switch drivers. Only platform-specific code produces CLI commands.
package portcfg

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/luscis/goroce/internal/driver/model"
)

type Session struct {
	Address, Host, Platform string
	Enter, Leave            string
	EnableLLDP              string
	EnableLACP              string
	JoinVLAN                *JoinVLAN
	PVID                    bool
	LACP                    bool
	Aggregate               string
	PrepareGroup            func(group int, mode string) ([]string, error)
	Valid                   func(string) bool
	Read                    func(feature string, ports []string) (model.PortPlan, error)
	Changes                 func(name string, from, to model.PortSettings) ([]string, error)
	Apply                   func([]string) error
}

func (s Session) Run(req model.PortRequest) (model.PortPlan, error) {
	var zero model.PortPlan
	if req.MigrateVLAN && (s.JoinVLAN == nil || req.Feature != "lacp" || req.Targets == nil) ||
		req.EnableLACP && (s.EnableLACP == "" || req.Feature != "lacp" || req.Targets == nil) {
		return zero, errors.New("不支持所选 LACP 前置操作")
	}
	switch req.Feature {
	case "lldp", "vlan":
	case "lacp":
		if req.Targets != nil && !s.LACP {
			return zero, errors.New("当前驱动不支持下发 LACP")
		}
	default:
		return zero, errors.New("未知端口配置项")
	}
	if len(req.Ports) == 0 || req.Targets == nil && req.Digest != "" || req.Targets != nil && len(req.Targets) != len(req.Ports) {
		return zero, errors.New("无效的端口请求")
	}
	ports := slices.Clone(req.Ports)
	slices.Sort(ports)
	for k, name := range ports {
		if !s.Valid(name) || k > 0 && ports[k-1] == name {
			return zero, errors.New("无效或重复的物理端口")
		}
		if req.Targets == nil {
			continue
		}
		goal := req.Targets[name]
		switch req.Feature {
		case "lldp":
			if (goal.LLDP != "on" && goal.LLDP != "off") || goal != (model.PortSettings{LLDP: goal.LLDP}) {
				return zero, errors.New("无效 LLDP 目标")
			}
		case "lacp":
			if goal != (model.PortSettings{LACP: goal.LACP, Group: goal.Group}) {
				return zero, errors.New("无效聚合目标")
			}
			switch goal.LACP {
			case "off":
				if goal.Group != 0 {
					return zero, errors.New("移除聚合时不能指定组")
				}
			case "active", "passive", "lacp", "lacp-static", "lacp-dynamic":
				if goal.Group < 1 || goal.Group > 4096 || strings.HasPrefix(goal.LACP, "lacp") != (s.Aggregate == "Eth-Trunk") {
					return zero, errors.New("请核对聚合组和模式")
				}
			default:
				return zero, errors.New("无效 LACP 模式")
			}
		case "vlan":
			v, err := model.NormalizeVLANs(goal.Mode, goal.VLANs)
			if err != nil || v == "" || goal != (model.PortSettings{Mode: goal.Mode, VLANs: v, PVID: goal.PVID}) {
				return zero, errors.New("无效 VLAN 目标")
			}
			if goal.PVID != 0 && !s.PVID {
				return zero, errors.New("当前设备不支持设置 PVID")
			}
			if err = model.ValidatePVID(goal.Mode, v, goal.PVID); err != nil {
				return zero, err
			}
		}
	}
	plan, err := s.Read(req.Feature, ports)
	if err != nil {
		return zero, err
	}
	if req.Targets == nil {
		if req.Feature != "lldp" || plan.Global {
			for _, name := range ports {
				if _, ok := plan.Ports[name]; !ok {
					return zero, fmt.Errorf("%s 未返回有效的端口配置", name)
				}
			}
		}
		return plan, nil
	}
	before := map[string]model.PortSettings{}
	expected := map[string]model.PortSettings{}
	var changes []string
	enableGlobal := false
	if req.Feature == "lldp" && !plan.Global {
		for _, goal := range req.Targets {
			if goal.LLDP == "on" {
				enableGlobal = true
			}
		}
		if !enableGlobal {
			if req.Digest != "" {
				return zero, errors.New("全局 LLDP 已关闭，请重新预览")
			}
			return plan, nil
		}
		for _, goal := range req.Targets {
			if goal.LLDP != "on" {
				return zero, errors.New("开启全局 LLDP 时请单独选择需要开启的端口")
			}
		}
	}
	if req.EnableLACP {
		for _, goal := range req.Targets {
			if goal.Group == 0 {
				return zero, errors.New("移出成员不能同时开启全局 LACP")
			}
		}
		if !plan.Global {
			changes = append(changes, s.EnableLACP)
		}
	}
	if req.MigrateVLAN {
		if err := s.prepareVLAN(req, ports, &plan); err != nil {
			return zero, err
		}
	}
	prepared := map[int]string{}
	if enableGlobal {
		if s.EnableLLDP == "" {
			return zero, errors.New("当前驱动不支持开启全局 LLDP")
		}
		changes = append(changes, s.EnableLLDP)
	}
	for _, name := range ports {
		from, ok := plan.Ports[name]
		if enableGlobal && !ok {
			// With LLDP disabled, some switches suppress the interface table.
			// Request both directions explicitly without fabricating readback.
			from.LLDP = "off"
		} else if !ok {
			return zero, fmt.Errorf("%s 无有效回读，请重新核对", name)
		}
		if from.ReadOnly {
			return zero, fmt.Errorf("%s 的当前配置仅支持读取", name)
		}
		before[name] = from
		target := req.Targets[name]
		if target.Mode == "trunk" {
			if target.PVID == 0 {
				target.PVID = from.PVID
			}
			if err := model.ValidatePVID("trunk", target.VLANs, target.PVID); err != nil {
				return zero, err
			}

		}
		if req.Feature == "lacp" {
			if from.LACP == "static" || from.LACP == "manual" || from.Aggregate == "Route-Aggregation" || from.LACP == "" {
				return zero, fmt.Errorf("%s 非动态二层聚合端口，不能自动变更", name)
			}
			if target.Group != 0 {
				if s.JoinVLAN != nil && from.LACP == "off" && !req.MigrateVLAN && s.Aggregate != "Eth-Trunk" {
					v, ok := plan.MemberVLANs[name]
					if !ok || v.ReadOnly {
						return zero, model.PortConflict(fmt.Sprintf("%s 无法确认二层 VLAN 配置，不能加入聚合组", name))
					}
					if v != (model.PortSettings{Mode: "access", VLANs: "1"}) {
						return zero, model.PortConflict(fmt.Sprintf("%s 已有 VLAN 配置，请勾选迁移到聚合口并重新预览", name))
					}
				}
				if s.Aggregate == "Bridge-Aggregation" {
					target.Aggregate = s.Aggregate
				}
				if s.PrepareGroup != nil && from != target {
					if mode, ok := prepared[target.Group]; ok {
						if mode != target.LACP {
							return zero, errors.New("同组 LACP 模式不一致")
						}
					} else {
						setup, err := s.PrepareGroup(target.Group, target.LACP)
						if err != nil {
							return zero, err
						}
						changes = append(changes, setup...)
						prepared[target.Group] = target.LACP
					}
				}
			}
		}
		observed := target
		if observed.PVID == 1 {
			observed.PVID = 0
		}
		expected[name] = observed
		if from == observed {
			continue
		}
		lines, err := s.Changes(name, from, target)
		if err != nil {
			return zero, err
		}
		if len(lines) == 0 {
			return zero, fmt.Errorf("%s 无法生成变更", name)
		}
		changes = append(changes, lines...)
	}
	if len(changes) > 0 {
		plan.Commands = append(append([]string{s.Enter}, changes...), s.Leave)
	}
	raw, err := json.Marshal([]any{s.Platform, s.Address, s.Host, req.Feature, plan.Global, before, req.Targets, plan.Commands, req.MigrateVLAN, req.EnableLACP, plan.GroupVLAN})
	if err != nil {
		return zero, err
	}
	plan.Digest = fmt.Sprintf("%x", sha256.Sum256(raw))
	if req.Digest == "" {
		return plan, nil
	}
	if req.Digest != plan.Digest || len(changes) == 0 {
		return zero, errors.New("端口配置或目标已变更，请重新预览")
	}
	if err = s.Apply(changes); err != nil {
		return zero, err
	}
	after, err := s.Read(req.Feature, ports)
	if err != nil || (req.Feature == "lldp" || req.EnableLACP) && !after.Global {
		return zero, errors.New("命令已发送，回读未通过，请重新核对所选端口")
	}
	for name, target := range expected {
		if after.Ports[name] != target {
			return zero, fmt.Errorf("%s 回读未通过，部分配置可能已生效", name)
		}
	}
	if req.MigrateVLAN {
		group := req.Targets[ports[0]].Group
		got, err := s.JoinVLAN.ReadGroup(group)
		if err != nil || got != *plan.GroupVLAN {
			return zero, errors.New("成员已下发，聚合口 VLAN 回读未通过，请核对")
		}
		after.GroupVLAN = &got
	}
	return after, nil
}

func LLDPDirections(state, target string) ([]string, error) {
	if target == "off" {
		switch state {
		case "on":
			return []string{"no lldp receive", "no lldp transmit"}, nil
		case "rx":
			return []string{"no lldp receive"}, nil
		case "tx":
			return []string{"no lldp transmit"}, nil
		}
	}
	switch state {
	case "off":
		return []string{"lldp receive", "lldp transmit"}, nil
	case "rx":
		return []string{"lldp transmit"}, nil
	case "tx":
		return []string{"lldp receive"}, nil
	}
	return nil, errors.New("LLDP 收发状态未知")
}

// Add the new PVID to the allowed set before changing the native VLAN.
// Remove the old VLAN only after the switch has accepted the new PVID.
func PVIDCommands(from, to model.PortSettings, prefix, reset string) ([]string, error) {
	if to.Mode != "trunk" {
		if from.PVID != 0 {
			return nil, errors.New("请先将 Trunk PVID 恢复为 1，再切换模式")
		}
		return nil, nil
	}
	id := to.PVID
	if id == 0 {
		id = from.PVID
	}
	if err := model.ValidatePVID(to.Mode, to.VLANs, id); err != nil {
		return nil, err
	}
	if id == from.PVID || id == 1 && from.PVID == 0 {
		return nil, nil
	}
	if id == 1 {
		return []string{reset}, nil
	}
	return []string{fmt.Sprintf("%s%d", prefix, id)}, nil
}

func ChannelGroup(from, to model.PortSettings) []string {
	var lines []string
	if from.Group != 0 {
		lines = append(lines, "no channel-group")
	}
	if to.Group != 0 {
		lines = append(lines, fmt.Sprintf("channel-group %d mode %s", to.Group, to.LACP))
	}
	return lines
}

func VLAN(mode, raw string) (model.PortSettings, error) {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if mode == "trunk" && raw == "all" {
		raw = "1-4094"
	}
	if mode == "trunk" && raw == "none" {
		return model.PortSettings{Mode: mode, VLANs: "none"}, nil
	}
	tags, err := model.NormalizeVLANs(mode, raw)
	if err != nil || tags == "" {
		return model.PortSettings{}, errors.New("无法核实 VLAN 模式或端口列表")
	}
	return model.PortSettings{Mode: mode, VLANs: tags}, nil
}

// Standard switchport commands replace the allowed list. MyPower and VRP
// require explicit add/remove operations instead.
func Switchport(from, to model.PortSettings, allowed string) ([]string, error) {
	if from.Mode != "access" && from.Mode != "trunk" {
		return nil, errors.New("仅支持当前为 Access 或 Trunk 的二层物理口")
	}
	var lines []string
	if from.Mode != to.Mode {
		lines = append(lines, "switchport mode "+to.Mode)
	}
	if to.Mode == "access" {
		lines = append(lines, "switchport access vlan "+to.VLANs)
	} else {
		lines = append(lines, allowed+to.VLANs)
	}
	return lines, nil
}
