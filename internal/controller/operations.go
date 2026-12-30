package controller

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const operationSchema = `
CREATE TABLE IF NOT EXISTS operations(
 id INTEGER PRIMARY KEY AUTOINCREMENT, at INTEGER NOT NULL,
 actor TEXT NOT NULL, action TEXT NOT NULL, target TEXT NOT NULL, status INTEGER NOT NULL,
 source TEXT NOT NULL DEFAULT '', channel TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS console_commands(
 id INTEGER PRIMARY KEY, operation INTEGER NOT NULL, at INTEGER NOT NULL, line TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS console_by_operation ON console_commands(operation,id);
CREATE INDEX IF NOT EXISTS legacy_console_open ON operations(substr(target,1,20))
 WHERE action='console.open';
CREATE INDEX IF NOT EXISTS legacy_console_command ON operations(substr(target,1,20))
 WHERE action='console.command';
-- Read older per-command events through their original opening row.
-- Leave the original audit trail intact.
CREATE VIEW IF NOT EXISTS legacy_console_commands AS
 SELECT o.id AS operation,c.id,c.at,substr(c.target,length(o.target)+4) AS line
 FROM operations o JOIN operations c ON substr(c.target,1,20)=substr(o.target,1,20)
 WHERE o.action='console.open' AND c.action='console.command'
 AND substr(c.target,1,length(o.target)+3)=o.target||' · ';`

// Databases created before source tracking keep their original rows.
func ensureOperationSources(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, column := range []string{"source", "channel"} {
		var exists bool
		if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('operations') WHERE name=?)", column).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			if _, err = tx.Exec("ALTER TABLE operations ADD COLUMN " + column + " TEXT NOT NULL DEFAULT ''"); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// The IP is the direct TCP peer. Client hints only label the channel and
// never grant permissions or override the peer address.
func operationSource(r *http.Request, action string) (string, string) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	source := ""
	if ip := net.ParseIP(host); ip != nil {
		source = ip.String()
	}
	_, cookieErr := r.Cookie(browserCookie(r, "", 0).Name)
	switch {
	case action == "device.join" || r.URL.Path == "/api/v1/join/scan":
		return source, "node"
	case (action == "session.login" && r.Header.Get("X-GoRoCE-Session") == "cookie") ||
		(cookieErr == nil && r.Header.Get("Authorization") == ""):
		return source, "web"
	case r.Header.Get("X-GoRoCE-Client") == "cli":
		return source, "cli"
	default:
		return source, "api"
	}
}

type operation struct {
	ID, At                int64
	Source, Channel       string
	Actor, Action, Target string
	Status                int
	CommandCount          int `json:",omitempty"`
}

type operationKey struct{}

func auditEntry(r *http.Request) *operation {
	if op, ok := r.Context().Value(operationKey{}).(*operation); ok {
		return op
	}
	// Read routes and standalone handlers do not write an audit entry.
	return &operation{}
}

type operationWriter struct {
	http.ResponseWriter
	status int
}

func (w *operationWriter) WriteHeader(n int) {
	if w.status == 0 {
		w.status = n
		w.ResponseWriter.WriteHeader(n)
	}
}
func (w *operationWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

// Only record explicit metadata. Headers, request/response bodies, query strings
// and driver errors may contain credentials and must never enter this table.
func record(db *sql.DB, action string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		op := operation{Actor: "anonymous", Action: action}
		op.Source, op.Channel = operationSource(r, action)
		if id, err := strconv.ParseInt(r.PathValue("id"), 10, 64); err == nil && id > 0 {
			op.Target = "#" + strconv.FormatInt(id, 10)
		}
		out := &operationWriter{ResponseWriter: w}
		defer func() {
			if out.status == 0 {
				out.status = 500
			}
			if action == "audit.read" && out.status == 200 {
				return
			}
			if _, err := db.Exec("INSERT INTO operations(at,actor,action,target,status,source,channel) VALUES(?,?,?,?,?,?,?)", time.Now().Unix(), op.Actor, op.Action, op.Target, out.status, op.Source, op.Channel); err != nil {
				log.Printf("failed to store operation %s: %v", op.Action, err)
			}
		}()
		next(out, r.WithContext(context.WithValue(r.Context(), operationKey{}, &op)))
	}
}

func (a accessControl) operations(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Has("console") {
		a.consoleHistory(w, r)
		return
	}
	before, err := strconv.ParseInt(q.Get("before"), 10, 64)
	term, group, result := strings.TrimSpace(q.Get("q")), q.Get("group"), q.Get("result")
	if (q.Has("before") && (err != nil || before <= 0)) || len(term) > 256 || len(group) > 32 || (result != "" && result != "ok" && result != "failed") {
		http.Error(w, "无效审计筛选条件", 400)
		return
	}
	query := `SELECT id,at,actor,action,target,status,source,channel,
 CASE action
 WHEN 'console.session' THEN (SELECT count(*) FROM console_commands WHERE operation=o.id)
 WHEN 'console.open' THEN (SELECT count(*) FROM legacy_console_commands WHERE operation=o.id)
 ELSE 0 END
 FROM operations o WHERE (action NOT IN ('console.command','console.close')
 OR NOT EXISTS(SELECT 1 FROM operations parent WHERE parent.action='console.open'
 AND substr(parent.target,1,20)=substr(o.target,1,20) AND substr(o.target,1,length(parent.target)+3)=parent.target||' · '))`
	args := []any{}
	if q.Has("since") {
		since, err := strconv.ParseInt(q.Get("since"), 10, 64)
		if err != nil || since < 0 {
			http.Error(w, "无效审计起始时间", 400)
			return
		}
		query += " AND at>=?"
		args = append(args, since)
	}
	if before > 0 {
		query += " AND id<?"
		args = append(args, before)
	}
	if group != "" {
		query += " AND instr(action,?||'.')=1"
		args = append(args, group)
	}
	if result == "ok" {
		query += " AND status BETWEEN 200 AND 299"
	} else if result == "failed" {
		query += " AND status NOT BETWEEN 200 AND 299"
	}
	if term != "" {
		query += ` AND (instr(lower(actor||' '||action||' '||target||' '||source||' '||channel),lower(?))>0
 OR (action='console.session' AND EXISTS(
 SELECT 1 FROM console_commands WHERE operation=o.id AND instr(lower(line),lower(?))>0))
 OR (action='console.open' AND EXISTS(
 SELECT 1 FROM legacy_console_commands WHERE operation=o.id AND instr(lower(line),lower(?))>0)))`
		args = append(args, term, term, term)
	}
	const maxPageSize = 25
	pageSize := maxPageSize
	if q.Has("limit") {
		pageSize, err = strconv.Atoi(q.Get("limit"))
		if err != nil || pageSize < 1 || pageSize > maxPageSize {
			http.Error(w, "审计每页条数须为 1–25", 400)
			return
		}
	}
	rows, err := a.db.QueryContext(r.Context(), query+" ORDER BY id DESC LIMIT ?", append(args, pageSize+1)...)
	fail := func() { http.Error(w, "审计记录读取失败", 500) }
	if err != nil {
		fail()
		return
	}
	defer rows.Close()
	page := struct {
		Items  []operation
		Before int64
	}{Items: []operation{}}
	for rows.Next() {
		if len(page.Items) == pageSize {
			page.Before = page.Items[pageSize-1].ID
			break
		}
		var op operation
		if rows.Scan(&op.ID, &op.At, &op.Actor, &op.Action, &op.Target, &op.Status, &op.Source, &op.Channel, &op.CommandCount) != nil {
			fail()
			return
		}
		page.Items = append(page.Items, op)
	}
	if rows.Err() != nil {
		fail()
		return
	}
	json.NewEncoder(w).Encode(page)
}

// Command data is loaded only when an auditor opens a session.
type commandEntry struct {
	ID, At int64
	Line   string
}
type commandPage struct {
	Items        []commandEntry
	After        int64
	Status       int    `json:",omitempty"`
	Target       string `json:",omitempty"`
	CommandCount int    `json:",omitempty"`
}

func (a accessControl) consoleHistory(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id, err := strconv.ParseInt(q.Get("console"), 10, 64)
	after, cursorErr := strconv.ParseInt(q.Get("after"), 10, 64)
	if err != nil || id <= 0 || q.Has("after") && (cursorErr != nil || after < 0) {
		http.Error(w, "无效的终端审计编号", 400)
		return
	}
	// Read status first. A finished session has already committed its final
	// command; a live one needs another read even if this page is empty.
	page := commandPage{Items: []commandEntry{}}
	err = a.db.QueryRowContext(r.Context(), `SELECT status,target,
 (SELECT count(*) FROM console_commands WHERE operation=o.id)
 FROM operations o WHERE id=? AND action='console.session'`, id).Scan(&page.Status, &page.Target, &page.CommandCount)
	if err != nil && err != sql.ErrNoRows {
		http.Error(w, "审计记录读取失败", 500)
		return
	}
	const limit = 200
	rows, err := a.db.QueryContext(r.Context(), `SELECT id,at,line FROM console_commands WHERE operation=? AND id>?
 UNION ALL SELECT id,at,line FROM legacy_console_commands WHERE operation=? AND id>?
 ORDER BY id LIMIT ?`, id, after, id, after, limit+1)
	if err != nil {
		http.Error(w, "审计记录读取失败", 500)
		return
	}
	defer rows.Close()
	for rows.Next() {
		if len(page.Items) == limit {
			page.After = page.Items[limit-1].ID
			break
		}
		var item commandEntry
		if rows.Scan(&item.ID, &item.At, &item.Line) != nil {
			http.Error(w, "审计记录读取失败", 500)
			return
		}
		page.Items = append(page.Items, item)
	}
	if rows.Err() != nil {
		http.Error(w, "审计记录读取失败", 500)
		return
	}
	json.NewEncoder(w).Encode(page)
}
