package controller

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/luscis/goroce/internal/driver"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func TestCLIRecorder(t *testing.T) {
	for _, tc := range []struct{ prompt, input, want string }{
		{"\x1b[32mops@host:~$ \x1b[0m", "iX\x7fp addr\r\n", "ip addr"},
		{"[leaf-GigabitEthernet0/0/1]", "discard\x15display this\r", "display this"},
		{"leaf (config) # ", "show version\n", "show version"},
		{"Password: ", "never-record-me\r", ""},
		{"ops@node:~$ ", "df -h\r", "df -h"},
		{"ops@node:~$ ", "\x1b[200~systemctl -a | grep roce-cher\x1b[201~\r", "systemctl -a | grep roce-cher"},
		{"ops@node:~$ ", "\x1b[200~echo password=private\x1b[201~\r", hiddenCLI},
		{"<leaf>", "local-user admin password simple example\r", hiddenCLI},
		{"# ", "curl -H 'Authorization: Bearer abc'\r", hiddenCLI},
		{"# ", "\x1b[A\r", hiddenCLI},
		{"# ", strings.Repeat("x", maxCLI+1) + "\r", hiddenCLI},
		{"$ ", "aborted\x03", ""},
	} {
		var c cliRecorder
		for _, b := range []byte(tc.prompt) {
			c.output([]byte{b})
		}
		var got []string
		for _, b := range []byte(tc.input) {
			got = append(got, c.input([]byte{b})...)
		}
		if strings.Join(got, "|") != tc.want {
			t.Errorf("prompt %q got %q want %q", tc.prompt, got, tc.want)
		}
	}
}

func TestCLIBashHistory(t *testing.T) {
	const prompt = "\x1b[?2004h[ops@node-15-1 ~]$ "
	const first = "systemctl -a | grep roce-cher"
	const second = "systemctl status roce-checker"
	var c cliRecorder
	c.output([]byte(prompt))
	c.input([]byte("\x1b[A"))
	c.output([]byte(second))
	c.input([]byte("\x1b[A"))
	// Readline keeps the common prefix and rewrites the suffix in place.
	for _, b := range []byte(strings.Repeat("\b", 19) + "-a | grep roce-cher") {
		c.output([]byte{b})
	}
	if got := c.input([]byte("\r")); len(got) != 1 || got[0] != first {
		t.Fatalf("first submission: %q", got)
	}
	c.output([]byte("\r\n" + prompt))
	if got := c.input([]byte(second + "\r")); len(got) != 1 || got[0] != second {
		t.Fatalf("second submission: %q", got)
	}
}

func TestCLIBashHistoryDifferentLengths(t *testing.T) {
	const status = "systemctl status roce-checker"
	// Readline reuses the shared prefix. ICH and DCH adjust the display
	// width at the cursor before the replacement text arrives.
	for _, tc := range []struct{ name, edit, suffix string }{
		{"insert", "\x1b[3@", "-a | grep roce-checker"},
		{"delete", "\x1b[2P", "-a|grep roce-cher"},
		{"one", "\x1b[P", "-a |grep roce-cher"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var c cliRecorder
			c.output([]byte("\r\n\x1b[?2004h[ops@node ~]$ "))
			c.input([]byte("\x1b[A"))
			c.output([]byte(status))
			c.input([]byte("\x1b[A"))
			for _, b := range []byte(strings.Repeat("\b", 19) + tc.edit + tc.suffix) {
				c.output([]byte{b})
			}
			if got := c.input([]byte("\r")); len(got) != 1 || got[0] != "systemctl "+tc.suffix {
				t.Fatalf("up twice: %q", got)
			}
			c.output([]byte("\r\n\x1b[?2004h[ops@node ~]$ "))
			c.input([]byte("\x1b[A"))
			c.output([]byte(status))
			if got := c.input([]byte("\r")); len(got) != 1 || got[0] != status {
				t.Fatalf("next submission: %q", got)
			}
		})
	}
}

func TestCLIReverseSearch(t *testing.T) {
	const prompt = "[root@node001 ~]#"
	const search = "(reverse-i-search)\x60"
	var c cliRecorder
	c.output([]byte("\x1b[?2004h" + prompt))
	c.input([]byte{18})
	c.output([]byte("\r" + search + "': "))
	// Readline highlights the matching letters and returns to their start.
	c.input([]byte("g"))
	c.output([]byte("\b\b\bg': systemctl -a | \x1b[7mg\x1b[27mrep roce-cher" + strings.Repeat("\b", 14)))
	for n, key := range []string{"r", "e", "p"} {
		c.input([]byte(key))
		c.output([]byte(strings.Repeat("\b", 18) + "\x1b[1@" + key + "': systemctl -a | \x1b[7m" + "grep"[:n+2] + "\x1b[27m" + strings.Repeat("\b", n+2)))
	}
	if got := c.input([]byte("\r")); len(got) != 1 || got[0] != "systemctl -a | grep roce-cher" {
		t.Fatal(got)
	}
	// Repeated Ctrl-R can rewrite the middle and leave a shared suffix.
	c.output([]byte("\r\n" + prompt))
	c.input([]byte("\x12sys"))
	c.output([]byte("\r" + search + "sys': systemctl status roce-checker" + strings.Repeat("\b", 29)))
	c.input([]byte("\x12"))
	c.output([]byte("\x1b[7msys\x1b[27mtemctl -a | grep roce-ch\r" + search + "sys': "))
	if got := c.input([]byte("\r")); len(got) != 1 || got[0] != "systemctl -a | grep roce-cher" {
		t.Fatal(got)
	}
	for _, tc := range []struct{ screen, want string }{
		{search + "status': systemctl status roce-checker", "systemctl status roce-checker"},
		{search + "token': echo token=private", hiddenCLI},
		{"(failed reverse-i-search)\x60absent': pwd", hiddenCLI},
		{search + "absent': ", hiddenCLI},
		{search + "x': " + strings.Repeat("x", maxCLI+1), hiddenCLI},
		{"Password: ", hiddenCLI},
	} {
		c.output([]byte("\r\n" + prompt))
		c.input([]byte("\x12status"))
		c.output([]byte("\r" + tc.screen + "\x1b[K"))
		if got := c.input([]byte("\r")); len(got) != 1 || got[0] != tc.want {
			t.Fatal(got)
		}
	}
	c.output([]byte("\r\n" + prompt))
	c.input([]byte("\x12private"))
	c.output([]byte("\r" + search + "private': echo private"))
	if got := c.input([]byte("\x07\r")); len(got) != 0 {
		t.Fatal("canceled search recorded")
	}
}

func TestCLIReadlineRedraw(t *testing.T) {
	for _, tc := range []struct{ name, echo, suffix, want string }{
		{"bell", "systemctl -a | grep roce\a", "-cher", "systemctl -a | grep roce-cher"},
		{"erase", "ls -la\b\b\b\b\x1b[K", "", "ls"},
		{"multiple", "ls\b\bip\b\bdf", " -h", "df -h"},
		{"partial", "ls -la\b\b", "", hiddenCLI},
		{"past-prompt", "x\b\bdate", "", hiddenCLI},
		{"unknown-cursor", "ls\x1b[2Ddf", "", hiddenCLI},
		{"oversize-insert", "ls\x1b[99999999999999999999@df", "", hiddenCLI},
		{"delete-outside-line", "ls\b\x1b[2P", "", hiddenCLI},
		{"secret-after-insert", "echo xxxx\b\b\b\b\x1b[9@token=private", "", hiddenCLI},
		{"secret", "echo xxxx\b\b\b\btoken=private", "", hiddenCLI},
		{"unknown-width", "界\bX", "", hiddenCLI},
		{"no-echo", "\a", "", hiddenCLI},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var c cliRecorder
			c.output([]byte("ops@node:~$ "))
			c.input([]byte("\t"))
			c.output([]byte(tc.echo))
			if got := c.input([]byte(tc.suffix + "\r")); len(got) != 1 || got[0] != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCLIComwareEcho(t *testing.T) {
	var c cliRecorder
	c.output([]byte("\r\r\n\x00<MSR3640>"))
	c.input([]byte("dis\t"))
	c.output([]byte("dis\r\r\n<MSR3640>display "))
	c.input([]byte("clock"))
	c.output([]byte("clock"))
	if got := c.input([]byte("\r")); len(got) != 1 || got[0] != "display clock" {
		t.Fatal(got)
	}
	c.output([]byte("\r\r\n<MSR3640>"))
	c.input([]byte("dis\t"))
	c.output([]byte("dis\r\r\n<MSR3640>display "))
	if got := c.input([]byte("version\r")); len(got) != 1 || got[0] != "display version" {
		t.Fatal(got)
	}
	c.output([]byte("\r\n<MSR3640>"))
	c.input([]byte("\x1b[A"))
	c.output([]byte("display version"))
	c.input([]byte("\x1b[A"))
	c.output([]byte("\r<MSR3640>display clock"))
	if got := c.input([]byte("\r")); len(got) != 1 || got[0] != "display clock" {
		t.Fatal(got)
	}
	for _, line := range []string{"display clock", "display clock", "password leaked"} {
		c.output([]byte("\r\r\n<MSR3640>"))
		c.input([]byte("\x1b[A"))
		c.output([]byte(line))
		want := line
		if strings.HasPrefix(line, "password") {
			want = hiddenCLI
		}
		if got := c.input([]byte("\r")); len(got) != 1 || got[0] != want {
			t.Fatal(got)
		}
	}
}

func TestCLIRecorderPaste(t *testing.T) {
	var c cliRecorder
	c.output([]byte("ops@node:~$ "))
	if got := c.input([]byte("\x1b[200~ip link show\x1b[201~")); len(got) != 0 {
		t.Fatal("paste submitted without Enter")
	}
	if got := c.input([]byte("\r")); len(got) != 1 || got[0] != "ip link show" {
		t.Fatal(got)
	}
	c.output([]byte("ops@node:~$ "))
	if got := c.input([]byte("sudo -s\rprivate-login\r")); len(got) != 2 || got[0] != "sudo -s" || got[1] != hiddenCLI {
		t.Fatal("unprompted input not protected")
	}
	c.output([]byte("ops@node:~$ "))
	if got := c.input([]byte("echo gr1.1234567890." + strings.Repeat("a", 43) + "\r")); len(got) != 1 || got[0] != hiddenCLI {
		t.Fatal("unmasked token")
	}
}

func terminalLogin(t *testing.T, h http.Handler, token string) string {
	t.Helper()
	var who identity
	qosCall(t, h, "POST", "session", token, nil, 200, &who)
	return "Session " + who.Session
}

func terminalSocket(t *testing.T, base, auth string, req terminalRequest) *websocket.Conn {
	t.Helper()
	headers := http.Header{"Origin": {base}, "Authorization": {auth}}
	ws, _, err := websocket.DefaultDialer.Dial("ws"+base[4:]+"/console/devices/1", headers)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.Close() })
	ws.SetReadDeadline(time.Now().Add(10 * time.Second))
	req.Cols, req.Rows = 110, 37
	if err := ws.WriteJSON(req); err != nil {
		t.Fatal(err)
	}
	var result struct{ Session string }
	if err := ws.ReadJSON(&result); err != nil || result.Session == "" {
		t.Fatal("terminal setup", err)
	}
	return ws
}

func terminalRead(t *testing.T, ws *websocket.Conn, want string) {
	t.Helper()
	var got string
	for len(got) < len(want) {
		kind, data, err := ws.ReadMessage()
		if err != nil || kind != websocket.BinaryMessage {
			t.Fatalf("reading %q: %v", want, err)
		}
		got += string(data)
	}
	if got != want {
		t.Fatalf("received %q, want %q", got, want)
	}
}

func TestTerminalPermissionAndTelnet(t *testing.T) {
	i, h := testController(t)
	srv := httptest.NewServer(h)
	defer srv.Close()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	var profile struct{ ID int64 }
	qosCall(t, h, "POST", "credentials", scenarioToken, credentialInput{Name: "switch", User: "reader", Kind: "password", Secret: "vault-password"}, 201, &profile)
	qosCall(t, h, "POST", "devices", scenarioToken, deviceInput{Name: "leaf-a0", Driver: driver.H3CComware, Target: listener.Addr().String(), CredentialID: profile.ID, AccessMethod: accessTelnet}, 200, nil)
	issue := func(perms ...string) accessKey {
		var key accessKey
		qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "ops", "Days": 2, "Permissions": perms}, 201, &key)
		return key
	}
	console := issue("console")
	login := terminalLogin(t, h, console.Token)
	other := terminalLogin(t, h, issue("devices", "scan", "credentials", "apply", "audit").Token)
	qosCall(t, h, "GET", "operations", console.Token, nil, 403, nil)
	qosCall(t, h, "GET", "credentials", console.Token, nil, 403, nil)
	for _, deny := range []struct{ origin, auth string }{
		{srv.URL, other}, {"https://wrong.invalid", login}, {"", login}, {srv.URL, "Bearer " + console.Token},
	} {
		header := http.Header{"Origin": {deny.origin}, "Authorization": {deny.auth}}
		ws, r, err := websocket.DefaultDialer.Dial("ws"+srv.URL[4:]+"/console/devices/1", header)
		if err == nil {
			ws.Close()
			t.Fatal("unexpected terminal upgrade")
		}
		if r == nil || r.StatusCode != 403 {
			t.Fatal(r, err)
		}
		r.Body.Close()
	}
	if _, err = i.terminalTarget(context.Background(), 1, terminalRequest{Protocol: "telnet"}); err == nil {
		t.Fatal("missing plaintext confirmation")
	}
	if d, err := i.terminalTarget(context.Background(), 1, terminalRequest{Protocol: "ssh"}); err != nil || d.address != "127.0.0.1:22" {
		t.Fatal(d.address, err)
	}
	ws := terminalSocket(t, srv.URL, login, terminalRequest{Protocol: "telnet", ConfirmPlaintext: true})
	peer, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	peer.SetDeadline(time.Now().Add(10 * time.Second))
	peer.Write([]byte{255, 251, 1})
	io.WriteString(peer, "Username: ")
	terminalRead(t, ws, "Username: ")
	var option [3]byte
	if _, err := io.ReadFull(peer, option[:]); err != nil || option != [3]byte{255, 253, 1} {
		t.Fatal(option, err)
	}
	r := bufio.NewReader(peer)
	for _, step := range []struct{ in, out string }{
		{"ops", "\r\nPassword: "}, {"private-login", "\r\n<leaf>"}, {"display interface", "\r\nprivate-output\r\n<leaf>"},
	} {
		for _, data := range []string{step.in, "\r"} {
			if err := ws.WriteMessage(websocket.BinaryMessage, []byte(data)); err != nil {
				t.Fatal(err)
			}
		}
		if s, err := r.ReadString('\n'); err != nil || s != step.in+"\r\n" {
			t.Fatal("Telnet input mismatch", err)
		}
		io.WriteString(peer, step.out)
		terminalRead(t, ws, step.out)
	}
	var audit struct{ Items []operation }
	qosCall(t, h, "GET", "operations?group=console", scenarioToken, nil, 200, &audit)
	if len(audit.Items) != 1 || audit.Items[0].Action != "console.session" || audit.Items[0].CommandCount != 1 || !strings.Contains(audit.Items[0].Actor, "ops") || audit.Items[0].Status != 202 {
		t.Fatal("incorrect CLI session", audit)
	}
	path := fmt.Sprintf("operations?console=%d", audit.Items[0].ID)
	qosCall(t, h, "GET", path, console.Token, nil, 403, nil)
	var history commandPage
	qosCall(t, h, "GET", path, scenarioToken, nil, 200, &history)
	if len(history.Items) != 1 || history.Items[0].Line != "display interface" || strings.Contains(fmt.Sprint(history.Items), "private-") {
		t.Fatal("incorrect CLI audit")
	}
	qosCall(t, h, "PATCH", fmt.Sprintf("tokens/%d", console.ID), scenarioToken, map[string]any{"Permissions": []string{"scan"}}, 204, nil)
	if _, _, err := ws.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseAbnormalClosure, websocket.ClosePolicyViolation) {
		t.Fatal("socket remained active")
	}
	if _, err := r.ReadByte(); err != io.EOF {
		t.Fatalf("peer not disconnected after permission removal: %v", err)
	}
}

func TestConsoleHistory(t *testing.T) {
	i, h := testController(t)
	const target = "CLI-26d49f2065b657d9 · core-15-2 #59 · SSH 10.10.100.2:22"
	// Older releases persisted separate events. Preserve the underlying rows.
	for _, e := range []struct{ action, detail string }{{"open", ""}, {"command", " · display clock"}, {"command", " · [redacted]"}, {"close", " · 2s"}} {
		if _, err := i.db.Exec("INSERT INTO operations(at,actor,action,target,status) VALUES(1,'ops',?,?,200)", "console."+e.action, target+e.detail); err != nil {
			t.Fatal(err)
		}
	}
	a := terminalAudit{db: i.db, actor: "ops", channel: "web", target: "CLI-ffffffffffffffff · core-15-2 #59"}
	if err := a.begin(202); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("operations?console=%d", a.id)
	var live commandPage
	qosCall(t, h, "GET", path, scenarioToken, nil, 200, &live)
	if live.Status != 202 || live.Target != a.target || len(live.Items) != 0 {
		t.Fatal(live)
	}
	if err := a.commands(strings.Fields(strings.Repeat("display-clock ", 201))); err != nil {
		t.Fatal(err)
	}
	a.finish(200, 2*time.Second)
	var list struct {
		Items  []operation
		Before int64
	}
	qosCall(t, h, "GET", "operations?group=console&q=clock&limit=1", scenarioToken, nil, 200, &list)
	if len(list.Items) != 1 || list.Items[0].CommandCount != 201 || list.Items[0].ID != a.id || list.Before != a.id || list.Items[0].Status != 200 {
		t.Fatal(list)
	}
	qosCall(t, h, "GET", fmt.Sprintf("operations?group=console&before=%d", list.Before), scenarioToken, nil, 200, &list)
	if len(list.Items) != 1 || list.Items[0].CommandCount != 2 || list.Items[0].Target != target {
		t.Fatal(list)
	}
	var page commandPage
	qosCall(t, h, "GET", fmt.Sprintf("operations?console=%d", list.Items[0].ID), scenarioToken, nil, 200, &page)
	if len(page.Items) != 2 || page.Items[0].Line != "display clock" || page.Items[1].Line != hiddenCLI {
		t.Fatal(page)
	}
	qosCall(t, h, "GET", path, scenarioToken, nil, 200, &page)
	if len(page.Items) != 200 || page.After == 0 || page.Status != 200 || page.CommandCount != 201 || page.Target != a.target+" · 2s" {
		t.Fatal(len(page.Items), page.After)
	}
	qosCall(t, h, "GET", fmt.Sprintf("%s&after=%d", path, page.After), scenarioToken, nil, 200, &page)
	if len(page.Items) != 1 || page.After != 0 {
		t.Fatal(page)
	}
	qosCall(t, h, "GET", "operations?console=x", scenarioToken, nil, 400, nil)
	qosCall(t, h, "GET", "operations?console=1&after=-1", scenarioToken, nil, 400, nil)
}

func TestTerminalAuditFailure(t *testing.T) {
	i, h := testController(t)
	srv := httptest.NewServer(h)
	defer srv.Close()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	_, err = i.db.Exec(`INSERT INTO devices(id,name,driver,target,access_method) VALUES(1,'leaf','fakenos',?,'telnet');
 CREATE TRIGGER fail_audit BEFORE INSERT ON console_commands
 BEGIN SELECT RAISE(ABORT,'audit unavailable'); END`, listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	ws := terminalSocket(t, srv.URL, terminalLogin(t, h, scenarioToken), terminalRequest{Protocol: "telnet", ConfirmPlaintext: true})
	peer, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	peer.SetDeadline(time.Now().Add(5 * time.Second))
	io.WriteString(peer, "leaf# ")
	terminalRead(t, ws, "leaf# ")
	if err := ws.WriteMessage(websocket.BinaryMessage, []byte("show version\r")); err != nil {
		t.Fatal(err)
	}
	if _, err := bufio.NewReader(peer).ReadByte(); err != io.EOF {
		t.Fatalf("expected disconnect before unaudited submission, got %v", err)
	}
}

func TestTerminalSSH(t *testing.T) {
	const searchEcho = "\r(reverse-i-search)\x60grep': systemctl -a | grep roce-cher"
	i, h := testController(t)
	srv := httptest.NewServer(h)
	defer srv.Close()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	host, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	target := listener.Addr().String()
	file := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(file, []byte(knownhosts.Line([]string{target}, host.PublicKey())+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOROCE_SSH_KNOWN_HOSTS", file)
	config := &ssh.ServerConfig{PasswordCallback: func(m ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
		if m.User() != "reader" || string(pass) != "test-only" {
			return nil, fmt.Errorf("wrong credentials")
		}
		return nil, nil
	}}
	config.PublicKeyCallback = func(m ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if m.User() != "collector" || !bytes.Equal(key.Marshal(), i.signer.PublicKey().Marshal()) {
			return nil, fmt.Errorf("wrong controller identity")
		}
		return nil, nil
	}
	config.AddHostKey(host)
	serve := func(denyPTY bool) {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(8 * time.Second))
		c, chs, reqs, err := ssh.NewServerConn(conn, config)
		if err != nil {
			return
		}
		defer c.Close()
		go ssh.DiscardRequests(reqs)
		incoming, ok := <-chs
		if !ok {
			return
		}
		ch, requests, err := incoming.Accept()
		if err != nil {
			return
		}
		defer ch.Close()
		for req := range requests {
			switch req.Type {
			case "pty-req":
				if denyPTY {
					req.Reply(false, nil)
					continue
				}
				var p struct {
					Term             string
					Cols, Rows, X, Y uint32
					Modes            string
				}
				if ssh.Unmarshal(req.Payload, &p) != nil || p.Cols != 110 || p.Rows != 37 {
					return
				}
				req.Reply(true, nil)
			case "shell":
				req.Reply(true, nil)
				io.WriteString(ch, "ops@node:~$ ")
			case "window-change":
				var size struct{ Cols, Rows, X, Y uint32 }
				if ssh.Unmarshal(req.Payload, &size) != nil || size.Cols != 132 || size.Rows != 52 {
					return
				}
				reader := bufio.NewReader(ch)
				cmd, err := reader.ReadString('\r')
				if err != nil || cmd != "ip link\r" {
					return
				}
				io.WriteString(ch, "ok\r\nops@node:~$ ")
				search := make([]byte, len("\x12grep"))
				if _, err := io.ReadFull(reader, search); err != nil || string(search) != "\x12grep" {
					return
				}
				// Enter must wait for the remote shell to select a line.
				time.Sleep(20 * time.Millisecond)
				io.WriteString(ch, searchEcho)
				if enter, err := reader.ReadByte(); err != nil || enter != '\r' {
					return
				}
				io.WriteString(ch, "\r\nops@node:~$ ")
				// Close as soon as the last command arrives, without echoing it.
				if last, err := reader.ReadString('\r'); err != nil || last != "exit\r" {
					t.Errorf("missing final SSH command: %v", err)
				}
				return
			}
		}
	}
	var profile struct{ ID int64 }
	qosCall(t, h, "POST", "credentials", scenarioToken, credentialInput{Name: "reader", User: "reader", Kind: "password", Secret: "test-only"}, 201, &profile)
	qosCall(t, h, "POST", "devices", scenarioToken, deviceInput{Name: "node-01", Driver: driver.LinuxSSH, Target: target, CredentialID: profile.ID}, 200, nil)
	if _, err := i.terminalTarget(context.Background(), 1, terminalRequest{Protocol: "telnet", ConfirmPlaintext: true}); err == nil {
		t.Fatal("server allowed Telnet")
	}
	login := terminalLogin(t, h, scenarioToken)
	expectFailure := func(req terminalRequest, reason string) {
		t.Helper()
		denied, _, err := websocket.DefaultDialer.Dial("ws"+srv.URL[4:]+"/console/devices/1", http.Header{"Origin": {srv.URL}, "Authorization": {login}})
		if err != nil {
			t.Fatal(err)
		}
		defer denied.Close()
		denied.SetReadDeadline(time.Now().Add(5 * time.Second))
		req.terminalSize = terminalSize{110, 37}
		if err := denied.WriteJSON(req); err != nil {
			t.Fatal(err)
		}
		if _, _, err := denied.ReadMessage(); !websocket.IsCloseError(err, 4000) || err.(*websocket.CloseError).Text != reason {
			t.Fatalf("expected %s, got %v", reason, err)
		}
	}
	controller := terminalRequest{Protocol: "ssh", UseControllerKey: true}
	expectFailure(controller, "unavailable") // Direct SSH must use its own bound credential.
	go serve(true)
	expectFailure(terminalRequest{Protocol: "ssh"}, "pty")
	for _, mode := range []string{"linux-ssh", "h3c-comware7", "join", "controller"} {
		req := terminalRequest{Protocol: "ssh"}
		switch mode {
		case "h3c-comware7":
			_, err = i.db.Exec("UPDATE devices SET driver=? WHERE id=1", mode)
		case "join":
			_, err = i.db.Exec("UPDATE devices SET driver='linux-ssh', access_method='join' WHERE id=1; DELETE FROM device_credentials; INSERT INTO managed_nodes VALUES(1,'collector',?)", host.PublicKey().Marshal())
			req.User, req.Password = "reader", "test-only"
			t.Setenv("GOROCE_SSH_KNOWN_HOSTS", filepath.Join(t.TempDir(), "missing"))
		case "controller":
			req = controller
			expectFailure(terminalRequest{Protocol: "ssh", UseControllerKey: true, User: "other"}, "unavailable")
			expectFailure(terminalRequest{Protocol: "ssh", UseControllerKey: true, Password: "test-only"}, "unavailable")
			go serve(true)
			expectFailure(req, "pty")
		}
		if err != nil {
			t.Fatal(err)
		}
		go serve(false)
		ws := terminalSocket(t, srv.URL, login, req)
		terminalRead(t, ws, "ops@node:~$ ")
		if err := ws.WriteJSON(terminalSize{132, 52}); err != nil {
			t.Fatal(err)
		}
		if err := ws.WriteMessage(websocket.BinaryMessage, []byte("ip link\r")); err != nil {
			t.Fatal(err)
		}
		terminalRead(t, ws, "ok\r\nops@node:~$ ")
		frames := []string{"\x12grep\r"}
		if mode == "join" {
			frames = []string{"\x12", "grep\r"}
		}
		for _, frame := range frames {
			if err := ws.WriteMessage(websocket.BinaryMessage, []byte(frame)); err != nil {
				t.Fatal(err)
			}
		}
		terminalRead(t, ws, searchEcho+"\r\nops@node:~$ ")
		for _, data := range []string{"exit", "\r"} {
			if err := ws.WriteMessage(websocket.BinaryMessage, []byte(data)); err != nil {
				t.Fatal(err)
			}
		}
		if _, _, err := ws.ReadMessage(); err == nil {
			t.Fatal("expected SSH session to close")
		}
		ws.Close()
		var opID int64
		if err := i.db.QueryRow("SELECT max(id) FROM operations WHERE action='console.session'").Scan(&opID); err != nil {
			t.Fatal(err)
		}
		var commands commandPage
		qosCall(t, h, "GET", fmt.Sprintf("operations?console=%d", opID), scenarioToken, nil, 200, &commands)
		if len(commands.Items) != 3 || commands.Items[0].Line != "ip link" ||
			commands.Items[1].Line != "systemctl -a | grep roce-cher" || commands.Items[2].Line != "exit" {
			t.Fatalf("%s final command missing: %+v", mode, commands)
		}
	}
	if _, err := i.db.Exec("UPDATE managed_nodes SET host_key=? WHERE id=1", i.signer.PublicKey().Marshal()); err != nil {
		t.Fatal(err)
	}
	go serve(false)
	expectFailure(controller, "host-key")
	if _, err := i.db.Exec("DELETE FROM managed_nodes"); err != nil {
		t.Fatal(err)
	}
	expectFailure(controller, "unavailable")
}
