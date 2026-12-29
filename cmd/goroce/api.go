package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/luscis/goroce/internal/tokenfile"
)

//go:embed api.txt
var apiCatalog string

//go:generate python3 ../../sdk/python/generate.py

type apiOperation struct {
	name, method, path       string
	jsonBody, binary, stream bool
}

func apiOperations() []apiOperation {
	var ops []apiOperation
	for _, line := range strings.Split(strings.TrimSpace(apiCatalog), "\n") {
		f := strings.Fields(line)
		op := apiOperation{name: f[0], method: f[1], path: f[2]}
		for _, kind := range f[3:] {
			switch kind {
			case "json":
				op.jsonBody = true
			case "binary":
				op.binary = true
			case "stream":
				op.stream = true
			default:
				panic("bad API catalog entry: " + line)
			}
		}
		ops = append(ops, op)
	}
	return ops
}

func (op apiOperation) route(args []string) (string, error) {
	path := op.path
	if strings.Contains(path, "{") {
		if len(args) != 1 || args[0] == "" || args[0] == "." || args[0] == ".." || strings.ContainsAny(args[0], "/\\\r\n") {
			return "", fmt.Errorf("expected one path argument for %s", path)
		}
		if strings.Contains(path, "{id}") {
			if id, err := strconv.ParseInt(args[0], 10, 64); err != nil || id < 1 {
				return "", errors.New("expected a positive ID")
			}
		}
		path = strings.Replace(path, "{id}", args[0], 1)
		path = strings.Replace(path, "{name}", url.PathEscape(args[0]), 1)
	} else if len(args) > 0 {
		return "", fmt.Errorf("unexpected path argument for %s", path)
	}
	return "/api/v1" + path, nil
}

func apiCommand(fs *flag.FlagSet, args []string) error {
	base := fs.String("url", "", "Controller origin (GOROCE_URL or http://127.0.0.1:8080)")
	tokenPath := fs.String("token-file", "", "Private bearer token file (or GOROCE_TOKEN_FILE)")
	session := fs.Bool("session", false, "Use a session key instead of a bearer token")
	ca := fs.String("ca", "", "Trusted controller certificate or CA bundle (PEM)")
	file := fs.String("file", "", "JSON request file, or - for stdin")
	out := fs.String("out", "", "New private output file, or - for stdout (required for downloads)")
	timeout := fs.Duration("timeout", 0, "Overall timeout (0 uses 60s or no deadline for streams)")
	query := url.Values{}
	fs.Func("q", "Query parameter KEY=VALUE (repeatable)", func(pair string) error {
		k, v, ok := strings.Cut(pair, "=")
		if !ok || k == "" {
			return errors.New("expected KEY=VALUE")
		}
		query.Add(k, v)
		return nil
	})
	// Allow both 'api -url ... scan-device 1' and 'api scan-device 1 -url ...'.
	var positional []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return err
		}
		args = fs.Args()
		if len(args) == 0 {
			break
		}
		positional = append(positional, args[0])
		args = args[1:]
	}
	if len(positional) == 0 || len(positional) == 1 && positional[0] == "list" {
		fmt.Println("Operation               Method Path relative to /api/v1      Format")
		fmt.Print(apiCatalog)
		return nil
	}
	var op apiOperation
	for _, candidate := range apiOperations() {
		if candidate.name == positional[0] {
			op = candidate
			break
		}
	}
	if op.name == "" {
		return errors.New("unknown operation. Run goroce api list")
	}
	path, err := op.route(positional[1:])
	if err != nil {
		return err
	}
	if op.jsonBody != (*file != "") {
		return errors.New("provide -file FILE or -file - only for operations marked json")
	}
	if op.binary && *out == "" {
		return errors.New("specify -out FILE or -out - for binary downloads")
	}
	if *timeout < 0 {
		return errors.New("timeout must be positive")
	}
	if *base == "" {
		*base = os.Getenv("GOROCE_URL")
	}
	if *base == "" {
		*base = "http://127.0.0.1:8080"
	}
	u, err := url.Parse(*base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Path != "" && u.Path != "/" {
		return errors.New("expected a controller origin without a path, credentials or query")
	}
	local := net.ParseIP(u.Hostname()).IsLoopback() || u.Hostname() == "localhost"
	if u.Scheme != "https" && !(u.Scheme == "http" && local) {
		return errors.New("use HTTPS for remote controllers")
	}
	port := 80
	if u.Scheme == "https" {
		port = 443
	}
	if u.Port() != "" {
		port, err = strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 {
			return errors.New("invalid port")
		}
	}
	join := op.path == "/join" || strings.HasPrefix(op.path, "/join/")
	if join && u.Scheme != "https" {
		return errors.New("node registration requires HTTPS")
	}
	if *tokenPath == "" {
		*tokenPath = os.Getenv("GOROCE_TOKEN_FILE")
	}
	token := os.Getenv("GOROCE_TOKEN")
	if *tokenPath != "" || token == "" {
		if *tokenPath == "" && (!local || join || *session || op.path == "/lab") {
			return errors.New("provide an explicit -token-file or GOROCE_TOKEN")
		}
		token, err = tokenfile.Load(*tokenPath, port, false)
		if err != nil {
			return err
		}
	}
	scheme := "Bearer "
	if *session {
		scheme = "Session "
	}
	var payload []byte
	if *file != "" {
		if *file == "-" {
			payload, err = io.ReadAll(os.Stdin)
		} else {
			payload, err = os.ReadFile(*file)
		}
		if err != nil {
			return err
		}
		if !json.Valid(payload) {
			return errors.New("invalid JSON request")
		}
	}
	if *timeout == 0 && !op.stream {
		*timeout = time.Minute
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	if op.stream {
		transport.ResponseHeaderTimeout = 30 * time.Second
		transport.DisableCompression = true
	}
	if *ca != "" {
		pem, err := os.ReadFile(*ca)
		if err != nil {
			return err
		}
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM(pem) {
			return errors.New("invalid CA certificate")
		}
		transport.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	}
	defer transport.CloseIdleConnections()
	client := http.Client{Transport: transport, Timeout: *timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	endpoint := strings.TrimSuffix(u.String(), "/") + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(context.Background(), op.method, endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", scheme+token)
	req.Header.Set("X-GoRoCE-Client", "cli")
	if op.jsonBody {
		req.Header.Set("Content-Type", "application/json")
	}
	if op.stream {
		req.Header.Set("Accept", "text/event-stream")
	}
	dst := os.Stdout
	if *out != "" && *out != "-" {
		f, err := os.OpenFile(*out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		dst = f
	}
	err = sendAPI(&client, req, dst)
	if dst != os.Stdout {
		if closeErr := dst.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			os.Remove(*out)
		}
	}
	return err
}

func sendAPI(client *http.Client, req *http.Request, dst io.Writer) error {
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		extra := ""
		if review := resp.Header.Get("X-GoRoCE-Host-Key"); review != "" {
			extra = "\nSSH host key: " + review
		}
		return fmt.Errorf("HTTP %d: %s%s", resp.StatusCode, strings.TrimSpace(string(msg)), extra)
	}
	_, err = io.Copy(dst, resp.Body)
	return err
}
