package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/luscis/goroce/internal/driver"
)

// Accept only a scanned port or the entire switch. Commands come from the
// driver and are never taken from a browser preview.
func (i inventory) checkSwitchQoS(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Revision int64
		Port     string
	}
	if !readInput(w, r, &req) {
		return
	}
	a, code, err := i.scanAsset(r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), code)
		return
	}
	if !driver.HasSwitchQoS(a.Driver) && a.Driver != "sonic-ssh" {
		http.Error(w, "当前驱动不支持交换机核对命令", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if i.syncer != nil {
		i.syncer.gate.RLock()
		defer i.syncer.gate.RUnlock()
		release := i.syncer.claim(ctx, a.ID, true)
		if release == nil {
			http.Error(w, "等待设备超时", 408)
			return
		}
		defer release()
	}
	var raw []byte
	var snap driver.Snapshot
	if req.Revision != a.Revision || i.db.QueryRow("SELECT snapshot FROM devices WHERE id=? AND revision=?", a.ID, a.Revision).Scan(&raw) != nil || json.Unmarshal(raw, &snap) != nil {
		http.Error(w, "设备已变更，请刷新并重新扫描", 409)
		return
	}
	var ports []string
	for _, p := range snap.Interfaces {
		if req.Port == "" || p.Name == req.Port {
			ports = append(ports, p.Name)
		}
	}
	if len(ports) == 0 {
		http.Error(w, "未找到交换机端口", 400)
		return
	}
	auditEntry(r).Target = fmt.Sprintf("%s #%d %s", a.Name, a.ID, req.Port)
	d, err := i.scanDriver(a)
	if err != nil {
		http.Error(w, connectionError(err).Error(), 400)
		return
	}
	reader, ok := d.(interface {
		CheckQoS(context.Context, []string) ([]driver.CommandResult, error)
	})
	if !ok {
		http.Error(w, "当前驱动不支持交换机核对命令", 400)
		return
	}
	results, err := reader.CheckQoS(ctx, ports)
	if err != nil {
		http.Error(w, connectionError(err).Error(), 502)
		return
	}
	json.NewEncoder(w).Encode(results)
}
