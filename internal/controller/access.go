package controller

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/luscis/goroce/internal/tokenfile"
)

const accessSchema = `
CREATE TABLE IF NOT EXISTS access_tokens(
 id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, digest BLOB NOT NULL UNIQUE,
 permissions TEXT NOT NULL, created INTEGER NOT NULL, expires INTEGER NOT NULL,
 last_used INTEGER NOT NULL DEFAULT 0, revoked INTEGER NOT NULL DEFAULT 0);`

type accessKey struct {
	ID                                  int64
	Default                             bool `json:",omitempty"`
	Name                                string
	Permissions                         []string
	DeviceScope                         *deviceScope `json:",omitempty"`
	Created, Expires, LastUsed, Revoked int64
	Token                               string `json:",omitempty"`
}

type tokenSource func() ([32]byte, int64)

func fileTokenSource(path string, days int) tokenSource {
	return func() ([32]byte, int64) {
		token, issued, err := tokenfile.Read(path)
		if err != nil || issued.After(time.Now()) {
			return [32]byte{}, 0
		}
		return sha256.Sum256([]byte(token)), issued.Add(time.Duration(days) * 24 * time.Hour).Unix()
	}
}

func staticTokenSource(token string) tokenSource {
	digest := sha256.Sum256([]byte(token))
	expires := time.Now().Add(tokenfile.DefaultDays * 24 * time.Hour).Unix()
	if token == "" {
		expires = 0
	}
	return func() ([32]byte, int64) { return digest, expires }
}

type administrator struct {
	read     tokenSource
	path     string
	days     int
	rotation sync.Mutex
}

func fileAdministrator(path string, days int) *administrator {
	return &administrator{read: fileTokenSource(path, days), path: path, days: days}
}

func (a *administrator) metadata(expires int64) accessKey {
	return accessKey{Default: true, Name: "admin", Permissions: []string{"admin"},
		Created: expires - int64(a.days)*86400, Expires: expires}
}

type accessControl struct {
	db       *sql.DB
	admin    *administrator
	sessions *sessions
}

func (a accessControl) routes(mux *http.ServeMux) {
	for path, action := range map[string]string{"GET /api/v1/tokens": "token.list", "POST /api/v1/tokens": "token.issue", "PATCH /api/v1/tokens/{id}": "token.edit", "DELETE /api/v1/tokens/{id}": "token.revoke"} {
		mux.HandleFunc(path, record(a.db, action, a.require("admin", a.tokens)))
	}
	mux.HandleFunc("POST /api/v1/tokens/{id}/rotate", record(a.db, "token.rotate", a.require("admin", a.rotate)))
	mux.HandleFunc("POST /api/v1/tokens/default/rotate", record(a.db, "token.rotate", a.require("admin", a.rotateDefault)))
	mux.HandleFunc("POST /api/v1/session", record(a.db, "session.login", a.require("", a.session)))
	mux.HandleFunc("GET /api/v1/session", a.require("", a.session))
	mux.HandleFunc("DELETE /api/v1/session", record(a.db, "session.logout", a.require("", a.session)))
	mux.HandleFunc("GET /api/v1/operations", record(a.db, "audit.read", a.require("audit", a.operations)))
}

func (a accessControl) rotateDefault(w http.ResponseWriter, r *http.Request) {
	who := r.Context().Value(identityKey{}).(identity)
	auditEntry(r).Target = "Default administrator token"
	if who.key == ([32]byte{}) {
		http.Error(w, "请先使用默认管理员令牌登录", http.StatusForbidden)
		return
	}
	var in struct{ Token string }
	if !readInput(w, r, &in) {
		return
	}
	admin := a.admin
	admin.rotation.Lock()
	defer admin.rotation.Unlock()
	// Another session may have rotated the file since authorization.
	digest, exp := admin.read()
	if admin.path == "" || exp <= time.Now().Unix() || digest != who.digest {
		http.Error(w, "默认令牌已失效或不可轮转", http.StatusConflict)
		return
	}
	if !a.sessions.confirmToken(who, in.Token) {
		http.Error(w, "请核对当前管理员令牌，连续失败 5 次后请等待 1 分钟", http.StatusForbidden)
		return
	}
	token, issued, err := tokenfile.Rotate(admin.path)
	if err != nil {
		http.Error(w, "无法更新默认令牌文件", http.StatusInternalServerError)
		return
	}
	key := admin.metadata(issued + int64(admin.days)*86400)
	key.Token = token
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(key)
}

func newAccessToken() (string, error) {
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return "", err
	}
	return "gr_" + base64.RawURLEncoding.EncodeToString(secret[:]), nil
}

func (a accessControl) rotate(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		http.Error(w, "无效令牌编号", 400)
		return
	}
	auditEntry(r).Target = "Token #" + r.PathValue("id")
	token, err := newAccessToken()
	if err != nil {
		http.Error(w, "无法生成令牌", 500)
		return
	}
	digest := sha256.Sum256([]byte(token))
	now := time.Now().Unix()
	key := accessKey{ID: id, Token: token, Created: now}
	var permissions, scope string
	err = a.db.QueryRowContext(r.Context(), `UPDATE access_tokens SET digest=?,created=?,expires=?+(expires-created),last_used=0
 WHERE id=? AND revoked=0 AND expires>? RETURNING name,permissions,device_scope,expires`, digest[:], now, now, id, now).Scan(&key.Name, &permissions, &scope, &key.Expires)
	if err == sql.ErrNoRows {
		http.Error(w, "令牌不存在或已失效", 409)
		return
	}
	if err != nil {
		http.Error(w, "令牌管理操作失败", 500)
		return
	}
	key.DeviceScope, err = decodeScope(scope)
	if err != nil {
		http.Error(w, "令牌管理操作失败", 500)
		return
	}
	key.Permissions = strings.Split(permissions, ",")
	auditEntry(r).Target += " · " + key.Name
	json.NewEncoder(w).Encode(key)
}

func (a accessControl) tokens(w http.ResponseWriter, r *http.Request) {
	fail := func() { http.Error(w, "令牌管理操作失败", 500) }
	ctx := r.Context()
	now := time.Now().Unix()
	if r.Method == "GET" {
		rows, err := a.db.QueryContext(ctx, "SELECT id,name,permissions,device_scope,created,expires,last_used,revoked FROM access_tokens ORDER BY id DESC")
		if err != nil {
			fail()
			return
		}
		defer rows.Close()
		// Only the default administrator can list tokens, so this request
		// itself is the latest use. Never store its secret in access_tokens.
		who := r.Context().Value(identityKey{}).(identity)
		admin := a.admin.metadata(who.TokenExpires)
		admin.LastUsed = now
		keys := []accessKey{admin}
		for rows.Next() {
			var key accessKey
			var permissions, scope string
			if rows.Scan(&key.ID, &key.Name, &permissions, &scope, &key.Created, &key.Expires, &key.LastUsed, &key.Revoked) != nil {
				fail()
				return
			}
			key.Permissions = strings.Split(permissions, ",")
			key.DeviceScope, err = decodeScope(scope)
			if err != nil {
				fail()
				return
			}
			keys = append(keys, key)
		}
		if rows.Err() != nil {
			fail()
			return
		}
		json.NewEncoder(w).Encode(keys)
		return
	}
	var input struct {
		Name        string
		Days        int
		Permissions []string
		DeviceScope *deviceScope
	}
	if r.Method != "DELETE" {
		if !readInput(w, r, &input) {
			return
		}
		if len(input.Permissions) == 0 {
			http.Error(w, "请指定令牌权限", 400)
			return
		}
		slices.Sort(input.Permissions)
		for j, p := range input.Permissions {
			if !slices.Contains([]string{"devices", "scan", "network", "qos", "audit", "console", "credentials", credentialExportPermission, "apply"}, p) || j > 0 && input.Permissions[j-1] == p {
				http.Error(w, "无效或重复的权限", 400)
				return
			}
		}
	}
	var id int64
	var err error
	if r.Method != "POST" {
		id, err = strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id < 1 {
			http.Error(w, "无效令牌编号", 400)
			return
		}
		auditEntry(r).Target = "Token #" + strconv.FormatInt(id, 10)
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		fail()
		return
	}
	defer tx.Rollback()
	scope := input.DeviceScope
	if scope != nil {
		empty := len(scope.IDs)+len(scope.PermissionLabels) == 0
		if scope.All != empty || scope.All && scope.Kind != "" || !scope.validKind() ||
			!normalizePermissionLabels(scope.PermissionLabels) || !validDeviceIDs(tx, scope.IDs, scope.kind()) {
			http.Error(w, "请检查设备类型、设备编号和权限标签", 400)
			return
		}
		if scope.All {
			scope = nil
		}
	} else if r.Method == "PATCH" {
		// A permissions-only edit from an older client must never widen access.
		var raw string
		err = tx.QueryRow("SELECT device_scope FROM access_tokens WHERE id=?", id).Scan(&raw)
		if err == sql.ErrNoRows {
			http.Error(w, "令牌不存在或已失效", 409)
			return
		}
		if err != nil {
			fail()
			return
		}
		if scope, err = decodeScope(raw); err != nil {
			fail()
			return
		}
	}
	grants := strings.Join(input.Permissions, ",")
	if scope != nil {
		for _, p := range input.Permissions {
			if p == "credentials" || p == credentialExportPermission || p == "audit" {
				http.Error(w, "指定设备的令牌不能授予全局凭据或审计权限", 400)
				return
			}
		}
		grants += " · " + scope.encode()
	} else if input.DeviceScope != nil {
		grants += " · All"
	}
	if r.Method == "POST" {
		input.Name = strings.TrimSpace(input.Name)
		if len(input.Name) == 0 || len([]rune(input.Name)) > 64 || strings.ContainsAny(input.Name, "\r\n\t") || input.Days < 1 || input.Days > 365 {
			http.Error(w, "名称须为 1–64 个字符，有效期为 1–365 天", 400)
			return
		}
		token, err := newAccessToken()
		if err != nil {
			fail()
			return
		}
		key := accessKey{Name: input.Name, Token: token, Permissions: input.Permissions, DeviceScope: scope, Created: now, Expires: now + int64(input.Days)*86400}
		hash := sha256.Sum256([]byte(key.Token))
		res, err := tx.ExecContext(ctx, "INSERT INTO access_tokens(name,digest,permissions,device_scope,created,expires) VALUES(?,?,?,?,?,?)", key.Name, hash[:], strings.Join(key.Permissions, ","), scope.encode(), now, key.Expires)
		if err != nil {
			fail()
			return
		}
		key.ID, err = res.LastInsertId()
		if err != nil || tx.Commit() != nil {
			fail()
			return
		}
		auditEntry(r).Target = "Token #" + strconv.FormatInt(key.ID, 10) + " · " + key.Name + " · " + grants
		w.WriteHeader(201)
		json.NewEncoder(w).Encode(key)
		return
	}
	var res sql.Result
	if r.Method == "DELETE" {
		res, err = tx.ExecContext(ctx, "UPDATE access_tokens SET revoked=? WHERE id=? AND revoked=0", now, id)
	} else {
		if input.Days != 0 || input.Name != "" {
			http.Error(w, "只能编辑权限", 400)
			return
		}
		auditEntry(r).Target += " · " + grants
		res, err = tx.ExecContext(ctx, "UPDATE access_tokens SET permissions=?,device_scope=? WHERE id=? AND revoked=0 AND expires>?", strings.Join(input.Permissions, ","), scope.encode(), id, now)
	}
	if err != nil {
		fail()
		return
	}
	if n, _ := res.RowsAffected(); n != 1 {
		http.Error(w, "令牌不存在或已失效", 409)
		return
	}
	if tx.Commit() != nil {
		fail()
		return
	}
	w.WriteHeader(204)
}
