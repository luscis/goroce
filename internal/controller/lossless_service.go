package controller

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"

	"github.com/luscis/goroce/internal/driver"
)

type serviceRequest struct {
	DeviceRevision int64
	Digest         string
	Confirm        bool
	InstallOnly    bool
}

type servicePreview struct {
	Arch, SHA256 string
	Revision     int64
	QoS          *driver.QoS
	Ports        []string
	Digest       string
}

// Only the stored policy and the controller's validated Linux build can be
// installed. Repeat the preview under the task lock before transferring bytes.
func (i inventory) installLosslessService(w http.ResponseWriter, r *http.Request) {
	if !permitted(r, "devices") || !permitted(r, "scan") || !permitted(r, "qos") {
		http.Error(w, "需要 devices、scan、qos 和 apply 权限", 403)
		return
	}
	var req serviceRequest
	if !readInput(w, r, &req) {
		return
	}
	if req.Confirm != (req.Digest != "") || req.Confirm && len(req.Digest) != 64 {
		http.Error(w, "请先预览并确认安装内容", 400)
		return
	}
	a, code, err := i.scanAsset(r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), code)
		return
	}
	if a.Revision != req.DeviceRevision {
		http.Error(w, "设备已变更，请刷新页面", 409)
		return
	}
	op := auditEntry(r)
	op.Target = fmt.Sprintf("%s #%d", a.Name, a.ID)
	if !req.Confirm {
		op.Action = "config.previewService"
	}
	tx, err := i.db.BeginTx(r.Context(), nil)
	if err != nil {
		http.Error(w, "配置数据库不可用", 500)
		return
	}
	defer tx.Rollback()
	node, raw, ok := linuxWriteTarget(tx, a.ID)
	var snap driver.Snapshot
	if !ok || json.Unmarshal(raw, &snap) != nil || snap.BeforeJoin || snap.LLDP == "simulated" {
		http.Error(w, "仅支持已扫描并绑定 SSH 身份的 Linux 节点", 400)
		return
	}
	services := snap.NetworkServices
	if services == nil || services.Lossless == nil || services.Lossless.Name != "goroce.service" || services.Lossless.LoadState != "not-found" {
		http.Error(w, "节点已有服务或尚未确认服务状态，请重新扫描", 409)
		return
	}
	// The unit can be installed before any RDMA hardware or policy exists.
	plan := servicePreview{Ports: []string{}}
	if slices.ContainsFunc(snap.Interfaces, driver.Interface.IsRDMAPF) {
		d, err := resolvePolicy(tx, a.ID, "", a.Name)
		if err != nil {
			http.Error(w, "设备已变更，请刷新页面", 409)
			return
		}
		p, err := d.read(tx)
		if err != nil {
			http.Error(w, "无法读取无损配置", 500)
			return
		}
		if !p.Conflict && p.Revision > 0 && p.QoS != nil && p.QoS.Validate(false) == nil && *p.RDMAPriority == 3 {
			plan.Revision, plan.QoS = p.Revision, p.QoS
		}
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "配置数据库不可用", 500)
		return
	}
	op.Target += " · goroce.service"
	if plan.QoS != nil && !req.InstallOnly {
		op.Target += fmt.Sprintf(" · v%d", plan.Revision)
	}
	if req.Confirm && runningTask(r) == nil {
		i.submit(w, r, req, i.installLosslessService)
		return
	}
	dev, err := i.scanDriver(node)
	if err != nil {
		http.Error(w, connectionError(err).Error(), 400)
		return
	}
	arch, err := driver.ServiceArchitecture(r.Context(), dev)
	if err != nil {
		http.Error(w, err.Error(), 409)
		return
	}
	bin, ok := i.bins[arch]
	if !ok {
		http.Error(w, "控制器缺少 goroce-linux-"+arch+"，请检查 -node-bin-dir", 503)
		return
	}
	plan.Arch, plan.SHA256 = arch, bin.digest
	var identities [][3]string
	for _, nic := range snap.Interfaces {
		if plan.QoS != nil && nic.IsRDMAPF() {
			plan.Ports = append(plan.Ports, nic.Name)
			identities = append(identities, [3]string{nic.PCI, nic.RDMA.Device, nic.Bond})
		}
	}
	manifest, _ := json.Marshal([]any{a.ID, a.Target, a.Revision, identities, plan})
	plan.Digest = fmt.Sprintf("%x", sha256.Sum256(manifest))
	if !req.Confirm {
		json.NewEncoder(w).Encode(plan)
		return
	}
	if plan.Digest != req.Digest {
		http.Error(w, "安装内容已变化，请重新预览", 409)
		return
	}
	if req.InstallOnly {
		plan.Revision, plan.QoS, plan.Ports = 0, nil, []string{}
	}
	if err := driver.InstallService(r.Context(), dev, arch, bin.digest, bin.data, snap.Interfaces, plan.QoS); err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	beginCheck(r)
	raw, _, err = i.snapshot(r.Context(), strconv.FormatInt(a.ID, 10))
	var latest driver.Snapshot
	if err != nil || json.Unmarshal(raw, &latest) != nil || latest.NetworkServices == nil {
		http.Error(w, "已下发，无法回读服务，请重新扫描", 502)
		return
	}
	unit := latest.NetworkServices.Lossless
	if unit == nil || unit.Name != "goroce.service" || unit.ActiveState != "active" || unit.UnitFileState != "enabled" {
		http.Error(w, "已下发，请核对 goroce.service 运行和开机启用状态", 502)
		return
	}
	if plan.QoS != nil {
		targets := make(map[string]driver.QoS, len(plan.Ports))
		for _, name := range plan.Ports {
			targets[name] = *plan.QoS
		}
		if err := checkObservedQoS(latest, targets, false); err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
	}
	json.NewEncoder(w).Encode(plan)
}
