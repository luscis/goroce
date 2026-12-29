package controller

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/fabric"
)

func TestSwitchScanQoSAlerts(t *testing.T) {
	on, off := true, false
	observed := &driver.QoS{Marking: &on, MinKiB: 3000, MaxKiB: 3000, PFC: &off}
	snap := driver.Snapshot{Interfaces: []driver.Interface{
		{Name: "Eth1/1", QoS: observed}, {Name: "Eth1/2", QoS: &driver.QoS{Marking: &off, PFC: &on}},
	}}
	var scanErr error
	inv, h := syncController(t, ":memory:", func(context.Context) (driver.Snapshot, error) { return snap, scanErr })
	events, err := newMonitor(inv.db).routes(fabric.Plan{}, http.NotFoundHandler())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := inv.db.Exec("INSERT INTO devices(name,driver,target) VALUES('leaf-1','onyx-ssh','leaf-1')"); err != nil {
		t.Fatal(err)
	}
	scan := func(code int) { t.Helper(); qosCall(t, h, "POST", "devices/1/scan", scenarioToken, nil, code, nil) }
	check := func(count int, active bool) {
		t.Helper()
		var history []archivedEvent
		qosCall(t, events, "GET", "events?type=qos", scenarioToken, nil, 200, &history)
		assets, err := readAssets(inv.db)
		if err != nil {
			t.Fatal(err)
		}
		if len(history) != count || (len(assets[0].QoSAlerts) > 0) != active {
			t.Fatalf("got %d events, alerts %v", len(history), assets[0].QoSAlerts)
		}
		if count == 0 {
			return
		}
		e := history[0]
		if e.Name != "leaf-1" || e.Port != "Eth1/1" || e.DeviceID != 1 || !e.IsSwitch || e.Valid || (active && e.Status != qosMismatch) || (!active && e.Status != qosCleared) || !slices.Equal(e.QoSDifferences, []qosDifference{{"Kmax", "3000", "4000"}}) {
			t.Fatalf("unexpected event %s %s %v", e.Port, e.Status, e.QoSDifferences)
		}
	}
	scan(200)
	check(0, false)
	qosCall(t, h, "PUT", "qos?id=1&name=leaf-1", scenarioToken, policy{EnabledPorts: []string{"Eth1/1"}, PFCPorts: []string{"Eth1/2"}, QoS: &driver.QoS{Marking: &on, MinKiB: 3000, MaxKiB: 4000, Probability: 40, PFC: &on}}, 200, nil)
	scan(200)
	check(1, true)
	scan(200)
	scanErr = errors.New("unavailable")
	scan(502)
	scanErr = nil
	snap.Interfaces[0].QoS = nil
	scan(200)
	check(1, true)
	observed.MaxKiB = 4000
	snap.Interfaces[0].QoS = observed
	a, _, err := inv.scanAsset("1")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := inv.collectSnapshot(context.Background(), a, true, false); err != nil {
		t.Fatal(err)
	}
	check(2, false)
	scan(200)
	check(2, false)
}

func TestSwitchScanIndependentPriorities(t *testing.T) {
	on, off, three, seven := true, false, 3, 7
	p := policy{RDMAPriority: &three, PFCPriority: &three, EnabledPorts: []string{"A"}, PFCPorts: []string{"B"}, QoS: &driver.QoS{Marking: &on, MinKiB: 128, MaxKiB: 256, Probability: 40, PFC: &on}}
	actual := &driver.QoS{Marking: &on, MinKiB: 0, MaxKiB: 256, Probability: 80, PFC: &off}
	for _, mode := range []string{"nxos-ssh", "sonic-ssh"} {
		if got := p.scanDifferences("A", mode, actual, nil); !slices.Equal(got, []qosDifference{{"Kmin", "0", "128"}, {"Probability", "80", "40"}}) {
			t.Fatal(mode, got)
		}
		if got := p.scanDifferences("B", mode, actual, nil); !slices.Equal(got, []qosDifference{{"ECN", "true", "false"}, {"PFC", "false", "true"}}) {
			t.Fatal(mode, got)
		}
	}
	p.RDMAPriority = &seven
	if got := p.scanDifferences("B", "onyx-ssh", actual, nil); !slices.Equal(got, []qosDifference{{"PFC", "false", "true"}}) {
		t.Fatal(got)
	}
	p.PFCPriority = &seven
	if got := p.scanDifferences("B", "onyx-ssh", actual, nil); len(got) > 0 {
		t.Fatal(got)
	}
}
