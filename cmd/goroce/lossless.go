package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/luscis/goroce/internal/driver"
)

func (p policy) lossless() bool {
	q := p.QoS
	return q != nil && (q.NP != nil && *q.NP || q.RP != nil && *q.RP || q.PFC != nil && *q.PFC)
}

// Bond members share a tagged parent. Once a network target is saved it
// supersedes discovery, including an explicitly empty target.
func (d policyDevice) vlans(tx *sql.Tx, id int64, next *networkPolicy) (map[string][]int, error) {
	explicit := next != nil
	if next == nil {
		realm, name := d.scope, d.name
		if id > 0 {
			realm, name = "asset", strconv.FormatInt(id, 10)
		}
		var b []byte
		next = &networkPolicy{Links: d.observed}
		err := tx.QueryRow("SELECT body FROM network_policy WHERE realm=? AND device=?", realm, name).Scan(&b)
		if err == nil {
			explicit = true
			next = &networkPolicy{}
			if err = json.Unmarshal(b, next); err != nil {
				return nil, err
			}
		} else if err != sql.ErrNoRows {
			return nil, err
		}
	}
	if err := d.bondParents(next.Bonds); err != nil {
		return nil, err
	}
	tags := map[string][]int{}
	for _, l := range next.Links {
		if !d.parents[l.Interface] || (l.Up != nil && !*l.Up) {
			continue
		}
		if l.VLAN > 0 && l.VLAN <= 4094 {
			tags[l.Interface] = append(tags[l.Interface], l.VLAN)
		} else if len(l.Addresses) > 0 || explicit {
			return nil, fmt.Errorf("%s · 无损网卡必须使用 VLAN 1–4094", l.Interface)
		}
	}
	for _, parent := range keys(d.parents) {
		if len(tags[parent]) == 0 {
			return nil, fmt.Errorf("%s · 无损网卡必须使用 VLAN 1–4094", parent)
		}
	}
	return tags, nil
}

func (i inventory) applyNIC(w http.ResponseWriter, r *http.Request) {
	if !permitted(r, "qos") {
		http.Error(w, "令牌没有此操作的权限", 403)
		return
	}
	var req struct {
		Revision int64
		Confirm  bool
	}
	if !readInput(w, r, &req) {
		return
	}
	id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if err != nil || id < 1 || req.Revision < 1 || !req.Confirm {
		http.Error(w, "请确认已保存的网卡策略版本", 400)
		return
	}
	tx, err := i.db.BeginTx(r.Context(), nil)
	if err != nil {
		http.Error(w, "配置数据库不可用", 500)
		return
	}
	defer tx.Rollback()
	d, err := resolvePolicy(tx, id, "", r.URL.Query().Get("name"))
	if err != nil || d.sw || len(d.parents) == 0 {
		http.Error(w, "未找到服务器网卡，请核对设备与扫描结果", 404)
		return
	}
	auditEntry(r).Target = fmt.Sprintf("%s #%d · v%d", d.name, id, req.Revision)
	p, err := d.read(tx)
	if err != nil || p.Revision != req.Revision || p.Conflict || p.QoS == nil || p.QoS.Validate(false) != nil || *p.RDMAPriority != 3 {
		http.Error(w, "请保存优先级 3 的最新网卡策略", 409)
		return
	}
	var tags map[string][]int
	if p.lossless() {
		tags, err = d.vlans(tx, id, nil)
		if err != nil {
			http.Error(w, err.Error(), 409)
			return
		}
	}
	var mode, target string
	var cid int64
	var raw []byte
	if tx.QueryRow("SELECT driver,target,snapshot,coalesce(credential,0) FROM devices LEFT JOIN device_credentials ON device=id WHERE id=?", id).Scan(&mode, &target, &raw, &cid) != nil ||
		(mode != managed && (mode != "linux-inventory" || cid == 0)) {
		http.Error(w, "仅支持使用 SSH 凭据接入的 Linux 采集节点", 400)
		return
	}
	var snap driver.Snapshot
	if json.Unmarshal(raw, &snap) != nil || snap.BeforeJoin || snap.LLDP == "simulated" {
		http.Error(w, "请先扫描真实网卡", 400)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "配置数据库不可用", 500)
		return
	}
	var dev driver.Driver
	if mode == managed {
		dev, err = i.openManaged(strconv.FormatInt(id, 10), target)
	} else {
		dev, err = i.openDevice(mode, target, cid)
	}
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	result, err := driver.ApplyNIC(ctx, dev, snap.Interfaces, tags, *p.QoS)
	if err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	_, _, err = i.snapshot(r.Context(), strconv.FormatInt(id, 10))
	result.Refreshed = err == nil
	json.NewEncoder(w).Encode(result)
}
