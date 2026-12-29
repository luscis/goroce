package controller

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/luscis/goroce/internal/driver"
)

func TestInterruptedTasksAndPagination(t *testing.T) {
	i, _ := testController(t)
	for n := 0; n < 27; n++ {
		if _, err := i.db.Exec("INSERT INTO config_tasks(owner,actor,action,target,state,created) VALUES(0,'admin','config.apply','node','running',1)"); err != nil {
			t.Fatal(err)
		}
	}
	h, err := i.handler(http.NotFoundHandler(), scenarioToken)
	if err != nil {
		t.Fatal(err)
	}
	qosCall(t, h, "GET", "tasks", "", nil, 401, nil)
	var page struct {
		Items  []configTask
		Before int64
	}
	qosCall(t, h, "GET", "tasks", scenarioToken, nil, 200, &page)
	if len(page.Items) != 25 || page.Before != 3 || page.Items[0].State != "interrupted" || page.Items[0].Error == "" {
		t.Fatal(page)
	}
	qosCall(t, h, "GET", fmt.Sprintf("tasks?before=%d", page.Before), scenarioToken, nil, 200, &page)
	if page.Before != 0 || len(page.Items) != 2 || page.Items[1].ID != 1 {
		t.Fatal(page)
	}
}

func TestLosslessReconciliation(t *testing.T) {
	i, _ := testController(t)
	if _, err := i.db.Exec(`INSERT INTO devices(name,driver,target,snapshot,revision) VALUES('leaf','onyx-ssh','leaf','{"Interfaces":[{"Name":"Eth1/1"}]}',1)`); err != nil {
		t.Fatal(err)
	}
	on := true
	q := driver.QoS{Marking: &on, MinKiB: 10, MaxKiB: 50}
	d := &fixtureDevice{snap: driver.Snapshot{Interfaces: []driver.Interface{{Name: "Eth1/1", QoS: &q}}}}
	i.open = func(string, string) (driver.Driver, error) { return d, nil }
	targets := map[string]driver.QoS{"Eth1/1": q}
	check := func() error { return i.checkLossless(context.Background(), 1, targets, true) }
	if err := check(); err != nil {
		t.Fatal(err)
	}
	q.MaxKiB++
	if check() == nil {
		t.Fatal("accepted stale threshold")
	}
	d.snap.Interfaces[0].QoS = nil
	if check() == nil {
		t.Fatal("accepted missing readback")
	}
}
