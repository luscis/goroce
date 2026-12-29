package controller

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/textproto"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/driver"
)

func TestMailSettings(t *testing.T) {
	inv, api := testController(t)
	var key accessKey
	qosCall(t, api, "POST", "tokens", scenarioToken, map[string]any{"Name": "Observer", "Days": 1, "Permissions": []string{"scan", "devices"}}, 201, &key)
	for _, endpoint := range []struct{ method, path string }{{"GET", "mail"}, {"PUT", "mail"}, {"POST", "mail/test"}} {
		qosCall(t, api, endpoint.method, endpoint.path, key.Token, nil, 403, nil)
		qosCall(t, api, endpoint.method, endpoint.path, "", nil, 401, nil)
	}
	cfg := map[string]any{"Enabled": true, "Security": "starttls", "Port": 587, "Host": "smtp.example.org", "Username": "login", "Password": "sensitive-value", "From": "alerts@example.org", "Recipients": []mailRecipient{{"first@example.org", true, []string{"congestion"}}, {"other@example.org", false, []string{"pfc"}}}}
	var settings map[string]any
	qosCall(t, api, "PUT", "mail", scenarioToken, cfg, 200, &settings)
	if settings["PasswordSet"] != true || settings["Password"] != nil {
		t.Fatal("password disclosure or missing password")
	}
	var stored []byte
	if err := inv.db.QueryRow("SELECT encrypted FROM mail_settings").Scan(&stored); err != nil || bytes.Contains(stored, []byte("sensitive-value")) || bytes.Contains(stored, []byte("first@example.org")) {
		t.Fatal("unencrypted settings", err)
	}
	qosCall(t, api, "PUT", "mail", scenarioToken, cfg, 409, nil)
	cfg["Revision"] = 1
	cfg["Password"] = ""
	cfg["Host"] = "other.example.org"
	qosCall(t, api, "PUT", "mail", scenarioToken, cfg, 400, nil)
	cfg["Host"] = "smtp.example.org"
	qosCall(t, api, "PUT", "mail", scenarioToken, cfg, 200, nil)
	inv.mailer = newMailNotifier()
	api, err := inv.handler(http.NotFoundHandler(), scenarioToken)
	if err != nil {
		t.Fatal(err)
	}
	if inv.mailer.current.Load().Password != "sensitive-value" {
		t.Fatal("secret lost after reload")
	}
	var raw json.RawMessage
	qosCall(t, api, "GET", "mail", scenarioToken, nil, 200, &raw)
	if bytes.Contains(raw, []byte("sensitive-value")) {
		t.Fatal("secret in public API")
	}
	cfg["Revision"] = 2
	cfg["ClearPassword"] = true
	cfg["Username"] = ""
	qosCall(t, api, "PUT", "mail", scenarioToken, cfg, 200, &settings)
	if settings["PasswordSet"] != false {
		t.Fatal("password not cleared")
	}
	cfg["Revision"] = 3
	for _, rec := range [][]mailRecipient{
		{{"same@example.org", true, []string{"pfc"}}, {"SAME@example.org", true, []string{"pfc"}}},
		{{"not an email", true, []string{"pfc"}}},
		{{"first@example.org", true, nil}},
		{{"first@example.org", true, []string{"unknown"}}},
		{{"first@example.org\r\nBcc: fake@example.org", true, []string{"pfc"}}},
	} {
		cfg["Recipients"] = rec
		qosCall(t, api, "PUT", "mail", scenarioToken, cfg, 400, nil)
	}
}

// A local SMTP sink verifies the real envelope and DATA without external mail.
func mailSink(t *testing.T) (int, <-chan string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	messages := make(chan string, 8)
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			func() {
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(5 * time.Second))
				reader := textproto.NewReader(bufio.NewReader(conn))
				fmt.Fprint(conn, "220 localhost\r\n")
				var to string
				for {
					line, err := reader.ReadLine()
					if err != nil {
						return
					}
					switch {
					case strings.HasPrefix(line, "RCPT TO:"):
						to += line
					case line == "DATA":
						fmt.Fprint(conn, "354 continue\r\n")
						b, err := reader.ReadDotBytes()
						if err != nil {
							return
						}
						messages <- to + "\n" + string(b)
					case line == "QUIT":
						fmt.Fprint(conn, "221 bye\r\n")
						return
					}
					fmt.Fprint(conn, "250 OK\r\n")
				}
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port, messages
}

func TestMailDelivery(t *testing.T) {
	inv, _ := testController(t)
	inv.mailer = newMailNotifier()
	api, err := inv.handler(http.NotFoundHandler(), scenarioToken)
	if err != nil {
		t.Fatal(err)
	}
	port, messages := mailSink(t)
	source := mailSettings{Host: "127.0.0.1", Port: port, Security: "none", From: "alerts@example.org", Recipients: []mailRecipient{
		{"alerts@example.org", true, []string{"congestion", "pfc"}},
		{"recover@example.org", true, []string{"congestion.clear"}},
		{"off@example.org", false, []string{"congestion"}},
	}}
	qosCall(t, api, "PUT", "mail", scenarioToken, source, 200, nil)
	request := map[string]any{"Address": "stranger@example.org", "Revision": 1}
	qosCall(t, api, "POST", "mail/test", scenarioToken, request, 400, nil)
	request["Address"] = "recover@example.org"
	qosCall(t, api, "POST", "mail/test", scenarioToken, request, 204, nil)
	expect := func(to string) string {
		t.Helper()
		select {
		case msg := <-messages:
			if !strings.HasPrefix(msg, "RCPT TO:<"+to+">\n") || !strings.Contains(msg, "To: "+to+"\n") || strings.Contains(msg, "off@example.org") {
				t.Fatal("wrong mail routing", msg)
			}
			return msg
		case <-time.After(4 * time.Second):
			t.Fatal("no mail")
		}
		return ""
	}
	expect("recover@example.org")
	idle := metric{Name: "leaf-1", reading: reading{Port: "Eth1/1"}, Time: time.Now()}
	busy := idle
	busy.Congested = true
	inv.mailer.portChanges(&idle, &busy)
	if len(inv.mailer.queue) != 0 {
		t.Fatal("disabled mail enqueued")
	}
	source.Enabled = true
	source.Revision = 1
	qosCall(t, api, "PUT", "mail", scenarioToken, source, 200, nil)
	inv.mailer.portChanges(&idle, &busy)
	inv.mailer.portChanges(&busy, &busy)
	inv.mailer.portChanges(&busy, &idle)
	if len(inv.mailer.queue) != 2 {
		t.Fatalf("want two transitions, got %d", len(inv.mailer.queue))
	}
	stop := inv.mailer.start()
	defer stop()
	if msg := expect("alerts@example.org"); !strings.Contains(msg, "Eth1/1") || strings.Contains(msg, "recover@example.org") {
		t.Fatal(msg)
	}
	expect("recover@example.org")
	source.Security = "starttls"
	source.Revision = 2
	qosCall(t, api, "PUT", "mail", scenarioToken, source, 200, nil)
	request["Revision"] = 3
	qosCall(t, api, "POST", "mail/test", scenarioToken, request, 502, nil)
	if len(messages) != 0 {
		t.Fatal("unexpected extra delivery or TLS downgrade")
	}
}

func TestMailRouting(t *testing.T) {
	m := newMailNotifier()
	m.current.Store(&mailConfig{mailSettings: mailSettings{Revision: 1, Enabled: true, Recipients: []mailRecipient{
		{"a@example.org", true, []string{"pfc", "drop", "drop.clear"}},
		{"b@example.org", true, []string{"pfc", "scan", "scan.clear"}},
	}}})
	var got []string
	m.send = func(_ context.Context, _ *mailConfig, to string, e mailEvent) error {
		got = append(got, to+" "+e.Topic)
		return nil
	}
	idle, on := metric{}, metric{Drop: true, PFC: true}
	m.portChanges(&idle, &on)
	m.portChanges(&on, &on)
	m.portChanges(&on, &idle)
	m.enqueue(mailEvent{Topic: "scan"})
	m.enqueue(mailEvent{Topic: "scan.clear"})
	for len(m.queue) > 0 {
		m.deliver(context.Background(), <-m.queue)
	}
	want := []string{"a@example.org drop", "a@example.org pfc", "b@example.org pfc", "a@example.org drop.clear", "b@example.org scan", "b@example.org scan.clear"}
	if !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
}

func TestMailScanTransitions(t *testing.T) {
	var failure error
	snapshot := scenario{name: "dual", cards: 2}.fixtures()["node-1"].snap
	inv, h := syncController(t, ":memory:", func(context.Context) (driver.Snapshot, error) { return snapshot, failure })
	scenarioCall(t, h, "POST", "devices", map[string]string{"Name": "node-001", "Driver": "linux-ssh", "Target": "node"}, nil)
	inv.mailer = newMailNotifier()
	inv.mailer.current.Store(&mailConfig{mailSettings: mailSettings{Enabled: true, Recipients: []mailRecipient{{"ops@example.org", true, []string{"scan", "scan.clear"}}}}})
	for _, failed := range []bool{false, true, true, false, false} {
		failure = nil
		if failed {
			failure = fmt.Errorf("offline")
		}
		_, _, err := inv.snapshot(context.Background(), "1")
		if (err != nil) != failed {
			t.Fatal(err)
		}
	}
	if len(inv.mailer.queue) != 2 {
		t.Fatalf("unexpected scan transitions: %d", len(inv.mailer.queue))
	}
	for _, topic := range []string{"scan", "scan.clear"} {
		if e := (<-inv.mailer.queue).event; e.Topic != topic || e.Device != "node-001" {
			t.Fatal(e)
		}
	}
}
