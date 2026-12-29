package main

import (
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Controller patterns are literal even when registered from a table or
// wrapped by multiple routers. Count each HTTP method and path only once.
func TestAPIClientCoverage(t *testing.T) {
	routes := map[string]bool{}
	pattern := regexp.MustCompile(`"(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS) /api/v1/[^"]+"`)
	files, err := filepath.Glob("../../internal/controller/*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range pattern.FindAllString(string(data), -1) {
			routes[strings.Trim(match, "\"")] = true
		}
	}
	sdk, err := os.ReadFile("../../sdk/python/goroce/_operations.py")
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, op := range apiOperations() {
		key := op.method + " /api/v1" + op.path
		if !routes[key] || names[op.name] {
			t.Errorf("unknown or duplicate operation %s %s", op.name, key)
		}
		delete(routes, key)
		names[op.name] = true
		method := strings.ReplaceAll(op.name, "-", "_")
		if !strings.Contains(string(sdk), "def "+method+"(") || !strings.Contains(string(sdk), `"""`+key+`"""`) {
			t.Errorf("missing Python operation %s for %s, run go generate ./cmd/goroce", method, key)
		}
	}
	for route := range routes {
		t.Errorf("missing client operation for %s", route)
	}
}

func TestAPICommand(t *testing.T) {
	t.Setenv("GOROCE_TOKEN_FILE", "")
	t.Setenv("GOROCE_TOKEN", strings.Repeat("a", 43))
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+os.Getenv("GOROCE_TOKEN") || r.Header.Get("X-GoRoCE-Client") != "cli" {
			t.Error("invalid auth")
		}
		switch r.Method + " " + r.URL.Path {
		case "PATCH /api/v1/tokens/2":
			data, _ := io.ReadAll(r.Body)
			if string(data) != `{"Permissions":["scan"]}` || r.Header.Get("Content-Type") != "application/json" || r.URL.RawQuery != "q=a%26b&q=a+b" {
				t.Errorf("invalid request %s %q", data, r.URL.RawQuery)
			}
			io.WriteString(w, `{"ID":2}`)
		case "GET /api/v1/join/binary":
			w.Write([]byte{0, 1, 255})
		case "GET /api/v1/performance/stream":
			if r.Header.Get("Accept") != "text/event-stream" {
				t.Error("expected SSE")
			}
			io.WriteString(w, "data: {}\n\n")
		case "POST /api/v1/devices/2/scan":
			w.Header().Set("X-GoRoCE-Host-Key", `{"Fingerprint":"SHA256:example"}`)
			http.Error(w, "untrusted", 502)
		case "GET /api/v1/devices":
			http.Redirect(w, r, "/unexpected", 302)
		default:
			t.Error("unexpected request", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	ca := filepath.Join(dir, "ca.pem")
	body := filepath.Join(dir, "input")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(body, []byte(`{"Permissions":["scan"]}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		args       []string
		want, fail string
	}{
		{[]string{"edit-token", "2", "-file", body, "-q", "q=a&b", "-q", "q=a b"}, `{"ID":2}`, ""},
		{[]string{"download-node"}, "\x00\x01\xff", ""},
		{[]string{"stream-performance"}, "data: {}\n\n", ""},
		{[]string{"scan-device", "2"}, "", "SHA256:example"},
		{[]string{"list-devices"}, "", "HTTP 302"},
	} {
		t.Run(tt.args[0], func(t *testing.T) {
			out := filepath.Join(dir, tt.args[0])
			args := append([]string{"api", "-url", server.URL}, tt.args...)
			args = append(args, "-ca", ca, "-out", out)
			err := runCLI(args)
			if tt.fail != "" {
				if err == nil || !strings.Contains(err.Error(), tt.fail) {
					t.Fatal(err)
				}
				if _, e := os.Stat(out); !os.IsNotExist(e) {
					t.Fatal("left an incomplete output file")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(out)
			if err != nil || string(data) != tt.want {
				t.Fatalf("%q %v", data, err)
			}
			if info, err := os.Stat(out); err != nil || info.Mode().Perm() != 0600 {
				t.Fatal("unsafe output permissions")
			}
			if runCLI(args) == nil {
				t.Fatal("overwrote existing file")
			}
		})
	}
}
func TestAPIValidation(t *testing.T) {
	for _, args := range [][]string{{"scan-device", "../3"}, {"scan-device", "0"}, {"list-devices", "-url", "http://example.org"}, {"download-node"}, {"apply-device-qos", "1"}, {"revoke-join-script", "../foo"}} {
		if runCLI(append([]string{"api"}, args...)) == nil {
			t.Error("accepted invalid command", args)
		}
	}
}

// Exercise every named command through flag parsing and HTTP dispatch,
// including role-specific and destructive operations, against an inert server.
func TestAPIDispatch(t *testing.T) {
	t.Setenv("GOROCE_TOKEN_FILE", "")
	t.Setenv("GOROCE_TOKEN", strings.Repeat("x", 43))
	calls := make(chan string, 1)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls <- r.Method + " " + r.URL.RequestURI()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	dir := t.TempDir()
	ca := filepath.Join(dir, "ca.pem")
	data := filepath.Join(dir, "body.json")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(data, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOROCE_URL", server.URL)
	for _, op := range apiOperations() {
		args := []string{"api", op.name, "-ca", ca}
		path := op.path
		if strings.Contains(path, "{id}") {
			args = append(args, "9")
			path = strings.ReplaceAll(path, "{id}", "9")
		}
		if strings.Contains(path, "{name}") {
			args = append(args, "node #1")
			path = strings.ReplaceAll(path, "{name}", "node%20%231")
		}
		if op.jsonBody {
			args = append(args, "-file", data)
		}
		if op.binary {
			args = append(args, "-out", filepath.Join(dir, op.name))
		}
		if err := runCLI(args); err != nil {
			t.Fatalf("%s: %v", op.name, err)
		}
		select {
		case got := <-calls:
			if want := op.method + " /api/v1" + path; got != want {
				t.Errorf("%s: got %q, want %q", op.name, got, want)
			}
		default:
			t.Errorf("%s: missing HTTP request", op.name)
		}
	}
}
