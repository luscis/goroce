package model

import (
	"context"
	"time"

	"github.com/luscis/goroce/internal/probe"
)

// A full switch scan includes inventory, counters, neighbor details and
// port configuration. Keep the shorter budget for performance samples.
func ReadTimeout(fullSwitch bool) time.Duration {
	if fullSwitch {
		return 40 * time.Second
	}
	return 15 * time.Second
}

// UnsupportedModel only carries a driver-defined expectation, never raw CLI output.
type UnsupportedModel string

func (m UnsupportedModel) Error() string {
	return "无法确认交换机型号，当前驱动仅支持 " + string(m)
}

// ModelMismatch retains only parsed identity fields for the connection
// test. Logs and other callers still see the original driver-defined error.
type ModelMismatch struct {
	UnsupportedModel
	ProductModel, ProductVersion string
}

func (m *ModelMismatch) Unwrap() error { return m.UnsupportedModel }

func (m UnsupportedModel) Detected(product, version string) error {
	if product == "" && version == "" {
		return m
	}
	return &ModelMismatch{UnsupportedModel: m, ProductModel: product, ProductVersion: version}
}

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

// Empty systemd properties indicate an unavailable reading, not a stopped unit.
type ServiceStatus struct {
	LoadState, ActiveState, UnitFileState string
	SubState                              string `json:",omitempty"`
	BootState                             string `json:",omitempty"`
}

// IfcfgBond keeps boot settings separate from live links and saved targets.
// Up is ONBOOT in these rows. Ports are the physical member profiles.
type IfcfgBond struct {
	Bond  Bond
	Links []Network
	Ports []Network
}

type LosslessService struct {
	ServiceStatus
	Name       string
	LastResult string         `json:",omitempty"`
	Timer      *ServiceStatus `json:",omitempty"`
}

type NetworkServices struct {
	NetworkManager, LLDPD ServiceStatus
	Network               *ServiceStatus   `json:",omitempty"` // network.service, absent on older collectors
	Lossless              *LosslessService `json:",omitempty"`
	Ifcfg                 []IfcfgBond
	NMCLI, LLDPADActive   bool
}

type Snapshot struct {
	// Controller clock immediately before reading device counters, when known.
	CounterTime time.Time `json:"-"`
	CounterEnd  time.Time `json:"-"`
	PFCTime     time.Time `json:"-"`
	PFCEnd      time.Time `json:"-"`
	// SONiC STATE_DB total MMU capacity, not a per-queue guarantee.
	MMUBytes        uint64           `json:",omitempty"`
	ProductVersion  string           `json:",omitempty"`
	ProductModel    string           `json:",omitempty"`
	Hostname        string           `json:",omitempty"`
	BeforeJoin      bool             `json:",omitempty"`
	Bonds           []Bond           `json:",omitempty"`
	BondLab         bool             `json:",omitempty"`
	Networks        []Network        `json:",omitempty"`
	Hardware        *Hardware        `json:",omitempty"`
	NetworkServices *NetworkServices `json:",omitempty"`
	LLDP            string
	Neighbors       []Neighbor
	Target          string
	Time            time.Time
	Interfaces      []Interface
}
type Interface struct {
	MTU                               int           `json:",omitempty"`
	Description                       string        `json:",omitempty"`
	Switch                            *PortSettings `json:",omitempty"`
	RoCEQoS                           *RoCEQoS      `json:",omitempty"`
	NXQoS                             *NXQoS        `json:",omitempty"`
	OnyxQoS                           *OnyxQoS      `json:",omitempty"`
	Speed                             string        `json:",omitempty"`
	QoS                               *QoS          `json:",omitempty"`
	Name, State                       string
	MAC, PCI, PCIID                   string
	Card, Bond, BondMode, MemberState string
	VirtualFunction                   bool `json:",omitempty"`
	Counters                          map[string]*uint64
	RDMA                              *probe.Port `json:",omitempty"`
}

// IsRDMAPF selects physical RDMA interfaces, including bond members.
// The Linux writer revalidates the PCI function on the host before use.
func (n Interface) IsRDMAPF() bool {
	return n.RDMA != nil && !n.VirtualFunction
}
