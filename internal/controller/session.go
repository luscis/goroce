package controller

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

type sessions struct {
	sync.Mutex
	active map[[32]byte]loginSession
}
type loginSession struct {
	digest              [32]byte
	expires             int64
	confirmFailures     int
	confirmBlockedUntil int64
}

// Sensitive operations require both a live session and its original token.
func (s *sessions) confirmToken(who identity, token string) bool {
	now := time.Now().Unix()
	digest := sha256.Sum256([]byte(token))
	s.Lock()
	defer s.Unlock()
	login, ok := s.active[who.key]
	if !ok || login.expires <= now || login.digest != who.digest || login.confirmBlockedUntil > now {
		return false
	}
	valid := subtle.ConstantTimeCompare(digest[:], login.digest[:]) == 1
	if valid {
		login.confirmFailures = 0
	} else {
		login.confirmFailures++
		if login.confirmFailures >= 5 {
			login.confirmFailures = 0
			login.confirmBlockedUntil = now + 60
		}
	}
	s.active[who.key] = login
	return valid
}

type identity struct {
	tokenID      int64
	Name         string
	Permissions  []string
	DeviceScope  *deviceScope `json:",omitempty"`
	Expires      int64
	TokenExpires int64
	Session      string `json:",omitempty"`
	digest       [32]byte
	key          [32]byte
}
type identityKey struct{}

func browserCookie(r *http.Request, value string, ttl int) *http.Cookie {
	_, port, _ := net.SplitHostPort(r.Host)
	return &http.Cookie{Name: "goroce_session_" + port, Value: value, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil, MaxAge: ttl}
}

// Sessions live only in this process. Re-check the original token on each
// authorized request, including after a permission change or revocation.
func (a accessControl) require(permission string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		deny := func() {
			if r.Method == "GET" {
				switch r.URL.Path {
				case "/", "/servers", "/switches", "/topology", "/performance":
					http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
					return
				}
			}
			w.Header().Set("WWW-Authenticate", `Bearer realm="GoRoCE devices"`)
			http.Error(w, "令牌缺失、无效、过期或已撤销", 401)
		}
		scheme, value, ok := strings.Cut(r.Header.Get("Authorization"), " ")
		if len(r.Header.Values("Authorization")) == 0 {
			if cookie, err := r.Cookie(browserCookie(r, "", 0).Name); err == nil {
				scheme, value, ok = "Session", cookie.Value, true
			}
		}
		if !ok || len(r.Header.Values("Authorization")) > 1 || value == "" {
			deny()
			return
		}
		now := time.Now().Unix()
		who := identity{Expires: now + 8*3600}
		switch {
		case strings.EqualFold(scheme, "Bearer"):
			if r.Method != "POST" && r.URL.Path == "/api/v1/session" {
				deny()
				return
			}
			who.digest = sha256.Sum256([]byte(value))
		case strings.EqualFold(scheme, "Session"):
			if r.Method == "POST" && r.URL.Path == "/api/v1/session" {
				deny()
				return
			}
			who.key = sha256.Sum256([]byte(value))
			a.sessions.Lock()
			current, found := a.sessions.active[who.key]
			a.sessions.Unlock()
			if !found || current.expires <= now {
				deny()
				return
			}
			who.digest, who.Expires = current.digest, current.expires
		default:
			deny()
			return
		}
		op := auditEntry(r)
		admin, expiry := a.admin.read()
		if subtle.ConstantTimeCompare(who.digest[:], admin[:]) == 1 {
			if expiry <= now {
				deny()
				return
			}
			who.TokenExpires = expiry
			who.Name = "admin"
			who.Permissions = []string{"admin"}
			op.Actor = "admin"
		} else {
			var id, exp int64
			var perms, scope string
			err := a.db.QueryRowContext(r.Context(), `UPDATE access_tokens SET last_used=?
     WHERE digest=? AND expires>? AND revoked=0 AND (?='' OR instr(','||permissions||',', ','||?||',')>0)
     RETURNING id,name,permissions,device_scope,expires`, now, who.digest[:], now, permission, permission).Scan(&id, &who.Name, &perms, &scope, &exp)
			if err == sql.ErrNoRows {
				err = a.db.QueryRowContext(r.Context(), "SELECT id,name FROM access_tokens WHERE digest=? AND expires>? AND revoked=0", who.digest[:], now).Scan(&id, &who.Name)
				if err == sql.ErrNoRows {
					deny()
					return
				}
				if err == nil {
					op.Actor = "Token #" + strconv.FormatInt(id, 10) + " · " + who.Name
					http.Error(w, "令牌没有此操作的权限", 403)
					return
				}
			}
			if err != nil {
				http.Error(w, "无法验证令牌", 500)
				return
			}
			op.Actor = "Token #" + strconv.FormatInt(id, 10) + " · " + who.Name
			who.tokenID = id
			who.Permissions = strings.Split(perms, ",")
			who.TokenExpires = exp
			who.DeviceScope, err = decodeScope(scope)
			if err != nil {
				http.Error(w, "无法验证令牌", 500)
				return
			}
			if who.DeviceScope != nil && !who.DeviceScope.permits(a.db, r) {
				http.Error(w, "超出令牌的设备授权范围", 403)
				return
			}
		}
		who.Expires = min(who.Expires, who.TokenExpires)
		ctx := context.WithValue(r.Context(), identityKey{}, who)
		if r.URL.Path == "/api/v1/performance/stream" {
			var cancel context.CancelFunc
			ctx, cancel = context.WithDeadline(ctx, time.Unix(who.Expires, 0))
			defer cancel()
			go a.watchStream(ctx, who, permission, 0, cancel)
		}
		next(w, r.WithContext(ctx))
	}
}

func (a accessControl) session(w http.ResponseWriter, r *http.Request) {
	who := r.Context().Value(identityKey{}).(identity)
	switch r.Method {
	case "POST":
		var raw [32]byte
		if _, err := rand.Read(raw[:]); err != nil {
			http.Error(w, "登录失败", 500)
			return
		}
		who.Session = base64.RawURLEncoding.EncodeToString(raw[:])
		key := sha256.Sum256([]byte(who.Session))
		now := time.Now().Unix()
		a.sessions.Lock()
		for k, v := range a.sessions.active {
			if v.expires <= now {
				delete(a.sessions.active, k)
			}
		}
		if r.Header.Get("X-GoRoCE-Session") == "cookie" {
			if old, err := r.Cookie(browserCookie(r, "", 0).Name); err == nil {
				delete(a.sessions.active, sha256.Sum256([]byte(old.Value)))
			}
		}
		a.sessions.active[key] = loginSession{digest: who.digest, expires: who.Expires}
		a.sessions.Unlock()
		if r.Header.Get("X-GoRoCE-Session") == "cookie" {
			http.SetCookie(w, browserCookie(r, who.Session, 0))
			who.Session = ""
		}
	case "DELETE":
		http.SetCookie(w, browserCookie(r, "", -1))
		a.sessions.Lock()
		delete(a.sessions.active, who.key)
		a.sessions.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	json.NewEncoder(w).Encode(who)
}

// Long-running responses must also stop after logout or revocation.
func (a accessControl) watchStream(ctx context.Context, who identity, permission string, deviceID int64, cancel context.CancelFunc) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if who.key != ([32]byte{}) {
				a.sessions.Lock()
				_, ok := a.sessions.active[who.key]
				a.sessions.Unlock()
				if !ok {
					return
				}
			}
			if who.tokenID == 0 {
				current, exp := a.admin.read()
				if current != who.digest || exp <= time.Now().Unix() {
					return
				}
			} else {
				var raw string
				err := a.db.QueryRowContext(ctx, `SELECT device_scope FROM access_tokens WHERE digest=? AND revoked=0 AND expires>?
 AND (?='' OR instr(','||permissions||',', ','||?||',')>0)`, who.digest[:], time.Now().Unix(), permission, permission).Scan(&raw)
				if err != nil || raw != who.DeviceScope.encode() {
					return
				}
				if who.DeviceScope != nil && !who.DeviceScope.allows(ctx, a.db, deviceID, false) {
					return
				}
			}
		}
	}
}
