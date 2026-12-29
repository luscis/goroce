package portcfg

import (
	"errors"
	"strings"

	"github.com/luscis/goroce/internal/driver/model"
)

// Record merges two independent observations into a full inventory scan.
// A failed LLDP query is unknown, not evidence that LLDP is disabled.
func Record(ports []model.Interface, settings map[string]model.PortSettings, lldp *model.PortPlan) {
	for i := range ports {
		port := &ports[i]
		v := settings[port.Name]
		if v.LACP != "" && v.LACP != "off" && v.Mode == "" {
			v.Mode, v.ReadOnly = "member", true
		}
		if lldp != nil {
			if lldp.Global {
				v.LLDP = lldp.Ports[port.Name].LLDP
			} else {
				v.LLDP = "off"
			}
		}
		if v.Mode != "" || v.LLDP != "" || v.LACP != "" {
			port.Switch = &v
		}
	}
}

// InterfaceBlocks reads only interface-scoped VRP/Comware replies. Empty
// blocks are valid default ports. A missing block must never imply defaults.
func InterfaceBlocks(raw string) (map[string][]string, error) {
	blocks := map[string][]string{}
	var name string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.Join(strings.Fields(line), " ")
		if n, ok := strings.CutPrefix(line, "interface "); ok {
			name = strings.ReplaceAll(n, " ", "")
			if _, dup := blocks[name]; dup {
				return nil, errors.New("端口配置重复")
			}
			blocks[name] = nil
		} else if strings.HasPrefix(line, "Error:") || strings.HasPrefix(line, "%") {
			return nil, errors.New("设备拒绝读取端口配置")
		} else if line == "#" || line == "return" {
			name = ""
		} else if name != "" && line != "" {
			blocks[name] = append(blocks[name], strings.ToLower(line))
		}
	}
	return blocks, nil
}
