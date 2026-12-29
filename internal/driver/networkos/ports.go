package networkos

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

func globalLLDP(cli *transport.CLI) (bool, error) {
	raw, err := cli.Run("show lldp local config")
	if err != nil {
		return false, err
	}
	switch field(raw, "LLDP function global enabled") {
	case "YES":
		return true, nil
	case "NO":
		return false, nil
	}
	return false, errors.New("无法确认 NetworkOS 全局 LLDP 状态")
}

func field(raw, name string) string {
	for _, line := range strings.Split(raw, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if ok && strings.TrimSpace(k) == name {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func (d device) SwitchPorts(ctx context.Context, req model.PortRequest) (model.PortPlan, error) {
	if req.Digest != "" || req.Targets != nil {
		return model.PortPlan{}, errors.New("NetworkOS E550 仅支持读取")
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cli, closeCLI, err := transport.ConnectSwitch(ctx, d.address, d.config)
	if err != nil {
		return model.PortPlan{}, err
	}
	defer closeCLI()
	if err = start(cli); err != nil {
		return model.PortPlan{}, err
	}
	return (portcfg.Session{Valid: physical.MatchString, Read: portReader{cli}.read}).Run(req)
}

type portReader struct{ *transport.CLI }

func (r portReader) read(feature string, names []string) (model.PortPlan, error) {
	cli := r.CLI
	plan := model.PortPlan{Ports: map[string]model.PortSettings{}}
	switch feature {
	case "vlan":
		raw, err := cli.Run("show interface switchport")
		if err != nil {
			return plan, err
		}
		all, err := vlans(raw)
		if err != nil {
			return plan, err
		}
		for _, name := range names {
			if v, ok := all[name]; ok {
				plan.Ports[name] = v
			}
		}
	case "lldp":
		on, err := globalLLDP(cli)
		plan.Global = on
		if err != nil || !on {
			return plan, err
		}
		for _, name := range names {
			raw, err := cli.Run("show lldp local config interface " + name)
			if err != nil {
				return plan, err
			}
			mode := map[string]string{"TXRX": "on", "TX": "tx", "RX": "rx", "DISABLE": "off", "DISABLED": "off"}[field(raw, "LLDP admin status")]
			if mode == "" || !strings.Contains(raw, "LLDP configuration on interface "+name+" :") {
				return plan, fmt.Errorf("无法确认 %s 的 LLDP 模式", name)
			}
			plan.Ports[name] = model.PortSettings{LLDP: mode}
		}
	case "lacp":
		raw, err := cli.Run("show channel-group summary")
		if err != nil {
			return plan, err
		}
		_, table, found := strings.Cut(raw, "Aggregator Name")
		if !found || !strings.Contains(table, "Protocol") || !strings.Contains(table, "Ports") {
			return plan, errors.New("无法确认 NetworkOS 聚合状态")
		}
		// An empty table is authoritative. For populated groups, the
		// physical interface config distinguishes static and LACP modes.
		rows := strings.Split(strings.TrimSpace(table), "\n")
		if len(rows) < 2 || !strings.HasPrefix(strings.TrimSpace(rows[1]), "---") {
			return plan, errors.New("无法确认 NetworkOS 聚合成员")
		}
		for _, name := range names {
			v := model.PortSettings{LACP: "off"}
			if len(rows) > 2 {
				raw, err := cli.Run("show running-config interface " + name)
				if err != nil {
					return plan, err
				}
				v, err = aggregation(raw, name)
				if err != nil {
					return plan, err
				}
			}
			plan.Ports[name] = v
		}
	}
	return plan, nil
}

func aggregation(raw, name string) (model.PortSettings, error) {
	lines, err := portcfg.InterfaceLines(raw, name)
	if err != nil {
		return model.PortSettings{}, err
	}
	for _, line := range lines {
		if !strings.HasPrefix(line, "channel-group ") {
			continue
		}
		f := strings.Fields(line)
		if len(f) == 4 && f[2] == "mode" {
			n, err := strconv.Atoi(f[1])
			mode := map[string]string{"on": "static", "active": "active", "passive": "passive"}[f[3]]
			if err == nil && n >= 0 && n <= 63 && mode != "" {
				return model.PortSettings{LACP: mode, Group: n}, nil
			}
		}
		return model.PortSettings{}, fmt.Errorf("无法确认 %s 的聚合模式", name)
	}
	return model.PortSettings{LACP: "off"}, nil
}

func vlans(raw string) (map[string]model.PortSettings, error) {
	ports := map[string]model.PortSettings{}
	for _, block := range strings.Split(raw, "Interface name")[1:] {
		first, _, _ := strings.Cut(block, "\n")
		_, name, _ := strings.Cut(first, ":")
		name = strings.TrimSpace(name)
		if !physical.MatchString(name) {
			continue
		}
		mode, pvid := field(block, "Switchport mode"), field(block, "Default Vlan")
		if _, err := portcfg.VLAN("access", pvid); err != nil {
			return nil, err
		}
		configured := strings.ReplaceAll(field(block, "Configured Vlans"), " ", "")
		tags := pvid
		if mode == "trunk" {
			tags = configured
		}
		v, err := portcfg.VLAN(mode, tags)
		if err != nil {
			return nil, err
		}
		if mode == "trunk" {
			v.PVID, _ = strconv.Atoi(pvid)
		} else if configured != "" && configured != pvid {
			list, err := portcfg.VLAN("trunk", configured)
			if err != nil {
				return nil, err
			}
			v.Allowed = list.VLANs
		}
		ports[name] = v
	}
	return ports, nil
}
