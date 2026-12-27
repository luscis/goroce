package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/luscis/goroce/internal/driver"
	"golang.org/x/crypto/ssh"
)

const managed = "linux-managed"

type invitation struct {
	Name, Target, Controller, PublicKey, Fingerprint, Token string
	Certificate                                             []byte
	Expires                                                 time.Time
}
type registration struct {
	identity ssh.Signer
	info     invitation
	slots    chan struct{}
}

func controllerKey(path string) (ed25519.PrivateKey, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		_, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, err
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if err != nil {
			return nil, err
		}
		_, err = f.Write(key.Seed())
		closeErr := f.Close()
		if err != nil {
			return nil, err
		}
		if closeErr != nil {
			return nil, closeErr
		}
	}
	stat, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() || stat.Mode().Perm()&0077 != 0 {
		return nil, fmt.Errorf("controller key requires a private file: %s", path)
	}
	seed, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("invalid controller key: %s", path)
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

func newRegistration(key ed25519.PrivateKey, addr string) (*registration, tls.Certificate, error) {
	host, _, err := net.SplitHostPort(addr)
	ip := net.ParseIP(host)
	if err != nil || ip == nil || ip.IsUnspecified() {
		return nil, tls.Certificate{}, fmt.Errorf("join-addr requires a specific management IP and port")
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		return nil, tls.Certificate{}, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(now.UnixNano()), NotBefore: now.Add(-5 * time.Minute), NotAfter: now.AddDate(5, 0, 0), IPAddresses: []net.IP{ip}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	if err != nil {
		return nil, tls.Certificate{}, err
	}
	info := invitation{Controller: addr, Certificate: der, PublicKey: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))), Fingerprint: ssh.FingerprintSHA256(signer.PublicKey())}
	return &registration{signer, info, make(chan struct{}, 6)}, tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}

var sshUser = regexp.MustCompile("^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,63}$")

func managementAddress(target string) (string, error) {
	host, port := target, "22"
	if strings.Contains(target, ":") {
		var err error
		host, port, err = net.SplitHostPort(target)
		if err != nil {
			return "", err
		}
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 || len(host) > 253 || (!sshUser.MatchString(host) && net.ParseIP(host) == nil) {
		return "", fmt.Errorf("invalid address")
	}
	return net.JoinHostPort(host, strconv.Itoa(n)), nil
}

func decodeJoin(w http.ResponseWriter, r *http.Request, out any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	d.DisallowUnknownFields()
	if d.Decode(out) != nil || d.Decode(new(any)) != io.EOF {
		http.Error(w, "无效注册信息", 400)
		return false
	}
	return true
}

func (i inventory) issue(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name, Target string }
	if !decodeJoin(w, r, &in) {
		return
	}
	in.Target = strings.TrimSpace(in.Target)
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		in.Name = in.Target
	}
	address, err := managementAddress(in.Target)
	if err != nil || len(in.Name) > 100 {
		http.Error(w, "请填写节点管理地址，例如 10.0.0.21 或 node01:22", 400)
		return
	}
	auditEntry(r).Target = in.Name
	v := i.reg.info
	v.Name, v.Target = in.Name, address
	var random [32]byte
	if _, err = rand.Read(random[:]); err != nil {
		http.Error(w, "生成失败", 500)
		return
	}
	v.Token = base64.RawURLEncoding.EncodeToString(random[:])
	hash := sha256.Sum256([]byte(v.Token))
	v.Expires = time.Now().UTC().Add(10 * time.Minute).Truncate(time.Second)
	tx, err := i.db.Begin()
	if err != nil {
		http.Error(w, "数据库不可用", 500)
		return
	}
	defer tx.Rollback()
	var exists bool
	if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM devices WHERE name=? OR (driver=? AND target=?))", v.Name, managed, address).Scan(&exists); err != nil {
		http.Error(w, "数据库不可用", 500)
		return
	}
	if exists {
		http.Error(w, "名称或管理地址已录入", 409)
		return
	}
	if _, err = tx.Exec("DELETE FROM invitations WHERE expires<=? OR name=? OR target=?", time.Now().Unix(), v.Name, address); err == nil {
		_, err = tx.Exec("INSERT INTO invitations(hash,name,target,expires) VALUES(?,?,?,?)", hash[:], v.Name, address, v.Expires.Unix())
	}
	if err != nil || tx.Commit() != nil {
		http.Error(w, "签发失败", 500)
		return
	}
	json.NewEncoder(w).Encode(v)
}

type joinRequest struct{ User, HostKey string }
type joinResult struct {
	ID    int64
	Ready bool
}

func (i inventory) joinHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/join/check", i.accept)
	mux.HandleFunc("POST /api/v1/join", record(i.db, "device.join", i.accept))
	return mux
}

func (i inventory) accept(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(token) != 43 || len(r.Header.Values("Authorization")) != 1 {
		http.Error(w, "注册文件无效", 401)
		return
	}
	hash := sha256.Sum256([]byte(token))
	var input joinRequest
	if !decodeJoin(w, r, &input) {
		return
	}
	host, _, opts, rest, err := ssh.ParseAuthorizedKey([]byte(input.HostKey))
	if err != nil || len(opts) != 0 || len(bytes.TrimSpace(rest)) != 0 || host.Type() != ssh.KeyAlgoED25519 || !sshUser.MatchString(input.User) {
		http.Error(w, "无效 SSH 用户或主机公钥", 400)
		return
	}
	check := r.URL.Path == "/api/v1/join/check"
	if !check {
		select {
		case i.reg.slots <- struct{}{}:
			defer func() { <-i.reg.slots }()
		case <-r.Context().Done():
			return
		case <-time.After(5 * time.Second):
			http.Error(w, "控制器忙，请重试", 503)
			return
		}
	}
	tx, err := i.db.Begin()
	if err != nil {
		http.Error(w, "数据库不可用", 500)
		return
	}
	defer tx.Rollback()
	var name, target string
	err = tx.QueryRow("SELECT name,target FROM invitations WHERE hash=? AND expires>?", hash[:], time.Now().Unix()).Scan(&name, &target)
	if err != nil {
		http.Error(w, "注册文件无效、过期或已使用", 401)
		return
	}
	auditEntry(r).Actor = "invitation"
	auditEntry(r).Target = name
	if check {
		json.NewEncoder(w).Encode(struct{ Name, Target string }{name, target})
		return
	}
	res, err := tx.Exec("INSERT INTO devices(name,driver,target) VALUES(?,?,?)", name, managed, target)
	if err != nil {
		http.Error(w, "设备名称或管理地址冲突", 409)
		return
	}
	id, err := res.LastInsertId()
	if err == nil {
		_, err = tx.Exec("INSERT INTO managed_nodes(id,username,host_key) VALUES(?,?,?)", id, input.User, host.Marshal())
	}
	if err == nil {
		_, err = tx.Exec("DELETE FROM invitations WHERE hash=?", hash[:])
	}
	if err != nil || tx.Commit() != nil {
		http.Error(w, "登记失败", 500)
		return
	}
	// Registration survives an unavailable SSH service. The controller owns
	// the first scan even if the node disconnects after submitting the file.
	_, _, err = i.snapshot(context.Background(), strconv.FormatInt(id, 10))
	json.NewEncoder(w).Encode(joinResult{id, err == nil})
}

func (i inventory) openManaged(id, target string) (driver.Driver, error) {
	if i.reg == nil {
		return nil, fmt.Errorf("未配置控制器密钥")
	}
	var raw []byte
	var user string
	if err := i.db.QueryRow("SELECT username,host_key FROM managed_nodes WHERE id=?", id).Scan(&user, &raw); err != nil {
		return nil, err
	}
	host, err := ssh.ParsePublicKey(raw)
	if err != nil {
		return nil, err
	}
	return driver.Managed(target, target, user, host, i.reg.identity), nil
}

func (i inventory) startJoin(addr, path string) (*http.Server, inventory, error) {
	key, err := controllerKey(path)
	if err != nil {
		return nil, i, err
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, i, err
	}
	reg, cert, err := newRegistration(key, l.Addr().String())
	if err != nil {
		l.Close()
		return nil, i, err
	}
	i.reg = reg
	srv := &http.Server{Handler: i.joinHandler(), ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, MaxHeaderBytes: 8192, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert}}}
	go func() {
		if err := srv.ServeTLS(l, "", ""); err != nil && err != http.ErrServerClosed {
			fmt.Fprintln(os.Stderr, err)
		}
	}()
	return srv, i, nil
}
