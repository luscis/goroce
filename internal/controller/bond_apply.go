package controller

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/luscis/goroce/internal/driver"
)

func (i inventory) applyBond(w http.ResponseWriter, r *http.Request) {
	if !permitted(r, "network") {
		http.Error(w, "需要网络配置权限", 403)
		return
	}
	var req struct {
		Action, Bond string
		Revision     int64
		Confirm      bool
	}
	if !readInput(w, r, &req) {
		return
	}
	rawID := r.URL.Query().Get("id")
	id, err := strconv.ParseInt(rawID, 10, 64)
	name := r.URL.Query().Get("name")
	if err != nil || id <= 0 || !req.Confirm || req.Revision <= 0 || (req.Action != "apply" && req.Action != "rollback") {
		http.Error(w, "请确认已排空业务和最新网络配置版本", 400)
		return
	}
	op := auditEntry(r)
	if req.Action == "rollback" {
		op.Action = "config.bondRollback"
	}
	op.Target = fmt.Sprintf("%s #%d / %s · v%d", name, id, req.Bond, req.Revision)
	tx, err := i.db.BeginTx(r.Context(), nil)
	if err != nil {
		http.Error(w, "配置数据库不可用", 500)
		return
	}
	defer tx.Rollback()
	goal, err := bondTarget(tx, id, name, req.Bond, req.Revision)
	if err != nil {
		http.Error(w, err.Error(), 409)
		return
	}
	node, raw, ok := linuxWriteTarget(tx, id)
	var snap driver.Snapshot
	if !ok || json.Unmarshal(raw, &snap) != nil || snap.BeforeJoin || snap.LLDP == "simulated" || snap.BondLab {
		http.Error(w, "只允许具有 SSH 凭据的真实 Linux 节点", 400)
		return
	}
	if req.Action == "apply" {
		if err = checkBondPeers(tx, name, snap, goal); err != nil {
			http.Error(w, err.Error(), 409)
			return
		}
	}
	if tx.Commit() != nil {
		http.Error(w, "配置数据库不可用", 500)
		return
	}
	if runningTask(r) == nil {
		i.submit(w, r, req, i.applyBond)
		return
	}
	dev, err := i.scanDriver(node)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	if i.signer == nil {
		http.Error(w, "控制器身份不可用", 409)
		return
	}
	// Keep ownership of previously installed rollback files across the rename.
	ownerMode := "linux-inventory"
	if node.AccessMethod == accessJoin {
		ownerMode = "linux-managed"
	}
	owner := fmt.Sprintf("%x/%d/%s/%s", i.signer.PublicKey().Marshal(), id, ownerMode, node.Target)
	data := driver.BondRequest{
		Action: req.Action, Revision: req.Revision, Target: goal,
		PCI: map[string]string{}, Scope: fmt.Sprintf("%x", sha256.Sum256([]byte(owner))),
	}
	for _, n := range snap.Interfaces {
		data.PCI[n.Name] = n.PCI
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	result, err := driver.ApplyBond(ctx, dev, data)
	if err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	beginCheck(r)
	raw, _, err = i.snapshot(r.Context(), rawID)
	var after driver.Snapshot
	if err != nil || json.Unmarshal(raw, &after) != nil {
		http.Error(w, "Bond 已下发，对账扫描失败", 502)
		return
	}
	if req.Action == "apply" {
		found := false
		for _, bond := range after.Bonds {
			if bond.Name != goal.Bond.Name {
				continue
			}
			found = true
			if !goal.Bond.Remove && (bond.Mode != goal.Bond.Mode || !sameMembers(bond.Members, goal.Bond.Members)) {
				http.Error(w, "Bond 模式或成员与目标不一致", 409)
				return
			}
		}
		if found == goal.Bond.Remove {
			http.Error(w, "Bond 回读与目标不一致", 409)
			return
		}
	}
	result.Refreshed = true
	json.NewEncoder(w).Encode(result)
}

func sameMembers(a, b []string) bool {
	for _, name := range b {
		if !slices.Contains(a, name) {
			return false
		}
	}
	return len(a) == len(b)
}
