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
	for _, h := range p.Hosts {
		for _, c := range h.Connections {
			leaf := switches[c.Leaf]
			key := owner{h.Name, c.Card}
			ip := netip.Addr{}
			if c.ServiceIP != "" || leaf.ProxyMAC != "" {
				var err error
				ip, err = netip.ParseAddr(c.ServiceIP)
				if leaf.ProxyMAC == "" || err != nil || !ip.Is4() || !ip.IsGlobalUnicast() {
					return fmt.Errorf("%s/%s: service IP and Leaf proxy MAC required together", h.Name, c.Card)
				}
				if other, ok := owners[ip]; ok && other != key {
					return fmt.Errorf("service IP %s belongs to multiple cards", ip)
				}
				owners[ip] = key
				used[c.Leaf] = true
			}
			if prev, ok := ips[key]; ok && prev != ip {
				return fmt.Errorf("%s/%s: service IP must match on both planes", h.Name, c.Card)
			}
			ips[key] = ip
		}
	}
	if len(macs) != len(used) {
		return fmt.Errorf("proxy MAC on Leaf without service endpoints")
	}
	if len(owners) == 0 {
		return nil
	}
	for _, n := range p.RailNetworks {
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
