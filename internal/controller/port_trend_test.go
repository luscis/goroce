package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPortTrend(t *testing.T) {
	m := newMonitor(nil)
	at := time.Now().Add(-6 * time.Minute)
	x := metric{Name: "node", EnvironmentID: "blue", Physical: &portObservation{}, reading: reading{Port: "eth0"}}
	for i := uint64(0); i <= 180; i++ {
		x = observePort(x, portSample(at, map[string]uint64{"rx_bytes": 250000000 * i, "tx_bytes": 500000000 * i, "tx_prio3_pause": i}).Interfaces[0], at, 2*time.Second)
		x.recordPoint()
		at = at.Add(2 * time.Second)
	}
	m.latest["node"] = []metric{x}
	var points []portPoint
	scenarioCall(t, http.HandlerFunc(m.servePortTrend), "GET", "performance/trend?device=node&port=eth0&environment=blue", nil, &points)
	if len(points) != 150 || points[0].RX != 1 || points[0].TX != 2 || *points[149].TXFrames != 1 || points[0].Frames != nil {
		t.Fatal(len(points))
	}
	w := httptest.NewRecorder()
	m.servePortTrend(w, httptest.NewRequest("GET", "/?environment=red&device=node&port=eth0", nil))
	if w.Code != 404 {
		t.Fatal(w.Code)
	}
	x.trend.trim(at.Add(trafficWindow))
	if len(x.trend.points) != 0 {
		t.Fatal("expired data")
	}
}

func TestPortTrendKeepsFlaggedRate(t *testing.T) {
	x := metric{Time: time.Now(), Physical: &portObservation{rateCheck: checkRate(2, 30, 25)}}
	x.pfcHistory[preSlots-1] = &pfcInterval{Bytes: true, RX: 2, TX: 30}
	x.recordPoint()
	got := x.trend.points[0]
	if !got.Bytes || got.RX != 2 || got.TX != 30 || got.RXOverLimit || !got.TXOverLimit {
		t.Fatalf("lost rate or directional flag: %+v", got)
	}
}
