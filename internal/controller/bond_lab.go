package controller

import (
	"context"
	"fmt"
	"reflect"
	"slices"

	"github.com/luscis/goroce/internal/driver"
)

func (m *monitor) savedBond(c change) (driver.BondState, error) {
	tx, err := m.db.Begin()
	if err != nil {
		return driver.BondState{}, err
	}
	defer tx.Rollback()
	var lab int
	if tx.QueryRow("SELECT coalesce(json_extract(snapshot,'$.BondLab'),0) FROM devices WHERE id=? AND name=? AND driver='linux-ssh' AND access_method='ssh'", c.NodeID, c.Name).Scan(&lab) != nil || lab != 1 {
		return driver.BondState{}, fmt.Errorf("节点不支持仿真 Bond 变更")
	}
	return bondTarget(tx, c.NodeID, c.Name, c.BondAfter.Bond.Name, c.PolicyRevision)
}

func (m *monitor) planBond(ctx context.Context, c *change) error {
	goal, err := m.savedBond(*c)
	if err != nil {
		return err
	}
	c.BondAfter = &goal
	row, err := m.readBond(ctx, *c, true)
	if err != nil {
		return err
	}
	c.BondBefore = row.bond
	if c.matches(row, true) {
		c.State = "no-op"
	}
	return nil
}

// Only the server is changed. A missing baseline, stale cable or incompatible
// partner blocks the whole change before a write is attempted.
func (m *monitor) readBond(ctx context.Context, c change, check bool) (reading, error) {
	s, err := m.device(ctx, c.Name, nil)
	if err != nil {
		return reading{}, err
	}
	if s.Bonds == nil {
		return reading{}, fmt.Errorf("仿真端点不支持 Bond 回读")
	}
	goal := *c.BondAfter
	actual, ok := s.Bonds[goal.Bond.Name]
	if !ok {
		actual.Bond = driver.Bond{Name: goal.Bond.Name, Remove: true}
	}
	members := slices.Clone(goal.Bond.Members)
	members = append(members, actual.Bond.Members...)
	if c.BondBefore != nil {
		members = append(members, c.BondBefore.Bond.Members...)
	}
	if !slices.Contains(members, c.Port) {
		return reading{}, fmt.Errorf("所选接口不是该 Bond 的成员")
	}
	seen := map[string]bool{}
	var peer string
	var group int
	samples := map[string]sample{}
	for _, name := range members {
		if seen[name] {
			continue
		}
		seen[name] = true
		x, ok := m.expected[c.Name][name]
		if !ok || x.IsSwitch || x.Plane != "A" {
			return reading{}, fmt.Errorf("%s 不属于可变更的仿真 A 平面", name)
		}
		idx := slices.IndexFunc(s.Ports, func(r reading) bool { return r.Port == name })
		if idx < 0 || s.Ports[idx].Peer+" "+s.Ports[idx].Remote != x.Expected {
			return reading{}, fmt.Errorf("%s 接线已变化", name)
		}
		if !check || !slices.Contains(goal.Bond.Members, name) {
			continue
		}
		r := s.Ports[idx]
		if _, ok := samples[r.Peer]; !ok {
			remote, e := m.device(ctx, r.Peer, nil)
			if e != nil {
				return reading{}, e
			}
			samples[r.Peer] = remote
		}
		sw := samples[r.Peer]
		j := slices.IndexFunc(sw.Ports, func(row reading) bool { return row.Port == r.Remote && row.Peer == c.Name && row.Remote == name })
		if j < 0 || sw.Ports[j].Switch == nil {
			return reading{}, fmt.Errorf("%s 未提供对端端口回读", name)
		}
		v := *sw.Ports[j].Switch
		if err := checkPartner(goal, v); err != nil {
			return reading{}, fmt.Errorf("%s / %s · %w", r.Peer, r.Remote, err)
		}
		if goal.Bond.Mode == "802.3ad" {
			if v.Group == 0 || peer != "" && (r.Peer != peer || v.Group != group) {
				return reading{}, fmt.Errorf("LACP 成员必须属于同一交换机聚合组")
			}
			peer, group = r.Peer, v.Group
		}
	}
	return reading{bond: &actual}, nil
}

func (m *monitor) checkBondChange(ctx context.Context, c change) error {
	saved, err := m.savedBond(c)
	if err != nil || !reflect.DeepEqual(saved, *c.BondAfter) {
		return fmt.Errorf("网络目标已更新，请重新生成变更")
	}
	_, err = m.readBond(ctx, c, true)
	return err
}
