package controller

import (
	"strings"

	"github.com/luscis/goroce/internal/fabric"
)

// Count physical alternatives, not observed flows. The monitor's topology
// snapshot is fixed for the lifetime of its port subscriptions.
type pathImpact struct {
	Paths, Pairs, Hosts int
	Examples            []pairImpact
}

type pairImpact struct {
	A, B              string
	Paths, PlanePaths int
}

type pathAccess struct {
	host, leaf, plane, rail string
	nic                     pathNIC
}

type pathIndex struct {
	switches map[string]fabric.Switch
	access   map[endpoint]pathAccess
	uplinks  map[endpoint]fabric.Uplink
	byHost   map[string][]pathAccess
	byLeaf   map[string][]pathAccess
	byRail   map[string][]pathAccess
	// Leaf → rail → sole active host, or "" when several hosts share it.
	railHosts map[string]map[string]string
	parallel  map[string]map[string]int // lower -> upper -> physical link count
	peers     map[string]map[string]int // bidirectional inter-Pod Core links
}

func newPathIndex(plan fabric.Plan, switches map[string]fabric.Switch) *pathIndex {
	idx := &pathIndex{
		switches:  switches,
		access:    make(map[endpoint]pathAccess),
		uplinks:   make(map[endpoint]fabric.Uplink),
		byHost:    make(map[string][]pathAccess),
		byLeaf:    make(map[string][]pathAccess),
		byRail:    make(map[string][]pathAccess),
		railHosts: make(map[string]map[string]string),
		parallel:  make(map[string]map[string]int),
		peers:     make(map[string]map[string]int),
	}
	port := func(sw string, n int) endpoint {
		return endpoint{sw, switches[sw].PortName(n)}
	}
	for _, h := range plan.Hosts {
		for _, c := range h.Connections {
			if c.Bond != "" && c.MemberState != "active" {
				continue
			}
			a := pathAccess{
				host: h.Name, leaf: c.Leaf, plane: switches[c.Leaf].Plane, rail: c.Rail,
				nic: pathNIC{Netdev: c.Netdev, Card: c.Card, Bond: c.Bond, LeafPort: port(c.Leaf, c.LeafPort).port},
			}
			idx.access[endpoint{h.Name, c.Netdev}] = a
			idx.access[port(c.Leaf, c.LeafPort)] = a
			idx.byHost[a.host] = append(idx.byHost[a.host], a)
			idx.byLeaf[a.leaf] = append(idx.byLeaf[a.leaf], a)
			rails := idx.railHosts[a.leaf]
			if rails == nil {
				rails = map[string]string{}
				idx.railHosts[a.leaf] = rails
			}
			if host, seen := rails[a.rail]; !seen {
				rails[a.rail] = a.host
			} else if host != a.host {
				rails[a.rail] = ""
			}
			idx.byRail[a.rail] = append(idx.byRail[a.rail], a)
		}
	}
	for _, u := range plan.Uplinks {
		idx.uplinks[port(u.Leaf, u.LeafPort)] = u
		idx.uplinks[port(u.Spine, u.SpinePort)] = u
		if switches[u.Leaf].Role == "core" && switches[u.Spine].Role == "core" {
			for _, pair := range [][2]string{{u.Leaf, u.Spine}, {u.Spine, u.Leaf}} {
				if idx.peers[pair[0]] == nil {
					idx.peers[pair[0]] = map[string]int{}
				}
				idx.peers[pair[0]][pair[1]]++
			}
			continue
		}
		if idx.parallel[u.Leaf] == nil {
			idx.parallel[u.Leaf] = make(map[string]int)
		}
		idx.parallel[u.Leaf][u.Spine]++
	}
	return idx
}

// A fixed uplink selects one physical branch. Count combinations on the
// remaining links. A centralized Core can serve both Spines, while two
// Pod-local Cores require an explicit physical link between them.
func (idx *pathIndex) branches(a, b string, fixed fabric.Uplink) int {
	if a == b {
		if fixed.Spine != "" {
			return 0
		}
		return 1
	}
	peerLink := idx.switches[fixed.Leaf].Role == "core"
	coreLink := !peerLink && idx.switches[fixed.Spine].Role == "core"
	if peerLink && !idx.switches[a].AcrossPods(idx.switches[b]) {
		return 0
	}
	if idx.switches[a].Plane != idx.switches[b].Plane {
		return 0
	}
	cross := idx.switches[a].AcrossPods(idx.switches[b])
	n := 0
	for spine, count := range idx.parallel[a] {
		if coreLink {
			if spine != fixed.Leaf {
				continue
			}
		} else if !peerLink {
			if fixed.Spine != "" {
				if spine != fixed.Spine {
					continue
				}
				count = 1
			}
			if !cross {
				n += count * idx.parallel[b][spine]
			}
		}
		if !cross {
			continue
		}
		for core, up := range idx.parallel[spine] {
			if coreLink {
				if core != fixed.Spine {
					continue
				}
				up = 1
			}
			if peerLink && core != fixed.Leaf && core != fixed.Spine {
				continue
			}
			for remote, down := range idx.parallel[b] {
				if remote == spine {
					continue
				}
				if peerLink {
					other := fixed.Leaf
					if core == other {
						other = fixed.Spine
					}
					n += count * up * idx.parallel[remote][other] * down
					continue
				}
				n += count * up * idx.parallel[remote][core] * down
				for other, links := range idx.peers[core] {
					n += count * up * links * idx.parallel[remote][other] * down
				}
			}
		}
	}
	return n
}

func (idx *pathIndex) behindCore(core string) []pathAccess {
	var ports []pathAccess
	for _, leaf := range keys(idx.byLeaf) {
		for spine := range idx.parallel[leaf] {
			if idx.parallel[spine][core] > 0 {
				ports = append(ports, idx.byLeaf[leaf]...)
				break
			}
		}
	}
	return ports
}

func (idx *pathIndex) impact(point endpoint) *pathImpact {
	out := &pathImpact{}
	u, uplink := idx.uplinks[point]
	local := idx.byLeaf[u.Leaf]
	if idx.switches[u.Leaf].Role == "core" {
		// Start on just one side to avoid counting each host pair twice.
		local = idx.behindCore(u.Leaf)
	} else if idx.switches[u.Spine].Role == "core" {
		for _, leaf := range keys(idx.byLeaf) {
			if idx.parallel[leaf][u.Leaf] > 0 {
				local = append(local, idx.byLeaf[leaf]...)
			}
		}
	} else if !uplink {
		a, ok := idx.access[point]
		if !ok {
			return out
		}
		local = []pathAccess{a}
	}
	hosts := map[string]bool{}
	pairs := map[[2]string]int{}
	// All NICs on the same two leaves have the same physical choices.
	counts := map[[2]string]int{}
	for _, a := range local {
		for _, b := range idx.byRail[a.rail] {
			if a.host == b.host || !idx.compatible(a, b) {
				continue
			}
			leaves := [2]string{a.leaf, b.leaf}
			n, ok := counts[leaves]
			if !ok {
				n = idx.branches(a.leaf, b.leaf, u)
				counts[leaves] = n
			}
			if n == 0 {
				continue
			}
			hosts[a.host], hosts[b.host] = true, true
			key := [2]string{min(a.host, b.host), max(a.host, b.host)}
			if _, seen := pairs[key]; !seen && len(out.Examples) < 5 {
				out.Examples = append(out.Examples, pairImpact{A: key[0], B: key[1]})
			}
			pairs[key] += n
			out.Paths += n
		}
	}
	for i, pair := range out.Examples {
		out.Examples[i].Paths = pairs[[2]string{pair.A, pair.B}]
		// Count the alternatives for this pair independently of the hot port.
		for _, a := range idx.byHost[pair.A] {
			for _, b := range idx.byHost[pair.B] {
				if idx.compatible(a, b) && (a.plane == local[0].plane || b.plane == local[0].plane) {
					out.Examples[i].PlanePaths += idx.branches(a.leaf, b.leaf, fabric.Uplink{})
				}
			}
		}
	}
	out.Hosts, out.Pairs = len(hosts), len(pairs)
	return out
}

func (idx *pathIndex) compatible(a, b pathAccess) bool {
	return a.plane == b.plane && a.rail == b.rail
}

// Path counters identify hosts and their adjacent leaves. Multiple active
// members are not proof of which NIC sent.
func (idx *pathIndex) resolveNICs(s *congestionSnapshot, plane, source string) {
	if len(s.Ranking) == 0 || s.NICSource != "" {
		return
	}
	s.NICSource = source
	for i := range s.Ranking {
		p := &s.Ranking[i]
		hops := strings.Split(p.Path, " → ")
		if len(hops) < 3 {
			continue
		}
		var tx, rx []pathAccess
		for _, a := range idx.byHost[hops[0]] {
			if a.leaf != hops[1] {
				continue
			}
			for _, b := range idx.byHost[hops[len(hops)-1]] {
				if b.leaf != hops[len(hops)-2] || (a.plane != plane && b.plane != plane) || !idx.compatible(a, b) {
					continue
				}
				if idx.branches(a.leaf, b.leaf, fabric.Uplink{}) == 0 {
					continue
				}
				tx = append(tx, a)
				rx = append(rx, b)
			}
		}
		p.SourceNIC, p.DestinationNIC = uniqueNIC(tx), uniqueNIC(rx)
	}
}

func uniqueNIC(candidates []pathAccess) *pathNIC {
	if len(candidates) == 0 || candidates[0].nic.Netdev == "" {
		return nil
	}
	for _, other := range candidates[1:] {
		if other.nic != candidates[0].nic {
			return nil
		}
	}
	return &candidates[0].nic
}
