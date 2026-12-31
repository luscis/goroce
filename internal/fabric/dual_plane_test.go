package fabric

import "testing"

func TestDualPlaneValidation(t *testing.T) {
	for name, mutate := range map[string]func(*Plan){
		"bad routed link": func(p *Plan) { n := &p.RailNetworks[0]; n.LeafIPs[n.Spines[0]] = n.SpineIPs[n.Spines[0]] },
		"missing proxy MAC": func(p *Plan) {
			for i, s := range p.Switches {
				if s.Role == "leaf" {
					p.Switches[i].ProxyMAC = ""
					return
				}
			}
		},
		"split service IP": func(p *Plan) { p.Hosts[0].Connections[0].ServiceIP = "10.1.2.3" },
		"duplicate service IP": func(p *Plan) {
			for i := 0; i < 2; i++ {
				p.Hosts[0].Connections[i].ServiceIP = p.Hosts[1].Connections[0].ServiceIP
			}
		},
		"service in access net": func(p *Plan) {
			for i := 0; i < 2; i++ {
				p.Hosts[0].Connections[i].ServiceIP = p.RailNetworks[0].Gateway
			}
		},
		"negative access rate": func(p *Plan) { p.Hosts[0].Connections[0].LinkGbps = -1 },
		"negative uplink rate": func(p *Plan) { p.Uplinks[0].LinkGbps = -1 },
		"opt in required":      func(p *Plan) { p.DualPlaneRails = false },
		"unpaired":             func(p *Plan) { p.Hosts[0].Connections = p.Hosts[0].Connections[1:] },
		"same plane":           func(p *Plan) { p.Switches[0].Plane = "B" },
		"wrong port":           func(p *Plan) { p.Hosts[0].Connections[1].Port = 3 },
		"wrong card":           func(p *Plan) { p.Hosts[0].Connections[1].Card = "other" },
		"missing rail":         func(p *Plan) { p.Hosts[0].Connections[0].Rail = "" },
		"wrong leaf":           func(p *Plan) { p.RailNetworks[0].Leaf = p.RailNetworks[1].Leaf },
		"missing network":      func(p *Plan) { p.RailNetworks = p.RailNetworks[1:] },
		"gateway collision":    func(p *Plan) { n := &p.RailNetworks[0]; n.Gateway = n.Addresses["node-001"] },
		"spine collision":      func(p *Plan) { n := &p.RailNetworks[0]; n.SpineIPs[n.Spines[1]] = n.Gateway },
		"spine missing":        func(p *Plan) { n := &p.RailNetworks[0]; delete(n.SpineIPs, n.Spines[0]) },
		"spine across planes":  func(p *Plan) { p.RailNetworks[0].Spines[0] = "spine-b101" },
		"foreign host":         func(p *Plan) { a := p.RailNetworks[0].Addresses; a["node-033"] = a["node-001"]; delete(a, "node-001") },
	} {
		t.Run(name, func(t *testing.T) {
			p := example(t, "hpn")
			mutate(&p)
			if err := p.Validate(); err == nil {
				t.Fatal("invalid topology accepted")
			}
		})
	}
}

func TestRailOnlyValidation(t *testing.T) {
	for name, mutate := range map[string]func(*Plan){
		"opt in required":  func(p *Plan) { p.RailOnlyPods = nil },
		"wrong pod":        func(p *Plan) { p.RailOnlyPods = append(p.RailOnlyPods, "unknown") },
		"conflicting mode": func(p *Plan) { p.DualPlanePods = p.RailOnlyPods },
		"spine": func(p *Plan) {
			p.Switches = append(p.Switches, Switch{Name: "extra", Role: "spine", Plane: "A", Pod: p.RailOnlyPods[0], Ports: 64, Naming: "nexus-nxos"})
		},
		"gateway": func(p *Plan) { p.RailNetworks[0].Gateway = "10.164.0.99" },
		"shared switch": func(p *Plan) {
			p.Switches[0].Ports++
			c := &p.Hosts[0].Connections[1]
			c.Leaf = p.Switches[0].Name
			c.LeafPort = 65
		},
		"split rail": func(p *Plan) {
			s := p.Switches[0]
			s.Name = "extra"
			p.Switches = append(p.Switches, s)
			p.Hosts[1].Connections[0].Leaf = s.Name
		},
		"implicit rail": func(p *Plan) { p.Hosts[0].Connections[0].Rail = "" },
	} {
		t.Run(name, func(t *testing.T) {
			p := example(t, "rail-only")
			mutate(&p)
			if err := p.Validate(); err == nil {
				t.Fatal("invalid topology accepted")
			}
		})
	}
}
