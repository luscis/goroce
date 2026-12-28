package driver

import "context"

// SampleInterfaces avoids hardware and policy discovery on the polling path.
func SampleInterfaces(ctx context.Context, d Driver) (Snapshot, error) {
	if sampler, ok := d.(interface {
		SampleInterfaces(context.Context) (Snapshot, error)
	}); ok {
		return sampler.SampleInterfaces(ctx)
	}
	return d.Snapshot(ctx)
}

// OpenInterfaceSampler binds one read-only SSH session to ctx. The owner
// serializes reads and cancels ctx on timeout, protocol error or shutdown.
func OpenInterfaceSampler(ctx context.Context, d Driver) (func() (Snapshot, error), error) {
	if sampler, ok := d.(interface {
		OpenInterfaceSampler(context.Context) (func() (Snapshot, error), error)
	}); ok {
		return sampler.OpenInterfaceSampler(ctx)
	}
	return func() (Snapshot, error) { return SampleInterfaces(ctx, d) }, nil
}
