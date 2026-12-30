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
	if runningTask(r) == nil {
		i.submit(w, r, req, i.applyNIC)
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
	beginCheck(r)
	targets := map[string]driver.QoS{}
	for _, nic := range snap.Interfaces {
		if nic.IsRDMAPF() {
			targets[nic.Name] = *p.QoS
		}
	}
	if err := i.checkLossless(r.Context(), id, targets, false); err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	result.Refreshed = true
	json.NewEncoder(w).Encode(result)
}

func (i inventory) checkLossless(ctx context.Context, id int64, targets map[string]driver.QoS, sw bool) error {
	raw, _, err := i.snapshot(ctx, strconv.FormatInt(id, 10))
	var snap driver.Snapshot
	if err != nil || json.Unmarshal(raw, &snap) != nil || len(targets) == 0 {
		return fmt.Errorf("配置已下发，无损参数对账扫描失败，请重新扫描")
	}
	return checkObservedQoS(snap, targets, sw)
}

func checkObservedQoS(snap driver.Snapshot, targets map[string]driver.QoS, sw bool) error {
	observed := qosFrom(snap, 0, sw)
	match := func(want, got *bool) bool { return want == nil || got != nil && *want == *got }
	for name, want := range targets {
		got := observed.Ports[name]
		if got == nil || !match(want.NP, got.NP) || !match(want.RP, got.RP) || !match(want.PFC, got.PFC) || !match(want.Marking, got.Marking) ||
			want.Marking != nil && *want.Marking && (want.MinKiB != got.MinKiB || want.MaxKiB != got.MaxKiB) {
			return fmt.Errorf("%s 无损参数回读缺失或与目标不一致", name)
		}
	}
	return nil
}
