package main

import (
	"database/sql"
	"html"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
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
	t.Setenv("GOROCE_TOKEN_FILE", "")
	cfg, err := loginInstructions("", 8080, "darwin", "", "")
	if err != nil {
		t.Fatal(err)
	}
	inv := inventory{db: db, login: cfg}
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
	for _, route := range []string{"devices", "devices/1/ports", "topology", "performance", "performance/stream", "performance/congestion", "changes", "events", "events?type=congestion", "audit", "operations", "network", "qos", "tokens", "credentials", "session"} {
		call("GET", "/api/v1/"+route, "", "", nil, 401)
	}
	call("HEAD", "/api/v1/devices", "", "", nil, 401)
	call("GET", "/dashboard.js", "", "", nil, 401)
	for _, path := range []string{"/goroce.svg", "/goroce-mark.svg"} {
		image := call("GET", path, "", "", nil, 200)
		if !strings.HasPrefix(image.Header().Get("Content-Type"), "image/svg+xml") ||
			!strings.Contains(image.Body.String(), "@keyframes") || !strings.Contains(image.Body.String(), "prefers-reduced-motion") {
			t.Fatalf("missing animated brand asset %s", path)
		}
	}
	login := call("GET", "/login?next=https%3A%2F%2Foutside.example%2F", "", "", nil, 200).Body.String()
	if !strings.Contains(login, `src="/goroce.svg#login"`) {
		t.Fatal("login animation missing")
	}
	if strings.Contains(login, "outside.example") || strings.Contains(login, "sender-01") || !strings.Contains(login, "8080.token") || !strings.Contains(login, "pbcopy") || !strings.Contains(login, "token reset -token-file") {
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
	console := call("GET", "/performance", "", "", c, 200).Body.String()
	if strings.Contains(console, `id="startup"`) || strings.Contains(console, `src="/goroce`) {
		t.Fatal("logged-in console must skip the brand animation")
	}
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

func TestDeploymentTokenInstructions(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "")
	abs, err := filepath.Abs("relative file.token")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, file, env, addr, ssh, arg string
	}{
		{"tunnel", "", "", "", "", `"$HOME/.config/GoRoCE/18082.token"`},
		{"service environment", "", "/run/private/ctrl.token", "192.0.2.1:8082", "", "/run/private/ctrl.token"},
		{"relative path", "relative file.token", "", "", "", "'" + abs + "'"},
		{"HTTPS with SSH", "/opt/lab/device.token", "/ignore", "192.0.2.1:8082", "ops@lab", "/opt/lab/device.token"},
		{"tunnel with SSH", "/opt/lab/device.token", "", "", "ops@lab", "/opt/lab/device.token"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GOROCE_TOKEN_FILE", tc.env)
			c, err := loginInstructions(tc.file, 18082, "linux", tc.addr, tc.ssh)
			if err != nil {
				t.Fatal(err)
			}
			for _, base := range []string{"http://127.0.0.1:8082", "https://192.0.2.1:8082"} {
				w := httptest.NewRecorder()
				r := httptest.NewRequest("GET", base+"/login", nil)
				r.Header.Set("X-Forwarded-Host", "untrusted.test")
				c.page(w, r)
				page := html.UnescapeString(w.Body.String())
				if !strings.Contains(page, "<code>cat "+tc.arg+"</code>") || !strings.Contains(page, "token reset -token-file "+tc.arg+"</code>") {
					t.Errorf("wrong commands for %s: %+v", base, c)
				}
				for _, unwanted := range []string{"untrusted.test", "$GOROCE_TOKEN_FILE", "/ignore", "/8082.token"} {
					if strings.Contains(page, unwanted) {
						t.Errorf("unexpected %q in login page", unwanted)
					}
				}
				if strings.Contains(page, "ssh ops@lab 'cat /opt/lab/device.token'") != (tc.ssh != "") || strings.Contains(page, "<strong>192.0.2.1</strong>") != (tc.addr != "") {
					t.Error("incorrect deployment information")
				}
			}
		})
	}
}

func TestTokenCommandQuoting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a ' $(echo wrong) $USER & <x>.token")
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := loginInstructions(path, 8080, "linux", "", "ops@lab")
	if err != nil {
		t.Fatal(err)
	}
	// Emulate SSH's second shell without connecting to a host.
	for _, script := range []string{c.Read, `ssh() { test "$1" = ops@lab && test "$#" = 2 && sh -c "$2"; }; ` + c.SSH} {
		out, err := exec.Command("sh", "-c", script).Output()
		if err != nil || string(out) != "fixture" {
			t.Fatalf("bad quoting: %s: %v", script, err)
		}
	}
	for _, dest := range []string{"-oProxyCommand=bad", "root@-oBad", "a b", "a;id", "a\nb"} {
		if _, err := loginInstructions(path, 8080, "linux", "", dest); err == nil {
			t.Errorf("accepted %q", dest)
		}
	}
	if c, err := loginInstructions("bad\nname", 8080, "linux", "", "ops@lab"); err != nil || c.Read != "" || c.SSH != "" || c.Reset != "" {
		t.Error("unsafe path in commands")
	}
}
