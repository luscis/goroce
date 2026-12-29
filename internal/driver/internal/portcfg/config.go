package portcfg

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/luscis/goroce/internal/driver/model"
)

// Only inspect the requested interface. Never infer defaults from an error,
// an unrelated block, or a response containing just the echoed show command.
func InterfaceLines(raw, name string) ([]string, error) {
	var found bool
	var lines []string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.ToLower(strings.Join(strings.Fields(line), " "))
		if strings.HasPrefix(line, "interface ") {
			if found || strings.ReplaceAll(strings.TrimPrefix(line, "interface "), " ", "") != strings.ToLower(strings.ReplaceAll(name, " ", "")) {
				return nil, errors.New("端口配置回读与所选接口不一致")
			}
			found = true
			continue
		}
		if strings.HasPrefix(line, "%") || strings.HasPrefix(line, "error:") || strings.HasPrefix(line, "invalid ") {
			return nil, errors.New("设备拒绝读取端口配置")
		}
		if found && line != "" {
			lines = append(lines, line)
		}
	}
	if !found {
		return nil, fmt.Errorf("%s 未返回端口配置", name)
	}
	return lines, nil
}

type vlanSet [4095]bool

func (v *vlanSet) change(raw string, add bool) error {
	if raw == "none" {
		return nil
	}
	tags, err := VLAN("trunk", raw)
	if err != nil {
		return err
	}
	for _, part := range strings.Split(tags.VLANs, ",") {
		lo, hi, span := strings.Cut(part, "-")
		a, _ := strconv.Atoi(lo)
		b := a
		if span {
			b, _ = strconv.Atoi(hi)
		}
		for n := a; n <= b; n++ {
			v[n] = add
		}
	}
	return nil
}

func (v vlanSet) String() string {
	var parts []string
	for n := 1; n < len(v); n++ {
		if !v[n] {
			continue
		}
		a := n
		for n+1 < len(v) && v[n+1] {
			n++
		}
		s := strconv.Itoa(a)
		if a != n {
			s += "-" + strconv.Itoa(n)
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, ",")
}

// Add first to retain VLANs common to the original and desired lists.
func Difference(before, after string) (add, remove string, err error) {
	var have, want vlanSet
	if err = have.change(before, true); err != nil {
		return
	}
	if err = want.change(after, true); err != nil {
		return
	}
	for n := range have {
		if have[n] && want[n] {
			have[n], want[n] = false, false
		}
	}
	return want.String(), have.String(), nil
}

func Allowed(lines []string, prefix, initial string, vrp bool) (string, error) {
	var tags vlanSet
	if err := tags.change(initial, true); err != nil {
		return "", err
	}
	for _, line := range lines {
		add := true
		if strings.HasPrefix(line, "undo ") {
			line = strings.TrimPrefix(line, "undo ")
			add = false
		}
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		value := strings.TrimPrefix(line, prefix)
		if vrp {
			value = strings.ReplaceAll(strings.ReplaceAll(value, " to ", "-"), " ", ",")
		} else if strings.HasPrefix(value, "add ") {
			value = strings.TrimPrefix(value, "add ")
		} else if strings.HasPrefix(value, "remove ") {
			value = strings.TrimPrefix(value, "remove ")
			add = false
		} else {
			tags = vlanSet{}
		}
		if err := tags.change(value, add); err != nil {
			return "", err
		}
	}
	result := tags.String()
	if result == "" {
		result = "none"
	}
	return result, nil
}

func ParseSwitchport(lines []string, defaultAllowed string) (model.PortSettings, error) {
	mode, access := "access", "1"
	for _, line := range lines {
		switch {
		case line == "no switchport", strings.HasPrefix(line, "channel-group "), strings.HasPrefix(line, "port-group "), strings.HasPrefix(line, "link-aggregation "), strings.HasPrefix(line, "switchport private-vlan "), strings.HasPrefix(line, "ip address "):
			return model.PortSettings{}, errors.New("请先核对三层、聚合成员或特殊 VLAN 端口")
		case strings.HasPrefix(line, "switchport mode "):
			mode = strings.TrimPrefix(line, "switchport mode ")
		case strings.HasPrefix(line, "switchport access vlan "):
			access = strings.TrimPrefix(line, "switchport access vlan ")
		}
	}
	if mode == "trunk" {
		allowed, err := Allowed(lines, "switchport trunk allowed vlan ", defaultAllowed, false)
		if err != nil {
			return model.PortSettings{}, err
		}
		return VLAN(mode, allowed)
	}
	return VLAN(mode, access)
}

// Aggregation interprets the local mode, including non-LACP static groups.
// The caller has already verified that the block belongs to this interface.
func Aggregation(lines []string) (model.PortSettings, error) {
	var result model.PortSettings
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "channel-group", "port-group", "link-aggregation":
		default:
			continue
		}
		bad := errors.New("无法核实端口聚合组或 LACP 模式")
		if len(fields) < 2 || result.LACP != "" {
			return model.PortSettings{}, bad
		}
		group, err := strconv.Atoi(fields[1])
		if err != nil || group < 1 || group > 4096 {
			return model.PortSettings{}, bad
		}
		mode := strings.Join(fields[2:], " ")
		if fields[0] == "channel-group" {
			mode = strings.TrimSpace(strings.TrimPrefix(mode, "force"))
			if mode == "" {
				mode = "on"
			}
		}
		switch strings.TrimPrefix(mode, "mode ") {
		case "active", "passive":
			result.LACP = strings.TrimPrefix(mode, "mode ")
		case "manual", "on", "static":
			result.LACP = "static"
		default:
			return model.PortSettings{}, bad
		}
		result.Group = group
	}
	if result.LACP == "" {
		result.LACP = "off"
	}
	return result, nil
}
