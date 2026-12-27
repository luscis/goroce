package main

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBrowserAccess(t *testing.T) {
	p, err := load(filepath.Join(t.TempDir(), "db"), example)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	inv := inventory{db: db, login: loginConfig{Port: 8080, OS: "darwin"}}
	h, err := inv.handler(handler(p), scenarioToken)
	if err != nil {
		t.Fatal(err)
	}
	const base = "http://127.0.0.1:8080"
	call := func(method, path, auth, origin string, cookie *http.Cookie, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, base+path, nil)
		if auth != "" {
			r.Header.Set("Authorization", auth)
		}
		if method == "POST" && path == "/api/v1/session" {
			r.Header.Set("X-GoRoCE-Session", "cookie")
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: got %d want %d", method, path, w.Code, status)
		}
		body := w.Body.String()
		if strings.Contains(body, scenarioToken) || (cookie != nil && strings.Contains(body, cookie.Value)) || (status != 200 && strings.Contains(body, "sender-01")) {
			t.Fatal("unexpected disclosure")
		}
		return w
	}
	for _, page := range []string{"/", "/servers?id=2&tab=diag", "/switches", "/topology", "/performance"} {
		w := call("GET", page, "", "", nil, 303)
		if !strings.HasPrefix(w.Header().Get("Location"), "/login?next=") {
			t.Fatal("login redirect missing")
		}
	}
	for _, route := range []string{"devices", "devices/1/ports", "topology", "performance", "performance/stream", "changes", "events", "audit", "operations", "network", "qos", "tokens", "credentials", "session"} {
		call("GET", "/api/v1/"+route, "", "", nil, 401)
	}
	call("HEAD", "/api/v1/devices", "", "", nil, 401)
	call("GET", "/dashboard.js", "", "", nil, 401)
	login := call("GET", "/login?next=https%3A%2F%2Foutside.example%2F", "", "", nil, 200).Body.String()
	if strings.Contains(login, "outside.example") || strings.Contains(login, "sender-01") || !strings.Contains(login, "8080.token") || !strings.Contains(login, "token reset -port 8080") {
		t.Fatal("unexpected login content")
	}
	auth := "Bearer " + scenarioToken
	call("POST", "/api/v1/session", auth, "http://localhost:8081", nil, 403)
	call("POST", "/api/v1/session", "Bearer wrong", base, nil, 401)
	w := call("POST", "/api/v1/session", auth, base, nil, 200)
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || strings.Contains(w.Body.String(), cookies[0].Value) || cookies[0].Value == scenarioToken {
		t.Fatal("invalid browser session")
	}
	c := cookies[0]
	call("GET", "/performance", "", "", c, 200)
	call("GET", "/api/v1/devices", "Bearer wrong", "", c, 401)
	call("GET", "/api/v1/topology", "", "", c, 200)
	call("POST", "/api/v1/devices/auth", "", "", c, 403)
	call("POST", "/api/v1/devices/auth", "", base, c, 204)
	call("DELETE", "/api/v1/session", "", base, c, 204)
	call("GET", "/api/v1/topology", "", "", c, 401)
	call("GET", "/api/v1/topology", auth, "", nil, 200)
}

func TestLocalTokenReset(t *testing.T) {
	file := filepath.Join(t.TempDir(), "controller.token")
	t.Setenv("GOROCE_TOKEN_FILE", file)
	if err := tokenCommand([]string{"reset", "-port", "8080"}); err != nil {
		t.Fatal(err)
	}
	secret, err := deviceToken("", 8080, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = tokenCommand([]string{"reset", "-token-file", file}); err != nil {
		t.Fatal(err)
	}
	next, err := deviceToken("", 8080, false)
	if err != nil || next == secret {
		t.Fatal("rotation failed")
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("token permissions")
	}
	link := file + ".link"
	if err = os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	if resetToken(link) == nil {
		t.Fatal("replaced symlink")
	}
}

func TestLinuxTokenInstructions(t *testing.T) {
	for _, tc := range []struct {
		custom   bool
		expected string
	}{
		{false, "${XDG_CONFIG_HOME:-$HOME/.config}/GoRoCE/18082.token"},
		{true, "$GOROCE_TOKEN_FILE"},
	} {
		w := httptest.NewRecorder()
		loginConfig{OS: "linux", Port: 18082, Custom: tc.custom}.page(w, httptest.NewRequest("GET", "http://127.0.0.1:8082/login", nil))
		page := w.Body.String()
		if !strings.Contains(page, tc.expected) || strings.Contains(page, "pbcopy") || strings.Contains(page, "/8082.token") {
			t.Error("incorrect Linux controller instructions")
		}
	}
}
