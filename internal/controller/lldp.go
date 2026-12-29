package controller

import "strings"

// LLDP system names identify devices. Inventory labels are used only for
// devices without a reported hostname (including older lab snapshots).
func lldpNames(list []asset) func(string) (name, match string) {
	full, short, labels := map[string]string{}, map[string]string{}, map[string]string{}
	normalize := func(s string) string { return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), ".")) }
	add := func(index map[string]string, key, label string) {
		if other, ok := index[key]; ok && other != label {
			index[key] = ""
		} else {
			index[key] = label
		}
	}
	for _, a := range list {
		host := normalize(snapshotHostname(a.Snapshot))
		if host == "" {
			host = normalize(a.Hostname)
		}
		if host == "" {
			add(labels, normalize(a.Name), a.Name)
			continue
		}
		add(full, host, a.Name)
		first, _, _ := strings.Cut(host, ".")
		add(short, first, a.Name)
	}
	result := func(name, method string) (string, string) {
		if name == "" {
			return "", "ambiguous"
		}
		return name, method
	}
	return func(raw string) (string, string) {
		host := normalize(raw)
		if host == "" {
			return "", "missing"
		}
		first, _, qualified := strings.Cut(host, ".")
		if !qualified {
			if name, ok := short[first]; ok {
				if name != "" && full[host] == name {
					return name, "hostname"
				}
				return result(name, "short")
			}
		} else {
			if name, ok := full[host]; ok {
				return result(name, "hostname")
			}
			// A short-only hostname may expand to an FQDN. Never merge two
			// different fully qualified names based on their first label.
			if _, ok := full[first]; ok {
				return result(short[first], "short")
			}
		}
		if name, ok := labels[host]; ok {
			return result(name, "label")
		}
		return "", "unknown"
	}
}

type lldpPeer struct {
	Name       string
	Match      string `json:",omitempty"`
	Reciprocal bool
	Conflict   bool `json:",omitempty"`
}

type lldpGraph struct {
	neighbors map[endpoint]endpoint
	incoming  map[endpoint]endpoint
	conflict  map[endpoint]bool
	match     map[string]string // Lookup method for each advertised name.
}

func indexLLDP(list []asset) lldpGraph {
	resolve := lldpNames(list)
	g := lldpGraph{
		neighbors: map[endpoint]endpoint{}, incoming: map[endpoint]endpoint{},
		conflict: map[endpoint]bool{}, match: map[string]string{},
	}
	for _, a := range list {
		if a.Snapshot == nil {
			continue
		}
		for _, n := range a.Snapshot.Neighbors {
			local := endpoint{a.Name, n.Local}
			name, method := resolve(n.Remote)
			g.match[n.Remote] = method
			remote := endpoint{name, n.Port}
			if prev, ok := g.neighbors[local]; ok && prev != remote {
				g.conflict[local] = true
			}
			g.neighbors[local] = remote
			if remote.name == "" || remote.port == "" || local.port == "" || remote.name == a.Name {
				g.conflict[local] = true
				continue
			}
			if prev, ok := g.incoming[remote]; ok && prev != local {
				g.conflict[remote] = true
			}
			g.incoming[remote] = local
		}
	}
	// A -> B and B -> C disagree about the cable at B, even if C is silent.
	for local, remote := range g.neighbors {
		if from, ok := g.incoming[local]; ok && from != remote {
			g.conflict[local] = true
		}
	}
	return g
}

// Check all observed ports, even outside the current plan or an inferred
// RoCE plane. Never modify the stored scan or the advertised system name.
func annotateLLDP(list []asset) {
	g := indexLLDP(list)
	for i := range list {
		a := &list[i]
		a.LLDPPeers = nil
		if a.Snapshot == nil || len(a.Snapshot.Neighbors) == 0 {
			continue
		}
		a.LLDPPeers = make(map[string]lldpPeer)
		for _, n := range a.Snapshot.Neighbors {
			local := endpoint{a.Name, n.Local}
			remote := g.neighbors[local]
			reverse, seen := g.neighbors[remote]
			peer := lldpPeer{Name: remote.name, Match: g.match[n.Remote]}
			if g.conflict[local] {
				peer.Name = ""
				if remote.name != "" {
					peer.Match = "conflict"
				}
			}
			peer.Conflict = g.conflict[local] || g.conflict[remote] || seen && reverse != local
			peer.Reciprocal = seen && !peer.Conflict
			a.LLDPPeers[n.Local] = peer
		}
	}
}
