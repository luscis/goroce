package controller

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/luscis/goroce/internal/driver"
	"golang.org/x/crypto/ssh"
)

const credentialSchema = `
CREATE TABLE IF NOT EXISTS ssh_credentials(
 id INTEGER PRIMARY KEY AUTOINCREMENT,name TEXT NOT NULL UNIQUE,username TEXT NOT NULL,kind TEXT NOT NULL,encrypted BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS device_credentials(device INTEGER PRIMARY KEY,credential INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS credential_usage ON device_credentials(credential);`

// Older controllers stored a separate kind for Telnet. Keep the original
// value for authenticated decryption and normalize only after opening it.
func credentialKind(kind string) string {
	if kind == "telnet-password" {
		return "password"
	}
	return kind
}

func (c credentialInput) validateFor(method string) error {
	if method == accessTelnet {
		if c.Kind != "password" {
			return errors.New("Telnet 仅支持用户名和密码凭据")
		}
		return driver.ValidateTelnetLogin(c.User, c.Secret)
	}
	if !sshUser.MatchString(c.User) {
		return errors.New("无效的 SSH 用户名")
	}
	return nil
}

var errTelnetCredential = errors.New("Telnet 请选择已保存的用户名和密码凭据")

type credentialInput struct{ Name, User, Kind, Secret string }
type managedIdentity struct {
	Name, Target, User, Fingerprint string
	Hostname, Distro, Version, Arch string
}
type credentialInfo struct {
	ID, Uses         int64
	Name, User, Kind string
}
type deviceInput struct {
	AccessMethod         string    `json:",omitempty"`
	Environment          *string   `json:",omitempty"`
	Plan                 *nodePlan `json:",omitempty"`
	Name, Driver, Target string
	CredentialID         int64
	Credential           *credentialInput `json:",omitempty"`
}

func permitted(r *http.Request, permission string) bool {
	who, _ := r.Context().Value(identityKey{}).(identity)
	return slices.Contains(who.Permissions, "admin") || slices.Contains(who.Permissions, permission)
}

func (i inventory) credentialRoutes(mux *http.ServeMux, acl accessControl) {
	for route, action := range map[string]string{
		"GET /api/v1/credentials":         "credential.list",
		"POST /api/v1/credentials":        "credential.create",
		"PUT /api/v1/credentials/{id}":    "credential.update",
		"DELETE /api/v1/credentials/{id}": "credential.delete",
	} {
		mux.HandleFunc(route, record(i.db, action, acl.require("credentials", i.credentials)))
	}
	mux.HandleFunc("GET /api/v1/credentials/{id}/public-key", record(i.db, "credential.public", acl.require("credentials", i.credentialPublicKey)))
	mux.HandleFunc("GET /api/v1/credentials/export", record(i.db, "credential.export_list", acl.require(credentialExportPermission, i.exportChoices)))
	mux.HandleFunc("POST /api/v1/credentials/export", record(i.db, "credential.export", acl.require(credentialExportPermission, i.exportCredentials(acl.sessions))))
	mux.HandleFunc("POST /api/v1/credentials/trust-host", record(i.db, "credential.trust", acl.require("admin", i.trustHost)))
	mux.HandleFunc("POST /api/v1/devices/test", record(i.db, "device.test", acl.require("scan", i.testDevice)))
}

func readInput(w http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		if r.URL.Path == "/api/v1/join" || r.URL.Path == "/api/v1/join/check" {
			http.Error(w, "Invalid Join request body.", 400)
		} else {
			http.Error(w, "无效的请求内容", 400)
		}
		return false
	}
	return true
}

var errCredential = errors.New("凭据不可用，请检查凭据和控制器密钥")

func (i inventory) auth(c credentialInput) (ssh.AuthMethod, error) {
	if !sshUser.MatchString(c.User) {
		return nil, errors.New("无效的 SSH 用户名")
	}
	if c.Kind == "controller" && c.Secret == "" && i.signer != nil {
		return ssh.PublicKeys(i.signer), nil
	}
	return driver.SSHAuth(c.Kind, c.Secret)
}

// Authenticate the row identity and public metadata as well as the encrypted secret.
func (c credentialInput) aad(id int64) []byte {
	b, _ := json.Marshal([]any{id, c.Name, c.User, c.Kind})
	return b
}

type rowQuery interface{ QueryRow(string, ...any) *sql.Row }

func (i inventory) readCredential(db rowQuery, id int64) (credentialInput, error) {
	var c credentialInput
	var raw []byte
	if i.vault == nil || db.QueryRow("SELECT name,username,kind,encrypted FROM ssh_credentials WHERE id=?", id).Scan(&c.Name, &c.User, &c.Kind, &raw) != nil || len(raw) < i.vault.NonceSize() {
		return c, errCredential
	}
	n := i.vault.NonceSize()
	secret, err := i.vault.Open(nil, raw[:n], raw[n:], c.aad(id))
	if err != nil {
		return c, errCredential
	}
	c.Kind = credentialKind(c.Kind)
	c.Secret = string(secret)
	return c, nil
}

func (i inventory) writeCredential(tx *sql.Tx, id int64, c credentialInput) (int64, error) {
	c.Kind = credentialKind(c.Kind)
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" || len([]rune(c.Name)) > 64 || strings.ContainsAny(c.Name, "\n\r\t") {
		return 0, errors.New("凭据名称须为 1–64 个字符")
	}
	if i.vault == nil {
		return 0, errCredential
	}
	if id != 0 {
		old, err := i.readCredential(tx, id)
		if err != nil {
			return 0, err
		}
		if c.Secret == "" && old.Kind == c.Kind {
			c.Secret = old.Secret
		}
		// A shared profile must remain usable by every linked transport.
		rows, err := tx.Query(`SELECT DISTINCT d.driver,d.access_method FROM device_credentials b
 JOIN devices d ON d.id=b.device WHERE b.credential=?`, id)
		if err != nil {
			return 0, errCredential
		}
		defer rows.Close()
		for rows.Next() {
			var mode, method string
			if rows.Scan(&mode, &method) != nil {
				return 0, errCredential
			}
			_, method, err := normalizeAccess(mode, method)
			if err != nil {
				return 0, err
			}
			if err := c.validateFor(method); err != nil {
				return 0, err
			}
		}
		if rows.Err() != nil {
			return 0, errCredential
		}
	}
	// Telnet can use login names outside the SSH username format.
	if c.Kind == "password" && !sshUser.MatchString(c.User) {
		if err := driver.ValidateTelnetLogin(c.User, c.Secret); err != nil {
			return 0, err
		}
	} else if _, err := i.auth(c); err != nil {
		return 0, err
	}
	conflict := errors.New("凭据名称已存在或无法保存")
	if id == 0 {
		res, err := tx.Exec("INSERT INTO ssh_credentials(name,username,kind,encrypted) VALUES(?,?,?,X'')", c.Name, c.User, c.Kind)
		if err != nil {
			return 0, conflict
		}
		id, err = res.LastInsertId()
		if err != nil {
			return 0, errCredential
		}
	}
	nonce := make([]byte, i.vault.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return 0, errCredential
	}
	raw := i.vault.Seal(nonce, nonce, []byte(c.Secret), c.aad(id))
	if _, err := tx.Exec("UPDATE ssh_credentials SET name=?,username=?,kind=?,encrypted=? WHERE id=?", c.Name, c.User, c.Kind, raw, id); err != nil {
		return 0, conflict
	}
	if _, err := tx.Exec("UPDATE devices SET revision=revision+1 WHERE id IN (SELECT device FROM device_credentials WHERE credential=?)", id); err != nil {
		return 0, errCredential
	}
	return id, nil
}

func generateSSHKey() (string, error) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	block, err := ssh.MarshalPrivateKey(key, "GoRoCE")
	if err != nil {
		return "", err
	}
	return string(pem.EncodeToMemory(block)), nil
}

func (i inventory) credentialPublicKey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		http.Error(w, "无效的凭据编号", 400)
		return
	}
	c, err := i.readCredential(i.db, id)
	if err != nil {
		http.Error(w, errCredential.Error(), 500)
		return
	}
	if c.Kind != "key" {
		http.Error(w, "请选择 SSH 私钥凭据", 400)
		return
	}
	signer, err := ssh.ParsePrivateKey([]byte(c.Secret))
	if err != nil {
		http.Error(w, errCredential.Error(), 500)
		return
	}
	auditEntry(r).Target = fmt.Sprintf("#%d · %s", id, c.Name)
	pub := signer.PublicKey()
	json.NewEncoder(w).Encode(struct{ PublicKey, Fingerprint string }{
		strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub))), ssh.FingerprintSHA256(pub),
	})
	return
}

func (i inventory) credentials(w http.ResponseWriter, r *http.Request) {
	fail := func() { http.Error(w, errCredential.Error(), 500) }
	if r.Method == "GET" {
		rows, err := i.db.Query(`SELECT c.id,c.name,c.username,c.kind,count(b.device) FROM ssh_credentials c
    LEFT JOIN device_credentials b ON b.credential=c.id GROUP BY c.id ORDER BY c.name`)
		if err != nil {
			fail()
			return
		}
		defer rows.Close()
		out := struct {
			Items                  []credentialInfo
			Managed                []managedIdentity
			PublicKey, Fingerprint string
		}{Items: []credentialInfo{}, Managed: []managedIdentity{}}
		if i.signer != nil {
			out.PublicKey = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(i.signer.PublicKey())))
			out.Fingerprint = ssh.FingerprintSHA256(i.signer.PublicKey())
		}
		for rows.Next() {
			var c credentialInfo
			if rows.Scan(&c.ID, &c.Name, &c.User, &c.Kind, &c.Uses) != nil {
				fail()
				return
			}
			c.Kind = credentialKind(c.Kind)
			out.Items = append(out.Items, c)
		}
		if rows.Err() != nil {
			fail()
			return
		}
		pinned, err := i.db.Query(`SELECT d.name,d.target,m.username,m.host_key,
 COALESCE(n.hostname,''),COALESCE(n.distro,''),COALESCE(n.version,''),COALESCE(n.arch,'')
 FROM managed_nodes m JOIN devices d ON m.id=d.id LEFT JOIN node_installs n ON n.id=m.id ORDER BY d.name`)
		if err != nil {
			fail()
			return
		}
		defer pinned.Close()
		for pinned.Next() {
			var n managedIdentity
			var raw []byte
			if pinned.Scan(&n.Name, &n.Target, &n.User, &raw, &n.Hostname, &n.Distro, &n.Version, &n.Arch) != nil {
				fail()
				return
			}
			host, err := ssh.ParsePublicKey(raw)
			if err != nil {
				fail()
				return
			}
			n.Fingerprint = ssh.FingerprintSHA256(host)
			out.Managed = append(out.Managed, n)
		}
		if pinned.Err() != nil {
			fail()
			return
		}
		json.NewEncoder(w).Encode(out)
		return
	}
	var id int64
	if r.Method != "POST" {
		var err error
		id, err = strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id < 1 {
			http.Error(w, "无效的凭据编号", 400)
			return
		}
	}
	if r.Method == "DELETE" {
		res, err := i.db.Exec("DELETE FROM ssh_credentials WHERE id=? AND NOT EXISTS(SELECT 1 FROM device_credentials WHERE credential=?)", id, id)
		if err != nil {
			fail()
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			http.Error(w, "凭据正被设备使用或已删除", 409)
			return
		}
		w.WriteHeader(204)
		return
	}
	var input struct {
		credentialInput
		Generate bool
	}
	if !readInput(w, r, &input) {
		return
	}
	c := input.credentialInput
	if input.Generate {
		if c.Kind != "key" || c.Secret != "" {
			http.Error(w, "生成 SSH 私钥时不能指定其他认证方式或密钥内容", 400)
			return
		}
		key, err := generateSSHKey()
		if err != nil {
			fail()
			return
		}
		c.Secret = key
	}
	tx, err := i.db.BeginTx(r.Context(), nil)
	if err != nil {
		fail()
		return
	}
	defer tx.Rollback()
	id, err = i.writeCredential(tx, id, c)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	if tx.Commit() != nil {
		fail()
		return
	}
	i.diagnosticsPool.invalidate(0, id)
	auditEntry(r).Target = fmt.Sprintf("#%d · %s", id, c.Name)
	if r.Method == "POST" {
		w.WriteHeader(201)
	}
	json.NewEncoder(w).Encode(map[string]int64{"ID": id})
}

func (i inventory) direct(mode, method, target string, c credentialInput) (driver.Driver, error) {
	c.Kind = credentialKind(c.Kind)
	if err := c.validateFor(method); err != nil {
		return nil, err
	}
	if method == accessTelnet {
		return driver.WithTelnet(mode, target, c.User, c.Secret)
	}
	auth, err := i.auth(c)
	if err != nil {
		return nil, err
	}
	if driver.ModelDriver(mode) == driver.NvidiaSN2010 && c.Kind == "password" {
		return driver.WithSSH(mode, target, c.User, driver.OnyxPassword(c.Secret), auth)
	}
	return driver.WithSSH(mode, target, c.User, auth)
}

func (i inventory) openDevice(mode, method, target string, id int64) (driver.Driver, error) {
	_, method, err := normalizeAccess(mode, method)
	if err != nil {
		return nil, err
	}
	if id == 0 {
		if method == accessTelnet {
			return nil, errTelnetCredential
		}
		return i.open(mode, target)
	}
	c, err := i.readCredential(i.db, id)
	if err != nil {
		return nil, err
	}
	return i.direct(mode, method, target, c)
}

func (a *deviceInput) validateDirect() error {
	if driver.IsSwitch(a.Driver) && a.Credential != nil {
		return errors.New("交换机不能在录入时创建凭据，请先在凭据管理中保存，再选择已有凭据")
	}
	if a.CredentialID < 0 || (a.CredentialID != 0 && a.Credential != nil) || (a.Driver != driver.LinuxSSH && !driver.IsSwitch(a.Driver)) {
		return errors.New("无效的驱动或凭据")
	}
	addr, err := deviceAddress(a.AccessMethod, a.Target)
	if err != nil {
		return errors.New("请填写有效的管理地址和端口")
	}
	a.Target = addr
	return nil
}

func connectionError(err error) error {
	var mismatch driver.UnsupportedModel
	if errors.As(err, &mismatch) {
		return mismatch
	}
	var host *driver.HostKeyError
	if errors.As(err, &host) {
		return host
	}
	if errors.Is(err, driver.ErrHostTrust) {
		return driver.ErrHostTrust
	}
	return errors.New("连接或采集失败，请检查地址、登录凭据和只读命令权限")
}

// Keep connection tests independent of inventory persistence. Only the
// parsed identity, never command output or the full snapshot, is returned.
type connectionTestResult struct {
	Interfaces     int
	Hostname       string `json:",omitempty"`
	ProductModel   string `json:",omitempty"`
	ProductVersion string `json:",omitempty"`
	DriverMatch    string `json:",omitempty"`
	ExpectedModel  string `json:",omitempty"`
	Error          string `json:",omitempty"`
}

func switchTestResult(mode string, snap driver.Snapshot, err error) connectionTestResult {
	result := connectionTestResult{Hostname: snap.Hostname, ProductModel: snap.ProductModel, ProductVersion: snap.ProductVersion, DriverMatch: "unknown"}
	var expected driver.UnsupportedModel
	var mismatch *driver.ModelMismatch
	switch {
	case errors.As(err, &expected):
		result.ExpectedModel = string(expected)
		if errors.As(err, &mismatch) {
			result.ProductModel, result.ProductVersion = mismatch.ProductModel, mismatch.ProductVersion
			if result.ProductModel != "" {
				result.DriverMatch = "mismatch"
			}
		}
	case mode == "fakenos" || mode == "sonic-ssh":
		result.DriverMatch = "generic"
	case snap.ProductModel != "":
		// Model-specific drivers populate ProductModel only after validation.
		result.DriverMatch = "matched"
	}
	if err != nil {
		result.Error = connectionError(err).Error()
	} else {
		result.Interfaces = len(snap.Interfaces)
	}
	return result
}

func (i inventory) testDevice(w http.ResponseWriter, r *http.Request) {
	var a deviceInput
	if !readInput(w, r, &a) {
		return
	}
	if !permitted(r, "devices") {
		http.Error(w, "令牌没有此操作的权限", 403)
		return
	}
	mode, method, err := normalizeAccess(a.Driver, a.AccessMethod)
	if err != nil || method == accessJoin {
		http.Error(w, "请选择有效的直连协议和凭据", 400)
		return
	}
	a.Driver, a.AccessMethod = mode, method
	var d driver.Driver
	if a.CredentialID != 0 || a.Credential != nil {
		if !permitted(r, "credentials") {
			http.Error(w, "令牌没有此操作的权限", 403)
			return
		}
		if err = a.validateDirect(); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if a.Credential != nil {
			d, err = i.direct(a.Driver, a.AccessMethod, a.Target, *a.Credential)
		} else {
			d, err = i.openDevice(a.Driver, a.AccessMethod, a.Target, a.CredentialID)
		}
	} else {
		if !driver.IsSwitch(a.Driver) && !(i.legacy && a.Driver == driver.LinuxSSH) {
			http.Error(w, "请选择 SSH 凭据", 400)
			return
		}
		d, err = i.openDevice(a.Driver, a.AccessMethod, a.Target, 0)
	}
	auditEntry(r).Target = a.Name
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), driver.SnapshotTimeout(mode))
	defer cancel()
	snap, err := d.Snapshot(ctx)
	if driver.IsSwitch(mode) {
		result := switchTestResult(mode, snap, err)
		if err == nil || result.ExpectedModel != "" || result.ProductModel != "" || result.ProductVersion != "" {
			w.Header().Set("Content-Type", "application/json")
			if err != nil {
				w.WriteHeader(http.StatusBadGateway)
			}
			json.NewEncoder(w).Encode(result)
			return
		}
	}
	if err != nil {
		i.offerHostKey(w, r, err)
		http.Error(w, connectionError(err).Error(), 502)
		return
	}
	json.NewEncoder(w).Encode(map[string]int{"Interfaces": len(snap.Interfaces)})
}
