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
	Valid                   func(string) bool
	Read                    func(feature string, ports []string) (model.PortPlan, error)
	Changes                 func(name string, from, to model.PortSettings) ([]string, error)
	Apply                   func([]string) error
}

func (s Session) Run(req model.PortRequest) (model.PortPlan, error) {
	var zero model.PortPlan
	switch req.Feature {
	case "lldp", "vlan":
	case "lacp":
		if req.Targets != nil || req.Digest != "" {
			return zero, errors.New("LACP 仅支持回读")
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
		if req.Feature == "lldp" {
			if goal != (model.PortSettings{LLDP: "on"}) {
				return zero, errors.New("仅支持开启 LLDP 收发")
			}
		} else {
			v, err := model.NormalizeVLANs(goal.Mode, goal.VLANs)
			if err != nil || v == "" || goal != (model.PortSettings{Mode: goal.Mode, VLANs: v}) {
				return zero, errors.New("无效 VLAN 目标")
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
	enableGlobal := req.Feature == "lldp" && !plan.Global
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
		before[name] = from
		target := req.Targets[name]
		// PVID is observed separately from the editable trunk allow list.
		if target.Mode == "trunk" {
			target.PVID = from.PVID
		}
		expected[name] = target
		if from == target {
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
	raw, err := json.Marshal([]any{s.Platform, s.Address, s.Host, req.Feature, plan.Global, before, req.Targets, plan.Commands})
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
	if err != nil || req.Feature == "lldp" && !after.Global {
		return zero, errors.New("命令已发送，回读未通过，请重新核对所选端口")
	}
	for name, target := range expected {
		if after.Ports[name] != target {
			return zero, fmt.Errorf("%s 回读未通过，部分配置可能已生效", name)
		}
	}
	return after, nil
}

func LLDPDirections(state string) ([]string, error) {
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
