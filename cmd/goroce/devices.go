package main

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	"github.com/luscis/goroce/internal/driver"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

//go:embed devices.js
var devicesJS string

type asset struct {
	ID                   int64
	Name, Driver, Target string
	Snapshot             *driver.Snapshot
}
type inventory struct {
	login  loginConfig
	reg    *registration
	legacy bool
	db     *sql.DB
	open   func(string, string) (driver.Driver, error)
}

func inventoryHandler(db *sql.DB, next http.Handler, token string) (http.Handler, error) {
	return inventory{db: db, open: driver.Open}.handler(next, token)
}
func (inv inventory) handler(next http.Handler, token string) (http.Handler, error) {
	db := inv.db
	db.SetMaxOpenConns(1)
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS devices (
 id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT UNIQUE NOT NULL,
 driver TEXT NOT NULL,target TEXT NOT NULL,snapshot TEXT, revision INTEGER DEFAULT 0,
 UNIQUE(driver,target));
 CREATE TABLE IF NOT EXISTS invitations(hash BLOB PRIMARY KEY,name TEXT UNIQUE,target TEXT UNIQUE,expires INTEGER NOT NULL);
 CREATE TABLE IF NOT EXISTS managed_nodes(id INTEGER PRIMARY KEY,username TEXT NOT NULL,host_key BLOB NOT NULL);
 CREATE TRIGGER IF NOT EXISTS forget_managed AFTER DELETE ON devices BEGIN DELETE FROM managed_nodes WHERE id=OLD.id; END;
 CREATE TABLE IF NOT EXISTS port_policy(scope TEXT,device TEXT,port TEXT,body BLOB,PRIMARY KEY(scope,device,port));` + networkSchema + accessSchema + operationSchema)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	acl := accessControl{db: db, admin: token, sessions: &sessions{active: make(map[[32]byte]loginSession)}}
	acl.routes(mux)
	// Default deny, including HTML with the embedded fabric and all monitoring endpoints.
	mux.Handle("/", acl.require("", next.ServeHTTP))
	mux.HandleFunc("GET /login", inv.login.page)
	mux.Handle("GET /logo.svg", next)
	mux.HandleFunc("POST /api/v1/lab/preview", record(db, "lab.plan", acl.require("qos", next.ServeHTTP)))
	mux.HandleFunc("POST /api/v1/lab", record(db, "lab.control", next.ServeHTTP))
	if inv.reg != nil {
		mux.HandleFunc("POST /api/v1/invitations", record(db, "device.invite", acl.require("devices", inv.issue)))
		mux.HandleFunc("GET /api/v1/join-status", acl.require("", func(w http.ResponseWriter, r *http.Request) {
			var status joinResult
			q := r.URL.Query()
			err := inv.db.QueryRow("SELECT id,snapshot IS NOT NULL FROM devices WHERE name=? AND target=? AND driver=?", q.Get("name"), q.Get("target"), managed).Scan(&status.ID, &status.Ready)
			if err != nil && err != sql.ErrNoRows {
				http.Error(w, "数据库不可用", 500)
				return
			}
			json.NewEncoder(w).Encode(status)
		}))
	}
	mux.HandleFunc("GET /devices.js", acl.require("", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		io.WriteString(w, devicesJS)
	}))

	mux.HandleFunc("GET /network.js", acl.require("", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		io.WriteString(w, networkJS)
	}))
	mux.HandleFunc("GET /api/v1/network", acl.require("", inv.network))
	mux.HandleFunc("PUT /api/v1/network", record(db, "config.network", acl.require("network", inv.network)))
	mux.HandleFunc("GET /qos.js", acl.require("", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		io.WriteString(w, qosJS)
	}))
	mux.HandleFunc("GET /api/v1/qos", acl.require("", inv.qos))
	mux.HandleFunc("PUT /api/v1/qos", record(db, "config.qos", acl.require("qos", inv.qos)))
	mux.HandleFunc("GET /api/v1/devices", acl.require("", inv.list))
	mux.HandleFunc("POST /api/v1/devices/auth", record(db, "session.verify", acl.require("", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })))
	mux.HandleFunc("POST /api/v1/devices", record(db, "device.add", acl.require("devices", inv.save)))
	mux.HandleFunc("PUT /api/v1/devices/{id}", record(db, "device.edit", acl.require("devices", inv.save)))
	mux.HandleFunc("DELETE /api/v1/devices/{id}", record(db, "device.delete", acl.require("devices", inv.remove)))
	mux.HandleFunc("POST /api/v1/devices/{id}/scan", record(db, "device.scan", acl.require("scan", inv.scan)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil || (host != "127.0.0.1" && host != "localhost") {
			http.Error(w, "local host required", 403)
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			origin := r.Header.Get("Origin")
			cookieAuth := r.Header.Get("Cookie") != "" && len(r.Header.Values("Authorization")) == 0
			if (origin != "" || cookieAuth || r.Header.Get("X-GoRoCE-Session") == "cookie") && origin != "http://"+r.Host {
				http.Error(w, "local request required", 403)
				return
			}
		}
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Cache-Control", "no-store")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Content-Type", "application/json")
		}
		mux.ServeHTTP(w, r)
	}), nil
}
func (i inventory) list(w http.ResponseWriter, r *http.Request) {
	rows, e := i.db.Query("SELECT id,name,driver,target,snapshot FROM devices ORDER BY name")
	if e != nil {
		http.Error(w, "database unavailable", 500)
		return
	}
	defer rows.Close()
	out := []asset{}
	for rows.Next() {
		var a asset
		var b []byte
		if rows.Scan(&a.ID, &a.Name, &a.Driver, &a.Target, &b) != nil || len(b) > 0 && json.Unmarshal(b, &a.Snapshot) != nil {
			http.Error(w, "invalid asset", 500)
			return
		}
		out = append(out, a)
	}
	if rows.Err() != nil {
		http.Error(w, "read failed", 500)
		return
	}
	json.NewEncoder(w).Encode(out)
}
func (i inventory) save(w http.ResponseWriter, r *http.Request) {
	var a struct{ Name, Driver, Target string }
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(&a) != nil || d.Decode(new(any)) != io.EOF || strings.TrimSpace(a.Name) == "" || len(a.Name) > 100 || a.Driver == "linux-local" {
		http.Error(w, "invalid device", 400)
		return
	}
	auditEntry(r).Target = a.Name
	var previous, target string
	if r.Method == "PUT" {
		if i.db.QueryRow("SELECT driver,target FROM devices WHERE id=?", r.PathValue("id")).Scan(&previous, &target) != nil {
			http.NotFound(w, r)
			return
		}
	}
	if a.Driver == managed || previous == managed {
		if previous != managed || a.Driver != managed || target != a.Target {
			http.Error(w, "更换托管节点需重新签发注册文件", 403)
			return
		}
	} else if strings.HasPrefix(a.Driver, "linux-") && !i.legacy && !strings.HasPrefix(previous, "linux-") {
		http.Error(w, "请签发注册文件并在节点执行 goroce join", 403)
		return
	} else if _, err := i.open(a.Driver, a.Target); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	var res sql.Result
	var err error
	var id int64
	if r.Method == "POST" {
		res, err = i.db.Exec("INSERT INTO devices(name,driver,target) VALUES(?,?,?)", a.Name, a.Driver, a.Target)
		if err == nil {
			id, err = res.LastInsertId()
		}
	} else {
		id, _ = strconv.ParseInt(r.PathValue("id"), 10, 64)
		res, err = i.db.Exec("UPDATE devices SET name=?,driver=?,target=?,snapshot=CASE WHEN driver=? AND target=? THEN snapshot END,revision=revision+1 WHERE id=?", a.Name, a.Driver, a.Target, a.Driver, a.Target, id)
	}
	if err != nil {
		http.Error(w, "设备名称或接入目标冲突", 409)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		http.NotFound(w, r)
		return
	}
	auditEntry(r).Target = a.Name + " #" + strconv.FormatInt(id, 10)
	json.NewEncoder(w).Encode(map[string]int64{"ID": id})
}
func (i inventory) remove(w http.ResponseWriter, r *http.Request) {
	if id, err := strconv.ParseInt(r.PathValue("id"), 10, 64); err == nil {
		var name string
		i.db.QueryRow("SELECT name FROM devices WHERE id=?", id).Scan(&name)
		auditEntry(r).Target = name + " #" + strconv.FormatInt(id, 10)
	}
	res, e := i.db.Exec("DELETE FROM devices WHERE id=?", r.PathValue("id"))
	if e != nil {
		http.Error(w, "delete failed", 500)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		http.NotFound(w, r)
		return
	}
	w.WriteHeader(204)
}
func (i inventory) scan(w http.ResponseWriter, r *http.Request) {
	if id, err := strconv.ParseInt(r.PathValue("id"), 10, 64); err == nil {
		var name string
		i.db.QueryRow("SELECT name FROM devices WHERE id=?", id).Scan(&name)
		auditEntry(r).Target = name + " #" + strconv.FormatInt(id, 10)
	}
	b, code, err := i.snapshot(r.Context(), r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), code)
		return
	}
	w.Write(b)
}
func (i inventory) snapshot(parent context.Context, id string) ([]byte, int, error) {
	var mode, target string
	var rev int
	if i.db.QueryRow("SELECT driver,target,revision FROM devices WHERE id=?", id).Scan(&mode, &target, &rev) != nil {
		return nil, 404, fmt.Errorf("找不到设备")
	}
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	var d driver.Driver
	var e error
	if mode == managed {
		d, e = i.openManaged(id, target)
	} else {
		d, e = i.open(mode, target)
	}
	if e != nil {
		return nil, 400, e
	}
	s, e := d.Snapshot(ctx)
	if e != nil {
		return nil, 502, fmt.Errorf("采集失败，已保留上次快照 · %w", e)
	}
	b, e := json.Marshal(s)
	if e != nil {
		return nil, 500, fmt.Errorf("invalid snapshot")
	}
	res, e := i.db.Exec("UPDATE devices SET snapshot=?,revision=revision+1 WHERE id=? AND revision=?", string(b), id, rev)
	if e != nil {
		return nil, 500, fmt.Errorf("save failed")
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, 409, fmt.Errorf("device changed during scan")
	}
	return b, 200, nil
}
