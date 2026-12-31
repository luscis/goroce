// Package fabric validates planned cabling independently of observations.
package fabric

import (
	"fmt"
	"github.com/luscis/goroce/internal/driver"
	"gopkg.in/yaml.v3"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type Switch struct {
	Name, Role, Plane, Naming string
	ProxyMAC                  string `yaml:"proxymac,omitempty" json:",omitempty"`
	Pod                       string `yaml:"pod,omitempty" json:",omitempty"`
	// RemotePod explicitly permits a centralized Core to serve remote Spines.
	RemotePod  string   `yaml:"remotepod,omitempty" json:",omitempty"`
	Rail       string   `yaml:"rail,omitempty" json:",omitempty"` // Legacy switch-based inventory only.
	PortNames  []string `yaml:"-" json:",omitempty"`              // Discovered modular chassis retain the full slot and port name.
	PortPrefix string   `yaml:"-"`
	Ports      int
}

// PortName expands a numbered, unsplit port into its native CLI name.
func (s Switch) PortName(n int) string {
	if n > 0 && n <= len(s.PortNames) {
		return s.PortNames[n-1]
	}
	prefix := s.PortPrefix
	if s.Naming == driver.MaipuNSS5820 {
		if n >= 51 {
			prefix = "100ge0/"
		} else if n >= 49 {
			prefix = "40ge0/"
		}
	}
	return prefix + strconv.Itoa(n)
}

// Leaf and Spine denote the lower and upper endpoints respectively.
// On a Spine-to-Core uplink they contain the Spine and Core names.
// Between two Pod-local Cores either endpoint may be listed first.
// LinkGbps is the planned physical line rate. Zero leaves it unspecified.
type Uplink struct {
	Leaf, Spine         string
	LeafPort, SpinePort int
	LinkGbps            int `yaml:"linkgbps,omitempty" json:",omitempty"`
}
type Connection struct {
	Card, Leaf, Netdev, Rail    string
	ServiceIP                   string `yaml:"serviceip,omitempty" json:",omitempty"`
	Bond, BondMode, MemberState string
	Port, LeafPort              int
	LinkGbps                    int `yaml:"linkgbps,omitempty" json:",omitempty"`
}

// ServerSpec describes planned capacity, independent of measured utilization.
type ServerSpec struct {
	CPUs      int
	MemoryGiB int
	DiskGiB   int
	HCAs      int
}
type Host struct {
	// A nonzero private ASN originates each card's /32 to its two Leaf SVIs.
	BGPASN      uint32      `yaml:"bgpasn,omitempty" json:",omitempty"`
	BFD         bool        `yaml:"bfd,omitempty" json:",omitempty"`
	Spec        *ServerSpec `yaml:"spec,omitempty" json:",omitempty"`
	Name        string
	Connections []Connection
}
type Plan struct {
	// Each HCA uses port 1 on A and port 2 on B, with independent IPs.
	DualPlaneRails bool     `yaml:"dualplanerails,omitempty" json:",omitempty"`
	DualPlanePods  []string `yaml:"dualplanepods,omitempty" json:",omitempty"`
	// Single-switch rails have no uplinks and no inter-rail forwarding.
	RailOnlyPods   []string      `yaml:"railonlypods,omitempty" json:",omitempty"`
	RailNetworks   []RailNetwork `yaml:"railnetworks,omitempty" json:",omitempty"`
	ServerDefaults *ServerSpec   `yaml:"serverdefaults,omitempty" json:",omitempty"`
	Name           string
	Issues         []string `yaml:"-" json:",omitempty"`
	Switches       []Switch
	Uplinks        []Uplink
	Hosts          []Host
}

func Parse(r io.Reader) (Plan, error) {
	var p Plan
	d := yaml.NewDecoder(r)
	d.KnownFields(true)
	if err := d.Decode(&p); err != nil {
		return p, err
	}
	if d.Decode(new(any)) != io.EOF {
		return p, fmt.Errorf("expected a single YAML document")
	}
	return p, p.Validate()
}

var railID = regexp.MustCompile("^[A-Za-z0-9_-]{1,32}$")
var planeID = regexp.MustCompile("^[A-Z]$")

// AcrossPods requires explicit routing boundaries. LLDP alone cannot establish them.
func (s Switch) AcrossPods(other Switch) bool {
	return s.Pod != "" && other.Pod != "" && s.Pod != other.Pod && s.Plane == other.Plane
}

// SharedPlane marks a physical Core serving independent routing domains.
// Its ports belong to the planes of their respective downstream Spines.
const SharedPlane = "shared"

func (p Plan) Validate() error {
	if strings.TrimSpace(p.Name) == "" || len(p.Hosts) == 0 {
		return fmt.Errorf("fabric name and hosts required")
	}
	switches := map[string]Switch{}
	names := map[string]bool{}
	legacy := map[string]string{}
	localCores := map[string]bool{}
	for i, s := range p.Switches {
		if s.Pod != "" && (!railID.MatchString(s.Pod) || s.Plane == SharedPlane) {
			return fmt.Errorf("invalid pod for %s", s.Name)
		}
		if s.Role == "core" && s.Pod != "" {
			localCores[s.Pod] = true
		}
		if s.RemotePod != "" && (s.Role != "core" || s.Pod == "" || s.Pod == s.RemotePod || !railID.MatchString(s.RemotePod)) {
			return fmt.Errorf("invalid remote Pod for %s", s.Name)
		}
		shared := s.Role == "core" && s.Plane == SharedPlane
		if (s.Rail != "" && !railID.MatchString(s.Rail)) || (!shared && !planeID.MatchString(s.Plane)) {
			return fmt.Errorf("invalid rail/plane for %s", s.Name)
		}
		if s.Role == "leaf" {
			legacy[s.Rail+"/"+s.Plane] = ""
		}
		prefix, err := driver.PortPrefix(s.Naming)
		if err != nil {
			return fmt.Errorf("%s: %w", s.Name, err)
		}
		p.Switches[i].PortPrefix = prefix
		if s.Naming == driver.H3CComware {
			if len(s.PortNames) != s.Ports {
				return fmt.Errorf("%s: h3c-comware7 requires discovered port names", s.Name)
			}
			seen := map[string]bool{}
			for _, name := range s.PortNames {
				if strings.TrimSpace(name) == "" || seen[name] {
					return fmt.Errorf("%s: invalid or duplicate physical port name", s.Name)
				}
				seen[name] = true
			}
		} else if len(s.PortNames) > 0 {
			return fmt.Errorf("%s: unexpected physical port names for %s", s.Name, s.Naming)
		}
		if s.Naming == driver.NetworkOSE550 && s.Ports > 40 {
			return fmt.Errorf("%s: E550 24T16X has 40 physical ports", s.Name)
		}
		if s.Naming == driver.HuaweiS5720S && s.Ports > 28 {
			return fmt.Errorf("%s: S5720S-28P-SI-AC has 28 physical ports", s.Name)
		}
		if s.Naming == driver.MaipuNSS5820 && s.Ports > 54 {
			return fmt.Errorf("%s: NSS5820-54XQFP has 54 physical ports", s.Name)
		}
		if strings.TrimSpace(s.Name) == "" || names[s.Name] || s.Ports < 1 || (s.Role != "leaf" && s.Role != "spine" && s.Role != "core") {
			return fmt.Errorf("invalid or duplicate switch %q", s.Name)
		}
		switches[s.Name] = s
		p.Switches[i].Rail = ""
		names[s.Name] = true
	}
	type socket struct {
		name string
		port int
	}
	used := map[socket]bool{}
	claim := func(name string, port int, role string) error {
		s := switches[name]
		k := socket{name, port}
		if s.Role != role || port < 1 || port > s.Ports || used[k] {
			return fmt.Errorf("invalid or occupied %s port %s/%d", role, name, port)
		}
		used[k] = true
		return nil
	}
	connected := map[string]bool{}
	corePlanes := map[string]map[string]bool{}
	for _, u := range p.Uplinks {
		if u.LinkGbps < 0 {
			return fmt.Errorf("invalid uplink rate for %s/%d", u.Leaf, u.LeafPort)
		}
		lower, upper := "leaf", "spine"
		a, b := switches[u.Leaf], switches[u.Spine]
		if a.Role == "core" && b.Role == "core" {
			if !a.AcrossPods(b) || a.RemotePod != "" || b.RemotePod != "" {
				return fmt.Errorf("Core peers must belong to distinct Pods on the same plane: %s to %s", a.Name, b.Name)
			}
			lower, upper = "core", "core"
		} else if b.Role == "core" {
			lower, upper = "spine", "core"
			// Legacy fabrics without Pod-local Cores use a common Core.
			if a.Pod != b.Pod && (localCores[a.Pod] || (b.Pod != "" && (a.Pod == "" || a.Pod != b.RemotePod))) {
				return fmt.Errorf("cross-pod Spine-Core link %s to %s", a.Name, b.Name)
			}
		}
		if err := claim(u.Leaf, u.LeafPort, lower); err != nil {
			return err
		}
		if err := claim(u.Spine, u.SpinePort, upper); err != nil {
			return err
		}
		if upper == "spine" && switches[u.Leaf].Pod != switches[u.Spine].Pod {
			return fmt.Errorf("cross-pod Leaf-Spine link %s to %s", u.Leaf, u.Spine)
		}
		if switches[u.Spine].Plane == SharedPlane {
			if corePlanes[u.Spine] == nil {
				corePlanes[u.Spine] = map[string]bool{}
			}
			corePlanes[u.Spine][switches[u.Leaf].Plane] = true
		} else if switches[u.Leaf].Plane != switches[u.Spine].Plane {
			return fmt.Errorf("cross-plane uplink %s to %s", u.Leaf, u.Spine)
		}
		connected[u.Leaf] = true
	}
	for _, s := range p.Switches {
		if s.Plane == SharedPlane && len(corePlanes[s.Name]) < 2 {
			return fmt.Errorf("shared core %s must connect at least two planes", s.Name)
		}
	}
	// Old plans identified an HCA path by its Leaf's (rail, plane) pair.
	keys := make([]string, 0, len(legacy))
	for key := range legacy {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for i, key := range keys {
		legacy[key] = strconv.Itoa(i)
	}
	dualPods := map[string]bool{}
	for _, pod := range p.DualPlanePods {
		if pod == "" || dualPods[pod] || p.DualPlaneRails {
			return fmt.Errorf("invalid or repeated dual-plane Pod %q", pod)
		}
		dualPods[pod] = true
	}
	railOnly := map[string]bool{}
	for _, pod := range p.RailOnlyPods {
		if pod == "" || railOnly[pod] || dualPods[pod] || p.DualPlaneRails {
			return fmt.Errorf("invalid or repeated Rail-only Pod %q", pod)
		}
		railOnly[pod] = true
	}
	railLeaf := map[[2]string]string{}
	leafRail := map[string]string{}
	podRails := map[string]map[string]string{}
	hostPods := map[string]string{}
	hostRails := map[string]map[string]string{}
	for _, h := range p.Hosts {
		if strings.TrimSpace(h.Name) == "" || names[h.Name] {
			return fmt.Errorf("invalid or duplicate host %q", h.Name)
		}
		names[h.Name] = true
		cards := map[string]string{}
		netdevs := map[string]bool{}
		ports := map[socket]bool{}
		rails := map[string]string{}
		hostRails[h.Name] = rails
		if len(h.Connections) == 0 {
			return fmt.Errorf("%s missing rail connections", h.Name)
		}
		dual := p.DualPlaneRails || dualPods[switches[h.Connections[0].Leaf].Pod]
		for i, c := range h.Connections {
			if c.LinkGbps < 0 {
				return fmt.Errorf("invalid access rate for %s/%s", h.Name, c.Card)
			}
			if c.Netdev != "" {
				if strings.TrimSpace(c.Netdev) != c.Netdev || netdevs[c.Netdev] {
					return fmt.Errorf("invalid or duplicate netdev %s/%s", h.Name, c.Netdev)
				}
				netdevs[c.Netdev] = true
			}
			if err := claim(c.Leaf, c.LeafPort, "leaf"); err != nil {
				return err
			}
			if !connected[c.Leaf] && !railOnly[switches[c.Leaf].Pod] {
				return fmt.Errorf("no uplink for %s", c.Leaf)
			}
			leaf := switches[c.Leaf]
			if leaf.Pod != switches[h.Connections[0].Leaf].Pod {
				return fmt.Errorf("host %s spans pods", h.Name)
			}
			hostPods[h.Name] = leaf.Pod
			if podRails[leaf.Pod] == nil {
				podRails[leaf.Pod] = map[string]string{}
			}
			railPlane := podRails[leaf.Pod]
			if c.Rail == "" && !dual && !railOnly[leaf.Pod] {
				c.Rail = legacy[leaf.Rail+"/"+leaf.Plane]
				h.Connections[i].Rail = c.Rail
			}
			if !railID.MatchString(c.Rail) {
				return fmt.Errorf("invalid rail for %s/%s", h.Name, c.Card)
			}
			k := socket{c.Card, c.Port}
			if strings.TrimSpace(c.Card) == "" || c.Port < 1 || ports[k] {
				return fmt.Errorf("invalid HCA port %s/%s/%d", h.Name, c.Card, c.Port)
			}
			if r := cards[c.Card]; r != "" && r != c.Rail {
				return fmt.Errorf("%s HCA %s spans rails %s and %s", h.Name, c.Card, r, c.Rail)
			}
			if card := rails[c.Rail]; card != "" && card != c.Card {
				return fmt.Errorf("%s rail %s has multiple HCAs", h.Name, c.Rail)
			}
			if railOnly[leaf.Pod] {
				key := [2]string{leaf.Pod, c.Rail}
				if c.Netdev == "" || c.Bond != "" || rails[c.Rail] != "" {
					return fmt.Errorf("%s: Rail-only requires one independent interface per rail", h.Name)
				}
				if existing := railLeaf[key]; existing != "" && existing != c.Leaf {
					return fmt.Errorf("Rail-only Pod %s rail %s spans multiple switches", leaf.Pod, c.Rail)
				}
				if existing := leafRail[c.Leaf]; existing != "" && existing != c.Rail {
					return fmt.Errorf("Rail-only Leaf %s carries multiple rails", c.Leaf)
				}
				railLeaf[key], leafRail[c.Leaf] = c.Leaf, c.Rail
			} else if dual {
				if c.Netdev == "" || c.Bond != "" ||
					!(c.Port == 1 && leaf.Plane == "A" || c.Port == 2 && leaf.Plane == "B") {
					return fmt.Errorf("%s/%s: dual-plane rails require independent interfaces on port 1/A and 2/B", h.Name, c.Card)
				}
			} else if plane := railPlane[c.Rail]; plane != "" && plane != leaf.Plane {
				return fmt.Errorf("%s rail %s changes plane from %s to %s", h.Name, c.Rail, plane, leaf.Plane)
			}
			cards[c.Card] = c.Rail
			rails[c.Rail] = c.Card
			railPlane[c.Rail] = leaf.Plane
			ports[k] = true
		}
		// Card/port uniqueness and the port-to-plane mapping above guarantee
		// exactly one attachment per plane when both ports are present.
		if dual && len(ports) != 2*len(cards) {
			return fmt.Errorf("%s: each dual-plane HCA requires both ports", h.Name)
		}
		spec := h.Spec
		if spec == nil {
			spec = p.ServerDefaults
		}
		if spec != nil && (spec.CPUs < 0 || spec.MemoryGiB < 0 || spec.DiskGiB < 0 || spec.HCAs < 0 || spec.HCAs > 0 && spec.HCAs < len(cards)) {
			return fmt.Errorf("invalid server capacity for %s", h.Name)
		}
	}
	for host, rails := range hostRails {
		for rail := range podRails[hostPods[host]] {
			if rails[rail] == "" {
				return fmt.Errorf("%s missing rail %s", host, rail)
			}
		}
	}
	for pod := range dualPods {
		if podRails[pod] == nil {
			return fmt.Errorf("unknown dual-plane Pod %q", pod)
		}
	}
	for pod := range railOnly {
		if podRails[pod] == nil {
			return fmt.Errorf("unknown Rail-only Pod %q", pod)
		}
	}
	for _, sw := range p.Switches {
		if railOnly[sw.Pod] && (sw.Role != "leaf" || connected[sw.Name] || leafRail[sw.Name] == "") {
			return fmt.Errorf("Rail-only Pod %s requires dedicated Leaf switches without uplinks", sw.Pod)
		}
	}
	if err := p.validateNetworks(switches, dualPods, railOnly); err != nil {
		return err
	}
	return p.validateHostRoutes(switches, dualPods)
}
