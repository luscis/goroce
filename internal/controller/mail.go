package controller

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type mailTopic struct{ ID, ZH, EN string }

var mailTopics = []mailTopic{
	{"congestion", "ECN 拥塞", "ECN congestion"},
	{"congestion.clear", "拥塞恢复", "Congestion cleared"},
	{"pfc", "PFC 告警", "PFC alert"},
	{"drop", "无损队列丢弃", "Lossless queue drops"},
	{"drop.clear", "无损队列丢弃恢复", "Lossless queue drops cleared"},
	{"mixed", "疑似网卡混用", "Possible shared NIC traffic"},
	{"mixed.clear", "网卡混用恢复", "Shared NIC alert cleared"},
	{"scan", "设备采集失败", "Device scan failed"},
	{"scan.clear", "设备采集恢复", "Device scan recovered"},
}

type mailRecipient struct {
	Address string
	Enabled bool
	Events  []string
}

type mailSettings struct {
	Revision                            int64
	Enabled                             bool
	Host                                string
	Port                                int
	Security, Username, From, PublicURL string
	Recipients                          []mailRecipient
}

type mailConfig struct {
	mailSettings
	Password string
}

type mailEvent struct {
	CongestionLevel                  int
	PFC                              *pfcInterval
	Topic, Device, Port, Environment string
	At                               time.Time
}
type mailJob struct {
	revision int64
	event    mailEvent
}

type mailNotifier struct {
	save    sync.Mutex
	current atomic.Pointer[mailConfig]
	queue   chan mailJob
	send    func(context.Context, *mailConfig, string, mailEvent) error
}

func newMailNotifier() *mailNotifier {
	return &mailNotifier{queue: make(chan mailJob, 256), send: sendSMTP}
}

func mailAddress(raw string) bool {
	a, err := mail.ParseAddress(raw)
	return err == nil && a.Address == raw && len(raw) <= 254 && !strings.ContainsAny(raw, "\r\n<>")
}

func (c *mailConfig) validate() error {
	c.Host = strings.TrimSpace(c.Host)
	c.From = strings.TrimSpace(c.From)
	c.Username = strings.TrimSpace(c.Username)
	c.PublicURL = strings.TrimRight(strings.TrimSpace(c.PublicURL), "/")
	if c.Security != "starttls" && c.Security != "tls" && c.Security != "none" {
		return errors.New("invalid_security")
	}
	if c.Port < 1 || c.Port > 65535 || len(c.Host) > 253 || strings.ContainsAny(c.Host, " /@?#\r\n\t[]") || (strings.Contains(c.Host, ":") && net.ParseIP(c.Host) == nil) {
		return errors.New("invalid_server")
	}
	if (c.Enabled || c.Host != "" || c.From != "" || c.Username != "") && (c.Host == "" || !mailAddress(c.From)) {
		return errors.New("invalid_sender")
	}
	if (c.Username == "") != (c.Password == "") || (c.Username != "" && c.Security == "none") || strings.ContainsAny(c.Username+c.Password, "\x00\r\n") {
		return errors.New("invalid_auth")
	}
	if c.PublicURL != "" {
		u, err := url.Parse(c.PublicURL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return errors.New("invalid_url")
		}
	}
	if len(c.Recipients) > 100 {
		return errors.New("too_many")
	}
	seen := map[string]bool{}
	for i := range c.Recipients {
		r := &c.Recipients[i]
		r.Address = strings.TrimSpace(r.Address)
		if !mailAddress(r.Address) {
			return errors.New("invalid_address")
		}
		key := strings.ToLower(r.Address)
		if seen[key] {
			return errors.New("duplicate_address")
		}
		seen[key] = true
		if r.Enabled && len(r.Events) == 0 {
			return errors.New("missing_events")
		}
		for _, id := range r.Events {
			if !slices.ContainsFunc(mailTopics, func(t mailTopic) bool { return t.ID == id }) {
				return errors.New("invalid_event")
			}
		}
	}
	return nil
}

const mailSchema = `CREATE TABLE IF NOT EXISTS mail_settings(id INTEGER PRIMARY KEY CHECK(id=1), encrypted BLOB NOT NULL);`

// Keep both credentials and the recipient list under the controller key.
// The public API projects only settings and the presence of a password.
func (i inventory) loadMail() error {
	var raw []byte
	c := &mailConfig{mailSettings: mailSettings{Port: 587, Security: "starttls", Recipients: []mailRecipient{}}}
	err := i.db.QueryRow("SELECT encrypted FROM mail_settings WHERE id=1").Scan(&raw)
	if err == nil {
		if i.vault == nil || len(raw) < i.vault.NonceSize() {
			return errors.New("mail settings unreadable")
		}
		n := i.vault.NonceSize()
		data, err := i.vault.Open(nil, raw[:n], raw[n:], []byte("goroce/mail/v1"))
		if err != nil || json.Unmarshal(data, c) != nil || c.validate() != nil {
			return errors.New("cannot unlock mail settings with controller key")
		}
	} else if err != sql.ErrNoRows {
		return err
	}
	i.mailer.current.Store(c)
	return nil
}

func (i inventory) mailRoutes(mux *http.ServeMux, acl accessControl) {
	mux.HandleFunc("GET /api/v1/mail", acl.require("admin", i.mailSettings))
	mux.HandleFunc("PUT /api/v1/mail", record(i.db, "config.mail", acl.require("admin", i.mailSettings)))
	mux.HandleFunc("POST /api/v1/mail/test", record(i.db, "config.mailTest", acl.require("admin", i.testMail)))
}

func (i inventory) mailSettings(w http.ResponseWriter, r *http.Request) {
	m := i.mailer
	if r.Method == "PUT" {
		var input struct {
			mailSettings
			Password      string
			ClearPassword bool
		}
		if !readInput(w, r, &input) {
			return
		}
		m.save.Lock()
		defer m.save.Unlock()
		prev := m.current.Load()
		if input.Revision != prev.Revision {
			http.Error(w, "stale", 409)
			return
		}
		c := &mailConfig{input.mailSettings, input.Password}
		if input.ClearPassword && c.Password != "" {
			http.Error(w, "invalid_auth", 400)
			return
		}
		if !input.ClearPassword && c.Password == "" && prev.Password != "" {
			// Changing the destination must never forward a stored secret.
			if c.Host != prev.Host || c.Port != prev.Port || c.Security != prev.Security || c.Username != prev.Username {
				http.Error(w, "reenter_password", 400)
				return
			}
			c.Password = prev.Password
		}
		if err := c.validate(); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if i.vault == nil {
			http.Error(w, "key_unavailable", 503)
			return
		}
		c.Revision++
		data, err := json.Marshal(c)
		nonce := make([]byte, i.vault.NonceSize())
		if err == nil {
			_, err = rand.Read(nonce)
		}
		if err == nil {
			sealed := i.vault.Seal(nonce, nonce, data, []byte("goroce/mail/v1"))
			_, err = i.db.Exec("INSERT OR REPLACE INTO mail_settings VALUES(1,?)", sealed)
		}
		if err != nil {
			http.Error(w, "save_failed", 500)
			return
		}
		m.current.Store(c)
		auditEntry(r).Target = fmt.Sprintf("SMTP · %d recipients", len(c.Recipients))
	}
	c := m.current.Load()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(struct {
		mailSettings
		PasswordSet bool
		Topics      []mailTopic
	}{c.mailSettings, c.Password != "", mailTopics})
}

func (i inventory) testMail(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Address  string
		Revision int64
	}
	if !readInput(w, r, &in) {
		return
	}
	c := i.mailer.current.Load()
	if in.Revision != c.Revision {
		http.Error(w, "stale", 409)
		return
	}
	if c.Host == "" || !slices.ContainsFunc(c.Recipients, func(rec mailRecipient) bool { return rec.Address == in.Address }) {
		http.Error(w, "select_recipient", 400)
		return
	}
	if err := i.mailer.send(r.Context(), c, in.Address, mailEvent{Topic: "test", At: time.Now()}); err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// During a sampling cycle only queue small, immutable event values. Never
// retain counters or wait for a network connection on the monitoring path.
func (m *mailNotifier) enqueue(e mailEvent) {
	if m == nil {
		return
	}
	c := m.current.Load()
	if c == nil || !c.Enabled || !slices.ContainsFunc(c.Recipients, func(r mailRecipient) bool { return r.Enabled && slices.Contains(r.Events, e.Topic) }) {
		return
	}
	select {
	case m.queue <- mailJob{c.Revision, e}:
	default:
		log.Print("mail queue full, notification skipped")
	}
}

func (m *mailNotifier) portChanges(prev, next *metric) {
	if m == nil {
		return
	}
	emit := func(id string) {
		e := mailEvent{Topic: id, Device: next.Name, Port: next.Port, Environment: next.EnvironmentID, At: next.Time}
		if id == "congestion" || id == "congestion.clear" {
			e.CongestionLevel = max(prev.CongestionLevel, next.CongestionLevel)
		}
		if id == "pfc" {
			e.PFC = next.pfcHistory[preSlots-1]
		}
		m.enqueue(e)
	}
	change := func(id string, old, on bool) {
		if old == on {
			return
		}
		if !on {
			id += ".clear"
		}
		emit(id)
	}
	change("congestion", prev.Congested, next.Congested)
	change("drop", prev.Drop, next.Drop)
	change("mixed", prev.Physical.mixed(), next.Physical.mixed())
	if next.startsPFC(prev) {
		emit("pfc")
	}
}

func (m *mailNotifier) start() func() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case job := <-m.queue:
				m.deliver(ctx, job)
			}
		}
	}()
	return func() { cancel(); <-done }
}

func (m *mailNotifier) deliver(ctx context.Context, job mailJob) {
	c := m.current.Load()
	if c.Revision != job.revision || !c.Enabled {
		return
	}
	// Try every recipient before retrying a rejected delivery. Never
	// repeat an accepted message when a different recipient fails.
	var pending []string
	for _, r := range c.Recipients {
		if r.Enabled && slices.Contains(r.Events, job.event.Topic) {
			pending = append(pending, r.Address)
		}
	}
	for _, delay := range []time.Duration{0, 2 * time.Second, 10 * time.Second} {
		if len(pending) == 0 {
			return
		}
		if delay > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
		}
		failed := pending[:0]
		for _, to := range pending {
			if ctx.Err() != nil || c != m.current.Load() {
				return
			}
			if err := m.send(ctx, c, to, job.event); err != nil {
				log.Printf("mail delivery %s failed: %v", job.event.Topic, err)
				failed = append(failed, to)
			}
		}
		pending = failed
	}
}
