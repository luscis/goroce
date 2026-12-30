package controller

import (
	"compress/gzip"
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/fabric"
	"github.com/luscis/goroce/internal/tokenfile"
	"github.com/luscis/goroce/internal/webui"
)

type asset struct {
	PermissionLabels     []string                   `json:",omitempty"`
	QoSAlerts            map[string][]qosDifference `json:",omitempty"`
	AccessMethod         string                     `json:",omitempty"`
	ConnectionStatus     string                     `json:",omitempty"`
	DiagnosticIntervalMS int64                      `json:",omitempty"`
	Sync                 *syncStatus                `json:",omitempty"`
	Environment          string                     `json:",omitempty"`
	EnvironmentID        string                     `json:",omitempty"`
	LLDPPeers            map[string]lldpPeer        `json:",omitempty"`
	PendingHostname      bool                       `json:",omitempty"`
	LabelWarning         string                     `json:",omitempty"`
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
	admin           *administrator
	tasks           *taskQueue
	hostKeys        *hostApprovals
	mailer          *mailNotifier
	performance     *monitor
	syncer          *deviceSync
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
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	_, err = tx.Exec(`CREATE TABLE IF NOT EXISTS devices (
 id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT UNIQUE NOT NULL,
 driver TEXT NOT NULL,target TEXT NOT NULL,snapshot TEXT, revision INTEGER DEFAULT 0,
 access_method TEXT NOT NULL DEFAULT '', UNIQUE(driver,target));
 CREATE TABLE IF NOT EXISTS port_policy(scope TEXT,device TEXT,port TEXT,body BLOB,PRIMARY KEY(scope,device,port));`)
	if err != nil {
		return nil, err
	}
	if err := migrateLinuxAccess(tx); err != nil {
		return nil, err
	}
	_, err = tx.Exec(`CREATE TABLE IF NOT EXISTS environment_labels(anchor TEXT PRIMARY KEY,label TEXT NOT NULL);
 CREATE TRIGGER IF NOT EXISTS forget_environment AFTER DELETE ON devices BEGIN
 DELETE FROM environment_labels WHERE anchor='device:'||OLD.id;
 END;
 CREATE TABLE IF NOT EXISTS invitations(hash BLOB PRIMARY KEY,name TEXT UNIQUE,target TEXT UNIQUE,expires INTEGER NOT NULL);
 CREATE TRIGGER IF NOT EXISTS forget_credential AFTER DELETE ON devices BEGIN DELETE FROM device_credentials WHERE device=OLD.id; END;
 CREATE TABLE IF NOT EXISTS join_reports(hash BLOB PRIMARY KEY,arch TEXT NOT NULL,report BLOB NOT NULL);
 CREATE TRIGGER IF NOT EXISTS forget_report AFTER DELETE ON invitations BEGIN DELETE FROM join_reports WHERE hash=OLD.hash; END;
 CREATE TABLE IF NOT EXISTS node_installs(id INTEGER PRIMARY KEY,hostname TEXT,distro TEXT,version TEXT,arch TEXT,sha256 TEXT);
 CREATE TRIGGER IF NOT EXISTS forget_install AFTER DELETE ON devices BEGIN DELETE FROM node_installs WHERE id=OLD.id; END;
 CREATE TABLE IF NOT EXISTS node_scans(id INTEGER PRIMARY KEY, hash BLOB UNIQUE NOT NULL, expires INTEGER NOT NULL);
 CREATE TRIGGER IF NOT EXISTS forget_node_scan AFTER DELETE ON devices BEGIN DELETE FROM node_scans WHERE id=OLD.id; END;
 CREATE TRIGGER IF NOT EXISTS revoke_node_scan AFTER UPDATE OF driver,target ON devices
 WHEN OLD.driver<>NEW.driver OR OLD.target<>NEW.target BEGIN DELETE FROM node_scans WHERE id=OLD.id; END;
 CREATE TABLE IF NOT EXISTS managed_nodes(id INTEGER PRIMARY KEY,username TEXT NOT NULL,host_key BLOB NOT NULL);
 CREATE TRIGGER IF NOT EXISTS forget_managed AFTER DELETE ON devices BEGIN DELETE FROM managed_nodes WHERE id=OLD.id; END;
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
 END;` + networkSchema + switchSchema + accessSchema + operationSchema + credentialSchema + nodePlanSchema + syncSchema + mailSchema + eventSchema + qosAlertSchema + taskSchema)
	if err != nil {
		return nil, err
	}
	if err := migrateDeviceScope(tx); err != nil {
		return nil, err
	}
	// Legacy scan credentials have no issue time. Give them one renewal
	// window on upgrade, without extending their lifetime on restart.
	var hasExpiry bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('node_scans') WHERE name='expires')").Scan(&hasExpiry); err != nil {
		return nil, err
	}
	if !hasExpiry {
		if _, err := tx.Exec("ALTER TABLE node_scans ADD COLUMN expires INTEGER NOT NULL DEFAULT 0"); err != nil {
			return nil, err
		}
		if _, err := tx.Exec("UPDATE node_scans SET expires=unixepoch()+?", tokenfile.DefaultDays*86400); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if err := ensureOperationSources(db); err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	if inv.admin == nil {
		inv.admin = &administrator{read: staticTokenSource(token), days: tokenfile.DefaultDays}
	}
	acl := accessControl{db: db, admin: inv.admin, sessions: &sessions{active: make(map[[32]byte]loginSession)}}
	applyLock := new(sync.RWMutex)
	if inv.reg != nil {
		applyLock = &inv.reg.applyLock
	}
	inv.tasks = &taskQueue{db: db, lock: applyLock}
	mux.HandleFunc("GET /api/v1/tasks", acl.require("", inv.tasks.list))
	mux.HandleFunc("GET /api/v1/tasks/{id}", acl.require("", inv.tasks.list))
	acl.routes(mux)
	// Browser-only WebSocket upgrade. REST wrappers cannot hijack the connection.
	mux.HandleFunc("GET /console/devices/{id}", acl.require("console", inv.terminalHandler(acl)))
	webui.RegisterInventory(mux, func(h http.HandlerFunc) http.HandlerFunc { return acl.require("", h) })
	if inv.performance != nil {
		serve := acl.require("scan", func(w http.ResponseWriter, r *http.Request) {
			if err := inv.performance.refreshPartitions(inv); err != nil {
				http.Error(w, "Monitor environments unavailable", 503)
				return
			}
			next.ServeHTTP(w, r)
		})
		for _, path := range []string{"performance", "performance/stream", "performance/traffic", "performance/trend", "performance/congestion", "events", "events/{id}"} {
			mux.HandleFunc("GET /api/v1/"+path, serve)
		}
	}
	// Default deny, including HTML with the embedded fabric and all monitoring endpoints.
	// Keep scoped sessions out of the global plan, lab and monitor routers.
	scopedConsole := sync.OnceValue(func() http.Handler {
		return consoleView(fabric.Plan{}, false, db, false)
	})
	mux.Handle("/", acl.require("", func(w http.ResponseWriter, r *http.Request) {
		if requestScope(r) != nil {
			scopedConsole().ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	}))
	mux.HandleFunc("GET /login", inv.login.page)
	mux.Handle("GET /logo.svg", next)
	mux.Handle("GET /goroce.svg", next)
	mux.Handle("GET /goroce-mark.svg", next)
	mux.HandleFunc("POST /api/v1/lab/preview", record(db, "lab.plan", acl.require("qos", next.ServeHTTP)))
	mux.HandleFunc("POST /api/v1/lab", record(db, "lab.control", next.ServeHTTP))
	if inv.mailer == nil {
		inv.mailer = newMailNotifier()
	}
	if err := inv.loadMail(); err != nil {
		return nil, err
	}
	inv.mailRoutes(mux, acl)
	inv.hostKeys = &hostApprovals{}
	inv.credentialRoutes(mux, acl)
	mux.HandleFunc("PUT /api/v1/devices/permission-labels", record(db, "device.permissions", acl.require("admin", inv.permissionLabels)))
	mux.HandleFunc("GET /api/v1/topology/labels", acl.require("", inv.environmentLabels))
	mux.HandleFunc("POST /api/v1/topology/labels", record(db, "device.environment", acl.require("devices", inv.environmentLabels)))
	mux.HandleFunc("PUT /api/v1/topology/labels", record(db, "device.environment", acl.require("devices", inv.environmentLabels)))
	if inv.reg != nil {
		mux.HandleFunc("GET /api/v1/join-scripts", acl.require("devices", inv.pending))
		mux.HandleFunc("DELETE /api/v1/join-scripts/{name}", record(db, "device.revoke", acl.require("devices", inv.pending)))
		mux.HandleFunc("POST /api/v1/join-scripts", record(db, "device.invite", acl.require("devices", inv.scripts)))
	}

	mux.HandleFunc("GET /api/v1/devices/{id}/ports", acl.require("", inv.switchPorts))
	mux.HandleFunc("PUT /api/v1/devices/{id}/ports", record(db, "config.ports", acl.require("network", inv.switchPorts)))
	mux.HandleFunc("POST /api/v1/devices/{id}/ports/lacp/apply", record(db, "config.lacpApply", acl.require("apply", inv.switchPortCommand)))
	mux.HandleFunc("POST /api/v1/devices/{id}/ports/lacp/read", record(db, "device.lacpRead", acl.require("scan", inv.switchPortCommand)))
	mux.HandleFunc("POST /api/v1/devices/{id}/ports/lldp/read", record(db, "device.lldpRead", acl.require("scan", inv.switchPortCommand)))
	mux.HandleFunc("POST /api/v1/devices/{id}/ports/lldp/apply", record(db, "config.lldpApply", acl.require("apply", inv.switchPortCommand)))
	mux.HandleFunc("POST /api/v1/devices/{id}/ports/vlan/read", record(db, "device.vlanRead", acl.require("scan", inv.switchPortCommand)))
	mux.HandleFunc("POST /api/v1/devices/{id}/ports/vlan/apply", record(db, "config.vlanApply", acl.require("apply", inv.switchPortCommand)))
	mux.HandleFunc("POST /api/v1/lab/ports/preview", record(db, "lab.plan", acl.require("network", next.ServeHTTP)))
	mux.HandleFunc("POST /api/v1/lab/bond/preview", record(db, "lab.plan", acl.require("network", next.ServeHTTP)))
	mux.HandleFunc("POST /api/v1/network/bond", record(db, "config.bondApply", acl.require("apply", inv.applyBond)))
	mux.HandleFunc("GET /api/v1/network", acl.require("", inv.network))
	mux.HandleFunc("PUT /api/v1/network", record(db, "config.network", acl.require("network", inv.network)))
	mux.HandleFunc("POST /api/v1/devices/{id}/lossless-service", record(db, "config.installService", acl.require("apply", inv.installLosslessService)))
	mux.HandleFunc("POST /api/v1/qos/apply", record(db, "config.apply", acl.require("apply", inv.applyNIC)))
	mux.HandleFunc("GET /api/v1/qos", acl.require("", inv.qos))
	mux.HandleFunc("POST /api/v1/devices/{id}/qos/apply", record(db, "config.switchApply", acl.require("apply", inv.switchQoS)))
	mux.HandleFunc("POST /api/v1/devices/{id}/qos/check", record(db, "device.qosCheck", acl.require("scan", inv.checkSwitchQoS)))
	mux.HandleFunc("GET /api/v1/devices/{id}/qos", acl.require("scan", inv.readDeviceQoS))
	mux.HandleFunc("PUT /api/v1/qos", record(db, "config.qos", acl.require("qos", inv.qos)))
	mux.HandleFunc("GET /api/v1/navigation", acl.require("", inv.list))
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
			portApply := strings.HasSuffix(r.URL.Path, "/ports/lacp/apply") || strings.HasSuffix(r.URL.Path, "/ports/lldp/apply") || strings.HasSuffix(r.URL.Path, "/ports/vlan/apply")
			// Confirmations take the exclusive lock in the task worker.
			if !portApply && !strings.HasSuffix(r.URL.Path, "/qos/apply") && r.URL.Path != "/api/v1/network/bond" {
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
	view, err := i.readEnvironments(i.db)
	if err != nil {
		http.Error(w, "read failed", 500)
		return
	}
	view.restrict(requestScope(r))
	if i.syncer != nil {
		for k := range view.Devices {
			period, _ := i.diagnosticTiming(view.Devices[k].Driver)
			view.Devices[k].DiagnosticIntervalMS = period.Milliseconds()
		}
	}
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path == "/api/v1/devices" {
		json.NewEncoder(w).Encode(view.Devices)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Vary", "Accept-Encoding")
	var dst io.Writer = w
	for _, coding := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		if strings.EqualFold(strings.TrimSpace(coding), "gzip") {
			w.Header().Set("Content-Encoding", "gzip")
			z, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
			defer z.Close()
			dst = z
			break
		}
	}
	json.NewEncoder(dst).Encode(view)
}

func readAssets(db inventoryQuery) ([]asset, error) {
	rows, e := db.Query(`SELECT d.id,d.name,d.driver,d.target,d.snapshot,coalesce(c.credential,0),d.revision,p.body,
 coalesce(n.hostname,''),coalesce(s.attempted,0),coalesce(s.failed,0),d.access_method,EXISTS(SELECT 1 FROM managed_nodes WHERE id=d.id),q.body,d.permission_labels FROM devices d
 LEFT JOIN switch_qos_alerts q ON q.device=d.id
 LEFT JOIN device_sync s ON s.device=d.id
 LEFT JOIN device_credentials c ON c.device=d.id LEFT JOIN node_plans p ON p.device=d.id
 LEFT JOIN node_installs n ON n.id=d.id ORDER BY d.name`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []asset{}
	type payload struct {
		snapshot, plan []byte
		registered     bool
	}
	var payloads []payload
	for rows.Next() {
		var a asset
		var b, plan, alerts, labels []byte
		var attempted int64
		var failed, registered bool
		if rows.Scan(&a.ID, &a.Name, &a.Driver, &a.Target, &b, &a.CredentialID, &a.Revision, &plan, &a.Hostname, &attempted, &failed, &a.AccessMethod, &registered, &alerts, &labels) != nil ||
			json.Unmarshal(labels, &a.PermissionLabels) != nil ||
			len(alerts) > 0 && json.Unmarshal(alerts, &a.QoSAlerts) != nil {
			return nil, fmt.Errorf("invalid asset")
		}
		if a.AccessMethod == "" && driver.IsSwitch(a.Driver) {
			a.AccessMethod = driver.DefaultSwitchProtocol(a.Driver)
		}
		if attempted > 0 {
			a.Sync = &syncStatus{Attempted: time.UnixMilli(attempted).UTC(), Failed: failed}
		}
		out = append(out, a)
		payloads = append(payloads, payload{b, plan, registered})
	}
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	// Exhaust rows and release the single SQLite connection before decoding.
	for k, raw := range payloads {
		a := &out[k]
		if len(raw.snapshot) > 0 && json.Unmarshal(raw.snapshot, &a.Snapshot) != nil ||
			len(raw.plan) > 0 && json.Unmarshal(raw.plan, &a.Plan) != nil {
			return nil, fmt.Errorf("invalid asset")
		}
		a.ConnectionStatus = a.connectionStatus(raw.registered)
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
	}
	annotateLLDP(out)
	return out, nil
}
func (i inventory) save(w http.ResponseWriter, r *http.Request) {
	var a deviceInput
	if !readInput(w, r, &a) {
		return
	}
	scoped := requestScope(r) != nil
	if scoped && (a.Environment != nil || a.Credential != nil || a.CredentialID != 0 || a.Plan != nil) {
		http.Error(w, "仅可修改设备编号", 403)
		return
	}
	keepMethod := a.AccessMethod == "" && (driver.IsSwitch(a.Driver) || scoped && a.Driver == driver.LinuxSSH)
	mode, method, err := normalizeAccess(a.Driver, a.AccessMethod)
	if err != nil || (method == accessJoin && (a.CredentialID != 0 || a.Credential != nil)) {
		http.Error(w, "无效的接入方式或凭据", 400)
		return
	}
	a.Driver, a.AccessMethod = mode, method
	a.Name = strings.TrimSpace(a.Name)
	if len(a.Name) > 253 {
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
	if bound && !permitted(r, "credentials") {
		http.Error(w, "令牌没有此操作的权限", 403)
		return
	}
	tx, err := i.db.BeginTx(r.Context(), nil)
	if err != nil {
		http.Error(w, "数据库不可用", 500)
		return
	}
	defer tx.Rollback()
	var previous, previousMethod, target, oldName, hostname string
	var registered bool
	var old int64
	if r.Method == "PUT" {
		if tx.QueryRow(`SELECT d.driver,d.access_method,EXISTS(SELECT 1 FROM managed_nodes WHERE id=d.id),d.target,coalesce(c.credential,0),d.name,
 coalesce(json_extract(d.snapshot,'$.Hostname'),json_extract(d.snapshot,'$.Hardware.Hostname'),n.hostname,'')
 FROM devices d LEFT JOIN device_credentials c ON c.device=d.id LEFT JOIN node_installs n ON n.id=d.id
 WHERE d.id=?`, r.PathValue("id")).Scan(&previous, &previousMethod, &registered, &target, &old, &oldName, &hostname) != nil {
			http.NotFound(w, r)
			return
		}
		if !scoped && old != 0 && !permitted(r, "credentials") {
			http.Error(w, "令牌没有此操作的权限", 403)
			return
		}
	}
	// A legacy spelling and its model ID are the same driver. Keep the
	// existing key so an edit cannot detach policies or clear a snapshot.
	if previous != "" && driver.ModelDriver(previous) == driver.ModelDriver(a.Driver) {
		a.Driver = previous
		if keepMethod && previousMethod != "" {
			method, a.AccessMethod = previousMethod, previousMethod
		}
	}
	if scoped {
		// The grant must not become a way to connect to a different target.
		protocol := previousMethod
		if protocol == "" {
			protocol = driver.DefaultSwitchProtocol(previous)
		}
		if previous != a.Driver || target != a.Target || a.AccessMethod != protocol {
			http.Error(w, "仅可修改设备编号", 403)
			return
		}
		a.CredentialID, a.AccessMethod, method = old, previousMethod, previousMethod
	} else if bound {
		if err := a.validateDirect(); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
	} else if method == accessTelnet {
		http.Error(w, errTelnetCredential.Error(), 400)
		return
	}
	if previous != "" && previousMethod != method && (previousMethod == accessJoin || method == accessJoin) {
		http.Error(w, "请通过 Join 脚本切换接入方式", 403)
		return
	}
	if registered {
		if method != accessJoin || target != a.Target || bound {
			http.Error(w, "托管节点仅支持修改名称", 403)
			return
		}
	} else if method == accessJoin {
		addr, e := managementAddress(a.Target)
		if e != nil {
			http.Error(w, "请填写有效节点名和管理地址", 400)
			return
		}
		a.Target = addr
	} else if bound {
		var c credentialInput
		if a.Credential != nil {
			c = *a.Credential
			a.CredentialID, err = i.writeCredential(tx, 0, c)
		} else {
			c, err = i.readCredential(tx, a.CredentialID)
		}
		if err == nil {
			err = c.validateFor(method)
		}
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
	} else if strings.HasPrefix(a.Driver, "linux-") && !scoped && !i.legacy && (previousMethod != accessSSH || old != 0 || a.Target != target) {
		http.Error(w, "请选择 SSH 凭据", 403)
		return
	} else if !scoped {
		if _, err := i.open(a.Driver, a.Target); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
	}
	if method == accessJoin || (bound && strings.HasPrefix(a.Driver, "linux-")) {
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
		res, err = tx.Exec("INSERT INTO devices(name,driver,target,access_method) VALUES(?,?,?,?)", a.Name, a.Driver, a.Target, method)
		if err == nil {
			id, err = res.LastInsertId()
		}
	} else {
		res, err = tx.Exec("UPDATE devices SET name=?,driver=?,target=?,access_method=?,snapshot=CASE WHEN driver=? AND target=? THEN snapshot END,revision=revision+1 WHERE id=?", a.Name, a.Driver, a.Target, method, a.Driver, a.Target, id)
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
	if err == nil && (previous != a.Driver || previousMethod != method || target != a.Target || old != a.CredentialID) {
		err = setSyncTarget(tx, id, method != accessJoin && permitted(r, "scan"))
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
		protocol := "SSH"
		if method == accessTelnet {
			protocol = "Telnet"
		}
		auditEntry(r).Target += fmt.Sprintf(" · %s #%d → #%d", protocol, old, a.CredentialID)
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
		if i.syncer != nil {
			i.syncer.samples.Delete(id)
		}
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
		i.offerHostKey(w, r, err)
		http.Error(w, err.Error(), code)
		return
	}
	if requestScope(r) != nil {
		// Raw neighbor reports can name devices outside the scope. Only
		// navigation has the full LLDP index needed to resolve them safely.
		var snap driver.Snapshot
		if json.Unmarshal(b, &snap) != nil {
			http.Error(w, "invalid snapshot", 500)
			return
		}
		snap.Neighbors = nil
		json.NewEncoder(w).Encode(snap)
		return
	}
	w.Write(b)
}
func (i inventory) scanAsset(id string) (asset, int, error) {
	var a asset
	var registered, failed bool
	if i.db.QueryRow(`SELECT id,driver,target,revision,coalesce(credential,0),access_method,EXISTS(SELECT 1 FROM managed_nodes WHERE id=devices.id),
 name,EXISTS(SELECT 1 FROM device_sync WHERE device=devices.id AND failed=1)
 FROM devices LEFT JOIN device_credentials ON device=id WHERE id=?`, id).Scan(&a.ID, &a.Driver, &a.Target, &a.Revision, &a.CredentialID, &a.AccessMethod, &registered, &a.Name, &failed) != nil {
		return a, 404, fmt.Errorf("找不到设备")
	}
	if failed {
		a.Sync = &syncStatus{Failed: true}
	}
	if a.AccessMethod == accessJoin && !registered {
		return a, 409, fmt.Errorf("请先在节点执行 Join 脚本，完成托管后自动扫描")
	}
	return a, 200, nil
}

func (i inventory) scanDriver(a asset) (driver.Driver, error) {
	if a.AccessMethod == accessJoin {
		return i.openManaged(strconv.FormatInt(a.ID, 10), a.Target)
	}
	return i.openDevice(a.Driver, a.AccessMethod, a.Target, a.CredentialID)
}

func (i inventory) snapshot(parent context.Context, id string) ([]byte, int, error) {
	if i.syncer != nil {
		key, _ := strconv.ParseInt(id, 10, 64)
		release := i.syncer.claimManual(parent, key)
		if release == nil {
			return nil, 408, parent.Err()
		}
		defer release()
	}
	a, code, err := i.scanAsset(id)
	if err != nil {
		return nil, code, err
	}
	return i.collectSnapshot(parent, a, false, false)
}

func (i inventory) collectSnapshot(parent context.Context, a asset, background, independent bool) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(parent, driver.SnapshotTimeout(a.Driver))
	defer cancel()
	d, e := i.scanDriver(a)
	var s driver.Snapshot
	if e == nil {
		s, e = d.Snapshot(ctx)
		// Optional tables can time out after counters have already arrived.
		// Do not replace the last complete inventory with a timed-out scan.
		if e == nil && driver.IsSwitch(a.Driver) {
			e = ctx.Err()
		}
	}
	if e != nil {
		if parent.Err() == nil {
			result, err := i.db.Exec(`INSERT INTO device_sync(device,attempted,failed)
 SELECT id,?,1 FROM devices WHERE id=? AND revision=?
 ON CONFLICT(device) DO UPDATE SET attempted=excluded.attempted,failed=1,enabled=1`, time.Now().UnixMilli(), a.ID, a.Revision)
			if err != nil {
				return nil, 500, fmt.Errorf("save sync status failed")
			}
			if n, _ := result.RowsAffected(); n == 1 && (a.Sync == nil || !a.Sync.Failed) {
				i.mailer.enqueue(mailEvent{Topic: "scan", Device: a.Name, At: time.Now()})
			}
		}
		if d == nil {
			return nil, 400, e
		}
		if a.CredentialID != 0 {
			return nil, 502, connectionError(e)
		}
		return nil, 502, fmt.Errorf("采集失败，已保留上次快照 · %w", e)
	}
	if independent {
		// Serialize publication with diagnostics and recheck the revision
		// in the transaction after the slow read has completed.
		release := i.syncer.claim(parent, a.ID, true)
		if release == nil {
			return nil, 408, parent.Err()
		}
		defer release()
	}
	if s.Time.IsZero() {
		s.Time = time.Now().UTC()
	}
	b, e := json.Marshal(s)
	if e != nil {
		return nil, 500, fmt.Errorf("invalid snapshot")
	}
	tx, e := i.db.BeginTx(parent, nil)
	if e != nil {
		return nil, 500, fmt.Errorf("save failed")
	}
	defer tx.Rollback()
	increment := 1
	if background {
		var previous []byte
		if err := tx.QueryRow("SELECT snapshot FROM devices WHERE id=? AND revision=?", a.ID, a.Revision).Scan(&previous); err != nil {
			return nil, 409, fmt.Errorf("device changed during scan")
		}
		if sameInventory(previous, b) {
			increment = 0
		}
	}
	host := snapshotHostname(&s)
	res, e := tx.Exec(`UPDATE devices SET snapshot=?,revision=revision+?,
 name=CASE WHEN ? AND name=? AND NOT EXISTS(SELECT 1 FROM devices WHERE name=? COLLATE NOCASE AND id<>?)
 THEN ? ELSE name END WHERE id=? AND revision=?`, string(b), increment, usableHostname(host), pendingLabel(a.Target), host, a.ID, host, a.ID, a.Revision)
	if e != nil {
		return nil, 500, fmt.Errorf("save failed")
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, 409, fmt.Errorf("device changed during scan")
	}
	_, e = tx.Exec("INSERT OR REPLACE INTO device_sync(device,attempted) VALUES(?,?)", a.ID, time.Now().UnixMilli())
	if e == nil {
		e = i.reconcileSwitchQoS(tx, a, s)
	}
	if e != nil || tx.Commit() != nil {
		return nil, 500, fmt.Errorf("save sync status failed")
	}
	if a.Sync != nil && a.Sync.Failed {
		i.mailer.enqueue(mailEvent{Topic: "scan.clear", Device: a.Name, At: time.Now()})
	}
	if i.syncer != nil {
		// Independent samplers own their timeline across inventory refreshes.
		if v, ok := i.syncer.samples.Load(a.ID); ok && background && increment == 0 {
			prev := v.(diagnosticSample)
			if prev.Revision == a.Revision && (independent || prev.ReportIntervalMS > 0 || (s.LLDP == "simulated" && i.syncer.lab != nil)) {
				return b, 200, nil
			}
		}
		s.Time = time.Now().UTC()
		i.syncer.samples.Store(a.ID, diagnosticFrom(s, a.Revision+int64(increment)))
	}
	return b, 200, nil
}
