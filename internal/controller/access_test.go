package controller

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestAccessPermissions(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h, err := inventoryHandler(db, http.NotFoundHandler(), scenarioToken)
	if err != nil {
		t.Fatal(err)
	}
	create := func(scopes []string, code int) accessKey {
		var result accessKey
		var out any
		if code == 201 {
			out = &result
		}
		qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "Team", "Days": 7, "Permissions": scopes}, code, out)
		return result
	}
	for _, s := range [][]string{nil, {"admin"}, {"operator"}, {"reviewer"}, {"scan", "scan"}} {
		create(s, 400)
	}
	key := create([]string{"scan"}, 201)
	if key.ID == 0 || len(key.Token) < 43 || key.Expires-key.Created != 7*86400 {
		t.Fatal("invalid issued token")
	}
	id := "tokens/" + strconv.FormatInt(key.ID, 10)
	qosCall(t, h, "GET", "tokens", "", nil, 401, nil)
	for _, r := range []string{"GET tokens", "POST tokens", "PATCH " + id, "DELETE " + id, "POST devices", "PUT network", "PUT qos", "DELETE devices/1"} {
		method, route, _ := strings.Cut(r, " ")
		qosCall(t, h, method, route, key.Token, nil, 403, nil)
	}
	qosCall(t, h, "POST", "devices/99/scan", key.Token, nil, 404, nil)
	qosCall(t, h, "POST", "devices/auth", key.Token, nil, 204, nil)
	qosCall(t, h, "PATCH", id, scenarioToken, map[string]any{"Permissions": []string{"qos", "network"}}, 204, nil)
	qosCall(t, h, "PUT", "qos", key.Token, nil, 400, nil)
	qosCall(t, h, "PUT", "network", key.Token, nil, 400, nil)
	qosCall(t, h, "POST", "devices/99/scan", key.Token, nil, 403, nil)
	var list []accessKey
	qosCall(t, h, "GET", "tokens", scenarioToken, nil, 200, &list)
	raw, _ := json.Marshal(list)
	if len(list) != 2 || !list[0].Default || list[0].ID != 0 || list[0].LastUsed == 0 ||
		!reflect.DeepEqual(list[0].Permissions, []string{"admin"}) || bytes.Contains(raw, []byte(scenarioToken)) ||
		list[1].Default || list[1].LastUsed == 0 || bytes.Contains(raw, []byte(key.Token)) || !reflect.DeepEqual(list[1].Permissions, []string{"network", "qos"}) {
		t.Fatal("bad metadata")
	}
	req := httptest.NewRequest("GET", "http://localhost:8080/api/v1/tokens", nil)
	req.Header.Add("Authorization", "Bearer "+scenarioToken)
	req.Header.Add("Authorization", "Bearer "+key.Token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatal("multiple authorization headers accepted")
	}
	qosCall(t, h, "DELETE", id, scenarioToken, nil, 204, nil)
	qosCall(t, h, "POST", "devices/auth", key.Token, nil, 401, nil)
	qosCall(t, h, "PATCH", id, scenarioToken, map[string]any{"Permissions": []string{"scan"}}, 409, nil)
	another := create([]string{"devices"}, 201)
	qosCall(t, h, "POST", "devices", another.Token, nil, 400, nil)
	if _, err = db.Exec("UPDATE access_tokens SET expires=0"); err != nil {
		t.Fatal(err)
	}
	qosCall(t, h, "POST", "devices/auth", another.Token, nil, 401, nil)
}
