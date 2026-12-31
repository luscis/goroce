package controller

import (
	"cmp"
	"slices"
	"time"
)

const (
	maxTraceDepth   = 6    // Leaf → Spine → Core → Core → Spine → Leaf, then a host NIC.
	maxTraceOptions = 4096 // Bound the frozen tree across parallel paths.
)

type portTraffic struct {
	Port, Peer, Remote    string
	LinkGbps              float64 `json:",omitempty"`
	Valid, Matched, Drops bool
	Reconstructed         bool `json:",omitempty"`
	RXBytes, TXBytes      uint64
	Buckets               []trafficBucket `json:",omitempty"`
}

// Changes are signed Gbit/s differences, not estimates of forwarded bytes.
type trafficChange struct {
	RX, TX float64
}

type ingressOption struct {
	Trend                string         `json:",omitempty"` // older two-interval snapshots
	Before, After        *trafficChange `json:",omitempty"`
	PeakBefore           int            `json:",omitempty"`
	TriggerRise          *trafficChange `json:",omitempty"`
	AtTrigger            *trafficChange `json:",omitempty"`
	rx                   uint64
	Port                 string
	Overlap, Uncontested float64
	OtherExits           int
	OtherTXBytes         uint64
	Incomplete           bool
	PeerTXBytes          *uint64         `json:",omitempty"`
	Range                *byteRange      `json:",omitempty"`
	Stop                 string          `json:",omitempty"`
	Upstream             []ingressOption `json:",omitempty"`
}

type traceAnalysis struct {
	idx     *pathIndex
	s       *congestionSnapshot
	batch   map[string][]metric
	root    string
	end     time.Time
	pre     int
	targets []pathAccess
	flows   map[string]*transferMatrix
	hosts   map[string][]portTraffic
	options int
}

// Pollers are staggered. Keep the alert's left boundary and clip the right
// boundary to the latest common sample. Never extend a counter into the future
// or let an offline device shorten the window for the other branches.
func (a *traceAnalysis) commonEnd(output endpoint) time.Time {
	end := a.end
	seen := map[endpoint]bool{output: true}
	layer := []endpoint{output}
	for depth := 1; depth <= maxTraceDepth; depth++ {
		var next []endpoint
		for _, out := range layer {
			for _, x := range a.batch[out.name] {
				back := endpoint{x.Peer, x.Remote}
				if x.Remote == "" || seen[back] || !a.idx.mayForward(out.name, x.Port, out.port) {
					continue
				}
				_, sw := a.idx.switches[x.Peer]
				if sw && depth == maxTraceDepth || x.Peer+" "+x.Remote != x.Expected {
					continue
				}
				for _, peer := range a.batch[x.Peer] {
					if peer.Port != x.Remote || len(peer.history) < 2 || a.end.Sub(peer.Time).Seconds() > 1.8*a.s.BucketSeconds {
						continue
					}
					if peer.Peer != out.name || peer.Remote != x.Port || peer.Expected != out.name+" "+x.Port {
						continue
					}
					// A peer still behind the trigger cannot supply follow-up
					// evidence. Do not let it erase both new intervals.
					if a.end.After(a.s.At) && !peer.Time.After(a.s.At) {
						continue
					}
					if peer.Time.Before(end) {
						end = peer.Time
					}
					seen[back] = true
					if sw {
						next = append(next, back)
					}
					break
				}
			}
		}
		layer = next
	}
	return end
}

func (idx *pathIndex) trace(s *congestionSnapshot, batch map[string][]metric, name string, hot int) {
	x := batch[name][hot]
	// A receiver observing upstream marks is not a congested egress.
	if o := s.Observation; o != nil && (!o.Bytes || o.MarkSource != "" && o.MarkSource != "tx_ecn_marks") {
		return
	}
	out := endpoint{name, x.Port}
	a := traceAnalysis{
		idx: idx, s: s, batch: batch, root: name,
		flows: map[string]*transferMatrix{}, hosts: map[string][]portTraffic{},
	}
	a.end = s.bounds[len(s.bounds)-1]
	a.pre = preSlots
	s.AnalysisAt = a.end
	if x.IsSwitch {
		s.AnalysisAt = a.commonEnd(out)
	}
	s.AnalysisSeconds = max(0, s.AnalysisAt.Sub(s.bounds[0]).Seconds())
	s.Ports = a.capture(name)
	if !x.IsSwitch {
		return
	}
	if dst, ok := idx.access[out]; ok {
		a.targets = []pathAccess{dst}
	} else if u, ok := idx.uplinks[out]; ok && idx.switches[u.Leaf].Role == "core" {
		peer := u.Leaf
		if name == peer {
			peer = u.Spine
		}
		a.targets = idx.behindCore(peer)
	} else if ok && u.Spine == name {
		// A downlink constrains the possible destination rails even though
		// it cannot prove which downstream host received the traffic.
		if idx.switches[name].Role == "core" {
			for leaf, ports := range idx.byLeaf {
				if idx.parallel[leaf][u.Leaf] > 0 {
					a.targets = append(a.targets, ports...)
				}
			}
		} else {
			a.targets = idx.byLeaf[u.Leaf]
		}
	}
	s.TraceLimited = false
	s.Options = a.walk(out, []string{name}, 0xff, nil)
	s.CandidateCount = len(s.Options)
}

// Each device is frozen once, even when reached over parallel links.
func (a *traceAnalysis) capture(name string) []portTraffic {
	s := a.s
	end, seconds := s.AnalysisAt, s.AnalysisSeconds
	start := s.bounds[0]
	var rows []portTraffic
	for _, x := range a.batch[name] {
		p := portTraffic{Port: x.Port, Peer: x.Peer, Remote: x.Remote, LinkGbps: x.LinkGbps}
		h := x.history
		if seconds > 0 && len(h) > 1 && !h[0].at.After(start) && !x.Time.Before(end) {
			p.Valid, p.Matched = true, true
			for j := 1; j < len(h); j++ {
				if h[j].at.After(start) && h[j-1].at.Before(end) {
					// Reject before resampling: a bad interval on a peer can
					// otherwise be diluted across two alert-port intervals.
					if x.Physical != nil && x.LinkGbps > 0 {
						dt := h[j].at.Sub(h[j-1].at).Seconds()
						rx, tx := h[j].rx-h[j-1].rx, h[j].tx-h[j-1].tx
						if dt <= 0 || checkRate(float64(rx)*8e-9/dt, float64(tx)*8e-9/dt, x.LinkGbps).exceeded() {
							p.Valid, p.Matched = false, false
							break
						}
					}
					p.Drops = p.Drops || h[j].drops != h[j-1].drops
					p.Matched = p.Matched && h[j].matched && h[j-1].matched
				}
			}
			if p.Valid {
				w := x.window(s.bounds, end, false)
				p.RXBytes, p.TXBytes, p.Buckets = w.RXBytes, w.TXBytes, w.Buckets
			}
		}
		rows = append(rows, p)
	}
	return rows
}

func (a *traceAnalysis) device(name string) []portTraffic {
	if name == a.root {
		return a.s.Ports
	}
	if a.s.Devices == nil {
		a.s.Devices = map[string][]portTraffic{}
	}
	if rows, ok := a.s.Devices[name]; ok {
		return rows
	}
	rows := a.capture(name)
	a.s.Devices[name] = rows
	return rows
}

func findPort(rows []portTraffic, port string) *portTraffic {
	for i := range rows {
		if rows[i].Port == port {
			return &rows[i]
		}
	}
	return nil
}

// The time mask follows the entire branch. Pairwise overlaps in disjoint
// intervals do not constitute an end-to-end observation.
func (a *traceAnalysis) walk(out endpoint, visited []string, active uint8, downstream *byteRange) []ingressOption {
	rows := a.device(out.name)
	hot := findPort(rows, out.port)
	if hot == nil || !hot.Matched || hot.TXBytes == 0 {
		return nil
	}
	matrix, ok := a.flows[out.name]
	if !ok {
		matrix = a.idx.transfers(out.name, rows)
		a.flows[out.name] = matrix
	}
	var options []ingressOption
	// Preserve each input's common time mask while ranking the local list.
	type input struct {
		row  int
		mask uint8
	}
	inputs := make(map[string]input)
	for row, in := range rows {
		src := endpoint{out.name, in.Port}
		if !in.Matched || in.RXBytes == 0 || !a.idx.mayForward(out.name, in.Port, out.port) {
			continue
		}
		if nic, access := a.idx.access[src]; access && len(a.targets) > 0 && !slices.ContainsFunc(a.targets, func(dst pathAccess) bool {
			return nic.host != dst.host && a.idx.compatible(nic, dst)
		}) {
			continue
		}
		option := ingressOption{Port: in.Port}
		if a.s.TriggerIndex != 0 {
			option.rx = in.RXBytes
			option.comparePeak(in.Buckets, hot.Buckets, a.pre)
			// A TX mark increase without a byte delta is ambiguous. Do not
			// reward the apparent drop in the trigger bucket on this exit.
			if o := a.s.Observation; out.name == a.root && o != nil && a.s.TXGbps == 0 &&
				o.TXMarks != nil && o.TXMarks.Delta != nil && *o.TXMarks.Delta > 0 {
				option.AtTrigger = nil
			}
		}
		var mask, competing uint8
		for k, b := range in.Buckets {
			if b.RX > 0 && hot.Buckets[k].TX > 0 {
				mask |= active & (1 << k)
			}
		}
		// Traffic first seen after the trigger cannot explain its onset.
		if mask == 0 || (a.pre > 0 && mask&((1<<a.pre)-1) == 0) {
			continue
		}
		if a.pre > 0 && a.s.TriggerIndex != 0 && mask&(1<<(a.pre-1)) != 0 {
			option.TriggerRise = triggerRise(in.Buckets, hot.Buckets, a.pre)
		}
		if matrix != nil && (len(visited) == 1 || downstream != nil) {
			option.Range = matrix.bounds(in.Port, out.port, downstream, hot.TXBytes)
			if option.Range.Max == 0 {
				continue
			}
		}
		for _, other := range rows {
			if other.Port == in.Port || other.Port == out.port {
				continue
			}
			if !other.Matched {
				option.Incomplete = true
				continue
			}
			if other.TXBytes == 0 || !a.idx.mayForward(out.name, in.Port, other.Port) {
				continue
			}
			option.OtherExits++
			option.OtherTXBytes += other.TXBytes
			for k, b := range other.Buckets {
				if b.TX > 0 {
					competing |= 1 << k
				}
			}
		}
		for k, b := range in.Buckets {
			if mask&(1<<k) != 0 {
				option.Overlap += b.Seconds
				if !option.Incomplete && competing&(1<<k) == 0 {
					option.Uncontested += b.Seconds
				}
			}
		}
		inputs[in.Port] = input{row, mask}
		options = append(options, option)
	}
	// Always retain every candidate at the alert port. Expand better
	// supported branches first and never present a partial sibling list.
	if len(visited) > 1 && a.options+len(options) > maxTraceOptions {
		a.s.TraceLimited = true
		return nil
	}
	a.options += len(options)
	slices.SortFunc(options, func(a, b ingressOption) int {
		// An exit shared with other traffic weakens a timing match.
		if (a.Uncontested > 0) != (b.Uncontested > 0) {
			return cmp.Compare(b.Uncontested, a.Uncontested)
		}
		if (a.TriggerRise != nil) != (b.TriggerRise != nil) {
			return cmp.Compare(b.riseScore(), a.riseScore())
		}
		an, av := a.agreement()
		bn, bv := b.agreement()
		return cmp.Or(cmp.Compare(bn, an), cmp.Compare(b.riseScore(), a.riseScore()), cmp.Compare(bv, av),
			cmp.Compare(b.Uncontested, a.Uncontested), cmp.Compare(b.Overlap, a.Overlap), cmp.Compare(b.rx, a.rx),
			cmp.Compare(portNumber(a.Port), portNumber(b.Port)), cmp.Compare(a.Port, b.Port))
	})
	for i := range options {
		port := options[i].Port
		in := inputs[port]
		a.follow(&options[i], endpoint{out.name, port}, rows[in.row], visited, in.mask)
	}
	return options
}

// Compare the first marked interval with the preceding unmarked traffic.
// A high steady rate, or an earlier peak, can otherwise hide a small burst.
// Only score a joint increase. Neither delta measures forwarded bytes.
func triggerRise(in, out []trafficBucket, pre int) *trafficChange {
	k := pre - 1
	if k < 1 || k >= len(in) || k >= len(out) || in[k].Seconds <= 0 || out[k].Seconds <= 0 {
		return nil
	}
	var rx, tx, seconds float64
	for i := 0; i < k; i++ {
		dt := min(in[i].Seconds, out[i].Seconds)
		rx += in[i].RX * dt
		tx += out[i].TX * dt
		seconds += dt
	}
	if seconds == 0 {
		return nil
	}
	rise := trafficChange{RX: in[k].RX - rx/seconds, TX: out[k].TX - tx/seconds}
	if min(rise.RX, rise.TX) < 1e-9 {
		return nil
	}
	return &rise
}

func (o ingressOption) riseScore() float64 {
	if o.TriggerRise == nil {
		return 0
	}
	return min(o.TriggerRise.RX, o.TriggerRise.TX)
}

// Use the same pre-trigger exit peak for every candidate. ECN can throttle
// a sender before the first marked interval ends. Compare the
// input at that exact time, never its independent maximum.
func (o *ingressOption) comparePeak(in, out []trafficBucket, pre int) {
	if pre < 1 || pre > len(out) || len(in) != len(out) {
		return
	}
	first := 0
	for first < pre && out[first].Seconds == 0 {
		first++
	}
	if first == pre {
		return
	}
	peak := first
	for k := first + 1; k < pre; k++ {
		if out[k].TX > out[peak].TX {
			peak = k
		}
	}
	o.PeakBefore = pre - peak
	if peak > first && in[first].Seconds > 0 {
		o.Before = &trafficChange{RX: in[peak].RX - in[first].RX, TX: out[peak].TX - out[first].TX}
	}
	var rx, tx, seconds float64
	for k := pre; k < len(out); k++ {
		dt := min(in[k].Seconds, out[k].Seconds)
		seconds += dt
		rx += in[k].RX * dt
		tx += out[k].TX * dt
	}
	if seconds > 0 {
		o.After = &trafficChange{RX: rx/seconds - in[peak].RX, TX: tx/seconds - out[peak].TX}
	}
	if peak < pre-1 && out[pre-1].Seconds > 0 && out[pre-1].TX < out[peak].TX {
		o.AtTrigger = &trafficChange{RX: in[pre-1].RX - in[peak].RX, TX: out[pre-1].TX - out[peak].TX}
	}
}

// Prefer evidence on both sides of the trigger. Cap each matching change
// at the smaller observed swing so unrelated excess traffic earns no credit.
func (o ingressOption) agreement() (phases int, change float64) {
	if d := o.Before; d != nil && d.RX > 0 && d.TX > 0 {
		phases++
		change += min(d.RX, d.TX)
	}
	// An early drop and a later low rate describe the same phase.
	fall := 0.0
	for _, d := range []*trafficChange{o.AtTrigger, o.After} {
		if d != nil && d.RX < 0 && d.TX < 0 {
			fall = max(fall, min(-d.RX, -d.TX))
		}
	}
	if fall > 0 {
		phases++
		change += fall
	}
	return phases, change
}

func (a *traceAnalysis) follow(o *ingressOption, src endpoint, in portTraffic, visited []string, mask uint8) {
	_, nic := a.idx.access[src]
	switch {
	case slices.Contains(visited, in.Peer):
		o.Stop = "cycle"
		return
	case !nic && len(visited) >= maxTraceDepth:
		o.Stop = "depth"
		return
	}
	var peer *portTraffic
	if nic {
		// A NIC is a terminal observation, never another forwarding device.
		rows, ok := a.hosts[in.Peer]
		if !ok {
			rows = a.capture(in.Peer)
			a.hosts[in.Peer] = rows
		}
		peer = findPort(rows, in.Remote)
		o.Stop = "nic"
	} else {
		peer = findPort(a.device(in.Peer), in.Remote)
	}
	if peer == nil || !peer.Valid {
		if !nic {
			o.Stop = "missing"
		}
		o.Range = nil
		return
	}
	if !peer.Matched || peer.Peer != src.name || peer.Remote != src.port {
		o.Stop = "peer"
		o.Range = nil
		return
	}
	o.PeerTXBytes = &peer.TXBytes
	if peer.TXBytes != in.RXBytes {
		o.Range = nil
	}
	for k, b := range peer.Buckets {
		if b.TX == 0 {
			mask &^= 1 << k
		}
	}
	if mask == 0 || (a.pre > 0 && mask&((1<<a.pre)-1) == 0) {
		o.Stop = "disjoint"
		o.Range = nil
		return
	}
	if !nic {
		if !a.s.TraceLimited && a.options < maxTraceOptions {
			o.Upstream = a.walk(endpoint{in.Peer, in.Remote}, append(visited, in.Peer), mask, o.Range)
		} else {
			a.s.TraceLimited = true
		}
		if len(o.Upstream) == 0 && a.s.TraceLimited {
			o.Stop = "limit"
		} else if len(o.Upstream) == 0 {
			o.Stop = "noInput"
		}
	}
}

// Only consider one switch crossing. Never relay between two upward links
// or return over a parallel link to the same switch.
func (idx *pathIndex) mayForward(name, in, out string) bool {
	if in == out {
		return false
	}
	src, dst := endpoint{name, in}, endpoint{name, out}
	a, accessIn := idx.access[src]
	b, accessOut := idx.access[dst]
	u, upIn := idx.uplinks[src]
	v, upOut := idx.uplinks[dst]
	switch {
	case accessIn && accessOut:
		return a.host != b.host && a.rail == b.rail && a.plane == b.plane
	case accessIn && upOut:
		return v.Leaf == name
	case upIn && accessOut:
		return u.Leaf == name
	case upIn && upOut:
		if idx.switches[name].Role == "core" && idx.switches[name].Pod != "" && idx.switches[name].RemotePod == "" {
			// A Pod-local Core only forwards between a Spine and a peer Core.
			return (idx.switches[u.Leaf].Role == "core") != (idx.switches[v.Leaf].Role == "core")
		}
		if u.Leaf == name || v.Leaf == name {
			if u.Leaf == v.Leaf || idx.switches[name].Role != "spine" {
				return false
			}
			core := u.Spine
			if v.Leaf == name {
				core = v.Spine
			}
			if len(idx.peers[core]) > 0 {
				return true
			}
			for other, up := range idx.parallel {
				if up[core] > 0 && idx.switches[name].AcrossPods(idx.switches[other]) {
					return true
				}
			}
			return false
		}
		if u.Leaf == v.Leaf {
			return false
		}
		if idx.switches[name].Role == "core" {
			return idx.switches[u.Leaf].AcrossPods(idx.switches[v.Leaf])
		}
		// Test rail membership once per rail, not once per pair of NICs
		// on every parallel downlink.
		if idx.switches[u.Leaf].Plane != idx.switches[v.Leaf].Plane {
			return false
		}
		for rail, from := range idx.railHosts[u.Leaf] {
			if to, ok := idx.railHosts[v.Leaf][rail]; ok && (from == "" || from != to) {
				return true
			}
		}
	}
	return false
}
