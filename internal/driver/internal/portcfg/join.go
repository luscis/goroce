package portcfg

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/luscis/goroce/internal/driver/model"
)

// JoinVLAN describes platform-specific steps to preserve a member VLAN
// when creating an aggregate. An existing aggregate must match exactly.
type JoinVLAN struct {
	ReadGroup func(int) (model.PortSettings, error)
	CheckDown func(string) error
	NewGroup  func(string, model.PortSettings) ([]string, error)
	Member    func(string, model.PortSettings, model.PortSettings) ([]string, error)
}

func (s *Session) prepareVLAN(req model.PortRequest, names []string, plan *model.PortPlan) error {
	first := names[0]
	group := req.Targets[first].Group
	shared := plan.MemberVLANs[first]
	for _, name := range names {
		v := plan.MemberVLANs[name]
		if group == 0 || req.Targets[name].Group != group || plan.Ports[name].LACP != "off" {
			return model.PortConflict("迁移 VLAN 仅支持将未聚合端口加入同一聚合组")
		}
		if v.ReadOnly || (v.Mode != "access" && v.Mode != "trunk") || v.VLANs == "" {
			return model.PortConflict(fmt.Sprintf("%s 含非标准二层配置，无法安全迁移 VLAN", name))
		}
		if err := model.ValidatePVID(v.Mode, v.VLANs, v.PVID); err != nil {
			return err
		}
		if shared != v {
			return model.PortConflict(fmt.Sprintf("%s 与 %s 的 VLAN 模式、允许列表或 PVID 不一致，不能迁移到同一聚合口", first, name))
		}
	}
	for _, name := range names {
		if err := s.JoinVLAN.CheckDown(name); err != nil {
			return err
		}
	}
	plan.GroupVLAN = &shared
	prepare := s.PrepareGroup
	s.PrepareGroup = func(id int, mode string) ([]string, error) {
		cmds, err := prepare(id, mode)
		if err != nil {
			return nil, err
		}
		if len(cmds) == 0 {
			existing, err := s.JoinVLAN.ReadGroup(id)
			if err != nil {
				return nil, err
			}
			if existing != shared {
				return nil, model.PortConflict(fmt.Sprintf("%s%d 已有 VLAN 与成员不一致，不能覆盖", s.Aggregate, id))
			}
			return nil, nil
		}
		more, err := s.JoinVLAN.NewGroup(s.Aggregate+strconv.Itoa(id), shared)
		if err != nil {
			return nil, err
		}
		return append(cmds, more...), nil
	}
	if s.JoinVLAN.Member != nil {
		s.Changes = func(name string, _, to model.PortSettings) ([]string, error) {
			return s.JoinVLAN.Member(name, shared, to)
		}
	}
	return nil
}

// Require the named interface and an explicit DOWN response. Unknown states
// and error text must never be treated as a disconnected port.
func CheckDown(read func(string) (string, error), name string) error {
	raw, err := read("display interface " + name)
	if err == nil {
		lines := strings.Split(strings.TrimSpace(strings.TrimPrefix(raw, "display interface "+name+"\n")), "\n")
		if strings.TrimSpace(lines[0]) == name+" current state : DOWN" ||
			len(lines) > 1 && strings.TrimSpace(lines[0]) == name && strings.TrimSpace(lines[1]) == "Current state: DOWN" {
			return nil
		}
	}
	return fmt.Errorf("%s 未确认处于 DOWN 状态，已停止 VLAN 迁移", name)
}

// Check one status table per preview or confirmation, including all members.
func DownPorts(read func() ([]model.Interface, error)) func(string) error {
	var states map[string]string
	return func(name string) error {
		if states == nil {
			list, err := read()
			if err != nil {
				return err
			}
			states = map[string]string{}
			for _, p := range list {
				states[p.Name] = p.State
			}
		}
		if states[name] != "down" {
			return model.PortConflict(fmt.Sprintf("%s 未确认处于 DOWN 状态，已停止 VLAN 迁移", name))
		}
		return nil
	}
}

func MemberVLANs(plan *model.PortPlan, vlans map[string]model.PortSettings) {
	plan.MemberVLANs = map[string]model.PortSettings{}
	for name, ag := range plan.Ports {
		if ag.LACP != "off" {
			plan.MemberVLANs[name] = model.PortSettings{Mode: "member", ReadOnly: true}
		} else if v, ok := vlans[name]; ok {
			plan.MemberVLANs[name] = v
		}
	}
}
