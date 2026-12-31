package fabric

import (
	"fmt"
	"net"
	"net/netip"
)

// The /32 belongs to a physical card. The two routed port addresses still
// belong to their respective Leaf subnets and must never be reused as /32s.
func (p Plan) validateHostRoutes(switches map[string]Switch, dual map[string]bool) error {
	macs := map[string]bool{}
	for _, sw := range p.Switches {
		if sw.ProxyMAC == "" {
			continue
		}
		mac, err := net.ParseMAC(sw.ProxyMAC)
		if sw.Role != "leaf" || !(p.DualPlaneRails || dual[sw.Pod]) || err != nil ||
			len(mac) != 6 || mac[0]&1 != 0 || mac.String() == "00:00:00:00:00:00" || macs[mac.String()] {
			return fmt.Errorf("invalid or repeated proxy MAC for %s", sw.Name)
		}
		macs[mac.String()] = true
	}
	type owner struct{ host, card string }
	owners := map[netip.Addr]owner{}
	ips := map[owner]netip.Addr{}
	used := map[string]bool{}
	proxyLeaves := map[string]bool{}
	hostAS := map[uint32]bool{}
	bgpPods := map[string]bool{}
	for _, h := range p.Hosts {
		if h.BGPASN == 0 {
			if h.BFD {
				return fmt.Errorf("%s: BFD requires Per-Node BGP", h.Name)
			}
			continue
		}
		if h.BGPASN < 4200000000 || h.BGPASN > 4294967294 || hostAS[h.BGPASN] {
			return fmt.Errorf("%s: unique four-byte private host ASN required", h.Name)
		}
		hostAS[h.BGPASN] = true
		for _, c := range h.Connections {
			bgpPods[switches[c.Leaf].Pod] = true
		}
	}
	for _, h := range p.Hosts {
		for _, c := range h.Connections {
			leaf := switches[c.Leaf]
			key := owner{h.Name, c.Card}
			ip := netip.Addr{}
			hostBGP := bgpPods[leaf.Pod]
			if hostBGP && (h.BGPASN == 0 || leaf.ProxyMAC != "" || !(p.DualPlaneRails || dual[leaf.Pod])) {
				return fmt.Errorf("%s: Per-Node BGP requires a dual-plane Pod without proxy ARP", h.Name)
			}
			if c.ServiceIP != "" || leaf.ProxyMAC != "" || hostBGP {
				var err error
				ip, err = netip.ParseAddr(c.ServiceIP)
				if (!hostBGP && leaf.ProxyMAC == "") || err != nil || !ip.Is4() || !ip.IsGlobalUnicast() {
					return fmt.Errorf("%s/%s: valid service IP and either Leaf proxy MAC or Per-Node BGP required", h.Name, c.Card)
				}
				if other, ok := owners[ip]; ok && other != key {
					return fmt.Errorf("service IP %s belongs to multiple cards", ip)
				}
				owners[ip] = key
				used[c.Leaf] = true
				if !hostBGP {
					proxyLeaves[c.Leaf] = true
				}
			}
			if prev, ok := ips[key]; ok && prev != ip {
				return fmt.Errorf("%s/%s: service IP must match on both planes", h.Name, c.Card)
			}
			ips[key] = ip
		}
	}
	if len(macs) != len(proxyLeaves) {
		return fmt.Errorf("proxy MAC on Leaf without service endpoints")
	}
	if len(owners) == 0 {
		return nil
	}
	for _, n := range p.RailNetworks {
		if bgpPods[n.Pod] && len(n.LeafIPs) == 0 {
			return fmt.Errorf("%s: Per-Node BGP requires routed uplinks", n.Leaf)
		}
		delete(used, n.Leaf)
		for peer, local := range n.LeafIPs {
			for _, address := range []string{local, n.SpineIPs[peer]} {
				addr, err := netip.ParseAddr(address)
				if err != nil {
					return err
				}
				if _, exists := owners[addr]; exists {
					return fmt.Errorf("service IP %s overlaps a routed link", addr)
				}
			}
		}
		subnet, err := netip.ParsePrefix(n.Subnet)
		if err != nil {
			return err
		}
		for ip := range owners {
			if subnet.Contains(ip) {
				return fmt.Errorf("service IP %s overlaps %s", ip, subnet)
			}
		}
	}
	if len(used) != 0 {
		return fmt.Errorf("host routes require Leaf-scoped networks")
	}
	return nil
}
