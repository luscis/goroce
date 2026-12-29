package controller

import (
	"strings"

	"github.com/luscis/goroce/internal/driver"
)

// Keep all candidates until the reporting port is known. The same system
// name can identify different servers on different switch ports.
type lldpLookup func(string) ([]*asset, string)

func lldpCandidates(list []asset) lldpLookup {
	full, short, labels := map[string][]*asset{}, map[string][]*asset{}, map[string][]*asset{}
	normalize := func(s string) string { return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), ".")) }
	for i := range list {
		a := &list[i]
		host := normalize(snapshotHostname(a.Snapshot))
		if host == "" {
			host = normalize(a.Hostname)
		}
		if host == "" {
			key := normalize(a.Name)
			labels[key] = append(labels[key], a)
			continue
		}
		full[host] = append(full[host], a)
		first, _, _ := strings.Cut(host, ".")
		short[first] = append(short[first], a)
	}
	return func(raw string) ([]*asset, string) {
		host := normalize(raw)
		if host == "" {
			return nil, "missing"
		}
		first, _, qualified := strings.Cut(host, ".")
		if !qualified {
			if matches := short[first]; len(matches) > 0 {
				if len(matches) == 1 && len(full[host]) == 1 {
					return matches, "hostname"
				}
				return matches, "short"
			}
		} else {
			if matches := full[host]; len(matches) > 0 {
				return matches, "hostname"
			}
			// Never merge different FQDNs solely on their first label.
			if len(full[first]) > 0 {
				if len(full[first]) != len(short[first]) {
					return nil, "ambiguous"
				}
				return full[first], "short"
			}
		}
		if matches := labels[host]; len(matches) > 0 {
			return matches, "label"
		}
		return nil, "unknown"
	}
}

func (lookup lldpLookup) unique(raw string) (string, string) {
	matches, method := lookup(raw)
	if len(matches) > 1 {
		return "", "ambiguous"
	}
	if len(matches) == 0 {
		return "", method
	}
	return matches[0].Name, method
}

// A reverse report must independently identify the reporting device. Never
// let two ambiguous lookups confirm one another.
func (lookup lldpLookup) resolve(local endpoint, raw, port string) (string, string) {
	candidates, method := lookup(raw)
	if len(candidates) == 0 {
		return "", method
	}
	if len(candidates) == 1 {
		return candidates[0].Name, method
	}
	if method == "label" || port == "" || local.port == "" {
		return "", "ambiguous"
	}

	var owner, reverse string
	var owners int
	for _, d := range candidates {
		s := d.Snapshot
		// A missing inventory is not evidence that a NIC belongs to another host.
		if d.Driver != driver.LinuxSSH || s == nil || s.BeforeJoin || len(s.Interfaces) == 0 || d.Sync != nil && d.Sync.Failed {
			return "", "ambiguous"
		}
		hasPort := false
		for _, nic := range s.Interfaces {
			if nic.Name == port {
				hasPort = true
				owner = d.Name
				owners++
				break
			}
		}
		for _, n := range s.Neighbors {
			if n.Local != port || n.Port != local.port {
				continue
			}
			peer, _ := lookup.unique(n.Remote)
			if peer != local.name {
				continue
			}
			if !hasPort || reverse != "" && reverse != d.Name {
				return "", "conflict"
			}
			reverse = d.Name
		}
	}
	if owners == 1 {
		return owner, "interface"
	}
	if reverse != "" {
		return reverse, "reverse"
	}
	return "", "ambiguous"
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
	match     map[endpoint]string // Evidence belongs to the reporting port.
}

func indexLLDP(list []asset) lldpGraph {
	lookup := lldpCandidates(list)
	g := lldpGraph{
		neighbors: map[endpoint]endpoint{}, incoming: map[endpoint]endpoint{},
		conflict: map[endpoint]bool{}, match: map[endpoint]string{},
	}
	for _, a := range list {
		if a.Snapshot == nil {
			continue
		}
		for _, n := range a.Snapshot.Neighbors {
			local := endpoint{a.Name, n.Local}
			name, method := lookup.resolve(local, n.Remote, n.Port)
			g.match[local] = method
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
			peer := lldpPeer{Name: remote.name, Match: g.match[local]}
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
