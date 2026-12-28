// Package driver exposes the same read-only contract for servers and switches.
package driver

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/luscis/goroce/internal/probe"
	"golang.org/x/crypto/ssh"
)

type Driver interface {
	Capabilities() Capabilities
	Snapshot(context.Context) (Snapshot, error)
}
type Capabilities struct {
	Kind, Transport string
	PowerControl    bool
}
type Neighbor struct{ Local, Remote, Port string }
type Disk struct {
	Mount       string
	Total, Free uint64
}

type Hardware struct {
	Hostname     string `json:",omitempty"`
	CPUModel     string
	CPUs         int
	CPUBusy      *float64
	MemTotal     uint64
	MemAvailable *uint64
	Disks        []Disk
}

// ConnectedRoute is an IPv4 kernel route with link scope on a scanned VLAN.
type ConnectedRoute struct {
	Destination string
	Source      string
}

// Network describes an untagged parent or one of its VLANs. Zero MTU is unmanaged.
type Network struct {
	Interface string
	VLAN      int
	// The kernel name and ifalias describe a scanned VLAN, not its parent.
	VLANDevice      string           `json:",omitempty"`
	Alias           string           `json:",omitempty"`
	ConnectedRoutes []ConnectedRoute `json:",omitempty"`
	MTU             int
	Up              *bool
	Addresses       []string
}

type Snapshot struct {
	ProductVersion string    `json:",omitempty"`
	ProductModel   string    `json:",omitempty"`
	Hostname       string    `json:",omitempty"`
	BeforeJoin     bool      `json:",omitempty"`
	Bonds          []Bond    `json:",omitempty"`
	BondLab        bool      `json:",omitempty"`
	Networks       []Network `json:",omitempty"`
	Hardware       *Hardware `json:",omitempty"`
	LLDP           string
	Neighbors      []Neighbor
	Target         string
	Time           time.Time
	Interfaces     []Interface
}
type Interface struct {
	NXQoS                             *NXQoS   `json:",omitempty"`
	OnyxQoS                           *OnyxQoS `json:",omitempty"`
	Speed                             string   `json:",omitempty"`
	QoS                               *QoS     `json:",omitempty"`
	Name, State                       string
	MAC, PCI, PCIID                   string
	Card, Bond, BondMode, MemberState string
	VirtualFunction                   bool `json:",omitempty"`
	Counters                          map[string]*uint64
	RDMA                              *probe.Port `json:",omitempty"`
}
type runSSH func(context.Context, string, string) ([]byte, error)
type device struct {
	address      string
	config       *ssh.ClientConfig
	mode, target string
	ssh          runSSH
}

var alias = regexp.MustCompile(`^([a-zA-Z0-9][a-zA-Z0-9._-]*@)?[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

func Open(mode, target string) (Driver, error) {
	switch mode {
	case "linux-local":
		if target != "" {
			return nil, fmt.Errorf("local driver does not accept a target")
		}
		target = "localhost"
	case "fakenos":
		return openFakeNOS(target)
	case "linux-inventory", "linux-ssh", "sonic-ssh", "onyx-ssh", "nxos-ssh":
		if !alias.MatchString(target) {
			return nil, fmt.Errorf("expected SSH config alias or hostname")
		}
		if mode == "nxos-ssh" {
			return nxos{target, nil}, nil
		}
		if mode == "onyx-ssh" {
			return onyx{target, nil}, nil
		}
	default:
		return nil, fmt.Errorf("unknown driver %q", mode)
	}
	return device{mode: mode, target: target, ssh: func(ctx context.Context, host, command string) ([]byte, error) {
		args := append(sshArgs("-T"), host, command)
		return exec.CommandContext(ctx, "ssh", args...).Output()
	}}, nil
}
func (d device) Capabilities() Capabilities {
	c := Capabilities{Kind: "server", Transport: "ssh"}
	if d.mode == "sonic-ssh" {
		c.Kind = "switch"
	}
	if d.mode == "linux-local" {
		c.Transport = "sysfs"
	}
	return c
}
func (d device) Snapshot(ctx context.Context) (Snapshot, error) {
	return d.snapshot(ctx, false)
}

// SampleInterfaces avoids hardware and policy discovery on the polling path.
func SampleInterfaces(ctx context.Context, d Driver) (Snapshot, error) {
	if sw, ok := d.(nxos); ok {
		return sw.snapshot(ctx, switchSample)
	}
	if sw, ok := d.(onyx); ok {
		return sw.snapshot(ctx, switchSample)
	}
	if dev, ok := d.(device); ok {
		return dev.snapshot(ctx, true)
	}
	return d.Snapshot(ctx)
}

func (d device) snapshot(ctx context.Context, interfacesOnly bool) (Snapshot, error) {
	snap := Snapshot{Target: d.target, Time: time.Now().UTC(), Interfaces: []Interface{}}
	if err := ctx.Err(); err != nil {
		return snap, err
	}
	if d.mode == "linux-inventory" || d.mode == "linux-managed" || interfacesOnly && d.mode == "linux-ssh" {
		s, err := d.inventory(ctx, interfacesOnly)
		// Older linux-ssh targets without Python only support the RDMA probe.
		if err == nil || d.mode != "linux-ssh" {
			return s, err
		}
	}
	if d.mode == "sonic-ssh" {
		b, e := d.ssh(ctx, d.target, "show interfaces counters")
		if e != nil {
			return snap, e
		}
		snap.Interfaces, e = parseSONiC(string(b))
		if e == nil && !interfacesOnly {
			d.sonicQoS(ctx, snap.Interfaces)
			if host, err := d.ssh(ctx, d.target, "hostname"); err == nil {
				snap.Hostname = strings.TrimSpace(string(host))
			}
		}
		return snap, e
	}
	var s probe.Sample
	var err error
	if d.mode == "linux-local" {
		s, err = probe.Collect("/sys")
	} else {
		b, e := d.ssh(ctx, d.target, "goroce probe -count 1")
		if e != nil {
			return snap, e
		}
		err = json.Unmarshal(b, &s)
	}
	if err != nil {
		return snap, err
	}
	if s.Time.IsZero() || s.Ports == nil {
		return snap, fmt.Errorf("missing probe data")
	}
	snap.Time = s.Time
	if d.mode == "linux-ssh" && !interfacesOnly {
		// Older probe binaries only return RDMA ports. Hardware is optional.
		snap.Hardware = d.hardware(ctx)
	}
	for i := range s.Ports {
		p := &s.Ports[i]
		snap.Interfaces = append(snap.Interfaces, Interface{Name: p.Device + "/" + p.Port, State: p.State, Counters: p.Counters, RDMA: p})
	}
	return snap, nil
}

// SONiC aligns columns with two or more spaces. Preserve spaces within rates.
var columns = regexp.MustCompile(`[ \t]{2,}`)

func parseSONiC(raw string) ([]Interface, error) {
	var result []Interface
	var fields []string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "IFACE ") {
			fields = columns.Split(line, -1)
			continue
		}
		if !strings.HasPrefix(line, "Ethernet") {
			continue
		}
		values := columns.Split(line, -1)
		if len(values) != len(fields) || len(fields) < 3 {
			return nil, fmt.Errorf("unsupported SONiC columns")
		}
		row := Interface{Name: values[0], Counters: map[string]*uint64{}}
		for i, k := range fields {
			switch k {
			case "STATE":
				row.State = values[i]
			case "RX_OK", "TX_OK", "RX_ERR", "TX_ERR", "RX_DRP", "TX_DRP":
				row.Counters[k] = nil
				if v, e := strconv.ParseUint(strings.ReplaceAll(values[i], ",", ""), 10, 64); e == nil {
					row.Counters[k] = &v
				}
			}
		}
		if row.State == "" || len(row.Counters) == 0 {
			return nil, fmt.Errorf("missing SONiC state or counters")
		}
		result = append(result, row)
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("no SONiC Ethernet interfaces")
	}
	return result, nil
}

func sshArgs(tty string) []string {
	args := []string{tty}
	if config := os.Getenv("GOROCE_SSH_CONFIG"); config != "" {
		args = append(args, "-F", config)
	}
	args = append(args, "-oBatchMode=yes", "-oStrictHostKeyChecking=yes", "-oConnectTimeout=5", "-oClearAllForwardings=yes", "-oForwardAgent=no")
	return args
}
