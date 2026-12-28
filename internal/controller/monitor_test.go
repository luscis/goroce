package controller

import (
	"testing"
	"time"
)

func TestWindows(t *testing.T) {
	now := time.Unix(0, 0)
	x := metric{Expected: "leaf Eth1/1"}
	var count uint64
	var drops, pfc uint64
	tick := func(busy bool) {
		count += 100
		now = now.Add(time.Second)
		marks := uint64(0)
		if x.Counters != nil {
			marks = x.Counters["ecn_marks"]
		}
		if busy {
			marks += 20
		}
		x = advance(x, reading{Queue: 3, Depth: 1, Peer: "leaf", Remote: "Eth1/1", Port: "enp1", Counters: map[string]uint64{"rx_packets": count, "rx_bytes": count * 1e6, "tx_bytes": count * 2e6, "queue_drops": drops, "pfc_frames": pfc, "ecn_marks": marks}}, now)
	}
	tick(false)
	if x.Valid {
		t.Fatal("baseline must not imply recovery")
	}
	tick(false)
	if x.RX != 0.8 || x.TX != 1.6 || x.Status != "正常" {
		t.Fatal(x)
	}
	tick(true)
	tick(true)
	if x.Congested {
		t.Fatal("early congestion")
	}
	tick(true)
	if !x.Congested {
		t.Fatal("missed sustained congestion")
	}
	tick(false)
	now = now.Add(3 * time.Second)
	tick(false)
	if x.Valid || !x.Congested || x.Status != "未知" {
		t.Fatal("gap cleared alert")
	}
	tick(false)
	tick(false)
	if !x.Congested {
		t.Fatal("early recovery")
	}
	tick(false)
	if x.Congested {
		t.Fatal("failed recovery")
	}
	pfc++
	tick(false)
	if x.Status != "PFC 事件" || x.Congested {
		t.Fatal(x)
	}
	drops++
	tick(false)
	if !x.Drop || x.Status != "无损队列丢弃" {
		t.Fatal(x)
	}
	drops = 0
	tick(false)
	if x.Valid || x.Status != "未知" {
		t.Fatal("counter reset")
	}
}
