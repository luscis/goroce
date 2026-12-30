package controller

// Conditional bounds for unicast forwarding with no loss or net buffer
// change. A feasible matrix supplies a witness, not an observed flow.
type byteRange struct{ Min, Max uint64 }

type transferMatrix struct {
	index    map[string]int
	residual [][]uint64
	scratch  [][]uint64
	ranges   map[[2]int]byteRange
}

func (idx *pathIndex) transfers(name string, ports []portTraffic) *transferMatrix {
	var rx, tx uint64
	for _, p := range ports {
		if !p.Matched || p.Drops || rx+p.RXBytes < rx || tx+p.TXBytes < tx {
			return nil
		}
		rx += p.RXBytes
		tx += p.TXBytes
	}
	if rx == 0 || rx != tx {
		return nil
	}
	n := len(ports)
	source, sink := 2*n, 2*n+1
	m := &transferMatrix{ranges: map[[2]int]byteRange{}, index: map[string]int{}, residual: make([][]uint64, 2*n+2)}
	for i := range m.residual {
		m.residual[i] = make([]uint64, 2*n+2)
	}
	for i, in := range ports {
		m.index[in.Port] = i
		m.residual[source][i] = in.RXBytes
		m.residual[n+i][sink] = in.TXBytes
		for j, out := range ports {
			if in.RXBytes > 0 && out.TXBytes > 0 && idx.mayForward(name, in.Port, out.Port) {
				m.residual[i][n+j] = min(in.RXBytes, out.TXBytes)
			}
		}
	}
	if transfer(m.residual, source, sink, rx) != rx {
		return nil
	}
	return m
}

// With row and column totals fixed, changing one cell requires rerouting
// the same amount along residual edges, excluding that cell in both directions.
func (m *transferMatrix) bounds(in, out string, downstream *byteRange, link uint64) *byteRange {
	i, j := m.index[in], len(m.index)+m.index[out]
	// Parallel paths can revisit a cell with different downstream bounds.
	// Cache only the local extrema and intersect a copy for each path.
	key := [2]int{i, j}
	b, ok := m.ranges[key]
	if !ok {
		b = m.localBounds(i, j)
		m.ranges[key] = b
	}
	if downstream != nil {
		// The two subsets share one physical link. Their intersection
		// has Fréchet bounds; multiplying independent shares is unsound.
		b.Min -= min(b.Min, link-downstream.Min)
		b.Max = min(b.Max, downstream.Max)
	}
	return &b
}

func (m *transferMatrix) localBounds(i, j int) byteRange {
	value, space := m.residual[j][i], m.residual[i][j]
	reroute := func(from, to int, limit uint64) uint64 {
		if limit == 0 {
			return 0
		}
		// This matrix belongs to one trace. Reuse its workspace for each
		// reroute instead of allocating a dense matrix per candidate.
		if m.scratch == nil {
			m.scratch = make([][]uint64, len(m.residual))
			for k := range m.scratch {
				m.scratch[k] = make([]uint64, len(m.residual))
			}
		}
		r := m.scratch
		for k, row := range m.residual {
			copy(r[k], row)
		}
		r[i][j], r[j][i] = 0, 0
		return transfer(r, from, to, limit)
	}
	return byteRange{value - reroute(i, j, value), value + reroute(j, i, space)}
}

func transfer(r [][]uint64, source, sink int, limit uint64) uint64 {
	parent := make([]int, len(r))
	queue := make([]int, 0, len(r))
	var sent uint64
	for sent < limit {
		for i := range parent {
			parent[i] = -1
		}
		parent[source] = source
		queue = append(queue[:0], source)
		for len(queue) > 0 && parent[sink] < 0 {
			v := queue[0]
			queue = queue[1:]
			for w, capacity := range r[v] {
				if capacity > 0 && parent[w] < 0 {
					parent[w] = v
					queue = append(queue, w)
				}
			}
		}
		if parent[sink] < 0 {
			break
		}
		amount := limit - sent
		for v := sink; v != source; v = parent[v] {
			amount = min(amount, r[parent[v]][v])
		}
		for v := sink; v != source; v = parent[v] {
			r[parent[v]][v] -= amount
			r[v][parent[v]] += amount
		}
		sent += amount
	}
	return sent
}
