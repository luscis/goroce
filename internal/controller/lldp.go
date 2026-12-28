package controller

import "strings"

// LLDP system names identify devices. Inventory labels are used only for
// devices without a reported hostname (including older lab snapshots).
func lldpNames(list []asset) func(string) string {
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
	return func(raw string) string {
		host := normalize(raw)
		if host == "" {
			return ""
		}
		first, _, qualified := strings.Cut(host, ".")
		if !qualified {
			if name, ok := short[first]; ok {
				return name
			}
		} else {
			if name, ok := full[host]; ok {
				return name
			}
			// A short-only hostname may expand to an FQDN. Never merge two
			// different fully qualified names based on their first label.
			if _, ok := full[first]; ok {
				return short[first]
			}
		}
		return labels[host]
	}
}

type lldpPeer struct {
	Name       string
	Reciprocal bool
	Conflict   bool `json:",omitempty"`
}

type lldpGraph struct {
	neighbors map[endpoint]endpoint
	incoming  map[endpoint]endpoint
	conflict  map[endpoint]bool
}

func indexLLDP(list []asset) lldpGraph {
	resolve := lldpNames(list)
	g := lldpGraph{map[endpoint]endpoint{}, map[endpoint]endpoint{}, map[endpoint]bool{}}
	for _, a := range list {
		if a.Snapshot == nil {
			continue
		}
		for _, n := range a.Snapshot.Neighbors {
			local := endpoint{a.Name, n.Local}
			remote := endpoint{resolve(n.Remote), n.Port}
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
			peer := lldpPeer{Name: remote.name}
			if g.conflict[local] {
				peer.Name = ""
			}
			peer.Conflict = g.conflict[local] || g.conflict[remote] || seen && reverse != local
			peer.Reciprocal = seen && !peer.Conflict
			a.LLDPPeers[n.Local] = peer
		}
	}
}
