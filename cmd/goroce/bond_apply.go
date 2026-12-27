package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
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
	var mode, target string
	var cid int64
	var raw []byte
	var snap driver.Snapshot
	if tx.QueryRow("SELECT driver,target,snapshot,coalesce(credential,0) FROM devices LEFT JOIN device_credentials ON device=id WHERE id=?", id).Scan(&mode, &target, &raw, &cid) != nil ||
		(mode != managed && (mode != "linux-inventory" || cid == 0)) || json.Unmarshal(raw, &snap) != nil || snap.BeforeJoin || snap.LLDP == "simulated" || snap.BondLab {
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
	var dev driver.Driver
	if mode == managed {
		dev, err = i.openManaged(rawID, target)
	} else {
		dev, err = i.openDevice(mode, target, cid)
	}
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	if i.signer == nil {
		http.Error(w, "控制器身份不可用", 409)
		return
	}
	owner := fmt.Sprintf("%x/%d/%s/%s", i.signer.PublicKey().Marshal(), id, mode, target)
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
	_, _, err = i.snapshot(ctx, rawID)
	result.Refreshed = err == nil
	json.NewEncoder(w).Encode(result)
}
