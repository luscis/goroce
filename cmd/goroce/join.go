package main

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

func joinNode(fs *flag.FlagSet) error {
	file := fs.String("file", "", "registration file downloaded from a trusted GoRoCE controller")
	hostFile := fs.String("host-key", "/etc/ssh/ssh_host_ed25519_key.pub", "sshd Ed25519 public host key")
	if err := fs.Parse(os.Args[2:]); err != nil {
		return err
	}
	who, err := user.Current()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(*file)
	if err != nil {
		return err
	}
	var v invitation
	if err = json.Unmarshal(raw, &v); err != nil {
		return fmt.Errorf("无效注册文件")
	}
	host, err := os.ReadFile(*hostFile)
	if err != nil {
		return err
	}
	pub, _, _, _, err := ssh.ParseAuthorizedKey(host)
	if err != nil {
		return fmt.Errorf("请指定 sshd 主机公钥")
	}
	result, err := v.register(joinRequest{who.Username, string(ssh.MarshalAuthorizedKey(pub))}, who.HomeDir, exe)
	if err != nil {
		return err
	}
	fmt.Printf("%s 已登记 · ID %d · 控制器 %s\n", v.Name, result.ID, v.Fingerprint)
	if !result.Ready {
		return fmt.Errorf("已注册，SSH 回连或采集失败。检查端口、sshd、Python 3 和采集程序路径后在控制面重试扫描")
	}
	fmt.Println("控制器 SSH 回连成功，首次采集完成")
	return nil
}

func (v invitation) register(node joinRequest, home, exe string) (joinResult, error) {
	var result joinResult
	host, _, err := net.SplitHostPort(v.Controller)
	if err != nil || net.ParseIP(host) == nil || time.Now().After(v.Expires) || len(v.Token) != 43 {
		return result, fmt.Errorf("注册文件无效或已过期")
	}
	cert, err := x509.ParseCertificate(v.Certificate)
	if err != nil {
		return result, err
	}
	key, err := ssh.NewPublicKey(cert.PublicKey)
	if err != nil || key.Type() != ssh.KeyAlgoED25519 || ssh.FingerprintSHA256(key) != v.Fingerprint || strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))) != v.PublicKey {
		return result, fmt.Errorf("控制器公钥不匹配")
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS13}}
	defer tr.CloseIdleConnections()
	client := http.Client{Transport: tr, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	call := func(path string, out any) error {
		data, err := json.Marshal(node)
		if err != nil {
			return err
		}
		r, err := http.NewRequest("POST", "https://"+v.Controller+"/api/v1/join"+path, bytes.NewReader(data))
		if err != nil {
			return err
		}
		r.Header.Set("Authorization", "Bearer "+v.Token)
		r.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(r)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		body := io.LimitReader(resp.Body, 4096)
		if resp.StatusCode != 200 {
			msg, _ := io.ReadAll(body)
			return fmt.Errorf("注册失败 %s · %s", resp.Status, strings.TrimSpace(string(msg)))
		}
		return json.NewDecoder(body).Decode(out)
	}
	var binding struct{ Name, Target string }
	if err = call("/check", &binding); err != nil {
		return result, err
	}
	if binding.Name != v.Name || binding.Target != v.Target {
		return result, fmt.Errorf("注册文件与控制器记录不一致")
	}
	if err = authorizeCollector(home, exe, v.PublicKey); err != nil {
		return result, err
	}
	err = call("", &result)
	return result, err
}

var safeBinary = regexp.MustCompile("^/[A-Za-z0-9_./+-]+$")

// Only append an exact, forced command. Never replace the user's other keys.
func authorizeCollector(home, exe, pub string) error {
	if !safeBinary.MatchString(exe) {
		return fmt.Errorf("请将 goroce 安装到固定路径，例如 /usr/local/bin/goroce")
	}
	dir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() || st.Mode().Perm()&0022 != 0 {
		return fmt.Errorf("请检查 .ssh 目录权限")
	}
	path := filepath.Join(dir, "authorized_keys")
	if st, err := os.Lstat(path); err == nil && (!st.Mode().IsRegular() || st.Mode().Perm()&0022 != 0) {
		return fmt.Errorf("请检查 authorized_keys 类型及权限")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	line := "restrict,command=\"" + exe + " collect\" " + pub + " GoRoCE-managed"
	for _, old := range strings.Split(string(data), "\n") {
		if old == line {
			return nil
		}
		if strings.HasSuffix(old, " GoRoCE-managed") || strings.Contains(old, pub) {
			return fmt.Errorf("已有控制器公钥，请先核对并移除旧授权")
		}
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		line = "\n" + line
	}
	if _, err = fmt.Fprintln(f, line); err != nil {
		return err
	}
	return f.Sync()
}
