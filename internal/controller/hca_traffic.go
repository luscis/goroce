package controller

// Compare the two counters on the same physical port, direction and time
// interval. Different accounting of framing overhead makes the gap an
// estimate. Never treat a missing RDMA counter as a zero reading.
type hcaTraffic struct {
	PortGbps, RDMAGbps, GapGbps, RDMAPercent float64
	Valid, Mixed                             bool
	busy, clean                              int
}

func compareHCA(old *hcaTraffic, direction string, seconds float64, delta func(string) (uint64, bool)) *hcaTraffic {
	total, t := delta(direction + "_bytes_phy")
	rdma, r := delta(direction + "_rdma_bytes")
	if !t || !r || seconds <= 0 || rdma > total {
		if old != nil && old.Mixed {
			return &hcaTraffic{Mixed: true}
		}
		return nil
	}
	h := &hcaTraffic{
		Valid: true, PortGbps: float64(total) * 8e-9 / seconds,
		RDMAGbps: float64(rdma) * 8e-9 / seconds,
		GapGbps:  float64(total-rdma) * 8e-9 / seconds,
	}
	if total > 0 {
		h.RDMAPercent = 100 * float64(rdma) / float64(total)
	}
	if old != nil {
		h.Mixed = old.Mixed
	}
	if rdma > 0 && h.GapGbps >= 0.1 && h.RDMAPercent <= 90 {
		h.busy = 1
		if old != nil {
			h.busy += old.busy
		}
		if h.busy >= 3 {
			h.Mixed = true
		}
	} else {
		h.clean = 1
		if old != nil {
			h.clean += old.clean
		}
		if h.clean >= 3 {
			h.Mixed = false
		}
	}
	return h
}

func (h *hcaTraffic) active() bool { return h != nil && h.Mixed }

func (o *portObservation) mixed() bool {
	return o != nil && (o.RXTraffic.active() || o.TXTraffic.active())
}
