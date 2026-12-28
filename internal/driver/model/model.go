package model

import (
	"context"
	"time"

	"github.com/luscis/goroce/internal/probe"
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
