package controller

import (
	"database/sql"
	"fmt"
	"io"
	"math"
	"mime"
	"mime/quotedprintable"
	"net/http"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/fabric"
)

func TestPFCWindow(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := &monitor{db: db, latest: map[string][]metric{}}
	api, err := m.routes(fabric.Plan{}, http.NotFoundHandler())
	if err != nil {
		t.Fatal(err)
	}
	const name = "node"
	const base = uint64(1<<54 + 1)
	rows := []metric{{Name: name, EnvironmentID: "label:blue", Physical: &portObservation{}, reading: reading{Port: "eth0", Peer: "leaf", Remote: "Eth1/3"}}}
	at := time.Unix(100, 0)
	var bytes uint64
	push := func(ms, rx, tx, mb uint64) int64 {
		at = at.Add(time.Duration(ms) * time.Millisecond)
		bytes += mb * 1000000
		c := map[string]uint64{"rx_prio3_pause": rx, "tx_prio3_pause": tx, "rx_pause_packets": bytes,
			"rx_bytes": bytes, "tx_bytes": 2 * bytes, "queue_drops": 0}
		rows = m.publishDiagnostic(name, rows, portSample(at, c), 2*time.Second)
		return rows[0].PFCEventID
	}
	event := func(id int64, n int) *pfcDetail {
		t.Helper()
		var x archivedEvent
		scenarioCall(t, api, "GET", fmt.Sprintf("events/%d?environment=label:blue", id), nil, &x)
		if x.PFCEventID != id || x.PFCDetail == nil || len(x.PFCDetail.Buckets) != n || x.Peer != "leaf" {
			t.Fatalf("event %d %+v", id, x.PFCDetail)
		}
		return x.PFCDetail
	}
	push(2000, base, 4, 0)
	push(2000, base, 4, 250)
	if push(2000, base, 4, 1250) != 0 {
		t.Fatal("ordinary pause triggered PFC")
	}
	first := push(1600, base+5, 4, 100)
	d := event(first, 3)
	b := d.Buckets
	if *d.RXTotal != base+5 || d.Total != nil || *b[2].RXFrames != 5 || *b[2].TXFrames != 0 || b[2].Seconds != 1.6 || b[2].TX != 1 || b[1].TX != 10 || b[0].RX != 1 {
		t.Fatalf("pre-trigger %+v %+v %+v", b[0], b[1], b[2])
	}
	if push(2400, base+5, 4, 300) != 0 {
		t.Fatal("unexpected PFC after burst")
	}
	event(first, 4)
	second := push(2000, 1, 7, 50)
	b = event(first, 5).Buckets
	if b[3].Seconds != 2.4 || math.Abs(b[3].TX-2) > 1e-9 || *b[3].RXFrames != 0 || b[4].RXFrames != nil || *b[4].TXFrames != 3 {
		t.Fatalf("post-trigger %+v %+v", b[3], b[4])
	}
	if second == first || *event(second, 3).Buckets[2].TXFrames != 3 {
		t.Fatal("overlapping windows")
	}
	push(4000, 7, 10, 1)
	push(2000, 7, 10, 1)
	if b = event(second, 5).Buckets; b[3] != nil || *b[4].TXFrames != 0 {
		t.Fatalf("gap %+v", b)
	}
	event(first, 5)
	for scope, n := range map[string]int{"blue": 2, "red": 0} {
		var events []archivedEvent
		scenarioCall(t, api, "GET", "events?type=pfc&environment=label:"+scope, nil, &events)
		if len(events) != n {
			t.Fatalf("%s got %d", scope, len(events))
		}
	}
	if _, err := db.Exec("UPDATE events SET data=json_remove(CAST(data AS TEXT),'$.PFCDirection') WHERE id=?", first); err != nil {
		t.Fatal(err)
	}
	legacyDirection := func(want string) {
		var e archivedEvent
		scenarioCall(t, api, "GET", fmt.Sprintf("events/%d", first), nil, &e)
		if e.PFCDirection != want {
			t.Fatalf("archived direction %q, want %q", e.PFCDirection, want)
		}
	}
	legacyDirection("RX")
	if _, err := db.Exec("UPDATE events SET data=json_remove(CAST(data AS TEXT),'$.PFCDetail') WHERE id=?", first); err != nil {
		t.Fatal(err)
	}
	legacyDirection("unknown")
	if legacy := event(first, 0); *legacy.RXTotal != base+5 || legacy.Total != nil {
		t.Fatalf("legacy %+v", legacy)
	}
}

func TestPFCOverlappingCongestion(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := &monitor{db: db, latest: map[string][]metric{}}
	api, err := m.routes(fabric.Plan{}, http.NotFoundHandler())
	if err != nil {
		t.Fatal(err)
	}
	const name = "leaf"
	m.latest[name] = []metric{{Name: name, IsSwitch: true, reading: reading{Port: "Eth1/1"}}}
	for i := uint64(0); i <= 6; i++ {
		c := map[string]uint64{"rx_bytes": i * 1000, "tx_bytes": i * 2000, "queue_drops": 0, "rx_packets": i * 100, "ecn_marks": i * 20, "pfc_frames": 0}
		if i >= 3 {
			c["pfc_frames"] = min(i-2, 2)
		}
		m.record(name, sample{period: 2 * time.Second, Ports: []reading{{Port: "Eth1/1", Queue: 3, Depth: 1, Counters: c}}}, time.Unix(int64(i)*2, 0))
	}
	var list []archivedEvent
	scenarioCall(t, api, "GET", "events?type=pfc", nil, &list)
	if len(list) != 2 || list[1].Snapshot == nil || list[1].Snapshot.PostPending || list[1].Snapshot.Buckets[4].Seconds != 2 {
		t.Fatalf("concurrent events %+v", list)
	}
	for i, e := range list {
		b := e.PFCDetail.Buckets
		if len(b) != 5 || b[2].RXFrames != nil || *b[2].Frames != 1 || *b[3].Frames != uint64(i) || *b[2].RXMarks != 20 {
			t.Fatalf("aggregate event %d %+v", i, b)
		}
	}
}

func TestPFCSendBursts(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := newMonitor(db)
	api, err := m.routes(fabric.Plan{}, http.NotFoundHandler())
	if err != nil {
		t.Fatal(err)
	}
	m.mailer = newMailNotifier()
	m.mailer.current.Store(&mailConfig{mailSettings: mailSettings{Enabled: true, Recipients: []mailRecipient{
		{"a@example.org", true, []string{"pfc"}},
	}}})
	at := time.Now().Add(-time.Minute)
	rows := []metric{{Name: "node", Physical: &portObservation{}, reading: reading{Port: "eth0"}}}
	const base = uint64(1<<54 + 1)
	push := func(rx, tx uint64) metric {
		at = at.Add(2 * time.Second)
		rows = m.publishDiagnostic("node", rows, portSample(at, map[string]uint64{
			"rx_prio3_pause": rx, "tx_prio3_pause_duration": tx, "tx_pause_packets": rx + tx,
		}), 2*time.Second)
		return rows[0]
	}
	if push(0, base).PFC {
		t.Fatal("baseline")
	}
	rx := push(1, base)
	send := push(2, base+1)
	if rx.PFCDirection != "RX" || send.PFCDirection != "RX/TX" || !rx.PFC || rx.PFCSend != nil || send.PFCSend == nil || send.PFCSend.Delta != 1 || send.PFCEventID == rx.PFCEventID {
		t.Fatal("send during RX", send.PFCSend)
	}
	if push(3, base+9).PFCEventID != send.PFCEventID || len(m.mailer.queue) != 2 {
		t.Fatal("duplicate burst")
	}
	<-m.mailer.queue
	mail := (<-m.mailer.queue).event
	if mail.PFC.direction() != "RX/TX" || *mail.PFC.TXDurationUS != 1 || !mail.At.Equal(send.Time) {
		t.Fatal(mail)
	}
	if push(3, 0).PFC {
		t.Fatal("reset")
	}
	var events []archivedEvent
	scenarioCall(t, api, "GET", "events?type=pfc", nil, &events)
	if len(events) != 2 || events[0].PFCSend.Delta != 1 {
		t.Fatal(events)
	}
	d := events[0].PFCDetail
	if *d.TXDurationTotalUS != base+1 || *d.Buckets[2].TXDurationUS != 1 || *d.Buckets[3].TXDurationUS != 8 || d.Buckets[4].TXDurationUS != nil {
		t.Fatal(d)
	}
	if push(3, 1).PFCEventID == send.PFCEventID || len(m.mailer.queue) != 1 {
		t.Fatal("new burst")
	}
	at = at.Add(time.Minute)
	if push(3, 100).PFC {
		t.Fatal("sampling gap")
	}
}

func TestSwitchPFCSend(t *testing.T) {
	x := metric{IsSwitch: true, Physical: &portObservation{}}
	at := time.Unix(100, 0)
	push := func(frames, raw uint64) bool {
		at = at.Add(time.Second)
		prev := x
		x = observePort(prev, portSample(at, map[string]uint64{"tx_prio3_pause": frames, "tx_prio3_pause_duration_raw": raw}).Interfaces[0], at, time.Second)
		return x.startsPFC(&prev)
	}
	if push(1, 100) || !push(2, 100) || x.PFCDirection != "TX" || x.PFCSend.Counter != "tx_prio3_pause" || push(3, 100) {
		t.Fatal("frame-only send")
	}
	if !push(3, 101) || x.PFCSend.Counter != "tx_prio3_pause_duration_raw" || x.PFCSend.Delta != 1 || push(4, 102) {
		t.Fatal("duration after frames")
	}
}

func TestPFCAlertDirections(t *testing.T) {
	one, zero := uint64(1), uint64(0)
	for _, tc := range []struct {
		interval                pfcInterval
		direction, label, delta string
	}{
		{pfcInterval{RXFrames: &one, TXFrames: &zero}, "RX", "接收 / Receive (RX)", "P3 RX +1"},
		{pfcInterval{TXFrames: &one}, "TX", "发送 / Send (TX)", "P3 TX +1"},
		{pfcInterval{TXDurationUS: &one}, "TX", "发送 / Send (TX)", "Pause duration +1 µs"},
		{pfcInterval{RXFrames: &one, TXDurationRaw: &one}, "RX/TX", "双向 / Both (RX/TX)", "Pause duration +1 原始值"},
		{pfcInterval{Frames: &one}, "unknown", "方向未知 / Unknown", "Total +1"},
	} {
		if got := tc.interval.direction(); got != tc.direction {
			t.Fatalf("got %s want %s", got, tc.direction)
		}
		message := mailMessage(&mailConfig{}, "a@example.org", mailEvent{Topic: "pfc", PFC: &tc.interval})
		m, err := mail.ReadMessage(strings.NewReader(message))
		if err != nil {
			t.Fatal(err)
		}
		subject, err := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
		if err != nil || subject != "[GoRoCE] PFC 告警 / PFC alert" {
			t.Fatal(subject, err)
		}
		body, err := io.ReadAll(quotedprintable.NewReader(m.Body))
		if err != nil || !strings.Contains(string(body), tc.label) || !strings.Contains(string(body), tc.delta) {
			t.Fatal(string(body), err)
		}
	}
}

func TestLegacyPFCDirection(t *testing.T) {
	for _, tc := range []struct {
		rx, tx, total, duration uint64
		want                    string
	}{
		{4, 0, 4, 0, "RX"}, {0, 2, 2, 1, "TX"}, {4, 0, 6, 0, "unknown"}, {4, 2, 6, 0, "unknown"},
		{4, 0, 4, 1, "unknown"}, {0, 0, 0, 0, "unknown"},
	} {
		e := archivedEvent{metric: metric{reading: reading{Counters: map[string]uint64{"pfc_frames": tc.total}}}}
		e.PFCDetail = &pfcDetail{RXTotal: &tc.rx, TXTotal: &tc.tx, TXDurationTotalUS: &tc.duration}
		if got, ok := e.inferPFCDirection(); got != tc.want || ok != (got != "unknown") {
			t.Fatal(tc, got, ok)
		}
		e.PFCDetail.RXTotal = nil
		if _, ok := e.inferPFCDirection(); ok {
			t.Fatal("missing direction counted as zero")
		}
	}
}
