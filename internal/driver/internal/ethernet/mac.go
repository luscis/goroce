package ethernet

import (
	"net"
	"regexp"
	"strings"

	"github.com/luscis/goroce/internal/driver/model"
)

// MAC normalizes local 48-bit unicast addresses, including VRP's xxxx-xxxx-xxxx.
func MAC(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) == 14 && raw[4] == '-' && raw[9] == '-' {
		raw = strings.ReplaceAll(raw, "-", ".")
	}
	addr, err := net.ParseMAC(raw)
	if err != nil || len(addr) != 6 || addr[0]&1 != 0 || addr.String() == "00:00:00:00:00:00" {
		return ""
	}
	return addr.String()
}

// Interface descriptions are local configuration, independent of the
// remote LLDP port description. Suppress common factory placeholders.
func Description(name, value string) string {
	value = strings.TrimSpace(value)
	if value == "-" || strings.EqualFold(value, "N/A") || strings.EqualFold(value, name+" Interface") || strings.EqualFold(value, name) {
		return ""
	}
	return value
}

func ReadDescription(p *model.Interface, line string) bool {
	key, v, ok := strings.Cut(line, ":")
	if !ok || !strings.EqualFold(strings.TrimSpace(key), "Description") {
		return false
	}
	p.Description = Description(p.Name, v)
	return true
}

var localAddress = regexp.MustCompile(`(?i)^(?:(?:mac|hardware) address\s*(?:is\s+|:\s*)|hardware is [^,]+,\s*address is\s+)(\S+)`)

// Read address fields only within a recognized local interface block.
// The header must also match unmanaged interfaces to reset the current port.
func AddMACs(ports []model.Interface, raw string, header *regexp.Regexp, short func(string) string) {
	byName := make(map[string]*model.Interface, len(ports))
	for i := range ports {
		byName[ports[i].Name] = &ports[i]
	}
	var port *model.Interface
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if m := header.FindStringSubmatch(line); m != nil {
			port = byName[short(strings.ReplaceAll(m[1], " ", ""))]
		} else if port != nil {
			if ReadDescription(port, line) {
				continue
			}
			if m := localAddress.FindStringSubmatch(line); m != nil && port.MAC == "" {
				port.MAC = MAC(m[1])
			}
		}
	}
}
