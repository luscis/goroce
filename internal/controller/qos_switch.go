package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/luscis/goroce/internal/driver"
)

// Preview and commit both run under the inventory change lock. A commit
// re-reads the device and compares the plan with the operator's preview.
func (i inventory) switchQoS(w http.ResponseWriter, r *http.Request) {
	if !permitted(r, "qos") || !permitted(r, "scan") {
		http.Error(w, "需要 scan、qos 和 apply 权限", 403)
		return
	}
	var req struct {
		DeviceRevision, Revision int64
		Confirm                  bool
		Digest                   string
	}
	if !readInput(w, r, &req) {
		return
	}
	if req.Revision < 1 || req.Confirm != (req.Digest != "") || req.Confirm && len(req.Digest) != 64 {
		http.Error(w, "请先预览并确认最新目标", 400)
		return
	}
	if !req.Confirm {
		if !i.tasks.lock.TryLock() {
			http.Error(w, "设备正在变更，请稍后重试", 409)
			return
		}
		defer i.tasks.lock.Unlock()
		if i.syncer != nil {
			i.syncer.gate.Lock()
			defer i.syncer.gate.Unlock()
		}
	}
	a, code, err := i.scanAsset(r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), code)
		return
	}
	if driver.ModelDriver(a.Driver) != driver.NvidiaSN2010 || a.CredentialID == 0 {
		http.Error(w, "仅支持已绑定 SSH 凭据的 Onyx 交换机", 400)
		return
	}
	if a.Revision != req.DeviceRevision {
		http.Error(w, "设备已变更，请刷新页面", 409)
		return
	}
	auditEntry(r).Target = fmt.Sprintf("%s #%d · v%d", a.Name, a.ID, req.Revision)
	if !req.Confirm {
		auditEntry(r).Action = "config.switchPreview"
	}
	tx, err := i.db.BeginTx(r.Context(), nil)
	if err != nil {
		http.Error(w, "配置数据库不可用", 500)
		return
	}
	defer tx.Rollback()
	device, err := resolvePolicy(tx, a.ID, "", a.Name)
	if err != nil || !device.sw {
		http.Error(w, "未找到交换机端口", 409)
		return
	}
	p, err := device.read(tx)
	if err != nil || p.Conflict || p.Revision != req.Revision || p.QoS == nil || p.QoS.Validate(true) != nil || *p.RDMAPriority != 3 || (p.QoS.PFC != nil && (p.PFCPriority == nil || *p.PFCPriority != 3)) {
		http.Error(w, "请先保存优先级 3 的最新交换机目标", 409)
		return
	}
	for _, scope := range [][]string{p.EnabledPorts, p.PFCPorts} {
		for _, port := range scope {
			if !device.ports[port] {
				http.Error(w, "目标端口已变更，请重新扫描", 409)
				return
			}
		}
	}
	targets := make(map[string]driver.QoS)
	for port := range device.ports {
		targets[port] = *p.target(port, true)
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "配置数据库不可用", 500)
		return
	}
	if req.Confirm && runningTask(r) == nil {
		i.submit(w, r, req, i.switchQoS)
		return
	}
	d, err := i.scanDriver(a)
	if err != nil {
		http.Error(w, connectionError(err).Error(), 400)
		return
	}
	sw, ok := d.(interface {
		SwitchQoS(context.Context, map[string]driver.QoS, string) ([]string, string, error)
	})
	if !ok {
		http.Error(w, "当前驱动不支持交换机下发", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	lines, digest, err := sw.SwitchQoS(ctx, targets, req.Digest)
	if req.Confirm {
		// A rejected command may follow successful changes. Drop cached reads
		// even on failure and force the form to request fresh observations.
		_, _ = i.db.Exec("UPDATE device_sync SET qos=NULL WHERE device=?", a.ID)
	}
	if err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	if req.Confirm {
		beginCheck(r)
		if err := i.checkLossless(r.Context(), a.ID, targets, true); err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
		json.NewEncoder(w).Encode(map[string]int64{"DeviceRevision": a.Revision + 1})
		return
	}
	json.NewEncoder(w).Encode(struct {
		Commands []string
		Digest   string
	}{lines, digest})
}
