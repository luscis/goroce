package fabric

import (
	"fmt"
	"net/netip"
)

// RailNetwork describes one tagged L2 domain. Addresses are keyed by host,
// so active members of a bond share one address. Spines carry the tag on
// links to participating Leaves only. A shared Core implies no L2 transit.
type RailNetwork struct {
	Pod          string `yaml:"pod,omitempty" json:",omitempty"`
	Rail, Subnet string
	VLAN         int
	Addresses    map[string]string
	Spines       []string
}

func (p Plan) validateNetworks(podRails map[string]map[string]string, switches map[string]Switch) error {
	if len(p.RailNetworks) == 0 {
		return nil // Legacy or cabling-only plan.
	}
	hosts := map[string][]Host{}
	for _, h := range p.Hosts {
		pod := switches[h.Connections[0].Leaf].Pod
		hosts[pod] = append(hosts[pod], h)
	}
	seen := map[[2]string]bool{}
	tags := map[string]map[int]bool{}
	var subnets []netip.Prefix
	for _, n := range p.RailNetworks {
		plane := podRails[n.Pod][n.Rail]
		key := [2]string{n.Pod, n.Rail}
		if tags[n.Pod] == nil {
			tags[n.Pod] = map[int]bool{}
		}
		if len(hosts[n.Pod]) == 0 || plane == "" || seen[key] || n.VLAN < 1 || n.VLAN > 4094 || tags[n.Pod][n.VLAN] {
			return fmt.Errorf("invalid or repeated rail %q or VLAN %d", n.Rail, n.VLAN)
		}
		seen[key], tags[n.Pod][n.VLAN] = true, true
		subnet, err := netip.ParsePrefix(n.Subnet)
		if err != nil || !subnet.Addr().Is4() || subnet != subnet.Masked() || subnet.Bits() > 30 {
			return fmt.Errorf("rail %s: invalid IPv4 subnet %q", n.Rail, n.Subnet)
		}
		for _, other := range subnets {
			if subnet.Overlaps(other) {
				return fmt.Errorf("overlapping rail subnets %s and %s", subnet, other)
			}
		}
		subnets = append(subnets, subnet)
		spines := map[string]bool{}
		for _, name := range n.Spines {
			sw := switches[name]
			if sw.Pod != n.Pod || sw.Role != "spine" || sw.Plane != plane || spines[name] {
				return fmt.Errorf("rail %s: invalid or repeated spine %q", n.Rail, name)
			}
			spines[name] = true
		}
		if len(n.Addresses) != len(hosts[n.Pod]) {
			return fmt.Errorf("rail %s requires one address per host", n.Rail)
		}
		used := map[netip.Addr]bool{}
		for _, h := range hosts[n.Pod] {
			addr, err := netip.ParseAddr(n.Addresses[h.Name])
			if err != nil || !subnet.Contains(addr) || addr == subnet.Addr() || !subnet.Contains(addr.Next()) || used[addr] {
				return fmt.Errorf("rail %s: invalid or duplicate address %q for %s", n.Rail, n.Addresses[h.Name], h.Name)
			}
			used[addr] = true
			var iface string
			for _, c := range h.Connections {
				if c.Rail != n.Rail {
					continue
				}
				dev := c.Netdev
				if c.Bond != "" {
					dev = c.Bond
				}
				if dev == "" || iface != "" && iface != dev {
					return fmt.Errorf("rail %s: ambiguous IP interface on %s", n.Rail, h.Name)
				}
				iface = dev
			}
		}
	}
	expected := 0
	for _, rails := range podRails {
		expected += len(rails)
	}
	if len(seen) != expected {
		return fmt.Errorf("network plan must cover all rails in each pod")
	}
	return nil
}
