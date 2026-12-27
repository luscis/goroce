package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

type invitation struct {
	Name, Target, Controller, PublicKey, Fingerprint, Token string
	Certificate                                             []byte
	Expires                                                 time.Time
}
type registration struct {
	info  invitation
	slots chan struct{}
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
	return &registration{info, make(chan struct{}, 6)}, tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}

type joinRequest struct {
	User, HostKey, Hostname, Distro, Version, Arch, SHA256 string
}
type joinResult struct {
	ID    int64
	Ready bool
}

func (i inventory) joinHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/join/check", i.accept)
	mux.HandleFunc("GET /api/v1/join/binary", i.downloadNode)
	mux.HandleFunc("POST /api/v1/join", record(i.db, "device.join", i.accept))
	return mux
}

func invitationHash(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	w.Header().Set("Cache-Control", "no-store")
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(token) != 43 || len(r.Header.Values("Authorization")) != 1 {
		http.Error(w, "注册凭据无效", 401)
		return nil, false
	}
	hash := sha256.Sum256([]byte(token))
	return hash[:], true
}

func (i inventory) accept(w http.ResponseWriter, r *http.Request) {
	hash, ok := invitationHash(w, r)
	if !ok {
		return
	}
	var input joinRequest
	if !readInput(w, r, &input) {
		return
	}
	host, _, opts, rest, err := ssh.ParseAuthorizedKey([]byte(input.HostKey))
	if err != nil || len(opts) != 0 || len(bytes.TrimSpace(rest)) != 0 || host.Type() != ssh.KeyAlgoED25519 || !sshUser.MatchString(input.User) {
		http.Error(w, "无效 SSH 用户或主机公钥", 400)
		return
	}
	input.HostKey = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(host)))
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
	err = tx.QueryRow("SELECT name,target FROM invitations WHERE hash=? AND expires>?", hash, time.Now().Unix()).Scan(&name, &target)
	if err != nil {
		http.Error(w, "注册凭据无效、过期或已使用", 401)
		return
	}
	auditEntry(r).Actor = "invitation"
	auditEntry(r).Target = name
	if !sshHost.MatchString(input.Hostname) || len(input.Hostname) > 253 || !nodeName.MatchString(input.Distro) || !nodeName.MatchString(input.Version) || (input.Arch != "amd64" && input.Arch != "arm64") {
		http.Error(w, "无效的主机名、系统版本或架构。请使用新版 Linux 注册脚本", 400)
		return
	}
	bin, ok := i.bins[input.Arch]
	if !ok {
		http.Error(w, "控制器缺少 goroce-linux-"+input.Arch+"，请配置 -node-bin-dir", 503)
		return
	}
	if check {
		input.SHA256 = bin.digest
		report, _ := json.Marshal(input)
		_, err = tx.Exec("INSERT OR REPLACE INTO join_reports(hash,arch,report) VALUES(?,?,?)", hash, input.Arch, report)
		if err != nil || tx.Commit() != nil {
			http.Error(w, "保存节点信息失败", 500)
			return
		}
		json.NewEncoder(w).Encode(struct {
			Name, Target, SHA256 string
			Size                 int
		}{name, target, bin.digest, len(bin.data)})
		return
	}
	report, _ := json.Marshal(input)
	var saved []byte
	if input.SHA256 != bin.digest || tx.QueryRow("SELECT report FROM join_reports WHERE hash=?", hash).Scan(&saved) != nil || !bytes.Equal(saved, report) {
		http.Error(w, "节点上报信息或程序摘要不匹配，请重新运行脚本", 409)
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
		_, err = tx.Exec("INSERT INTO node_installs(id,hostname,distro,version,arch,sha256) VALUES(?,?,?,?,?,?)", id, input.Hostname, input.Distro, input.Version, input.Arch, input.SHA256)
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

func (i inventory) startJoin(addr, path string) (*http.Server, inventory, error) {
	err := i.loadIdentity(path)
	if err != nil {
		return nil, i, err
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, i, err
	}
	reg, cert, err := newRegistration(i.private, l.Addr().String())
	if err != nil {
		l.Close()
		return nil, i, err
	}
	i.reg = reg
	srv := &http.Server{Handler: i.joinHandler(), ReadTimeout: 10 * time.Second, WriteTimeout: 2 * time.Minute, MaxHeaderBytes: 8192, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert}}}
	go func() {
		if err := srv.ServeTLS(l, "", ""); err != nil && err != http.ErrServerClosed {
			fmt.Fprintln(os.Stderr, err)
		}
	}()
	return srv, i, nil
}

//go:embed onboard.sh
var onboardScript string

var nodeName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,99}$`)

func (i inventory) scripts(w http.ResponseWriter, r *http.Request) {
	if !permitted(r, "credentials") {
		http.Error(w, "令牌没有此操作的权限", 403)
		return
	}
	if len(i.bins) == 0 {
		http.Error(w, "请先通过 -node-bin-dir 配置 Linux 节点程序", 503)
		return
	}
	var batch []nodeSpec
	if !readInput(w, r, &batch) {
		return
	}
	if len(batch) < 1 || len(batch) > 2048 {
		http.Error(w, "请指定 1–2048 个节点", 400)
		return
	}
	names, targets := map[string]bool{}, map[string]bool{}
	for n, item := range batch {
		address, err := managementAddress(item.Target)
		if err != nil || !nodeName.MatchString(item.Name) || names[strings.ToLower(item.Name)] || targets[address] {
			http.Error(w, "节点名称或管理地址无效或重复", 400)
			return
		}
		names[strings.ToLower(item.Name)], targets[address] = true, true
		batch[n].Target = address
	}
	tx, err := i.db.BeginTx(r.Context(), nil)
	fail := func() { http.Error(w, "签发失败", 500) }
	if err != nil {
		fail()
		return
	}
	defer tx.Rollback()
	if _, err = tx.Exec("DELETE FROM invitations WHERE expires<=?", time.Now().Unix()); err != nil {
		fail()
		return
	}
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	v := i.reg.info
	v.Expires = time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	filename := "goroce-nodes.zip"
	for _, node := range batch {
		v.Name, v.Target = node.Name, node.Target
		var exists bool
		if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM devices WHERE name=? OR (driver LIKE 'linux-%' AND target=?))", v.Name, v.Target).Scan(&exists); err != nil {
			fail()
			return
		}
		if exists {
			http.Error(w, "名称或管理地址已录入", 409)
			return
		}
		var token [32]byte
		if _, err = rand.Read(token[:]); err != nil {
			fail()
			return
		}
		v.Token = base64.RawURLEncoding.EncodeToString(token[:])
		digest := sha256.Sum256([]byte(v.Token))
		// Explicit deletion also clears a previous report via forget_report.
		if _, err = tx.Exec("DELETE FROM invitations WHERE name=? OR target=?", v.Name, v.Target); err != nil {
			fail()
			return
		}
		if _, err = tx.Exec("INSERT INTO invitations(hash,name,target,expires) VALUES(?,?,?,?)", digest[:], v.Name, v.Target, v.Expires.Unix()); err != nil {
			fail()
			return
		}
		data, _ := json.Marshal(v)
		script := strings.Replace(onboardScript, "__INVITATION__", string(data), 1)
		if len(batch) == 1 {
			filename = v.Name + ".sh"
			buf.WriteString(script)
		} else {
			header := &zip.FileHeader{Name: v.Name + ".sh", Method: zip.Deflate}
			header.SetMode(0700)
			f, e := archive.CreateHeader(header)
			if e != nil {
				fail()
				return
			}
			if _, e = f.Write([]byte(script)); e != nil {
				fail()
				return
			}
		}
	}
	if len(batch) > 1 && archive.Close() != nil {
		fail()
		return
	}
	if tx.Commit() != nil {
		fail()
		return
	}
	auditEntry(r).Target = fmt.Sprintf("%s · %d", batch[0].Name, len(batch))
	w.Header().Set("X-GoRoCE-Join", v.Controller)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", filename))
	w.Write(buf.Bytes())
}

func (i inventory) pending(w http.ResponseWriter, r *http.Request) {
	if !permitted(r, "credentials") {
		http.Error(w, "令牌没有此操作的权限", 403)
		return
	}
	if r.Method == "DELETE" {
		name := r.PathValue("name")
		auditEntry(r).Target = name
		res, err := i.db.Exec("DELETE FROM invitations WHERE name=?", name)
		if err != nil {
			http.Error(w, "数据库不可用", 500)
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			http.Error(w, "脚本已使用或已撤销", 409)
			return
		}
		w.WriteHeader(204)
		return
	}
	rows, err := i.db.Query("SELECT name,target,expires FROM invitations WHERE expires>? ORDER BY name", time.Now().Unix())
	if err != nil {
		http.Error(w, "数据库不可用", 500)
		return
	}
	defer rows.Close()
	type entry struct {
		Name, Target string
		Expires      int64
	}
	items := []entry{}
	for rows.Next() {
		var e entry
		if rows.Scan(&e.Name, &e.Target, &e.Expires) != nil {
			http.Error(w, "数据库不可用", 500)
			return
		}
		items = append(items, e)
	}
	if rows.Err() != nil {
		http.Error(w, "数据库不可用", 500)
		return
	}
	json.NewEncoder(w).Encode(map[string]any{"Address": i.reg.info.Controller, "Items": items, "Architectures": keys(i.bins)})
}
