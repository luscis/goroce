package driver

import (
	"context"
	"io"

	"github.com/luscis/goroce/internal/driver/fakenos"
	"github.com/luscis/goroce/internal/driver/linux"
	"golang.org/x/crypto/ssh"
)

func Collect(ctx context.Context, out io.Writer) error { return linux.Collect(ctx, out) }

func Managed(target, address, user string, host ssh.PublicKey, controller ssh.Signer, installed bool) Driver {
	return linux.Managed(target, address, user, host, controller, installed)
}

func ApplyBond(ctx context.Context, dev Driver, req BondRequest) (NICResult, error) {
	return linux.ApplyBond(ctx, dev, req)
}

func ApplyNIC(ctx context.Context, dev Driver, interfaces []Interface, tags map[string][]int, q QoS) (NICResult, error) {
	return linux.ApplyNIC(ctx, dev, interfaces, tags, q)
}

func OpenNXSession(ctx context.Context, d Driver) (*NXSession, error) {
	return fakenos.OpenNXSession(ctx, d)
}
