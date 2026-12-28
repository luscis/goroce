package main

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	"github.com/luscis/goroce/internal/driver"
)

//go:embed network.js
var networkJS string

// Planned fabrics and discovered devices have separate address spaces.
// A server edit replaces its address reservations in the same transaction.
const networkSchema = `
CREATE TABLE IF NOT EXISTS network_policy(
 realm TEXT, device TEXT, asset INTEGER, body BLOB NOT NULL, PRIMARY KEY(realm,device));
CREATE TABLE IF NOT EXISTS network_address(
 realm TEXT, ip TEXT, device TEXT NOT NULL, PRIMARY KEY(realm,ip));
CREATE INDEX IF NOT EXISTS address_owner ON network_address(realm,device);
CREATE TRIGGER IF NOT EXISTS forget_network_ips AFTER DELETE ON network_policy BEGIN
 DELETE FROM network_address WHERE realm=OLD.realm AND device=OLD.device;
END;
CREATE TRIGGER IF NOT EXISTS forget_network AFTER DELETE ON devices BEGIN
 DELETE FROM network_policy WHERE asset=OLD.id;
END;
DROP TRIGGER IF EXISTS replace_network;
CREATE TRIGGER IF NOT EXISTS replace_network_target AFTER UPDATE OF driver,target ON devices
 WHEN OLD.target<>NEW.target OR (OLD.driver<>NEW.driver AND NOT
  (NEW.driver='linux-managed' AND OLD.driver IN ('linux-enrolled','linux-inventory','linux-ssh') AND OLD.name=NEW.name)) BEGIN
 DELETE FROM network_policy WHERE asset=OLD.id;
END;`

type networkPolicy struct {
	Bonds    []driver.Bond
	Revision int64
	Links    []driver.Network
}

var vlanDeviceName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,14}$`)

func vlanDevice(link driver.Network) string {
	if link.VLAN != 0 && link.VLANDevice == "" {
		return link.Interface + "." + strconv.Itoa(link.VLAN)
	}
	return link.VLANDevice
}

func (p *networkPolicy) validate(d policyDevice) (map[netip.Addr]bool, error) {
	addresses := map[netip.Addr]bool{}
	type key struct {
		nic string
		tag int
	}
	used := map[key]bool{}
	reserved := map[string]bool{"lo": true}
	for _, nic := range d.nics {
		reserved[nic.Name] = true
		reserved[nic.Bond] = true
	}
	observed := map[string]key{}
	for _, link := range d.observed {
		if link.VLANDevice != "" {
			observed[link.VLANDevice] = key{link.Interface, link.VLAN}
		}
	}
	for i := range p.Links {
		link := &p.Links[i]
		if link.Alias != "" || len(link.ConnectedRoutes) > 0 {
			return nil, fmt.Errorf("VLAN 别名和直连路由为只读扫描信息")
		}
		if !d.network[link.Interface] || link.Interface == "" {
			return nil, fmt.Errorf("请选择本机网卡或 Bond 主接口")
		}
		if link.VLAN < 0 || link.VLAN > 4094 {
			return nil, fmt.Errorf("VLAN ID 须为 1–4094，未打标签请留空")
		}
		k := key{link.Interface, link.VLAN}
		if used[k] {
			return nil, fmt.Errorf("%s 的 VLAN 重复，请合并到同一条配置", link.Interface)
		}
		used[k] = true
		if link.VLAN == 0 && link.VLANDevice != "" {
			return nil, fmt.Errorf("指定 VLAN 设备名称时须填写 VLAN ID")
		}
		if link.VLAN > 0 {
			name := vlanDevice(*link)
			if !vlanDeviceName.MatchString(name) {
				return nil, fmt.Errorf("VLAN 设备名称须为 1–15 位字母、数字、下划线、点或短横线，不能以点或短横线开头，请指定有效名称")
			}
			owner, exists := observed[name]
			if reserved[name] || d.network[name] || d.ports[name] || (exists && owner != k) {
				return nil, fmt.Errorf("VLAN 设备名称 %s 已被占用", name)
			}
			reserved[name] = true
		}
		if link.MTU != 0 && (link.MTU < 68 || link.MTU > 65535) {
			return nil, fmt.Errorf("MTU 须在 68–65535 之间")
		}
		for j, raw := range link.Addresses {
			prefix, err := netip.ParsePrefix(strings.TrimSpace(raw))
			addr := prefix.Addr()
			if err != nil || addr.Is4In6() || !addr.IsGlobalUnicast() {
				return nil, fmt.Errorf("请填写单播 IPv4 或 IPv6 地址和前缀长度，例如 10.20.0.1/24")
			}
			if addr.Is4() && prefix.Bits() < 31 {
				a := addr.As4()
				n := uint32(a[0])<<24 | uint32(a[1])<<16 | uint32(a[2])<<8 | uint32(a[3])
				mask := ^uint32(0) >> prefix.Bits()
				if n&mask == 0 || n&mask == mask {
					return nil, fmt.Errorf("%s 为网络地址或广播地址", raw)
				}
			}
			if addr.Is6() && link.MTU > 0 && link.MTU < 1280 {
				return nil, fmt.Errorf("IPv6 接口的 MTU 至少为 1280")
			}
			if addresses[addr] {
				return nil, fmt.Errorf("%s 在本机重复", addr)
			}
			addresses[addr] = true
			link.Addresses[j] = prefix.String()
		}
	}
	return addresses, nil
}

func (i inventory) network(w http.ResponseWriter, r *http.Request) {
	args := r.URL.Query()
	var id int64
	var err error
	if raw := args.Get("id"); raw != "" {
		id, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || id < 1 {
			http.Error(w, "无效设备 ID", 400)
			return
		}
	}
	var next networkPolicy
	if r.Method == "PUT" {
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&next) != nil || decoder.Decode(new(any)) != io.EOF || next.Links == nil {
			http.Error(w, "无效网络配置", 400)
			return
		}
	}
	fail := func() { http.Error(w, "网络配置数据库操作失败", 500) }
	tx, err := i.db.BeginTx(r.Context(), nil)
	if err != nil {
		fail()
		return
	}
	defer tx.Rollback()
	d, err := resolvePolicy(tx, id, args.Get("plan"), args.Get("name"))
	if err != nil || d.sw || len(d.network) == 0 {
		http.Error(w, "未找到服务器网卡，请核对设备与扫描结果", 404)
		return
	}
	auditEntry(r).Target = d.name
	realm, device := d.scope, d.name
	if id != 0 {
		realm, device = "asset", strconv.FormatInt(id, 10)
	}
	current := networkPolicy{Links: []driver.Network{}}
	var raw []byte
	err = tx.QueryRow("SELECT body FROM network_policy WHERE realm=? AND device=?", realm, device).Scan(&raw)
	if err != sql.ErrNoRows && (err != nil || json.Unmarshal(raw, &current) != nil) {
		fail()
		return
	}
	if r.Method == "GET" {
		json.NewEncoder(w).Encode(current)
		return
	}
	if next.Revision != current.Revision {
		http.Error(w, "网络配置已更新，请重新读取", 409)
		return
	}
	if next.Bonds == nil {
		next.Bonds = current.Bonds
	}
	if err = d.bondParents(next.Bonds); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	ips, err := next.validate(d)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	// Store resolved names on new writes. Keep older revisions unchanged
	// because the node compares their exact contents during rollback.
	for i, link := range next.Links {
		next.Links[i].VLANDevice = vlanDevice(link)
	}
	qos, e := d.read(tx)
	if e != nil {
		fail()
		return
	}
	if qos.lossless() {
		if _, e = d.vlans(tx, id, &next); e != nil {
			http.Error(w, e.Error(), 400)
			return
		}
	}
	if _, err = tx.Exec("DELETE FROM network_policy WHERE realm=? AND device=?", realm, device); err != nil {
		fail()
		return
	}
	for ip := range ips {
		result, err := tx.Exec("INSERT INTO network_address(realm,ip,device) VALUES(?,?,?) ON CONFLICT(realm,ip) DO NOTHING", realm, ip.String(), device)
		if err != nil {
			fail()
			return
		}
		if n, _ := result.RowsAffected(); n != 1 {
			http.Error(w, ip.String()+" 已在其他服务器的网络目标中使用", 409)
			return
		}
	}
	if len(next.Bonds) > 0 || len(current.Bonds) > 0 {
		op := auditEntry(r)
		op.Action = "config.bond"
		for _, b := range next.Bonds {
			op.Target += " · " + b.Name + " " + b.Mode + " " + strings.Join(b.Members, ",")
			if b.Remove {
				op.Target += "remove"
			}
		}
	}
	next.Revision++
	raw, _ = json.Marshal(next)
	if _, err = tx.Exec("INSERT INTO network_policy(realm,device,asset,body) VALUES(?,?,?,?)", realm, device, id, raw); err != nil || tx.Commit() != nil {
		fail()
		return
	}
	auditEntry(r).Target += " · v" + strconv.FormatInt(int64(next.Revision), 10)
	json.NewEncoder(w).Encode(next)
}
