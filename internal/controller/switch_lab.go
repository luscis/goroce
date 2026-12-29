package controller

import (
	"context"
	"fmt"
	"maps"
	"strings"
)

// Batch changes use one simulated device write. All physical peers must
// still match the approved wiring, including on rollback.
func (m *monitor) readChange(ctx context.Context, c change) (reading, error) {
	if c.BondAfter != nil {
		return m.readBond(ctx, c, false)
	}
	if c.SwitchAfter == nil {
		return m.read(ctx, c.Name, c.Port)
	}
	s, err := m.device(ctx, c.Name, nil)
	if err != nil {
		return reading{}, err
	}
	ports := portMap{}
	all := portMap{}
	for _, r := range s.Ports {
		if r.Switch != nil {
			all[r.Port] = *r.Switch
		}
		if _, ok := c.SwitchAfter[r.Port]; !ok {
			continue
		}
		x := m.expected[c.Name][r.Port]
		if !x.IsSwitch || x.Plane != "A" || x.Expected != r.Peer+" "+r.Remote {
			return reading{}, fmt.Errorf("%s 未通过 A 平面接线核对", r.Port)
		}
		if r.Switch == nil || r.Switch.Mode == "" || r.Switch.LACP == "" || r.Switch.LLDP == "" || r.Switch.normalize() != nil {
			return reading{}, fmt.Errorf("%s 未提供完整的仿真端口配置", r.Port)
		}
		ports[r.Port] = *r.Switch
	}
	if len(ports) != len(c.SwitchAfter) {
		return reading{}, fmt.Errorf("未采集到全部所选端口")
	}
	return reading{batch: ports, allPorts: all}, nil
}

func (m *monitor) switchTarget(c change) (portMap, error) {
	tx, err := m.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var id int64
	if tx.QueryRow("SELECT id FROM devices WHERE name=? AND driver='fakenos'", c.Name).Scan(&id) != nil || id != c.SwitchID {
		return nil, fmt.Errorf("请核对仿真交换机")
	}
	target, err := readPortTargets(tx, id)
	if err != nil || target.Revision != c.PolicyRevision {
		return nil, fmt.Errorf("交换机端口目标已更新，请重新生成变更")
	}
	if err := checkServerPairs(tx, id, target.Ports, keys(c.SwitchBefore)); err != nil {
		return nil, err
	}
	out := portMap{}
	for p, base := range c.SwitchBefore {
		v, ok := target.Ports[p]
		if !ok {
			return nil, fmt.Errorf("请先保存 %s 的端口目标", p)
		}
		out[p] = base.overlay(v)
		// LLDP alone can change on one member without modifying its group.
		if v.Group > 0 && (out[p].Group != base.Group || out[p].LACP != base.LACP || out[p].Mode != base.Mode || out[p].VLANs != base.VLANs) {
			for other, o := range target.Ports {
				if o.Group != v.Group {
					continue
				}
				if _, selected := c.SwitchBefore[other]; !selected {
					return nil, fmt.Errorf("请选中聚合组 %d 的所有成员", v.Group)
				}
			}
		}
	}
	return out, nil
}

func (m *monitor) planPorts(ctx context.Context, c *change, names []string) error {
	c.SwitchAfter = portMap{}
	for _, name := range names {
		if _, ok := c.SwitchAfter[name]; ok || name == "" {
			return fmt.Errorf("端口不存在或重复")
		}
		c.SwitchAfter[name] = switchPort{}
	}
	row, err := m.readChange(ctx, *c)
	if err != nil {
		return err
	}
	c.SwitchBefore = row.batch
	c.SwitchAfter, err = m.switchTarget(*c)
	if err != nil {
		return err
	}
	maps.Copy(row.allPorts, c.SwitchAfter)
	peers := map[int]string{}
	for name, v := range row.allPorts {
		if v.Group == 0 {
			continue
		}
		peer, _, _ := strings.Cut(m.expected[c.Name][name].Expected, " ")
		if old, ok := peers[v.Group]; ok && old != peer {
			return fmt.Errorf("聚合成员须接入同一对端")
		}
		peers[v.Group] = peer
	}
	if err := row.allPorts.checkGroups(true); err != nil {
		return err
	}
	if maps.Equal(c.SwitchBefore, c.SwitchAfter) {
		c.State = "no-op"
	}
	return nil
}
