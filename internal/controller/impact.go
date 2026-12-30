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
	shared    bool
	all       []pathAccess
	parallel  map[string]map[string]int // lower -> upper -> physical link count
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
	}
	port := func(sw string, n int) endpoint {
		return endpoint{sw, switches[sw].PortName(n)}
	}
	for _, sw := range plan.Switches {
		if sw.Plane == fabric.SharedPlane {
			idx.shared = true
		}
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
			if idx.shared {
				idx.all = append(idx.all, a)
			} else {
				idx.byRail[a.rail] = append(idx.byRail[a.rail], a)
			}
		}
	}
	for _, u := range plan.Uplinks {
		idx.uplinks[port(u.Leaf, u.LeafPort)] = u
		idx.uplinks[port(u.Spine, u.SpinePort)] = u
		if idx.parallel[u.Leaf] == nil {
			idx.parallel[u.Leaf] = make(map[string]int)
		}
		idx.parallel[u.Leaf][u.Spine]++
	}
	return idx
}

// A fixed uplink selects one physical branch. Count combinations on the
// remaining links, including Spine-Core-Spine only across distinct Spines.
func (idx *pathIndex) branches(a, b string, fixed fabric.Uplink) int {
	if a == b {
		if fixed.Spine != "" {
			return 0
		}
		return 1
	}
	coreLink := idx.switches[fixed.Spine].Role == "core"
	cross := idx.switches[a].Plane != idx.switches[b].Plane
	n := 0
	for spine, count := range idx.parallel[a] {
		if coreLink {
			if spine != fixed.Leaf {
				continue
			}
		} else {
			if fixed.Spine != "" {
				if spine != fixed.Spine {
					continue
				}
				count = 1
			}
			n += count * idx.parallel[b][spine]
		}
		for core, up := range idx.parallel[spine] {
			// Shared cores provide inter-plane transit only. A normal
			// three-tier fabric retains its original same-plane paths.
			if (idx.switches[core].Plane == fabric.SharedPlane) != cross {
				continue
			}
			if coreLink {
				if core != fixed.Spine {
					continue
				}
				up = 1
			}
			for remote, down := range idx.parallel[b] {
				if remote != spine {
					n += count * up * idx.parallel[remote][core] * down
				}
			}
		}
	}
	return n
}

func (idx *pathIndex) impact(point endpoint) *pathImpact {
	out := &pathImpact{}
	u, uplink := idx.uplinks[point]
	local := idx.byLeaf[u.Leaf]
	if idx.switches[u.Spine].Role == "core" {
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
		targets := idx.byRail[a.rail]
		if idx.shared {
			targets = idx.all
		}
		for _, b := range targets {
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

// Across planes a matching shared Core is still required by branches.
func (idx *pathIndex) compatible(a, b pathAccess) bool {
	if a.plane != b.plane {
		return idx.shared
	}
	return a.rail == b.rail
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
				if a.plane != b.plane && idx.branches(a.leaf, b.leaf, fabric.Uplink{}) == 0 {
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
