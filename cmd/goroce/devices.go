package main

import (
	"context"
	"crypto/tls"
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/fabric"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed node_plan.js
var nodePlanJS string

//go:embed diagnostics.js
var diagnosticsJS string

//go:embed devices.js
var devicesJS string

type asset struct {
	Environment          string              `json:",omitempty"`
	EnvironmentID        string              `json:",omitempty"`
	LLDPPeers            map[string]lldpPeer `json:",omitempty"`
	PendingHostname      bool                `json:",omitempty"`
	LabelWarning         string              `json:",omitempty"`
	Revision             int64
	Plan                 *nodePlan `json:",omitempty"`
	ID                   int64
	CredentialID         int64 `json:",omitempty"`
	Name, Driver, Target string
	Hostname             string `json:",omitempty"`
	Snapshot             *driver.Snapshot
	BondPairs            []bondPair `json:",omitempty"`
}
type inventory struct {
	planned         *fabric.Plan
	diagnosticsPool *diagnosticPool
	login           loginConfig
	httpsAddr       string
	controllerIdentity
	reg    *registration
	bins   map[string]nodeBinary
	legacy bool
	db     *sql.DB
	open   func(string, string) (driver.Driver, error)
}

func inventoryHandler(db *sql.DB, next http.Handler, token string) (http.Handler, error) {
	return inventory{db: db, open: driver.Open}.handler(next, token)
}
func (inv inventory) handler(next http.Handler, token string) (http.Handler, error) {
	if inv.diagnosticsPool == nil {
		inv.diagnosticsPool = newDiagnosticPool()
	}
	db := inv.db
	db.SetMaxOpenConns(1)
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS devices (
 id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT UNIQUE NOT NULL,
 driver TEXT NOT NULL,target TEXT NOT NULL,snapshot TEXT, revision INTEGER DEFAULT 0,
 UNIQUE(driver,target));
 CREATE TABLE IF NOT EXISTS environment_labels(anchor TEXT PRIMARY KEY,label TEXT NOT NULL);
 CREATE TRIGGER IF NOT EXISTS forget_environment AFTER DELETE ON devices BEGIN
 DELETE FROM environment_labels WHERE anchor='device:'||OLD.id;
 END;
 CREATE TABLE IF NOT EXISTS invitations(hash BLOB PRIMARY KEY,name TEXT UNIQUE,target TEXT UNIQUE,expires INTEGER NOT NULL);
 CREATE TRIGGER IF NOT EXISTS forget_credential AFTER DELETE ON devices BEGIN DELETE FROM device_credentials WHERE device=OLD.id; END;
 CREATE TABLE IF NOT EXISTS join_reports(hash BLOB PRIMARY KEY,arch TEXT NOT NULL,report BLOB NOT NULL);
 CREATE TRIGGER IF NOT EXISTS forget_report AFTER DELETE ON invitations BEGIN DELETE FROM join_reports WHERE hash=OLD.hash; END;
 CREATE TABLE IF NOT EXISTS node_installs(id INTEGER PRIMARY KEY,hostname TEXT,distro TEXT,version TEXT,arch TEXT,sha256 TEXT);
 CREATE TRIGGER IF NOT EXISTS forget_install AFTER DELETE ON devices BEGIN DELETE FROM node_installs WHERE id=OLD.id; END;
 CREATE TABLE IF NOT EXISTS node_scans(id INTEGER PRIMARY KEY, hash BLOB UNIQUE NOT NULL);
 CREATE TRIGGER IF NOT EXISTS forget_node_scan AFTER DELETE ON devices BEGIN DELETE FROM node_scans WHERE id=OLD.id; END;
 CREATE TRIGGER IF NOT EXISTS revoke_node_scan AFTER UPDATE OF driver,target ON devices
 WHEN OLD.driver<>NEW.driver OR OLD.target<>NEW.target BEGIN DELETE FROM node_scans WHERE id=OLD.id; END;
 CREATE TABLE IF NOT EXISTS managed_nodes(id INTEGER PRIMARY KEY,username TEXT NOT NULL,host_key BLOB NOT NULL);
 CREATE TRIGGER IF NOT EXISTS forget_managed AFTER DELETE ON devices BEGIN DELETE FROM managed_nodes WHERE id=OLD.id; END;
 CREATE TABLE IF NOT EXISTS port_policy(scope TEXT,device TEXT,port TEXT,body BLOB,PRIMARY KEY(scope,device,port));
 CREATE TRIGGER IF NOT EXISTS cancel_pending AFTER INSERT ON devices BEGIN
 DELETE FROM invitations WHERE name=NEW.name OR target=NEW.target;
 END;
 CREATE TRIGGER IF NOT EXISTS revoke_on_edit AFTER UPDATE OF name,driver,target ON devices
 WHEN OLD.name<>NEW.name OR OLD.driver<>NEW.driver OR OLD.target<>NEW.target BEGIN
 DELETE FROM invitations WHERE name IN (OLD.name,NEW.name) OR target IN (OLD.target,NEW.target);
 END;
 CREATE TRIGGER IF NOT EXISTS forget_policy AFTER DELETE ON devices BEGIN
 DELETE FROM port_policy WHERE scope='asset/'||OLD.id||'/'||OLD.driver||'/'||OLD.target;
 DELETE FROM invitations WHERE name=OLD.name OR target=OLD.target;
 END;
 CREATE TRIGGER IF NOT EXISTS move_policy AFTER UPDATE OF name,driver,target ON devices BEGIN
 DELETE FROM port_policy WHERE scope='asset/'||OLD.id||'/'||OLD.driver||'/'||OLD.target AND (NEW.driver<>OLD.driver OR NEW.target<>OLD.target);
 UPDATE port_policy SET device=NEW.name WHERE scope='asset/'||OLD.id||'/'||OLD.driver||'/'||OLD.target AND device=OLD.name;
 END;` + networkSchema + switchSchema + accessSchema + operationSchema + credentialSchema + nodePlanSchema)
	if err != nil {
		return nil, err
	}
	if err := ensureOperationSources(db); err != nil {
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
	inv.credentialRoutes(mux, acl)
	mux.HandleFunc("GET /api/v1/topology/labels", acl.require("", inv.environmentLabels))
	mux.HandleFunc("PUT /api/v1/topology/labels", record(db, "device.environment", acl.require("devices", inv.environmentLabels)))
	if inv.reg != nil {
		mux.HandleFunc("GET /api/v1/join-scripts", acl.require("devices", inv.pending))
		mux.HandleFunc("DELETE /api/v1/join-scripts/{name}", record(db, "device.revoke", acl.require("devices", inv.pending)))
		mux.HandleFunc("POST /api/v1/join-scripts", record(db, "device.invite", acl.require("devices", inv.scripts)))
	}
	mux.HandleFunc("GET /devices.js", acl.require("", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		io.WriteString(w, nodePlanJS)
		io.WriteString(w, diagnosticsJS)
		io.WriteString(w, devicesJS)
	}))

	mux.HandleFunc("GET /switch_ports.js", acl.require("", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		io.WriteString(w, switchPortsJS)
	}))
	mux.HandleFunc("GET /api/v1/devices/{id}/ports", acl.require("", inv.switchPorts))
	mux.HandleFunc("PUT /api/v1/devices/{id}/ports", record(db, "config.ports", acl.require("network", inv.switchPorts)))
	mux.HandleFunc("POST /api/v1/lab/ports/preview", record(db, "lab.plan", acl.require("network", next.ServeHTTP)))
	mux.HandleFunc("GET /bond.js", acl.require("", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		io.WriteString(w, bondJS)
	}))
	mux.HandleFunc("POST /api/v1/lab/bond/preview", record(db, "lab.plan", acl.require("network", next.ServeHTTP)))
	mux.HandleFunc("GET /network.js", acl.require("", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		io.WriteString(w, networkJS)
	}))
	mux.HandleFunc("POST /api/v1/network/bond", record(db, "config.bondApply", acl.require("apply", inv.applyBond)))
	mux.HandleFunc("GET /api/v1/network", acl.require("", inv.network))
	mux.HandleFunc("PUT /api/v1/network", record(db, "config.network", acl.require("network", inv.network)))
	mux.HandleFunc("GET /qos.js", acl.require("", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		io.WriteString(w, qosJS)
	}))
	mux.HandleFunc("POST /api/v1/qos/apply", record(db, "config.apply", acl.require("apply", inv.applyNIC)))
	mux.HandleFunc("GET /api/v1/qos", acl.require("", inv.qos))
	mux.HandleFunc("GET /api/v1/devices/{id}/qos", acl.require("scan", inv.readDeviceQoS))
	mux.HandleFunc("PUT /api/v1/qos", record(db, "config.qos", acl.require("qos", inv.qos)))
	mux.HandleFunc("GET /api/v1/devices", acl.require("", inv.list))
	mux.HandleFunc("POST /api/v1/devices/auth", record(db, "session.verify", acl.require("", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })))
	mux.HandleFunc("POST /api/v1/devices", record(db, "device.add", acl.require("devices", inv.save)))
	mux.HandleFunc("PUT /api/v1/devices/{id}", record(db, "device.edit", acl.require("devices", inv.save)))
	mux.HandleFunc("DELETE /api/v1/devices/{id}", record(db, "device.delete", acl.require("devices", inv.remove)))
	mux.HandleFunc("PUT /api/v1/devices/{id}/plan", record(db, "device.plan", acl.require("devices", inv.editNodePlan)))
	mux.HandleFunc("GET /api/v1/devices/{id}/diagnostics", acl.require("scan", inv.diagnostics))
	mux.HandleFunc("POST /api/v1/devices/{id}/scan", record(db, "device.scan", acl.require("scan", inv.scan)))
	// Exclude concurrent edits while an explicit hardware write is in progress.
	var join http.Handler
	if inv.httpsAddr != "" && inv.reg != nil && inv.reg.info.Controller == inv.httpsAddr {
		join = inv.joinHandler()
	}
	applyLock := new(sync.RWMutex)
	if inv.reg != nil {
		applyLock = &inv.reg.applyLock
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		originBase := consoleOrigin(r, inv.httpsAddr)
		if originBase == "" {
			http.Error(w, "invalid console host", 403)
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			origin := r.Header.Get("Origin")
			cookieAuth := r.Header.Get("Cookie") != "" && len(r.Header.Values("Authorization")) == 0
			if len(r.Header.Values("Origin")) > 1 || (origin != "" || cookieAuth || r.Header.Get("X-GoRoCE-Session") == "cookie") && origin != originBase {
				http.Error(w, "same origin required", 403)
				return
			}
		}
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Cache-Control", "no-store")
		// Only the HTTPS join endpoints accept invitation tokens. Script
		// issuance and the console stay behind their normal permissions.
		if join != nil && r.TLS != nil && (r.URL.Path == "/api/v1/join" || strings.HasPrefix(r.URL.Path, "/api/v1/join/")) {
			if r.TLS.Version < tls.VersionTLS13 {
				http.Error(w, "node registration requires TLS 1.3", http.StatusForbidden)
				return
			}
			join.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Content-Type", "application/json")
		}
		if r.Method != "GET" && r.Method != "HEAD" && (strings.HasPrefix(r.URL.Path, "/api/v1/devices") || strings.HasPrefix(r.URL.Path, "/api/v1/credentials") || strings.HasPrefix(r.URL.Path, "/api/v1/qos") || strings.HasPrefix(r.URL.Path, "/api/v1/network")) {
			if r.URL.Path == "/api/v1/qos/apply" || r.URL.Path == "/api/v1/network/bond" {
				if !applyLock.TryLock() {
					http.Error(w, "设备正在变更，请稍后重试", 409)
					return
				}
				defer applyLock.Unlock()
			} else {
				if !applyLock.TryRLock() {
					http.Error(w, "设备正在变更，请稍后重试", 409)
					return
				}
				defer applyLock.RUnlock()
			}
		}
		mux.ServeHTTP(w, r)
	}), nil
}
func (i inventory) list(w http.ResponseWriter, r *http.Request) {
	out, _, err := i.readEnvironments(i.db)
	if err != nil {
		http.Error(w, "read failed", 500)
		return
	}
	json.NewEncoder(w).Encode(out)
}

func readAssets(db inventoryQuery) ([]asset, error) {
	rows, e := db.Query(`SELECT d.id,d.name,d.driver,d.target,d.snapshot,coalesce(c.credential,0),d.revision,p.body,
 coalesce(n.hostname,'') FROM devices d
 LEFT JOIN device_credentials c ON c.device=d.id LEFT JOIN node_plans p ON p.device=d.id
 LEFT JOIN node_installs n ON n.id=d.id ORDER BY d.name`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []asset{}
	for rows.Next() {
		var a asset
		var b, plan []byte
		if rows.Scan(&a.ID, &a.Name, &a.Driver, &a.Target, &b, &a.CredentialID, &a.Revision, &plan, &a.Hostname) != nil ||
			len(b) > 0 && json.Unmarshal(b, &a.Snapshot) != nil ||
			len(plan) > 0 && json.Unmarshal(plan, &a.Plan) != nil {
			return nil, fmt.Errorf("invalid asset")
		}
		if host := snapshotHostname(a.Snapshot); host != "" {
			a.Hostname = host
		}
		a.PendingHostname = a.Name == pendingLabel(a.Target)
		if !a.PendingHostname {
			a.LabelWarning = labelWarning(a.Driver, a.Name)
		}
		if a.Snapshot != nil && strings.HasPrefix(a.Driver, "linux-") {
			a.BondPairs = bondPairs(a.Snapshot.Interfaces)
		}
		out = append(out, a)
	}
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	annotateLLDP(out)
	return out, nil
}
func (i inventory) save(w http.ResponseWriter, r *http.Request) {
	var a deviceInput
	if !readInput(w, r, &a) {
		return
	}
	a.Name = strings.TrimSpace(a.Name)
	if len(a.Name) > 253 || a.Driver == "linux-local" {
		http.Error(w, "invalid device", 400)
		return
	}
	auditEntry(r).Target = a.Name
	if a.Plan != nil {
		if r.Method != "POST" || !strings.HasPrefix(a.Driver, "linux-") {
			http.Error(w, "仅新增服务器时可附带规划，修改已有规划请使用设备规划接口", 400)
			return
		}
		if err := a.Plan.validate(); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
	}
	bound := a.CredentialID != 0 || a.Credential != nil
	if bound {
		if !permitted(r, "credentials") {
			http.Error(w, "令牌没有此操作的权限", 403)
			return
		}
		if err := a.validateSSH(); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
	}
	tx, err := i.db.BeginTx(r.Context(), nil)
	if err != nil {
		http.Error(w, "数据库不可用", 500)
		return
	}
	defer tx.Rollback()
	var previous, target, oldName, hostname string
	var old int64
	if r.Method == "PUT" {
		if tx.QueryRow(`SELECT d.driver,d.target,coalesce(c.credential,0),d.name,
 coalesce(json_extract(d.snapshot,'$.Hostname'),json_extract(d.snapshot,'$.Hardware.Hostname'),n.hostname,'')
 FROM devices d LEFT JOIN device_credentials c ON c.device=d.id LEFT JOIN node_installs n ON n.id=d.id
 WHERE d.id=?`, r.PathValue("id")).Scan(&previous, &target, &old, &oldName, &hostname) != nil {
			http.NotFound(w, r)
			return
		}
		if old != 0 && !permitted(r, "credentials") {
			http.Error(w, "令牌没有此操作的权限", 403)
			return
		}
	}
	if a.Driver == managed || previous == managed {
		if previous != managed || a.Driver != managed || target != a.Target || bound {
			http.Error(w, "托管节点仅支持修改名称", 403)
			return
		}
	} else if a.Driver == enrolled {
		addr, e := managementAddress(a.Target)
		if e != nil {
			http.Error(w, "请填写有效节点名和管理地址", 400)
			return
		}
		a.Target = addr
	} else if bound {
		if a.Credential != nil {
			a.CredentialID, err = i.writeCredential(tx, 0, *a.Credential)
		} else {
			_, err = i.readCredential(tx, a.CredentialID)
		}
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
	} else if strings.HasPrefix(a.Driver, "linux-") && !i.legacy && (previous == enrolled || !strings.HasPrefix(previous, "linux-") || old != 0 || a.Target != target) {
		http.Error(w, "请选择 SSH 凭据", 403)
		return
	} else if _, err := i.open(a.Driver, a.Target); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	if a.Driver == enrolled || (bound && strings.HasPrefix(a.Driver, "linux-")) {
		var conflict bool
		if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM devices WHERE driver LIKE 'linux-%' AND target=? AND id<>?)", a.Target, r.PathValue("id")).Scan(&conflict); err != nil {
			http.Error(w, "数据库不可用", 500)
			return
		}
		if conflict {
			http.Error(w, "服务器管理地址已录入", 409)
			return
		}
	}
	var id int64
	if r.Method == "PUT" {
		id, _ = strconv.ParseInt(r.PathValue("id"), 10, 64)
	}
	if a.Name == "" {
		a.Name = pendingLabel(a.Target)
		if target == a.Target && usableHostname(hostname) {
			a.Name = hostname
		}
	} else if a.Name != oldName || previous != a.Driver {
		if warning := labelWarning(a.Driver, a.Name); warning != "" || len(a.Name) > 100 {
			if warning == "" {
				warning = "Device label exceeds 100 characters."
			}
			http.Error(w, warning, 400)
			return
		}
	}
	if taken, err := labelTaken(tx, a.Name, id); err != nil || taken {
		http.Error(w, "设备名称或接入目标冲突", 409)
		return
	}
	var res sql.Result
	if r.Method == "POST" {
		res, err = tx.Exec("INSERT INTO devices(name,driver,target) VALUES(?,?,?)", a.Name, a.Driver, a.Target)
		if err == nil {
			id, err = res.LastInsertId()
		}
	} else {
		res, err = tx.Exec("UPDATE devices SET name=?,driver=?,target=?,snapshot=CASE WHEN driver=? AND target=? THEN snapshot END,revision=revision+1 WHERE id=?", a.Name, a.Driver, a.Target, a.Driver, a.Target, id)
	}
	if err != nil {
		http.Error(w, "设备名称或接入目标冲突", 409)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		http.NotFound(w, r)
		return
	}
	if old != a.CredentialID {
		if _, err = tx.Exec("DELETE FROM device_credentials WHERE device=?", id); err == nil && bound {
			_, err = tx.Exec("INSERT INTO device_credentials(device,credential) VALUES(?,?)", id, a.CredentialID)
		}
	}
	if err == nil && a.Environment != nil {
		label := strings.TrimSpace(*a.Environment)
		if !validEnvironment(label) {
			http.Error(w, "Invalid environment label", 400)
			return
		}
		err = setEnvironment(tx, memberKey(asset{ID: id}), label)
	}
	if err == nil && a.Plan != nil {
		err = a.Plan.store(tx, id)
	}
	if err != nil || tx.Commit() != nil {
		http.Error(w, "无法保存设备凭据或规划", 500)
		return
	}
	i.diagnosticsPool.invalidate(id, 0)
	auditEntry(r).Target = a.Name + " #" + strconv.FormatInt(id, 10)
	if a.Plan != nil {
		auditEntry(r).Target += a.Plan.summary()
	}
	if old != 0 || bound {
		auditEntry(r).Target += fmt.Sprintf(" · SSH #%d → #%d", old, a.CredentialID)
		if a.Credential != nil {
			auditEntry(r).Target += " · " + a.Credential.Name
		}
	}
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
	if id, err := strconv.ParseInt(r.PathValue("id"), 10, 64); err == nil && id > 0 {
		i.diagnosticsPool.invalidate(id, 0)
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
func (i inventory) openScan(id string) (asset, driver.Driver, int, error) {
	var a asset
	if i.db.QueryRow("SELECT id,driver,target,revision,coalesce(credential,0) FROM devices LEFT JOIN device_credentials ON device=id WHERE id=?", id).Scan(&a.ID, &a.Driver, &a.Target, &a.Revision, &a.CredentialID) != nil {
		return a, nil, 404, fmt.Errorf("找不到设备")
	}
	if a.Driver == enrolled {
		return a, nil, 409, fmt.Errorf("请先在节点执行 Join 脚本，完成托管后自动扫描")
	}
	var d driver.Driver
	var e error
	if a.Driver == managed {
		d, e = i.openManaged(id, a.Target)
	} else {
		d, e = i.openDevice(a.Driver, a.Target, a.CredentialID)
	}
	if e != nil {
		return a, nil, 400, e
	}
	return a, d, 200, nil
}

func (i inventory) snapshot(parent context.Context, id string) ([]byte, int, error) {
	a, d, code, err := i.openScan(id)
	if err != nil {
		return nil, code, err
	}
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	s, e := d.Snapshot(ctx)
	if e != nil {
		if a.CredentialID != 0 {
			return nil, 502, connectionError(e)
		}
		return nil, 502, fmt.Errorf("采集失败，已保留上次快照 · %w", e)
	}
	b, e := json.Marshal(s)
	if e != nil {
		return nil, 500, fmt.Errorf("invalid snapshot")
	}
	var res sql.Result
	if host := snapshotHostname(&s); usableHostname(host) {
		res, e = i.db.Exec(`UPDATE devices SET snapshot=?,revision=revision+1,
 name=CASE WHEN name=? AND NOT EXISTS(SELECT 1 FROM devices WHERE name=? COLLATE NOCASE AND id<>?)
 THEN ? ELSE name END WHERE id=? AND revision=?`, string(b), pendingLabel(a.Target), host, id, host, id, a.Revision)
	} else {
		res, e = i.db.Exec("UPDATE devices SET snapshot=?,revision=revision+1 WHERE id=? AND revision=?", string(b), id, a.Revision)
	}
	if e != nil {
		return nil, 500, fmt.Errorf("save failed")
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, 409, fmt.Errorf("device changed during scan")
	}
	return b, 200, nil
}
