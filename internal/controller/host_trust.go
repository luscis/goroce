package controller

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/luscis/goroce/internal/driver"
)

type pendingHost struct {
	host    *driver.HostKeyError
	expires time.Time
	session [32]byte
}

type hostApprovals struct {
	sync.Mutex
	pending map[string]pendingHost
}

type hostReview struct {
	Target, Algorithm, Fingerprint string
	Changed                        bool
	Challenge                      string `json:",omitempty"`
}

// Preserve the plain error for old clients. Only interactive admin requests
// can obtain a short-lived, single-use reference to a presented public key.
func (i inventory) offerHostKey(w http.ResponseWriter, r *http.Request, err error) {
	var host *driver.HostKeyError
	if !errors.As(err, &host) || !permitted(r, "admin") {
		return
	}
	if target, e := managementAddress(host.Target); e != nil || target != host.Target {
		return
	}
	review := hostReview{Target: host.Target, Algorithm: host.Algorithm, Fingerprint: host.Fingerprint, Changed: host.Changed}
	if !host.Changed {
		var id [24]byte
		if _, err := rand.Read(id[:]); err != nil {
			return
		}
		pending := i.hostKeys
		pending.Lock()
		defer pending.Unlock()
		if pending.pending == nil {
			pending.pending = make(map[string]pendingHost)
		}
		now := time.Now()
		for key, p := range pending.pending {
			if !now.Before(p.expires) {
				delete(pending.pending, key)
			}
		}
		if len(pending.pending) < 256 {
			review.Challenge = base64.RawURLEncoding.EncodeToString(id[:])
			pending.pending[review.Challenge] = pendingHost{host, now.Add(5 * time.Minute), r.Context().Value(identityKey{}).(identity).key}
		}
	}
	data, _ := json.Marshal(review)
	w.Header().Set("X-GoRoCE-Host-Key", string(data))
}

func (i inventory) trustHost(w http.ResponseWriter, r *http.Request) {
	var input struct{ Challenge, Target, Fingerprint string }
	if !readInput(w, r, &input) {
		return
	}
	pending := i.hostKeys
	pending.Lock()
	p, ok := pending.pending[input.Challenge]
	if ok && p.session == r.Context().Value(identityKey{}).(identity).key {
		delete(pending.pending, input.Challenge)
	} else {
		ok = false
	}
	pending.Unlock()
	if !ok || !time.Now().Before(p.expires) || p.host.Target != input.Target || p.host.Fingerprint != input.Fingerprint {
		http.Error(w, "主机密钥确认已失效，请重新测试连接或扫描", 409)
		return
	}
	auditEntry(r).Target = p.host.Target + " · " + p.host.Fingerprint
	if err := p.host.Trust(); err != nil {
		if errors.Is(err, driver.ErrHostTrust) {
			http.Error(w, "主机密钥记录已变化，请核对 known_hosts", 409)
		} else {
			http.Error(w, "无法更新 known_hosts，请检查文件内容和读写权限", 500)
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
