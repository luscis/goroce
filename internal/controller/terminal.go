package controller

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/luscis/goroce/internal/driver"
	"golang.org/x/crypto/ssh"
)

type terminalSize struct{ Cols, Rows int }

func (s terminalSize) valid() bool {
	return s.Cols >= 2 && s.Cols <= 1000 && s.Rows >= 1 && s.Rows <= 500
}

type terminalRequest struct {
	terminalSize
	Protocol, User, Password string
	UseControllerKey         bool
	ConfirmPlaintext         bool
}

type terminalTarget struct {
	asset
	address  string
	pin      ssh.PublicKey
	joinUser string
}

// Derive both endpoints from inventory. Never accept a browser-supplied host,
// port, SSH config alias or arbitrary vault credential ID.
func (i inventory) terminalTarget(ctx context.Context, id int64, req terminalRequest) (terminalTarget, error) {
	var d terminalTarget
	var key []byte
	err := i.db.QueryRowContext(ctx, `SELECT d.id,d.name,d.driver,d.access_method,d.target,coalesce(c.credential,0),m.host_key,coalesce(m.username,'')
 FROM devices d LEFT JOIN device_credentials c ON c.device=d.id LEFT JOIN managed_nodes m ON m.id=d.id
 WHERE d.id=?`, id).Scan(&d.ID, &d.Name, &d.Driver, &d.AccessMethod, &d.Target, &d.CredentialID, &key, &d.joinUser)
	if err != nil {
		return d, err
	}
	invalid := errors.New("unsupported terminal")
	if d.Driver != driver.LinuxSSH && !driver.IsSwitch(d.Driver) {
		return d, invalid
	}
	// Join authentication always uses the enrolled identity and host pin.
	// Direct devices still use their bound credential or a one-time login.
	if req.UseControllerKey && (req.Protocol != accessSSH || d.AccessMethod != accessJoin ||
		req.User != "" || req.Password != "" || !sshUser.MatchString(d.joinUser) || i.signer == nil) {
		return d, invalid
	}
	if d.AccessMethod == accessJoin {
		if d.pin, err = ssh.ParsePublicKey(key); err != nil {
			return d, invalid
		}
	} else if d.CredentialID == 0 && d.Driver != "fakenos" {
		// Legacy aliases can point to a different host in ssh_config.
		return d, invalid
	}
	_, d.AccessMethod, err = normalizeAccess(d.Driver, d.AccessMethod)
	if err != nil {
		return d, invalid
	}
	d.address, err = deviceAddress(d.AccessMethod, d.Target)
	if err != nil {
		return d, err
	}
	host, _, _ := net.SplitHostPort(d.address)
	switch req.Protocol {
	case accessSSH:
		if d.AccessMethod == accessTelnet {
			d.address = net.JoinHostPort(host, "22")
		}
	case accessTelnet:
		if !driver.IsSwitch(d.Driver) || !req.ConfirmPlaintext || req.User != "" || req.Password != "" {
			return d, invalid
		}
		if d.AccessMethod != accessTelnet {
			d.address = net.JoinHostPort(host, "23")
		}
	default:
		return d, invalid
	}
	return d, nil
}

func (i inventory) dialTerminal(ctx context.Context, d terminalTarget, req terminalRequest) (driver.Terminal, error) {
	if req.Protocol == accessTelnet {
		// A human handles vendor-specific login prompts. Never downgrade a
		// saved SSH secret to plaintext on a second port.
		return driver.TelnetConsole(ctx, d.address)
	}
	c := credentialInput{User: req.User, Kind: "password", Secret: req.Password}
	if req.UseControllerKey {
		c = credentialInput{User: d.joinUser, Kind: "controller"}
	} else if c.User == "" && c.Secret == "" {
		var err error
		c, err = i.readCredential(i.db, d.CredentialID)
		if err != nil {
			return nil, err
		}
	}
	auth, err := i.auth(c)
	if err != nil {
		return nil, err
	}
	methods := []ssh.AuthMethod{auth}
	if driver.ModelDriver(d.Driver) == driver.NvidiaSN2010 && c.Kind == "password" {
		methods = append([]ssh.AuthMethod{driver.OnyxPassword(c.Secret)}, methods...)
	}
	return driver.SSHConsole(ctx, d.Driver, d.address, c.User, d.pin, req.Cols, req.Rows, methods...)
}

type terminalAudit struct {
	db                             *sql.DB
	actor, source, channel, target string
	id                             int64
}

func (a *terminalAudit) begin(status int) error {
	err := a.db.QueryRow(`INSERT INTO operations(at,actor,action,target,status,source,channel)
 VALUES(?,?,'console.session',?,?,?,?) RETURNING id`,
		time.Now().Unix(), a.actor, a.target, status, a.source, a.channel).Scan(&a.id)
	if err != nil {
		log.Print("failed to start console audit")
	}
	return err
}

func (a terminalAudit) finish(status int, duration time.Duration) {
	if _, err := a.db.Exec(`UPDATE operations SET status=?,target=target||? WHERE id=? AND action='console.session'`,
		status, fmt.Sprintf(" · %ds", int(duration.Seconds())), a.id); err != nil {
		log.Print("failed to close console audit")
	}
}

func (a terminalAudit) commands(lines []string) error {
	if len(lines) == 0 {
		return nil
	}
	// Persist the complete submission before forwarding its terminating key.
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	for _, line := range lines {
		if _, err := tx.Exec("INSERT INTO console_commands(operation,at,line) VALUES(?,?,?)", a.id, now, line); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (i inventory) terminalHandler(acl accessControl) http.HandlerFunc {
	slots := make(chan struct{}, 32)
	upgrade := websocket.Upgrader{HandshakeTimeout: 5 * time.Second, CheckOrigin: func(r *http.Request) bool {
		origin := consoleOrigin(r, i.httpsAddr)
		return origin != "" && len(r.Header.Values("Origin")) == 1 && r.Header.Get("Origin") == origin
	}}
	return func(w http.ResponseWriter, r *http.Request) {
		who := r.Context().Value(identityKey{}).(identity)
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 || who.key == ([32]byte{}) || r.URL.RawQuery != "" {
			http.Error(w, "device and session required", 403)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "terminal limit reached", 429)
			return
		}
		ws, err := upgrade.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		ctx, cancel := context.WithDeadline(r.Context(), time.Unix(who.Expires, 0))
		defer cancel()
		go acl.watchStream(ctx, who, "console", id, cancel)
		stop := context.AfterFunc(ctx, func() { ws.Close() })
		defer stop()
		ws.SetReadLimit(64 << 10)
		ws.SetReadDeadline(time.Now().Add(10 * time.Second))
		var req terminalRequest
		if err := ws.ReadJSON(&req); err != nil || !req.valid() {
			return
		}
		// A public correlation ID, never the login session or its digest.
		var nonce [8]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return
		}
		session := fmt.Sprintf("%x", nonce)
		source, channel := operationSource(r, "console.session")
		a := terminalAudit{db: i.db, actor: who.Name, source: source, channel: channel, target: fmt.Sprintf("CLI-%s · #%d", session, id)}
		if who.tokenID != 0 {
			a.actor = fmt.Sprintf("Token #%d · %s", who.tokenID, who.Name)
		}
		fail := func(code string, status int) {
			a.target += " · " + code
			a.begin(status)
			ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4000, code), time.Now().Add(time.Second))
		}
		d, err := i.terminalTarget(ctx, id, req)
		if err != nil {
			fail("unavailable", 400)
			return
		}
		a.target = fmt.Sprintf("CLI-%s · %s #%d · %s %s", session, d.Name, d.ID, strings.ToUpper(req.Protocol), d.address)
		term, err := i.dialTerminal(ctx, d, req)
		req.Password = ""
		if err != nil {
			var networkError net.Error
			switch {
			case errors.Is(err, driver.ErrHostTrust):
				fail("host-key", 403)
			case errors.As(err, &networkError) && networkError.Timeout():
				fail("timeout", 504)
			case errors.Is(err, driver.ErrTerminalPTY):
				fail("pty", 502)
			case errors.Is(err, driver.ErrTerminalShell):
				fail("shell", 502)
			default:
				fail("connect", 502)
			}
			return
		}
		if err := a.begin(202); err != nil {
			term.Close()
			return
		}
		start := time.Now()
		status := relayTerminal(ctx, ws, term, a, session)
		a.finish(status, time.Since(start))
	}
}

func relayTerminal(ctx context.Context, ws *websocket.Conn, term driver.Terminal, audit terminalAudit, session string) int {
	ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if ws.WriteJSON(map[string]string{"Session": session}) != nil {
		term.Close()
		return 502
	}
	var lines cliRecorder
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer ws.Close()
		buffer := make([]byte, 16384)
		for {
			n, err := term.Read(buffer)
			if n > 0 {
				lines.output(buffer[:n])
				ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if ws.WriteMessage(websocket.BinaryMessage, buffer[:n]) != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	stop := context.AfterFunc(ctx, func() { term.Close() })
	defer func() {
		stop()
		term.Close()
		ws.Close()
		<-done
	}()
	const idle = 15 * time.Minute
	ws.SetReadDeadline(time.Now().Add(idle))
	for {
		kind, data, err := ws.ReadMessage()
		if err != nil || ctx.Err() != nil {
			return 200
		}
		if kind == websocket.TextMessage {
			var size terminalSize
			if json.Unmarshal(data, &size) != nil || !size.valid() {
				return 400
			}
			if err := term.Resize(size.Cols, size.Rows); err != nil {
				return 502
			}
			continue
		}
		if len(data) == 0 {
			continue
		}
		ws.SetReadDeadline(time.Now().Add(idle))
		if end := bytes.IndexAny(data, "\r\n"); end >= 0 {
			// A client can coalesce a history key and Enter. Let the device
			// echo the selection, but keep Enter behind the audit commit.
			if end > 0 && lines.needsEcho(data[:end]) {
				lines.input(data[:end])
				if _, err := term.Write(data[:end]); err != nil {
					return 502
				}
				data = data[end:]
			}
			lines.waitEcho(ctx)
			if ctx.Err() != nil {
				return 200
			}
		}
		commands := lines.input(data)
		if len(commands) > 128 {
			return 413
		}
		if err := audit.commands(commands); err != nil {
			log.Print("failed to store console commands")
			return 500
		}
		if _, err := term.Write(data); err != nil {
			return 502
		}
	}
}
