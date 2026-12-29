package maipu

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/luscis/goroce/internal/driver/internal/portcfg"
	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
)

// MyPower omits interfaces still using their defaults, even from a query
// for that exact interface. Require a complete switchport configuration
// and independently identify each physical port and PVID in the brief table.
const vlanCommand = "show running-config interface switchport"

func switchportBlocks(raw string) (map[string][]string, error) {
	blocks := map[string][]string{}
	var name string
	var started bool
	invalid := errors.New("迈普二层接口配置不完整，请核对 show running-config interface switchport 的读取权限")
	for _, line := range strings.Split(raw, "\n") {
		line = strings.ToLower(strings.Join(strings.Fields(line), " "))
		switch {
		case line == "", line == "!", line == vlanCommand:
		case line == "building configuration..." && !started:
			started = true
		case strings.HasPrefix(line, "interface "):
			if !started || name != "" {
				return nil, invalid
			}
			name = short(strings.ReplaceAll(strings.TrimPrefix(line, "interface "), " ", ""))
			if _, dup := blocks[name]; dup || name == "" {
				return nil, invalid
			}
			blocks[name] = nil
		case line == "exit":
			if name == "" {
				return nil, invalid
			}
			name = ""
		case name == "", strings.HasPrefix(line, "%"), strings.HasPrefix(line, "error:"), strings.Contains(line, "you may not be authorized"):
			return nil, invalid
		default:
			blocks[name] = append(blocks[name], line)
		}
	}
	if name != "" || len(blocks) == 0 {
		return nil, invalid
	}
	return blocks, nil
}

// Read the Pvid column at its header offset. VSL can be blank and the
// free-form description after Pvid can start with another VLAN number.
func briefPVIDs(raw string) map[string]int {
	pvids := map[string]int{}
	column, end := -1, -1
	for _, line := range strings.Split(raw, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "Interface ") {
			column, end = strings.Index(line, "Pvid"), strings.Index(line, "Desc")
			continue
		}
		if column <= 0 || len(line) <= column || line[column-1] != ' ' {
			continue
		}
		f := strings.Fields(line[:column])
		last := len(line)
		if end > column {
			last = min(last, end)
		}
		values := strings.Fields(line[column:last])
		if len(f) < 5 || len(values) == 0 {
			continue
		}
		name := short(f[0])
		if !physical.MatchString(name) {
			continue
		}
		n, err := strconv.Atoi(values[0])
		if _, dup := pvids[name]; dup || err != nil || n < 1 || n > 4094 {
			n = 0
		}
		pvids[name] = n
	}
	return pvids
}

func portVLAN(lines []string, pvid int) (model.PortSettings, error) {
	bad := errors.New("无法核实迈普端口模式或 PVID")
	if pvid < 1 || pvid > 4094 {
		return model.PortSettings{}, bad
	}
	v, err := portcfg.ParseSwitchport(lines, "1")
	if err != nil {
		return model.PortSettings{}, err
	}
	if v.Mode == "access" && v.VLANs != strconv.Itoa(pvid) {
		return model.PortSettings{}, bad
	}
	for _, line := range lines {
		if id, ok := strings.CutPrefix(line, "switchport trunk pvid vlan "); ok && (v.Mode != "trunk" || id != strconv.Itoa(pvid)) {
			return model.PortSettings{}, bad
		}
	}
	if v.Mode == "trunk" && pvid != 1 {
		v.PVID = pvid
	}
	return v, nil
}

func readVLANs(cli *transport.CLI, names []string) (map[string]model.PortSettings, error) {
	brief, err := cli.Run("show interface switchport brief")
	if err != nil {
		return nil, err
	}
	raw, err := cli.Run(vlanCommand)
	if err != nil {
		return nil, err
	}
	blocks, err := switchportBlocks(raw)
	if err != nil {
		return nil, err
	}
	pvids := briefPVIDs(brief)
	out := make(map[string]model.PortSettings, len(names))
	for _, name := range names {
		v, err := portVLAN(blocks[name], pvids[name])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out[name] = v
	}
	return out, nil
}

func addVLANs(ports []model.Interface, brief, raw string) {
	blocks, err := switchportBlocks(raw)
	if err != nil {
		return
	}
	pvids := briefPVIDs(brief)
	for i := range ports {
		p := &ports[i]
		if v, err := portVLAN(blocks[p.Name], pvids[p.Name]); err == nil {
			p.Switch = &v
		}
	}
}
