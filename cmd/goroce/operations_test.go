package main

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
	cursor := results.Before
	read("operations?result=ok&before=" + strconv.FormatInt(cursor, 10))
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
