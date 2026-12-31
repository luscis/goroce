package controller

import (
	"encoding/json"
	"net/http"
	"sort"

	"github.com/luscis/goroce/internal/fabric"
)

// Both proxy bindings and host eBGP advertisements are restricted to the
// configured /32 on each access port. A session loss withdraws only its side.
type hostBinding struct {
	ASN                                          uint32 `json:",omitempty"`
	BFD                                          bool   `json:",omitempty"`
	Gateway                                      string `json:",omitempty"`
	Host, Leaf, Netdev, Rail, Plane, Prefix, VRF string
	Port                                         int
}

type hostRIB struct {
	allowed map[endpoint]hostBinding
	learned map[endpoint]hostBinding
}

func newHostRIB() *hostRIB {
	return &hostRIB{map[endpoint]hostBinding{}, map[endpoint]hostBinding{}}
}

// Only the configured port and address may originate this prefix.
func (rib *hostRIB) learn(port endpoint, ip string) bool {
	entry, ok := rib.allowed[port]
	if !ok || entry.Prefix != ip+"/32" {
		return false
	}
	rib.learned[port] = entry
	return true
}

func (rib *hostRIB) withdraw(port endpoint) { delete(rib.learned, port) }

type hostRoutePath struct {
	Rail, Plane, VRF                        string
	Source, Target                          hostBinding
	SourceLearned, TargetLearned, Reachable bool
	SourceProxy, TargetProxy                string
	SourceNextHop, TargetNextHop            string `json:",omitempty"`
}

// Both directions must have a live host route on the same rail and plane.
// Host eBGP uses the Leaf gateway, so its proxy MAC fields stay empty.
func (rib *hostRIB) resolve(a, b endpoint, idx *pathIndex) hostRoutePath {
	src, dst := rib.allowed[a], rib.allowed[b]
	path := hostRoutePath{Rail: src.Rail, Plane: src.Plane, VRF: src.VRF, Source: src, Target: dst}
	_, path.SourceLearned = rib.learned[a]
	_, path.TargetLearned = rib.learned[b]
	if path.SourceLearned && path.TargetLearned && src.VRF == dst.VRF &&
		idx.branches(src.Leaf, dst.Leaf, fabric.Uplink{}) > 0 {
		path.Reachable = true
		path.SourceNextHop, path.TargetNextHop = src.Gateway, dst.Gateway
		path.SourceProxy = idx.switches[src.Leaf].ProxyMAC
		path.TargetProxy = idx.switches[dst.Leaf].ProxyMAC
	}
	return path
}

type hostFault struct {
	Device, Pod, Plane, Host, Port, Card, Neighbor string
	LeafUplinks, Egress                            string
}

// A fabric cut leaves the Node–Leaf peers and same-Leaf forwarding intact.
func (f hostFault) cut(lower, upper fabric.Switch) bool {
	if f.LeafUplinks != "" && lower.Name == f.LeafUplinks && lower.Role == "leaf" {
		return true
	}
	return f.Egress != "" && (f.Egress == "AB" || f.Egress == lower.Plane) && lower.AcrossPods(upper)
}

// A and B are side names reused in each Pod. Omitting Pod retains the
// existing scenario where that side fails across the whole fabric.
func (f hostFault) offline(s fabric.Switch) bool {
	return s.Name == f.Device || (f.Plane != "" && s.Plane == f.Plane && (f.Pod == "" || s.Pod == f.Pod))
}

func hostRoutes(p fabric.Plan, from, to string, fault hostFault) []hostRoutePath {
	if from == "" || to == "" || from == to {
		return nil
	}
	sw := map[string]fabric.Switch{}
	for _, s := range p.Switches {
		sw[s.Name] = s
	}
	gateways := map[string]string{}
	for _, n := range p.RailNetworks {
		gateways[n.Leaf] = n.Gateway
	}
	// Losing an upper tier does not tear down the local access session.
	up := []fabric.Uplink{}
	for _, u := range p.Uplinks {
		lower, upper := sw[u.Leaf], sw[u.Spine]
		if !fault.offline(lower) && !fault.offline(upper) && !fault.cut(lower, upper) {
			up = append(up, u)
		}
	}
	idx := newPathIndex(fabric.Plan{Uplinks: up}, sw)
	rib := newHostRIB()
	type ends struct{ source, target endpoint }
	pairs := map[string]ends{}
	for _, h := range p.Hosts {
		if h.Name != from && h.Name != to {
			continue
		}
		for _, c := range h.Connections {
			if c.ServiceIP == "" {
				continue
			}
			leaf := sw[c.Leaf]
			port := endpoint{c.Leaf, leaf.PortName(c.LeafPort)}
			vrf := leaf.Plane + "-R" + c.Rail
			entry := hostBinding{Host: h.Name, Leaf: c.Leaf, Netdev: c.Netdev, Rail: c.Rail,
				Plane: leaf.Plane, Prefix: c.ServiceIP + "/32", VRF: vrf, Port: c.LeafPort}
			if h.BGPASN != 0 {
				entry.ASN, entry.BFD, entry.Gateway = h.BGPASN, h.BFD, gateways[c.Leaf]
			}
			rib.allowed[port] = entry
			rib.learn(port, c.ServiceIP)
			if fault.offline(leaf) ||
				(h.Name == fault.Host && (c.Netdev == fault.Port || c.Card == fault.Card || c.Netdev == fault.Neighbor)) {
				rib.withdraw(port)
			}
			e := pairs[vrf]
			if h.Name == from {
				e.source = port
			} else {
				e.target = port
			}
			pairs[vrf] = e
		}
	}
	var paths []hostRoutePath
	for _, e := range pairs {
		if e.source == (endpoint{}) || e.target == (endpoint{}) {
			continue
		}
		paths = append(paths, rib.resolve(e.source, e.target, idx))
	}
	sort.Slice(paths, func(i, j int) bool {
		if paths[i].Rail != paths[j].Rail {
			return paths[i].Rail < paths[j].Rail
		}
		return paths[i].Plane < paths[j].Plane
	})
	return paths
}

func hostRouteView(current func(*http.Request) (fabric.Plan, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, err := current(r)
		if err != nil {
			http.Error(w, "topology unavailable", 500)
			return
		}
		q := r.URL.Query()
		fault := hostFault{Device: q.Get("device"), Pod: q.Get("pod"), Plane: q.Get("plane"), Host: q.Get("host"),
			Port: q.Get("port"), Card: q.Get("card"), Neighbor: q.Get("neighbor"),
			LeafUplinks: q.Get("leafUplinks"), Egress: q.Get("egress")}
		if fault.Egress != "" && (fault.LeafUplinks != "" ||
			(fault.Egress != "A" && fault.Egress != "B" && fault.Egress != "AB")) {
			http.Error(w, "invalid fabric outage", http.StatusBadRequest)
			return
		}
		if fault.LeafUplinks != "" {
			found := false
			for _, sw := range p.Switches {
				if sw.Name == fault.LeafUplinks && sw.Role == "leaf" {
					found = true
					break
				}
			}
			if !found {
				http.Error(w, "unknown Leaf", http.StatusBadRequest)
				return
			}
		}
		if fault.Pod != "" {
			found := false
			for _, sw := range p.Switches {
				if sw.Role == "leaf" && sw.Pod == fault.Pod && sw.Plane == fault.Plane {
					found = true
					break
				}
			}
			if !found {
				http.Error(w, "unknown Pod/plane pair", http.StatusBadRequest)
				return
			}
		}
		paths := hostRoutes(p, q.Get("from"), q.Get("to"), fault)
		if len(paths) == 0 {
			http.Error(w, "no matching dual-ToR host bindings", 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(map[string]any{"source": "planned", "paths": paths})
	}
}
