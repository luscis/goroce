package main

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestManagementHTTPS(t *testing.T) {
	if srv, err := managementServer("", "", ""); err != nil || srv != nil {
		t.Fatal("HTTPS should be opt-in")
	}
	for _, addr := range []string{"", "0.0.0.0:8082", "[::]:8082", "localhost:8082", "192.0.2.1:0", "192.0.2.1:8082"} {
		if _, err := managementServer(addr, "console.crt", ""); err == nil {
			t.Fatalf("accepted incomplete listener %q", addr)
		}
	}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const host = "192.0.2.1:8082"
	const base = "https://" + host
	h, err := (inventory{db: db, httpsAddr: host}).handler(http.NotFoundHandler(), scenarioToken)
	if err != nil {
		t.Fatal(err)
	}
	request := func(url, origin string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("POST", url+"/api/v1/session", nil)
		r.Header.Set("Origin", origin)
		r.Header.Set("X-GoRoCE-Session", "cookie")
		r.Header.Set("Authorization", "Bearer "+scenarioToken)
		r.Header.Set("X-Forwarded-Proto", "https")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s from %s: got %d want %d", url, origin, w.Code, want)
		}
		return w
	}
	request("http://"+host, base, 403)
	request("https://localhost:8082", "https://localhost:8082", 403)
	request("https://192.0.2.2:8082", "https://192.0.2.2:8082", 403)
	request(base, "http://"+host, 403)
	request(base, "", 403)
	request(base, "https://192.0.2.1:8083", 403)
	cookies := request(base, base, 200).Result().Cookies()
	if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatal("invalid management session cookie")
	}
	request("http://127.0.0.1:18082", "http://127.0.0.1:18082", 200)
	r := httptest.NewRequest("GET", "https://192.0.2.1/", nil)
	if consoleOrigin(r, "192.0.2.1:443") != "https://192.0.2.1" || consoleOrigin(r, "") != "" {
		t.Fatal("default TLS port origin mismatch")
	}
}
