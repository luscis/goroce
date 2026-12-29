package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/driver/model"
)

type portCommandRequest struct {
	DeviceRevision, Revision int64
	Ports                    []string
	Confirm                  bool
	MigrateVLAN, EnableLACP  bool
	Digest                   string
}

// Read, preview and commit use fresh device state. The read-only route must
// never pass a target or confirmation to the driver.
func (i inventory) switchPortCommand(w http.ResponseWriter, r *http.Request) {
	readOnly := strings.HasSuffix(r.Pattern, "/read")
	_, action, _ := strings.Cut(r.Pattern, "/ports/")
	feature, _, _ := strings.Cut(action, "/")
	var req portCommandRequest
	if !readInput(w, r, &req) {
		return
	}
	if (req.MigrateVLAN || req.EnableLACP) && (readOnly || feature != "lacp") {
		http.Error(w, "前置操作仅适用于 LACP 下发", 400)
		return
	}
	if readOnly {
		if req.Revision != 0 || req.Confirm || req.Digest != "" {
			http.Error(w, "读取端口不接受下发参数", 400)
			return
		}
	} else {
		if !permitted(r, "scan") || !permitted(r, "network") || !permitted(r, "apply") {
			http.Error(w, "需要 scan、network 和 apply 权限", 403)
			return
		}
		if req.Revision < 1 || len(req.Ports) == 0 || req.Confirm != (req.Digest != "") || req.Confirm && len(req.Digest) != 64 {
			http.Error(w, "请先保存对应目标并预览下发命令", 400)
			return
		}
		if !req.Confirm {
			if !i.tasks.lock.TryLock() {
				http.Error(w, "设备正在变更，请稍后重试", 409)
				return
			}
			defer i.tasks.lock.Unlock()
			auditEntry(r).Action = "config." + feature + "Preview"
		}
	}
	a, code, err := i.scanAsset(r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), code)
		return
	}
	switch driver.ModelDriver(a.Driver) {
	case driver.NvidiaSN2010, driver.Cisco93180, driver.MaipuNSS5820, driver.HuaweiS5720S, driver.H3CComware, driver.NetworkOSE550:
	default:
		http.Error(w, "当前驱动不支持端口下发", 400)
		return
	}
	initial := a
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	if i.syncer != nil && (!req.Confirm || runningTask(r) != nil) {
		i.syncer.gate.RLock()
		defer i.syncer.gate.RUnlock()
		release := i.syncer.claimManual(ctx, a.ID)
		if release == nil {
			http.Error(w, "等待交换机采集结束超时", 408)
			return
		}
		defer release()
	}
	// A scan can finish while waiting for the device claim.
	a, code, err = i.scanAsset(r.PathValue("id"))
	if err != nil || code != 200 || req.DeviceRevision != a.Revision || a.Driver != initial.Driver {
		http.Error(w, "设备已变更，请刷新重试", 409)
		return
	}
	op := auditEntry(r)
	op.Target = fmt.Sprintf("%s #%d", a.Name, a.ID)
	tx, err := i.db.BeginTx(ctx, nil)
	if err != nil {
		http.Error(w, "配置数据库不可用", 500)
		return
	}
	defer tx.Rollback()
	dev, err := resolvePolicy(tx, a.ID, "", a.Name)
	if err != nil || !dev.sw {
		http.Error(w, "请先扫描交换机端口", 409)
		return
	}
	if dev.readOnlyPorts && !readOnly {
		http.Error(w, "该设备端口仅支持读取", 400)
		return
	}
	if req.EnableLACP && dev.platform != driver.NvidiaSN2010 {
		http.Error(w, "该驱动不支持所选 LACP 前置操作", 400)
		return
	}
	request := driver.PortRequest{Feature: feature, Ports: req.Ports, Digest: req.Digest, MigrateVLAN: req.MigrateVLAN, EnableLACP: req.EnableLACP}
	var policy portTargets
	if !readOnly {
		policy, err = readPortTargets(tx, a.ID)
		if err != nil || policy.Revision != req.Revision {
			http.Error(w, "端口目标已更新，请重新预览", 409)
			return
		}
		request.Targets = make(map[string]driver.PortSettings)
	} else if len(req.Ports) == 0 {
		for _, n := range dev.nics {
			request.Ports = append(request.Ports, n.Name)
		}
	}
	seen := make(map[string]bool)
	for _, name := range request.Ports {
		if !dev.ports[name] || seen[name] {
			http.Error(w, "端口不存在或重复", 400)
			return
		}
		seen[name] = true
		if readOnly {
			continue
		}
		goal := policy.Ports[name]
		switch feature {
		case "lldp":
			if goal.LLDP != "on" && goal.LLDP != "off" {
				http.Error(w, "所选端口须先保存 LLDP 目标", 409)
				return
			}
			request.Targets[name] = driver.PortSettings{LLDP: goal.LLDP}
		case "lacp":
			if goal.LACP == "" {
				http.Error(w, "所选端口须先保存 LACP 目标", 409)
				return
			}
			request.Targets[name] = driver.PortSettings{LACP: goal.LACP, Group: goal.Group}
		case "vlan":
			if goal.Mode == "" || goal.VLANs == "" {
				http.Error(w, "所选端口须先保存 VLAN 目标", 409)
				return
			}
			request.Targets[name] = driver.PortSettings{Mode: goal.Mode, VLANs: goal.VLANs, PVID: goal.PVID}
		}
	}
	if tx.Commit() != nil {
		http.Error(w, "配置数据库不可用", 500)
		return
	}
	op.Target += fmt.Sprintf(" / %s · v%d", strings.Join(request.Ports, ", "), req.Revision)
	if req.Confirm && runningTask(r) == nil {
		i.submit(w, r, req, i.switchPortCommand)
		return
	}
	d, err := i.scanDriver(a)
	if err != nil {
		http.Error(w, connectionError(err).Error(), 400)
		return
	}
	sw, ok := d.(interface {
		SwitchPorts(context.Context, driver.PortRequest) (driver.PortPlan, error)
	})
	if !ok {
		http.Error(w, "当前驱动不支持端口下发", 400)
		return
	}
	plan, err := sw.SwitchPorts(ctx, request)
	if err != nil {
		var conflict model.PortConflict
		if errors.As(err, &conflict) {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	if req.Confirm {
		beginCheck(r)
		checkCtx, finishCheck := context.WithTimeout(r.Context(), 45*time.Second)
		defer finishCheck()
		current, err := sw.SwitchPorts(checkCtx, driver.PortRequest{Feature: feature, Ports: req.Ports})
		if err != nil {
			http.Error(w, "已下发，对账回读失败 · "+err.Error(), 502)
			return
		}
		for _, name := range req.Ports {
			v, ok := current.Ports[name]
			if !ok || v != plan.Ports[name] || current.Global != plan.Global || current.MemberVLANs[name] != plan.MemberVLANs[name] {
				http.Error(w, name+" 下发后对账不一致，请重新回读", 409)
				return
			}
		}
		plan.Commands, plan.Digest = nil, ""
		// Preserve unrelated observations. Only store verified values from
		// this write, never the requested target or a stale preview.
		for idx := range dev.nics {
			nic := &dev.nics[idx]
			if !seen[nic.Name] {
				continue
			}
			v, ok := plan.Ports[nic.Name]
			if !ok {
				http.Error(w, "命令已发送，但回读不完整，请重新扫描", 502)
				return
			}
			if nic.Switch == nil {
				nic.Switch = &driver.PortSettings{}
			}
			old := nic.Switch
			switch feature {
			case "lldp":
				old.LLDP = v.LLDP
			case "lacp":
				old.LACP, old.Group, old.Aggregate = v.LACP, v.Group, v.Aggregate
				if current, ok := plan.MemberVLANs[nic.Name]; ok {
					current.LLDP, current.LACP, current.Group, current.Aggregate = old.LLDP, v.LACP, v.Group, v.Aggregate
					nic.Switch = &current
				} else if old.Mode == "member" && v.LACP == "off" {
					old.Mode = ""
					old.ReadOnly = false
				}
			case "vlan":
				v.LLDP, v.LACP, v.Group, v.Aggregate = old.LLDP, old.LACP, old.Group, old.Aggregate
				nic.Switch = &v
			}
		}
		raw, err := json.Marshal(dev.nics)
		if err != nil || i.storePortReadback(checkCtx, a.ID, a.Revision, string(raw), req, policy, &plan) != nil {
			http.Error(w, "设备已回读确认，快照或目标已变化，请重新扫描后再操作", 409)
			return
		}
		plan.DeviceRevision = a.Revision + 1
	}
	json.NewEncoder(w).Encode(plan)
}

// Retire standalone VLAN targets only after both membership and aggregate
// VLAN have been verified. A concurrent target edit must survive a slow write.
func (i inventory) storePortReadback(ctx context.Context, id, revision int64, snapshot string, req portCommandRequest, policy portTargets, plan *driver.PortPlan) error {
	tx, err := i.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE devices SET snapshot=json_set(snapshot,'$.Interfaces',json(?)),revision=revision+1 WHERE id=? AND revision=?`, snapshot, id, revision)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errors.New("设备已变化")
	}
	if req.MigrateVLAN {
		if plan.GroupVLAN == nil {
			return errors.New("缺少聚合口 VLAN 回读")
		}
		changed := false
		for _, name := range req.Ports {
			v := policy.Ports[name]
			if v.Mode != "" {
				v.Mode, v.VLANs, v.PVID = "", "", 0
				policy.Ports[name] = v
				changed = true
			}
		}
		if changed {
			policy.Revision++
			body, err := json.Marshal(policy)
			if err != nil {
				return err
			}
			result, err = tx.ExecContext(ctx, `UPDATE switch_ports SET body=? WHERE asset=? AND json_extract(CAST(body AS TEXT),'$.Revision')=?`, body, id, req.Revision)
			if err != nil {
				return err
			}
			if n, err := result.RowsAffected(); err != nil || n != 1 {
				return errors.New("端口目标已变化")
			}
			plan.Revision = policy.Revision
		}
	}
	return tx.Commit()
}
