package controller

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/driver/model"
)

const switchSchema = `
CREATE TABLE IF NOT EXISTS switch_ports(asset INTEGER PRIMARY KEY, body BLOB NOT NULL);
CREATE TRIGGER IF NOT EXISTS forget_switch AFTER DELETE ON devices BEGIN
 DELETE FROM switch_ports WHERE asset=OLD.id;
END;
CREATE TRIGGER IF NOT EXISTS replace_switch AFTER UPDATE OF driver,target ON devices
 WHEN OLD.driver<>NEW.driver OR OLD.target<>NEW.target BEGIN
 DELETE FROM switch_ports WHERE asset=OLD.id;
END;`

// Empty fields leave that feature unmanaged. A change is merged with the
// actual state only when creating an approval, never from LLDP inference.
type switchPort struct {
	LLDP, LACP  string
	Group       int
	PVID        int `json:",omitempty"`
	Mode, VLANs string
}
type portMap map[string]switchPort
type portTargets struct {
	Revision int64
	Ports    portMap
}

func (v switchPort) overlay(p switchPort) switchPort {
	if p.LLDP != "" {
		v.LLDP = p.LLDP
	}
	if p.LACP != "" {
		v.LACP, v.Group = p.LACP, p.Group
	}
	if p.Mode != "" {
		v.Mode, v.VLANs, v.PVID = p.Mode, p.VLANs, p.PVID
	}
	return v
}

func (p *switchPort) normalize() error {
	if *p == (switchPort{}) || (p.LLDP != "" && p.LLDP != "on" && p.LLDP != "off") {
		return fmt.Errorf("请指定有效的端口配置")
	}
	switch p.LACP {
	case "", "off":
		if p.Group != 0 {
			return fmt.Errorf("未启用 LACP 时不能设置聚合组")
		}
	case "active", "passive", "lacp", "lacp-static", "lacp-dynamic":
		if p.Group < 1 || p.Group > 4096 {
			return fmt.Errorf("聚合组编号须为 1–4096")
		}
	default:
		return fmt.Errorf("无效 LACP 模式")
	}
	tags, err := model.NormalizeVLANs(p.Mode, p.VLANs)
	if err == nil {
		p.VLANs = tags
		err = model.ValidatePVID(p.Mode, tags, p.PVID)
	}
	return err
}

func (ports portMap) checkGroups(requirePair bool) error {
	first := map[int]switchPort{}
	counts := map[int]int{}
	for _, v := range ports {
		if v.Group == 0 {
			continue
		}
		// Hardware applies LACP separately. Standalone VLAN targets may be
		// stale or unmanaged. The driver compares live VLANs before migration.
		// FakeNOS applies all features together and requires identical targets.
		if p, ok := first[v.Group]; ok && (p.LACP != v.LACP || requirePair && (p.Mode != v.Mode || p.VLANs != v.VLANs || p.PVID != v.PVID)) {
			return fmt.Errorf("聚合组 %d 的 LACP 模式和 VLAN 配置须一致，请同时选择所有成员", v.Group)
		}
		first[v.Group] = v
		counts[v.Group]++
	}
	for g, n := range counts {
		if requirePair && n < 2 {
			return fmt.Errorf("聚合组 %d 至少需要两个成员端口，请同时选择", g)
		}
	}
	return nil
}

func readPortTargets(tx *sql.Tx, id int64) (portTargets, error) {
	p := portTargets{Ports: portMap{}}
	var b []byte
	err := tx.QueryRow("SELECT body FROM switch_ports WHERE asset=?", id).Scan(&b)
	if err == sql.ErrNoRows {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	err = json.Unmarshal(b, &p)
	return p, err
}

func (inv inventory) switchPorts(w http.ResponseWriter, r *http.Request) {
	id, e := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if e != nil || id <= 0 {
		http.Error(w, "无效交换机 ID", 400)
		return
	}
	var req struct {
		Revision int64
		Ports    []string
		Settings *switchPort
		Clear    bool
		Feature  string
	}
	if r.Method == "PUT" {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		dec.DisallowUnknownFields()
		if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF || len(req.Ports) == 0 || req.Clear != (req.Settings == nil) {
			http.Error(w, "请指定端口与配置", 400)
			return
		}
		if req.Feature != "" && (!req.Clear || (req.Feature != "lldp" && req.Feature != "lacp" && req.Feature != "vlan")) {
			http.Error(w, "无效的端口配置项", 400)
			return
		}
		if !req.Clear {
			if err := req.Settings.normalize(); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
		}
	}
	fail := func() { http.Error(w, "交换机端口配置读写失败", 500) }
	tx, err := inv.db.BeginTx(r.Context(), nil)
	if err != nil {
		fail()
		return
	}
	defer tx.Rollback()
	name := r.URL.Query().Get("name")
	if name == "" {
		if err := tx.QueryRow("SELECT name FROM devices WHERE id=?", id).Scan(&name); err != nil {
			http.Error(w, "未找到交换机", 404)
			return
		}
	}
	d, err := resolvePolicy(tx, id, "", name)
	if err != nil || !d.sw {
		http.Error(w, "未找到交换机，请先扫描设备", 404)
		return
	}
	if d.readOnlyPorts && r.Method == "PUT" {
		http.Error(w, "该设备端口仅支持读取", 400)
		return
	}
	op := auditEntry(r)
	op.Target = d.name
	cur, err := readPortTargets(tx, id)
	if err != nil {
		fail()
		return
	}
	if r.Method == "PUT" {
		if v := req.Settings; v != nil {
			if v.PVID != 0 && !driver.SupportsPVID(d.platform) {
				http.Error(w, "此设备不支持设置 Trunk PVID", 400)
				return
			}
			if d.platform == driver.HuaweiS5720S && strings.HasPrefix(v.LACP, "lacp-") {
				http.Error(w, "该型号仅支持 mode lacp，请选择 LACP", 400)
				return
			}
			if v.LACP != "" && v.LACP != "off" && (strings.HasPrefix(v.LACP, "lacp") != (d.platform == driver.HuaweiS5720S)) {
				http.Error(w, "聚合模式与设备不匹配", 400)
				return
			}
		}
		if cur.Revision != req.Revision {
			http.Error(w, "端口目标已更新，请刷新后重试", 409)
			return
		}
		seen := map[string]bool{}
		for _, name := range req.Ports {
			if name == "" || !d.ports[name] || seen[name] {
				http.Error(w, "端口不存在或重复", 400)
				return
			}
			seen[name] = true
			if req.Clear {
				target := cur.Ports[name]
				switch req.Feature {
				case "lldp":
					target.LLDP = ""
				case "lacp":
					target.LACP, target.Group = "", 0
				case "vlan":
					target.Mode, target.VLANs, target.PVID = "", "", 0
				default:
					target = switchPort{}
				}
				if target == (switchPort{}) {
					delete(cur.Ports, name)
				} else {
					cur.Ports[name] = target
				}
			} else {
				cur.Ports[name] = cur.Ports[name].overlay(*req.Settings)
			}
		}
		op.Target += " / " + strings.Join(req.Ports, ", ")
		if err := cur.Ports.checkGroups(d.platform == "fakenos"); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if err := checkServerPairs(tx, id, cur.Ports, req.Ports); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		cur.Revision++
		raw, _ := json.Marshal(cur)
		if _, err = tx.Exec("INSERT OR REPLACE INTO switch_ports(asset,body) VALUES(?,?)", id, raw); err != nil || tx.Commit() != nil {
			fail()
			return
		}
	}
	json.NewEncoder(w).Encode(cur)
}
