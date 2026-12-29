package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/luscis/goroce/internal/driver"
)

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
	if err != nil || d.sw || len(d.ports) == 0 {
		http.Error(w, "未找到服务器网卡，请核对设备与扫描结果", 404)
		return
	}
	auditEntry(r).Target = fmt.Sprintf("%s #%d · v%d", d.name, id, req.Revision)
	p, err := d.read(tx)
	if err != nil || p.Revision != req.Revision || p.Conflict || p.QoS == nil || p.QoS.Validate(false) != nil || *p.RDMAPriority != 3 {
		http.Error(w, "请保存优先级 3 的最新网卡策略", 409)
		return
	}
	node, raw, ok := linuxWriteTarget(tx, id)
	if !ok {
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
	dev, err := i.scanDriver(node)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	result, err := driver.ApplyNIC(ctx, dev, snap.Interfaces, *p.QoS)
	if err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	_, _, err = i.snapshot(r.Context(), strconv.FormatInt(id, 10))
	result.Refreshed = err == nil
	json.NewEncoder(w).Encode(result)
}
