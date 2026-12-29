package controller

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestLoginAndOperations(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h, err := inventoryHandler(db, http.NotFoundHandler(), scenarioToken)
	if err != nil {
		t.Fatal(err)
	}
	var key accessKey
	qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "Ops team", "Days": 2, "Permissions": []string{"scan"}}, 201, &key)
	id := "tokens/" + strconv.FormatInt(key.ID, 10)
	var login identity
	qosCall(t, h, "POST", "session", "invalid", nil, 401, nil)
	qosCall(t, h, "POST", "session", key.Token, nil, 200, &login)
	if login.Name != "Ops team" || login.Session == "" || login.Session == key.Token || login.Expires > time.Now().Unix()+8*3600 {
		t.Fatal("incorrect session")
	}
	call := func(method, path string, code int) string {
		t.Helper()
		req := httptest.NewRequest(method, "http://127.0.0.1:8080/api/v1/"+path, nil)
		req.Header.Set("Authorization", "Session "+login.Session)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		if out.Code != code {
			t.Fatalf("%s %s got %d, want %d", method, path, out.Code, code)
		}
		body := out.Body.String()
		for _, s := range []string{scenarioToken, key.Token, login.Session, "private-parameter"} {
			if strings.Contains(body, s) {
				t.Fatal("sensitive data returned")
			}
		}
		return body
	}
	call("GET", "session", 200)
	call("POST", "session", 401)
	call("GET", "tokens", 403)
	call("GET", "operations", 403)
	call("POST", "devices/99/scan?key=private-parameter", 404)
	qosCall(t, h, "PATCH", id, scenarioToken, map[string]any{"Permissions": []string{"audit"}}, 204, nil)
	call("POST", "devices/99/scan", 403)
	var results struct {
		Items  []operation
		Before int64
	}
	read := func(path string) {
		if err := json.Unmarshal([]byte(call("GET", path, 200)), &results); err != nil {
			t.Fatal(err)
		}
	}
	read("operations?group=device&result=failed&q=Ops%20team")
	if len(results.Items) != 2 || results.Items[0].Status != 403 || results.Items[1].Status != 404 || results.Items[1].Action != "device.scan" || !strings.Contains(results.Items[1].Target, "99") {
		t.Fatal(results)
	}
	call("GET", "operations?before=bad", 400)
	for _, limit := range []string{"0", "26", "bad"} {
		call("GET", "operations?limit="+limit, 400)
	}
	call("GET", "operations?since=-1", 400)
	call("GET", "operations?since=bad", 400)
	latest := results.Items[0].At
	read("operations?group=device&result=failed&since=" + strconv.FormatInt(latest, 10))
	if len(results.Items) == 0 || results.Items[0].At != latest {
		t.Fatal("audit start time must be inclusive")
	}
	read("operations?group=device&result=failed&since=" + strconv.FormatInt(latest+1, 10))
	if len(results.Items) != 0 {
		t.Fatal("audit entries before the time range")
	}
	for n := 0; n < 27; n++ {
		call("POST", "devices/auth", 204)
	}
	read("operations?result=ok")
	if len(results.Items) != 25 || results.Before == 0 {
		t.Fatal("missing page cursor")
	}
	read("operations?result=ok&limit=10")
	if len(results.Items) != 10 || results.Before != results.Items[9].ID {
		t.Fatal("wrong audit page size or cursor")
	}
	cursor := results.Before
	read("operations?result=ok&limit=10&before=" + strconv.FormatInt(cursor, 10))
	if len(results.Items) == 0 || results.Items[0].ID >= cursor {
		t.Fatal("unstable page cursor")
	}
	call("DELETE", "session", 204)
	call("GET", "session", 401)
	qosCall(t, h, "POST", "session", key.Token, nil, 200, &login)
	qosCall(t, h, "DELETE", id, scenarioToken, nil, 204, nil)
	call("GET", "operations", 401)
	call("GET", "session", 401)
}

func TestAuditSourceMigration(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE operations(
 id INTEGER PRIMARY KEY AUTOINCREMENT, at INTEGER NOT NULL,
 actor TEXT NOT NULL, action TEXT NOT NULL, target TEXT NOT NULL, status INTEGER NOT NULL);
 INSERT INTO operations VALUES(1,1,'admin','device.add','legacy',200)`); err != nil {
		t.Fatal(err)
	}
	h, err := inventoryHandler(db, http.NotFoundHandler(), scenarioToken)
	if err != nil {
		t.Fatal(err)
	}
	if err := ensureOperationSources(db); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "http://127.0.0.1:8080/api/v1/devices/auth?token=private", nil)
	r.RemoteAddr = "[2001:db8::5]:18443"
	r.Header.Set("Authorization", "Bearer "+scenarioToken)
	r.Header.Set("X-Forwarded-For", "192.0.2.19")
	r.Header.Set("X-GoRoCE-Client", "cli")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 204 {
		t.Fatal(w.Code)
	}
	var result struct{ Items []operation }
	qosCall(t, h, "GET", "operations", scenarioToken, nil, 200, &result)
	if len(result.Items) != 2 || result.Items[1].ID != 1 || result.Items[1].Source != "" || result.Items[1].Channel != "" {
		t.Fatal("lost old audit data", result)
	}
	if result.Items[0].Source != "2001:db8::5" || result.Items[0].Channel != "cli" {
		t.Fatal(result)
	}
	for _, q := range []string{"2001:db8::5", "CLI", "legacy", "192.0.2.19", "private"} {
		qosCall(t, h, "GET", "operations?q="+q, scenarioToken, nil, 200, &result)
		want := 1
		if q == "192.0.2.19" || q == "private" {
			want = 0
		}
		if len(result.Items) != want {
			t.Fatal(q, result)
		}
	}
}

func TestAuditChannels(t *testing.T) {
	r := httptest.NewRequest("POST", "http://127.0.0.1:8080/api/v1/session", nil)
	r.RemoteAddr = "127.0.0.1:50001"
	check := func(action, want string) {
		t.Helper()
		ip, channel := operationSource(r, action)
		if ip != "127.0.0.1" || channel != want {
			t.Fatalf("got %s %s, want %s", ip, channel, want)
		}
	}
	check("session.login", "api")
	r.Header.Set("X-GoRoCE-Session", "cookie")
	check("session.login", "web")
	r.Header.Del("X-GoRoCE-Session")
	r.AddCookie(browserCookie(r, "test", 60))
	check("device.scan", "web")
	check("device.join", "node")
	r.Header.Set("Authorization", "Bearer example")
	check("device.scan", "api")
}
