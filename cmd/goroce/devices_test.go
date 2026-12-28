package main

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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

func TestDeviceBearer(t *testing.T) {
	file := t.TempDir() + "/api.token"
	secret, err := deviceToken(file, 8080, true)
	if err != nil {
		t.Fatal(err)
	}
	if second, e := deviceToken(file, 8080, true); e != nil || second != secret {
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
