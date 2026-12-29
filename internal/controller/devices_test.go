package controller

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/luscis/goroce/internal/tokenfile"
)

func TestInventory(t *testing.T) {
	db, e := sql.Open("sqlite", ":memory:")
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	h, e := inventoryHandler(db, http.NotFoundHandler(), "test-token")
	if e != nil {
		t.Fatal(e)
	}
	call := func(method, id, data string, code int) string {
		r := httptest.NewRequest(method, "http://127.0.0.1:8080/api/v1/devices"+id, strings.NewReader(data))
		if data != "cross-site" {
			r.Header.Set("Authorization", "Bearer test-token")
		} else {
			r.Header.Set("Origin", "http://bad.example")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s %s: %d %s", method, id, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	body := `{"Name":"node-001","Driver":"linux-inventory","Target":"demo"}`
	call("POST", "", "cross-site", 403)
	call("POST", "", body, 403)
	invalid := `{"Name":"node-001","Driver":"linux-ssh","Target":"demo","CredentialID":1,"AccessMethod":"join"}`
	call("POST", "", invalid, 400)
	call("POST", "/test", invalid, 400)
	body = strings.NewReplacer("linux-inventory", "sonic-ssh", "node-001", "leaf-a0").Replace(body)
	call("POST", "", body, 200)
	call("POST", "", body, 409)
	call("PUT", "/1", strings.Replace(body, "leaf-a0", "core-15-3", 1), 200)
	if !strings.Contains(call("GET", "", "", 200), "core-15-3") {
		t.Fatal("edit missing")
	}
	call("DELETE", "/1", "", 204)
	call("POST", "/1/scan", "", 404)
}

func TestMigrateLinuxAccess(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	start := func() {
		t.Helper()
		if _, err := inventoryHandler(db, http.NotFoundHandler(), "test-token"); err != nil {
			t.Fatal(err)
		}
	}
	start()
	_, err = db.Exec(`
ALTER TABLE devices DROP COLUMN access_method;
INSERT INTO devices(id,name,driver,target) VALUES
 (1,'node-1','linux-managed','joined:22'),(2,'node-2','linux-enrolled','pending:22'),(3,'node-3','linux-ssh','probe:22');
INSERT INTO managed_nodes VALUES(1,'collector',x'01');
ALTER TABLE node_scans DROP COLUMN expires;
INSERT INTO node_scans VALUES(1,x'02');
INSERT INTO invitations VALUES(x'03','node-2','pending:22',123);
INSERT INTO devices(id,name,driver,target,revision,snapshot) VALUES(8,'node-8','linux-inventory','host:22',5,'{"Interfaces":[]}');
INSERT INTO device_credentials VALUES(8,3);
INSERT INTO environment_labels VALUES('device:8','lab');
INSERT INTO node_plans VALUES(8,'{}');
INSERT INTO network_policy VALUES('asset','8',8,'{}');
INSERT INTO network_address VALUES('asset','192.0.2.8','8');
INSERT INTO port_policy VALUES('asset/8/linux-inventory/host:22','node-8','','{}');
INSERT INTO device_sync(device,enabled) VALUES(8,0);`)
	if err != nil {
		t.Fatal(err)
	}
	start()
	if result, err := db.Exec("UPDATE node_scans SET expires=1 WHERE expires>unixepoch()"); err != nil {
		t.Fatal(err)
	} else if n, err := result.RowsAffected(); err != nil || n != 1 {
		t.Fatal("legacy node scan token did not receive a renewal window")
	}
	start()
	for _, query := range []string{
		"SELECT count(*) FROM devices WHERE id=8 AND name='node-8' AND driver='linux-ssh' AND access_method='ssh' AND target='host:22' AND revision=6 AND snapshot IS NOT NULL",
		"SELECT count(*) FROM devices WHERE id=1 AND driver='linux-ssh' AND access_method='join'",
		"SELECT count(*) FROM devices WHERE id=2 AND driver='linux-ssh' AND access_method='join'",
		"SELECT count(*) FROM devices WHERE id=3 AND driver='linux-ssh' AND access_method='ssh'",
		"SELECT count(*) FROM managed_nodes WHERE id=1 AND username='collector'",
		"SELECT count(*) FROM node_scans WHERE id=1 AND expires=1 AND hash=x'02'",
		"SELECT count(*) FROM invitations WHERE name='node-2' AND hash=x'03'",
		"SELECT count(*) FROM device_credentials WHERE device=8 AND credential=3",
		"SELECT count(*) FROM environment_labels WHERE anchor='device:8' AND label='lab'",
		"SELECT count(*) FROM node_plans WHERE device=8",
		"SELECT count(*) FROM network_policy WHERE asset=8",
		"SELECT count(*) FROM network_address WHERE device='8'",
		"SELECT count(*) FROM port_policy WHERE scope='asset/8/linux-ssh/host:22'",
		"SELECT count(*) FROM device_sync WHERE device=8 AND enabled=0",
	} {
		var count int
		if err := db.QueryRow(query).Scan(&count); err != nil || count != 1 {
			t.Fatalf("%s: count=%d err=%v", query, count, err)
		}
	}
	if _, err = db.Exec("UPDATE devices SET target='other:22' WHERE id=8"); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err = db.QueryRow("SELECT count(*) FROM network_policy WHERE asset=8").Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("network replacement trigger missing after migration: count=%d err=%v", remaining, err)
	}
}

func TestDeviceBearer(t *testing.T) {
	file := t.TempDir() + "/api.token"
	secret, err := tokenfile.Load(file, 8080, true)
	if err != nil {
		t.Fatal(err)
	}
	if second, e := tokenfile.Load(file, 8080, true); e != nil || second != secret {
		t.Fatal("token changed on restart")
	}
	db, e := sql.Open("sqlite", ":memory:")
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	h, e := inventoryHandler(db, http.NotFoundHandler(), secret)
	if e != nil {
		t.Fatal(e)
	}
	for _, route := range []string{"POST /devices", "PUT /devices/1", "DELETE /devices/1", "POST /devices/1/scan", "POST /devices/auth"} {
		method, path, _ := strings.Cut(route, " ")
		for _, auth := range []string{"", "Bearer wrong", "Basic " + secret} {
			r := httptest.NewRequest(method, "http://localhost:8080/api/v1"+path, nil)
			r.Header.Set("X-GoRoCE", "local")
			r.Header.Set("Authorization", auth)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != 401 || w.Header().Get("WWW-Authenticate") == "" {
				t.Fatalf("unprotected %s: %d", route, w.Code)
			}
		}
	}
}
