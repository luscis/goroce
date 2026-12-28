package controller

import (
	"bytes"
	"crypto/tls"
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

// Exercise the same TLS listener for login, preflight, download and registration.
func sharedController(t *testing.T) (inventory, http.Handler) {
	t.Helper()
	fixture := httptest.NewTLSServer(http.NotFoundHandler())
	defer fixture.Close()
	web := httptest.NewUnstartedServer(nil)
	web.TLS = fixture.TLS.Clone()
	web.Config.Addr = web.Listener.Addr().String()
	web.Config.TLSConfig = web.TLS
	i, h := testControllerWithHTTPS(t, web.Config, "")
	web.Config.Handler = h
	web.StartTLS()
	t.Cleanup(web.Close)
	if i.reg.info.Controller != web.Config.Addr || !bytes.Equal(i.reg.info.Certificate, web.Certificate().Raw) {
		t.Fatal("join address or certificate differs from the console")
	}
	return i, h
}

func TestJoinListenerSelection(t *testing.T) {
	i, h := sharedController(t)
	base := "https://" + i.httpsAddr
	for _, tc := range []struct {
		url    string
		token  string
		status int
	}{
		{base + "/login", "", 200},
		{base + "/api/v1/join-scripts", "", 401},
		{base + "/api/v1/join-scripts", scenarioToken, 200},
		{base + "/api/v1/join/binary", scenarioToken, 401},
		{"http://127.0.0.1:8080/api/v1/join/binary", scenarioToken, 404},
	} {
		r := httptest.NewRequest("GET", tc.url, nil)
		if r.TLS != nil {
			r.TLS.Version = tls.VersionTLS13
		}
		if tc.token != "" {
			r.Header.Set("Authorization", "Bearer "+tc.token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s got %d want %d", tc.url, w.Code, tc.status)
		}
	}
	fixture := httptest.NewTLSServer(http.NotFoundHandler())
	defer fixture.Close()
	web := &http.Server{Addr: "192.0.2.1:8082", TLSConfig: fixture.TLS}
	same, _ := testControllerWithHTTPS(t, web, web.Addr)
	if same.reg.info.Controller != web.Addr {
		t.Fatal("explicit matching addresses should share HTTPS")
	}
	separate, _ := testControllerWithHTTPS(t, web, "127.0.0.1:0")
	if separate.reg.info.Controller == web.Addr || separate.httpsAddr != web.Addr {
		t.Fatal("explicit separate listener ignored")
	}
}
