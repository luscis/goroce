package fabric

import (
	"fmt"
	"net/netip"
)

// RailNetwork describes a tagged L2 domain. Legacy plans use one per Pod
// and Rail. Leaf-scoped plans put each routed Leaf in its own subnet.
type RailNetwork struct {
	Pod          string `yaml:"pod,omitempty" json:",omitempty"`
	Rail, Subnet string
	VLAN         int
	Addresses    map[string]string
	Spines       []string
	Leaf         string `yaml:"leaf,omitempty" json:",omitempty"`
	Gateway      string `yaml:"gateway,omitempty" json:",omitempty"`
	// When LeafIPs is set, each Leaf/Spine address pair is a routed /31.
	LeafIPs  map[string]string `yaml:"leafips,omitempty" json:",omitempty"`
	SpineIPs map[string]string `yaml:"spineips,omitempty" json:",omitempty"`
}

type networkKey struct {
	pod, rail, leaf string
}

func (p Plan) validateNetworks(switches map[string]Switch, dualPods, railOnly map[string]bool) error {
	if len(p.RailNetworks) == 0 {
		return nil // Cabling-only plan.
	}
	// A host may have two interfaces on a dual-plane rail. Each belongs
	// to a different Leaf. Legacy bond members share a single address.
	// Independent environments can use different addressing models.
	leafPods := map[string]bool{}
	for _, n := range p.RailNetworks {
		perLeaf := n.Leaf != ""
		if prev, ok := leafPods[n.Pod]; ok && prev != perLeaf {
			return fmt.Errorf("mixed network scopes in Pod %q", n.Pod)
		}
		if (p.DualPlaneRails || dualPods[n.Pod]) && !perLeaf {
			return fmt.Errorf("dual-plane rails require a network per Leaf")
		}
		if railOnly[n.Pod] && (perLeaf || len(n.Spines) != 0) {
			return fmt.Errorf("Rail-only Pod %s requires one isolated subnet per rail", n.Pod)
		}
		leafPods[n.Pod] = perLeaf
	}
	members := map[networkKey]map[string]string{}
	planes := map[networkKey]string{}
	leafRails := map[string]string{}
	neighbors := map[string]map[string]bool{}
	for _, u := range p.Uplinks {
		if leafPods[switches[u.Leaf].Pod] {
			if neighbors[u.Leaf] == nil {
				neighbors[u.Leaf] = map[string]bool{}
			}
			neighbors[u.Leaf][u.Spine] = true
		}
	}
	for _, h := range p.Hosts {
		for _, c := range h.Connections {
			key := networkKey{pod: switches[c.Leaf].Pod, rail: c.Rail}
			if leafPods[key.pod] {
				key.leaf = c.Leaf
				if other := leafRails[c.Leaf]; other != "" && other != c.Rail {
					return fmt.Errorf("Leaf %s carries multiple rails", c.Leaf)
				}
				leafRails[c.Leaf] = c.Rail
			}
			planes[key] = switches[c.Leaf].Plane
			if members[key] == nil {
				members[key] = map[string]string{}
			}
			dev := c.Netdev
			if c.Bond != "" {
				dev = c.Bond
			}
			if prev := members[key][h.Name]; dev == "" || prev != "" && prev != dev {
				return fmt.Errorf("rail %s: ambiguous IP interface on %s", c.Rail, h.Name)
			}
			members[key][h.Name] = dev
		}
	}
	tags := map[string]map[int]bool{}
	var subnets []netip.Prefix
	transit := map[netip.Addr]bool{}
	for _, n := range p.RailNetworks {
		key := networkKey{n.Pod, n.Rail, n.Leaf}
		hosts := members[key]
		delete(members, key)
		perLeaf := n.Leaf != ""
		scope := n.Pod
		if perLeaf {
			scope = "" // Each Leaf owns a distinct VLAN across all Pods.
		}
		if tags[scope] == nil {
			tags[scope] = map[int]bool{}
		}
		if hosts == nil || n.VLAN < 1 || n.VLAN > 4094 || tags[scope][n.VLAN] {
			return fmt.Errorf("invalid or repeated rail %q Leaf %q or VLAN %d", n.Rail, n.Leaf, n.VLAN)
		}
		tags[scope][n.VLAN] = true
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
		used := map[netip.Addr]bool{}
		claim := func(name, value string) error {
			addr, err := netip.ParseAddr(value)
			if err != nil || !subnet.Contains(addr) || addr == subnet.Addr() || !subnet.Contains(addr.Next()) || used[addr] {
				return fmt.Errorf("rail %s: invalid or duplicate address %q for %s", n.Rail, value, name)
			}
			used[addr] = true
			return nil
		}
		if len(n.Addresses) != len(hosts) {
			return fmt.Errorf("rail %s requires one address per attached host", n.Rail)
		}
		for name := range hosts {
			if err := claim(name, n.Addresses[name]); err != nil {
				return err
			}
		}
		if perLeaf {
			if err := claim(n.Leaf, n.Gateway); err != nil {
				return err
			}
			if len(n.Spines) != len(neighbors[n.Leaf]) || len(n.SpineIPs) != len(n.Spines) {
				return fmt.Errorf("Leaf %s requires one IP per connected Spine", n.Leaf)
			}
			if n.LeafIPs != nil && len(n.LeafIPs) != len(n.Spines) {
				return fmt.Errorf("Leaf %s requires a local /31 endpoint per Spine", n.Leaf)
			}
			if switches[n.Leaf].ProxyMAC != "" && len(n.LeafIPs) == 0 {
				return fmt.Errorf("Leaf %s with host routes requires routed uplinks", n.Leaf)
			}
		} else if n.Gateway != "" || n.SpineIPs != nil || n.LeafIPs != nil {
			return fmt.Errorf("gateway and spineips require a Leaf-scoped network")
		}
		spines := map[string]bool{}
		for _, name := range n.Spines {
			sw := switches[name]
			if sw.Pod != n.Pod || sw.Role != "spine" || sw.Plane != planes[key] || spines[name] {
				return fmt.Errorf("rail %s: invalid or repeated spine %q", n.Rail, name)
			}
			spines[name] = true
			if perLeaf {
				if !neighbors[n.Leaf][name] {
					return fmt.Errorf("Leaf %s has no uplink to %s", n.Leaf, name)
				}
				if n.LeafIPs != nil {
					local, e1 := netip.ParseAddr(n.LeafIPs[name])
					peer, e2 := netip.ParseAddr(n.SpineIPs[name])
					if e1 != nil || e2 != nil || !local.Is4() || !peer.Is4() || local == peer ||
						!local.IsGlobalUnicast() || !peer.IsGlobalUnicast() ||
						!netip.PrefixFrom(local, 31).Contains(peer) || transit[local] || transit[peer] {
						return fmt.Errorf("invalid or repeated /31 on %s to %s", n.Leaf, name)
					}
					transit[local], transit[peer] = true, true
				} else if err := claim(name, n.SpineIPs[name]); err != nil {
					return err
				}
			}
		}
	}
	for addr := range transit {
		for _, subnet := range subnets {
			if subnet.Contains(addr) {
				return fmt.Errorf("routed endpoint %s overlaps %s", addr, subnet)
			}
		}
	}
	if len(members) != 0 {
		return fmt.Errorf("network plan must cover all attached rail domains")
	}
	return nil
}
