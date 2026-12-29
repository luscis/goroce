package huawei

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/luscis/goroce/internal/driver/internal/portcfg"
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
	mode, access := "hybrid", "1"
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "port link-type "):
			mode = strings.TrimPrefix(line, "port link-type ")
		case strings.HasPrefix(line, "port default vlan "):
			access = strings.TrimPrefix(line, "port default vlan ")
		case line == "undo portswitch", strings.HasPrefix(line, "eth-trunk "), strings.HasPrefix(line, "port hybrid "), strings.HasPrefix(line, "port trunk pvid vlan "), strings.HasPrefix(line, "port vlan-stacking "):
			return model.PortSettings{}, errors.New("请先核对三层、聚合、Hybrid 或自定义 PVID 端口")
		}
	}
	if mode == "trunk" {
		tags, err := portcfg.Allowed(lines, "port trunk allow-pass vlan ", "1", true)
		if err != nil {
			return model.PortSettings{}, err
		}
		return portcfg.VLAN(mode, tags)
	}
	if mode == "hybrid" && access == "1" {
		return model.PortSettings{Mode: "hybrid", VLANs: "1"}, nil
	}
	return portcfg.VLAN(mode, access)
}

func (s *session) readPorts(feature string, ports []string) (model.PortPlan, error) {
	plan := model.PortPlan{Global: true, Ports: map[string]model.PortSettings{}}
	if feature == "lldp" {
		raw, err := s.run("display current-configuration | include lldp enable")
		if err != nil || strings.Contains(raw, "Error:") {
			return plan, errors.New("无法确认全局 LLDP 状态")
		}
		plan.Global = false
		for _, line := range strings.Split(raw, "\n") {
			if strings.TrimRight(line, " ") == "lldp enable" {
				plan.Global = true
			}
		}
		if !plan.Global {
			return plan, nil
		}
	}
	for _, name := range ports {
		raw, err := s.run("display current-configuration interface " + name)
		if err != nil {
			return plan, errors.New("无法读取 VRP 端口配置")
		}
		lines, err := portcfg.InterfaceLines(raw, name)
		if err != nil {
			return plan, err
		}
		v, err := portSettings(feature, lines)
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
	if to.LLDP == "on" {
		if from.LLDP == "off" {
			lines = append(lines, "lldp enable")
		}
		lines = append(lines, "lldp admin-status txrx")
	} else {
		// VRP requires the old link type to have default VLAN settings before
		// switching modes. Include every reset in the operator's preview.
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
			diff, err := trunkChanges(before, to.VLANs)
			if err != nil {
				return nil, err
			}
			lines = append(lines, diff...)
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
		if err := s.WriteLine(line); err != nil {
			return errors.New("配置连接已断开，请回读核对")
		}
		short := strings.Replace(want, "-GigabitEthernet", "-GE", 1)
		raw, got, err := s.ReadUntil(func(b []byte) bool {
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
	if err := s.SetDeadline(time.Now().Add(40 * time.Second)); err != nil {
		return model.PortPlan{}, err
	}
	return d.portSession(s).Run(req)
}

func (d device) portSession(s *session) portcfg.Session {
	return portcfg.Session{Address: d.address, Host: s.prompt, Platform: chassis, Enter: "system-view", Leave: "return", Valid: physical.MatchString, Read: s.readPorts, Changes: portChanges, Apply: s.configure}
}
