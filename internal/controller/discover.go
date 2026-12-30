package controller

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/fabric"
)

func discover(db *sql.DB) (fabric.Plan, error) {
	rows, e := db.Query(`SELECT d.name,d.driver,d.snapshot,coalesce(n.hostname,''),coalesce(s.failed,0) FROM devices d
 LEFT JOIN node_installs n ON n.id=d.id
 LEFT JOIN device_sync s ON s.device=d.id AND s.attempted>0 ORDER BY d.name`)
	if e != nil {
		return fabric.Plan{}, e
	}
	defer rows.Close()
	var list []asset
	for rows.Next() {
		var a asset
		var raw []byte
		var failed bool
		if e = rows.Scan(&a.Name, &a.Driver, &raw, &a.Hostname, &failed); e != nil {
			return fabric.Plan{}, e
		}
		// Duplicate hostnames require the same scan status as the navigation view.
		if failed {
			a.Sync = &syncStatus{Failed: true}
		}
		if len(raw) > 0 {
			if e = json.Unmarshal(raw, &a.Snapshot); e != nil {
				return fabric.Plan{}, e
			}
		}
		list = append(list, a)
	}
	return infer(list), rows.Err()
}

type endpoint struct{ name, port string }

func portNumber(s string) int {
	if suffix, ok := strings.CutPrefix(s, "eth-0-"); ok {
		n, err := strconv.Atoi(suffix)
		if err == nil && n >= 1 && n <= 40 && strconv.Itoa(n) == suffix {
			return n
		}
		return 0
	}
	prefix, num, ok := strings.Cut(s, "/")
	if prefix == "GigabitEthernet0" || prefix == "Ten-GigabitEthernet1" {
		num, ok = strings.CutPrefix(num, "0/")
	}
	if !ok {
		return 0
	}
	n, err := strconv.Atoi(num)
	if err != nil || n < 1 || strconv.Itoa(n) != num {
		return 0
	}
	switch prefix {
	case "Ten-GigabitEthernet1":
		if n <= 24 {
			return n
		}
	case "GigabitEthernet0":
		if n <= 28 {
			return n
		}
	case "Eth1":
		return n
	case "te0":
		if n <= 48 {
			return n
		}
	case "40ge0":
		if n == 49 || n == 50 {
			return n
		}
	case "100ge0":
		if n >= 51 && n <= 54 {
			return n
		}
	}
	return 0
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// infer builds a candidate Leaf/Spine/Core topology. Only switch-to-switch links join planes.
func infer(list []asset) fabric.Plan {
	return inferGraph(list, indexLLDP(list), false)
}

func inferGraph(list []asset, g lldpGraph, allowStandalone bool) fabric.Plan {
	p := fabric.Plan{Name: "LLDP", Switches: []fabric.Switch{}, Hosts: []fabric.Host{}, Uplinks: []fabric.Uplink{}}
	sw := map[string]int{}
	profiles := map[string]string{}
	// A modular chassis can have the same port number in multiple slots.
	portNames := map[string][]string{}
	indices := map[endpoint]int{}
	neighbors, conflict := g.neighbors, g.conflict
	for _, a := range list {
		if a.Snapshot == nil {
			p.Issues = append(p.Issues, a.Name+" 未扫描")
			continue
		}
		if driver.NonFabricDevice(a.Driver, a.Snapshot.ProductModel) {
			continue
		}
		if driver.IsSwitch(a.Driver) {
			profiles[a.Name] = "nexus-nxos"
			switch driver.ModelDriver(a.Driver) {
			case driver.NetworkOSE550, driver.MaipuNSS5820, driver.HuaweiS5720S, driver.H3CComware:
				profiles[a.Name] = a.Driver
			case driver.NvidiaSN2010:
				profiles[a.Name] = "nvidia-onyx"
			}
			for _, nic := range a.Snapshot.Interfaces {
				e := endpoint{a.Name, nic.Name}
				if a.Driver == driver.H3CComware {
					portNames[a.Name] = append(portNames[a.Name], nic.Name)
					indices[e] = len(portNames[a.Name])
				} else {
					indices[e] = portNumber(nic.Name)
				}
				sw[a.Name] = max(sw[a.Name], indices[e])
			}
		}
	}
	// Only inventoried port names can join components. Collapse parallel
	// links for discovery, retaining individual cables in p.Uplinks.
	adj := map[string]map[string]bool{}
	for a, b := range neighbors {
		if conflict[a] || conflict[b] || neighbors[b] != a || indices[a] < 1 {
			continue
		}
		if indices[b] < 1 {
			// A standalone Leaf can forward between local NICs. Never
			// join two switch components through their shared host.
			if allowStandalone && profiles[b.name] == "" && adj[a.name] == nil {
				adj[a.name] = map[string]bool{}
			}
			continue
		}
		if adj[a.name] == nil {
			adj[a.name] = map[string]bool{}
		}
		adj[a.name][b.name] = true
	}
	planes := map[string]string{}
	planeIndex := map[string]int{}
	count := 0
	for _, start := range keys(adj) {
		if planes[start] != "" {
			continue
		}
		plane := string(rune('A' + count))
		if count >= 26 {
			plane = fmt.Sprintf("P%d", count+1)
		}
		planeIndex[plane] = count
		count++
		planes[start] = plane
		queue := []string{start}
		for len(queue) > 0 {
			n := queue[0]
			queue = queue[1:]
			for peer := range adj[n] {
				if planes[peer] == "" {
					planes[peer] = plane
					queue = append(queue, peer)
				}
			}
		}
	}
	leaf := map[string]bool{}
	for _, a := range list {
		if a.Snapshot == nil || driver.IsSwitch(a.Driver) {
			continue
		}
		h := fabric.Host{Name: a.Name}
		perPlane := map[string]map[string]bool{}
		cardPlane := map[string]string{}
		cardBond := map[string]string{}
		ports := map[string]int{}
		for _, nic := range a.Snapshot.Interfaces {
			if nic.VirtualFunction || (nic.RDMA == nil && nic.Bond == "") {
				continue
			}
			local := endpoint{a.Name, nic.Name}
			peer, ok := neighbors[local]
			if !ok {
				// A standby member can be silent on the host. Use a unique physical switch observation.
				peer, ok = g.incoming[local]
				ok = ok && sw[peer.name] > 0
			}
			plane := planes[peer.name]
			reverse, seen := neighbors[peer]
			port := indices[peer]
			if !ok || conflict[local] || conflict[peer] || seen && reverse != local || plane == "" || port < 1 {
				p.Issues = append(p.Issues, a.Name+" / "+nic.Name+" 缺少可确认的 LLDP 接线")
				continue
			}
			card := physicalCard(nic)
			if card == "" && nic.RDMA != nil {
				card = nic.RDMA.Device
			}
			if card == "" {
				p.Issues = append(p.Issues, a.Name+" / "+nic.Name+" 缺少物理卡标识")
				continue
			}
			if old := cardPlane[card]; old == "" {
				cardPlane[card] = plane
				cardBond[card] = nic.Bond
			} else if old != plane {
				if nic.Bond == "" || cardBond[card] != nic.Bond || nic.BondMode != "active-backup" {
					p.Issues = append(p.Issues, a.Name+" / "+card+" 跨平面，需核对聚合域及轨道")
				}
				if planeIndex[plane] < planeIndex[old] {
					cardPlane[card] = plane
				}
			}
			leaf[peer.name] = true
			ports[card]++
			h.Connections = append(h.Connections, fabric.Connection{Card: card, Netdev: nic.Name, Port: ports[card], Leaf: peer.name, LeafPort: port, Bond: nic.Bond, BondMode: nic.BondMode, MemberState: nic.MemberState})
		}
		if len(h.Connections) == 0 {
			continue
		}
		for card, plane := range cardPlane {
			if perPlane[plane] == nil {
				perPlane[plane] = map[string]bool{}
			}
			perPlane[plane][card] = true
		}
		rails := map[string]string{}
		for plane, cards := range perPlane {
			for index, card := range keys(cards) {
				rails[card] = strconv.Itoa(index*count + planeIndex[plane])
			}
		}
		for i, c := range h.Connections {
			h.Connections[i].Rail = rails[c.Card]
		}
		p.Hosts = append(p.Hosts, h)
	}
	// A third tier must have reciprocal links to distinct Spine switches.
	// Never promote a switch with a host or Leaf neighbor.
	spine, core := map[string]bool{}, map[string]bool{}
	for name := range leaf {
		for peer := range adj[name] {
			if !leaf[peer] {
				spine[peer] = true
			}
		}
	}
	hostNeighbor := map[string]bool{}
	for local, peer := range neighbors {
		if sw[peer.name] == 0 {
			hostNeighbor[local.name] = true
		}
		if sw[local.name] == 0 {
			hostNeighbor[peer.name] = true
		}
	}
	for name, peers := range adj {
		if leaf[name] || spine[name] || hostNeighbor[name] || len(peers) < 2 {
			continue
		}
		core[name] = true
		for peer := range peers {
			if !spine[peer] {
				core[name] = false
				break
			}
		}
	}
	for _, name := range keys(sw) {
		if planes[name] == "" || len(adj[name]) == 0 && !leaf[name] {
			p.Issues = append(p.Issues, name+" 尚未确认交换机互联")
			continue
		}
		role := "spine"
		if leaf[name] {
			role = "leaf"
		} else if core[name] {
			role = "core"
		}
		var prefix string
		if len(portNames[name]) == 0 {
			prefix, _ = driver.PortPrefix(profiles[name])
		}
		p.Switches = append(p.Switches, fabric.Switch{Name: name, Plane: planes[name], Naming: profiles[name], Role: role, Ports: sw[name], PortPrefix: prefix, PortNames: portNames[name]})
	}
	for a, b := range neighbors {
		if planes[a.name] == "" || planes[b.name] == "" || neighbors[b] != a || conflict[a] || conflict[b] || indices[a] < 1 || indices[b] < 1 {
			continue
		}
		if !(leaf[a.name] && spine[b.name] || spine[a.name] && core[b.name]) {
			continue
		}
		p.Uplinks = append(p.Uplinks, fabric.Uplink{Leaf: a.name, LeafPort: indices[a], Spine: b.name, SpinePort: indices[b]})
	}
	sort.Slice(p.Uplinks, func(i, j int) bool {
		a, b := p.Uplinks[i], p.Uplinks[j]
		if a.Leaf != b.Leaf {
			return a.Leaf < b.Leaf
		}
		return a.LeafPort < b.LeafPort
	})
	return p
}
