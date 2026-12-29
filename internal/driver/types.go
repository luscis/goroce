package driver

import (
	"time"

	"github.com/luscis/goroce/internal/driver/fakenos"
	"github.com/luscis/goroce/internal/driver/linux"
	"github.com/luscis/goroce/internal/driver/model"
)

func SnapshotTimeout(mode string) time.Duration {
	return model.ReadTimeout(IsSwitch(mode))
}

// The driver API shares one wire format across all platform packages.
type (
	Driver           = model.Driver
	UnsupportedModel = model.UnsupportedModel
	ModelMismatch    = model.ModelMismatch
	CommandResult    = model.CommandResult
	PortPlan         = model.PortPlan
	PortRequest      = model.PortRequest
	PortSettings     = model.PortSettings
	Capabilities     = model.Capabilities
	Neighbor         = model.Neighbor
	Disk             = model.Disk
	Hardware         = model.Hardware
	ConnectedRoute   = model.ConnectedRoute
	Network          = model.Network
	Snapshot         = model.Snapshot
	Interface        = model.Interface
	Bond             = model.Bond
	BondState        = model.BondState
	QoS              = model.QoS
	RoCEQoS          = model.RoCEQoS
	NXQoS            = model.NXQoS
	OnyxQoS          = model.OnyxQoS

	NICResult   = linux.NICResult
	BondRequest = linux.BondRequest
	NXSession   = fakenos.NXSession
)
