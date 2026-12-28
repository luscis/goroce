package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

type invitation struct {
	Name, Target, Controller, PublicKey, Fingerprint, Token string
	Certificate                                             []byte
	Expires                                                 time.Time
}
type registration struct {
	info      invitation
	slots     chan struct{}
	applyLock sync.RWMutex
}

func (i inventory) registrationAt(addr string, certificate []byte) *registration {
	pub := i.signer.PublicKey()
	return &registration{info: invitation{
		Controller: addr, Certificate: certificate,
		PublicKey:   strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub))),
		Fingerprint: ssh.FingerprintSHA256(pub),
	}, slots: make(chan struct{}, 6)}
}

func joinCertificate(key ed25519.PrivateKey, addr string) (tls.Certificate, error) {
	host, _, err := net.SplitHostPort(addr)
	ip := net.ParseIP(host)
	if err != nil || ip == nil || ip.IsUnspecified() {
		return tls.Certificate{}, fmt.Errorf("join-addr requires a specific management IP and port")
	}
	now := time.Now()
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(now.UnixNano()), NotBefore: now.Add(-5 * time.Minute), NotAfter: now.AddDate(5, 0, 0), IPAddresses: []net.IP{ip}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}

type joinRequest struct {
	User, HostKey, Hostname, Distro, Version, Arch, SHA256 string
}
type joinResult struct {
	ID           int64
	Ready, Retry bool
	ScanToken    string
}

func (i inventory) joinHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/join/check", i.accept)
	mux.HandleFunc("POST /api/v1/join/scan", record(i.db, "device.scan", i.nodeScan))
	mux.HandleFunc("GET /api/v1/join/binary", i.downloadNode)
	mux.HandleFunc("POST /api/v1/join", record(i.db, "device.join", i.accept))
	return mux
}

func invitationHash(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	w.Header().Set("Cache-Control", "no-store")
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(token) != 43 || len(r.Header.Values("Authorization")) != 1 {
		http.Error(w, "Invalid Join token.", 401)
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
		http.Error(w, "Invalid SSH user or host public key.", 400)
		return
	}
	input.HostKey = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(host)))
	check := r.URL.Path == "/api/v1/join/check"
	if !check {
		if !i.reg.acquire(w, r) {
			return
		}
		defer i.reg.release()
	}
	tx, err := i.db.Begin()
	if err != nil {
		http.Error(w, "Database unavailable.", 500)
		return
	}
	defer tx.Rollback()
	var name, target string
	err = tx.QueryRow("SELECT name,target FROM invitations WHERE hash=? AND expires>?", hash, time.Now().Unix()).Scan(&name, &target)
	if err != nil {
		http.Error(w, "Invalid, expired or already used Join token. If already registered, run ~/.local/bin/goroce join --install-lldpd for LLDP setup. Otherwise request a new script.", 401)
		return
	}
	auditEntry(r).Actor = "invitation"
	auditEntry(r).Target = name
	id, err := joinCandidate(tx, name, target)
	if err != nil {
		http.Error(w, "Device name or management address conflict.", 409)
		return
	}
	// Check the original pin before releasing a binary and again at commit.
	// An upgrade can never create or replace the SSH binding.
	var upgrade bool
	if id != 0 {
		var user string
		var pin []byte
		err = tx.QueryRow(`SELECT d.driver='linux-managed',coalesce(m.username,''),m.host_key
 FROM devices d LEFT JOIN managed_nodes m ON d.id=m.id WHERE d.id=?`, id).Scan(&upgrade, &user, &pin)
		if err != nil {
			http.Error(w, "Could not read the node identity.", 500)
			return
		}
		if upgrade && !bytes.Equal(pin, host.Marshal()) {
			http.Error(w, "SSH host key fingerprint does not match the registered node.", 403)
			return
		}
		if upgrade && user != input.User {
			http.Error(w, "Run the upgrade as the original SSH collection user.", 403)
			return
		}
	}
	if (input.Hostname != "" && !usableHostname(input.Hostname)) || !nodeName.MatchString(input.Distro) || !nodeName.MatchString(input.Version) || (input.Arch != "amd64" && input.Arch != "arm64") {
		http.Error(w, "Invalid hostname, OS version or architecture. Use the latest Linux Join script.", 400)
		return
	}
	label := name
	if name == pendingLabel(target) {
		if !usableHostname(input.Hostname) {
			http.Error(w, "No hostname available. Specify a device label.", 400)
			return
		}
		label = input.Hostname
		if taken, e := labelTaken(tx, label, id); e != nil || taken {
			http.Error(w, "Hostname is already in use. Specify a unique device label.", 409)
			return
		}
	}
	bin, ok := i.bins[input.Arch]
	if !ok {
		http.Error(w, "Missing goroce-linux-"+input.Arch+" on the controller. Run make node-binaries and start the controller with -node-bin-dir ./node-binaries.", 503)
		return
	}
	if check {
		input.SHA256 = bin.digest
		report, _ := json.Marshal(input)
		_, err = tx.Exec("INSERT OR REPLACE INTO join_reports(hash,arch,report) VALUES(?,?,?)", hash, input.Arch, report)
		if err != nil || tx.Commit() != nil {
			http.Error(w, "Could not save the node report.", 500)
			return
		}
		json.NewEncoder(w).Encode(struct {
			Name, Target, SHA256 string
			Size                 int
			Upgrade              bool
			Label                string
			LabelWarning         bool
		}{name, target, bin.digest, len(bin.data), upgrade, label, !serverLabel.MatchString(label)})
		return
	}
	report, _ := json.Marshal(input)
	var saved []byte
	if input.SHA256 != bin.digest || tx.QueryRow("SELECT report FROM join_reports WHERE hash=?", hash).Scan(&saved) != nil || !bytes.Equal(saved, report) {
		http.Error(w, "Node report or binary checksum mismatch. Run the script again.", 409)
		return
	}
	if upgrade {
		// No device insert or driver change to trigger invitation removal.
		_, err = tx.Exec("DELETE FROM invitations WHERE hash=?", hash)
	} else if id == 0 {
		var res sql.Result
		res, err = tx.Exec("INSERT INTO devices(name,driver,target) VALUES(?,?,?)", label, managed, target)
		if err == nil {
			id, err = res.LastInsertId()
		}
	} else {
		// Move the QoS scope before the driver-change trigger removes the old one.
		// The device update also consumes the invitation and invalidates in-flight scans.
		_, err = tx.Exec(`UPDATE port_policy SET scope='asset/'||?||'/linux-managed/'||?
   WHERE scope=(SELECT 'asset/'||id||'/'||driver||'/'||target FROM devices WHERE id=?)`, id, target, id)
		if err == nil {
			_, err = tx.Exec("DELETE FROM device_credentials WHERE device=?", id)
		}
		if err == nil {
			_, err = tx.Exec(`UPDATE devices SET driver=?, name=?, revision=revision+1,
    snapshot=CASE WHEN snapshot IS NOT NULL THEN json_set(snapshot,'$.BeforeJoin',json('true')) END WHERE id=?`, managed, label, id)
		}
	}
	auditEntry(r).Target = fmt.Sprintf("%s #%d", label, id)
	if err == nil && !upgrade {
		_, err = tx.Exec("INSERT INTO managed_nodes(id,username,host_key) VALUES(?,?,?)", id, input.User, host.Marshal())
	}
	if err == nil {
		_, err = tx.Exec(`INSERT INTO node_installs(id,hostname,distro,version,arch,sha256) VALUES(?,?,?,?,?,?)
 ON CONFLICT(id) DO UPDATE SET hostname=excluded.hostname,distro=excluded.distro,
 version=excluded.version,arch=excluded.arch,sha256=excluded.sha256`, id, input.Hostname, input.Distro, input.Version, input.Arch, input.SHA256)
	}
	// Rotate the scan-only credential in the same transaction as the install.
	var secret [32]byte
	if err == nil {
		_, err = rand.Read(secret[:])
	}
	token := base64.RawURLEncoding.EncodeToString(secret[:])
	digest := sha256.Sum256([]byte(token))
	if err == nil {
		_, err = tx.Exec("INSERT OR REPLACE INTO node_scans(id,hash) VALUES(?,?)", id, digest[:])
	}
	if err == nil {
		err = setSyncTarget(tx, id, true)
	}
	if err != nil || tx.Commit() != nil {
		http.Error(w, "Node registration failed.", 500)
		return
	}
	// Registration survives an unavailable SSH service. The controller owns
	// the first scan even if the node disconnects after submitting the file.
	retry, err := i.scanJoinedNode(id, digest[:])
	json.NewEncoder(w).Encode(joinResult{ID: id, Ready: err == nil, Retry: retry, ScanToken: token})
}

func (i inventory) startJoin(addr, path string, https *http.Server) (*http.Server, inventory, error) {
	err := i.loadIdentity(path)
	if err != nil {
		return nil, i, err
	}
	// Share the management listener and pin its TLS leaf. SSH callbacks
	// still use the persistent controller identity, independent of TLS.
	if https != nil {
		i.httpsAddr = https.Addr
		if addr == "" || addr == https.Addr {
			i.reg = i.registrationAt(https.Addr, https.TLSConfig.Certificates[0].Certificate[0])
			return nil, i, nil
		}
	}
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, i, err
	}
	cert, err := joinCertificate(i.private, l.Addr().String())
	if err != nil {
		l.Close()
		return nil, i, err
	}
	i.reg = i.registrationAt(l.Addr().String(), cert.Certificate[0])
	srv := &http.Server{Handler: i.joinHandler(), ReadTimeout: 10 * time.Second, WriteTimeout: 2 * time.Minute, MaxHeaderBytes: 8192, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert}}}
	go func() {
		if err := srv.ServeTLS(l, "", ""); err != nil && err != http.ErrServerClosed {
			fmt.Fprintln(os.Stderr, err)
		}
	}()
	return srv, i, nil
}

//go:embed onboard.py
var onboardScript string

var nodeName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,99}$`)

// Only an exact match can be promoted or upgraded. A collision across two
// different devices is ambiguous, even if one of them would otherwise qualify.
func joinCandidate(tx *sql.Tx, name, target string) (int64, error) {
	var matches int
	var id int64
	err := tx.QueryRow(`SELECT count(*),coalesce(max(CASE WHEN name=? AND target=?
     AND driver IN ('linux-enrolled','linux-inventory','linux-ssh','linux-managed') THEN id END),0)
   FROM devices WHERE name=? COLLATE NOCASE OR (driver LIKE 'linux-%' AND target=?)`, name, target, name, target).Scan(&matches, &id)
	if err != nil {
		return 0, err
	}
	if matches > 1 || (matches == 1 && id == 0) {
		return 0, fmt.Errorf("device name or address conflict for %s", name)
	}
	return id, nil
}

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
	names, targets := map[string]bool{}, map[string]bool{}
	for _, node := range batch {
		v.Target, err = managementAddress(node.Target)
		v.Name = strings.TrimSpace(node.Name)
		automatic := v.Name == ""
		if automatic && err == nil {
			err = tx.QueryRow("SELECT name FROM devices WHERE driver LIKE 'linux-%' AND target=?", v.Target).Scan(&v.Name)
			if err == sql.ErrNoRows {
				v.Name, err = pendingLabel(v.Target), nil
			}
		}
		key := strings.ToLower(v.Name)
		if err != nil || !usableHostname(v.Name) || names[key] || targets[v.Target] {
			http.Error(w, "节点名称或管理地址无效或重复", 400)
			return
		}
		names[key], targets[v.Target] = true, true
		id, err := joinCandidate(tx, v.Name, v.Target)
		if err != nil || (node.ID != 0 && node.ID != id) {
			http.Error(w, v.Name+" 设备信息不匹配，请刷新清单", 409)
			return
		}
		if id == 0 && !automatic && (!serverLabel.MatchString(v.Name) || len(v.Name) > 100) {
			http.Error(w, serverLabelError, 400)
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
		if _, err = tx.Exec("DELETE FROM invitations WHERE name=? COLLATE NOCASE OR target=?", v.Name, v.Target); err != nil {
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
			filename = v.Name + ".py"
			buf.WriteString(script)
		} else {
			header := &zip.FileHeader{Name: v.Name + ".py", Method: zip.Deflate}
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
