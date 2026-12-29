package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/luscis/goroce/internal/driver"
)

type portCommandRequest struct {
	DeviceRevision, Revision int64
	Ports                    []string
	Confirm                  bool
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
	if i.syncer != nil {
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
	request := driver.PortRequest{Feature: feature, Ports: req.Ports, Digest: req.Digest}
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
		if feature == "lldp" {
			if goal.LLDP != "on" {
				http.Error(w, "所选端口须先保存 LLDP 开启收发目标", 409)
				return
			}
			request.Targets[name] = driver.PortSettings{LLDP: "on"}
		} else {
			if goal.Mode == "" || goal.VLANs == "" {
				http.Error(w, "所选端口须先保存 VLAN 目标", 409)
				return
			}
			request.Targets[name] = driver.PortSettings{Mode: goal.Mode, VLANs: goal.VLANs}
		}
	}
	if tx.Commit() != nil {
		http.Error(w, "配置数据库不可用", 500)
		return
	}
	op.Target += fmt.Sprintf(" / %s · v%d", strings.Join(request.Ports, ", "), req.Revision)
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
		http.Error(w, err.Error(), 502)
		return
	}
	json.NewEncoder(w).Encode(plan)
}
