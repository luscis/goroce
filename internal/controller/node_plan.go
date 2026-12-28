package controller

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/luscis/goroce/internal/driver"
)

// A plan belongs to an inventory ID, independent of the transport used to
// collect snapshots. Joining changes the transport but keeps the plan.
const nodePlanSchema = `
CREATE TABLE IF NOT EXISTS node_plans(device INTEGER PRIMARY KEY, body BLOB NOT NULL);
CREATE TRIGGER IF NOT EXISTS forget_node_plan AFTER DELETE ON devices BEGIN
 DELETE FROM node_plans WHERE device=OLD.id;
END;
CREATE TRIGGER IF NOT EXISTS forget_server_plan AFTER UPDATE OF driver ON devices
 WHEN NEW.driver NOT LIKE 'linux-%' BEGIN
 DELETE FROM node_plans WHERE device=OLD.id;
END;`

type plannedInterface struct {
	Name string
	MAC  string `json:",omitempty"`
	PCI  string `json:",omitempty"`
	RDMA string `json:",omitempty"`
}

type nodePlan struct {
	Interfaces  []plannedInterface
	Connections []driver.Neighbor
}

type planEdit struct {
	ConfirmPort string `json:",omitempty"`
	Revision    *int64
	Plan        *nodePlan
}

var plannedPCI = regexp.MustCompile(`^[0-9a-f]{4}:[0-9a-f]{2}:[01][0-9a-f]\.[0-7]$`)

func planLabel(s string) bool {
	return s != "" && len(s) <= 255 && strings.TrimSpace(s) == s && !strings.ContainsFunc(s, unicode.IsControl)
}

func (p *nodePlan) validate() error {
	if len(p.Interfaces) > 256 || len(p.Connections) > 256 {
		return fmt.Errorf("每台服务器最多规划 256 个接口和 256 条接线")
	}
	names := map[string]bool{}
	for n := range p.Interfaces {
		nic := &p.Interfaces[n]
		if !planLabel(nic.Name) || names[nic.Name] || (nic.RDMA != "" && !planLabel(nic.RDMA)) {
			return fmt.Errorf("规划网卡名称无效或重复，或 RDMA 设备名无效")
		}
		names[nic.Name] = true
		if nic.MAC != "" {
			mac, err := net.ParseMAC(nic.MAC)
			if err != nil || len(mac) != 6 {
				return fmt.Errorf("%s 的 MAC 地址无效", nic.Name)
			}
			nic.MAC = mac.String()
		}
		nic.PCI = strings.ToLower(nic.PCI)
		if nic.PCI != "" && !plannedPCI.MatchString(nic.PCI) {
			return fmt.Errorf("%s 的 PCI 地址无效，请使用 0000:01:00.0 格式", nic.Name)
		}
	}
	linksOnly := len(names) == 0
	locals := map[string]bool{}
	peers := map[[2]string]bool{}
	for _, c := range p.Connections {
		peer := [2]string{c.Remote, c.Port}
		if !planLabel(c.Local) || !planLabel(c.Remote) || !planLabel(c.Port) || locals[c.Local] || peers[peer] {
			return fmt.Errorf("请完整填写本端网卡、对端设备和端口，每个物理端口只能规划一条接线")
		}
		if linksOnly {
			p.Interfaces = append(p.Interfaces, plannedInterface{Name: c.Local})
		} else if !names[c.Local] {
			return fmt.Errorf("接线引用了未规划的网卡 %s", c.Local)
		}
		locals[c.Local], peers[peer] = true, true
	}
	return nil
}

// Require an explicit, per-port decision for any change to a previously
// planned NIC or endpoint. Reordering a manifest is not a change.
type plannedPort struct {
	plannedInterface
	Remote, Port string
}

func (p *nodePlan) ports() map[string]plannedPort {
	rows := map[string]plannedPort{}
	for _, nic := range p.Interfaces {
		rows[nic.Name] = plannedPort{plannedInterface: nic}
	}
	for _, edge := range p.Connections {
		row := rows[edge.Local]
		row.Remote, row.Port = edge.Remote, edge.Port
		rows[edge.Local] = row
	}
	return rows
}

func (e planEdit) confirmed(old nodePlan) bool {
	before, after := old.ports(), e.Plan.ports()
	changed, added := 0, 0
	for k, v := range before {
		if after[k] != v {
			if e.ConfirmPort != k {
				return false
			}
			changed++
		}
	}
	for k := range after {
		if _, ok := before[k]; !ok {
			added++
		}
	}
	// An edit may rename one interface, but may not batch unrelated changes.
	if changed > 0 {
		_, kept := after[e.ConfirmPort]
		return added == 0 || (!kept && added == 1)
	}
	return e.ConfirmPort == ""
}

func (p *nodePlan) store(tx *sql.Tx, id int64) error {
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO node_plans(device,body) VALUES(?,?) ON CONFLICT(device) DO UPDATE SET body=excluded.body", id, b)
	return err
}

func (p *nodePlan) summary() string {
	return fmt.Sprintf(" · 规划网卡 %d · 接线 %d", len(p.Interfaces), len(p.Connections))
}

func (i inventory) editNodePlan(w http.ResponseWriter, r *http.Request) {
	var input planEdit
	if !readInput(w, r, &input) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 || input.Revision == nil || input.Plan == nil {
		http.Error(w, "请提供设备版本和规划", 400)
		return
	}
	if err = input.Plan.validate(); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	fail := func() { http.Error(w, "无法保存节点规划", 500) }
	tx, err := i.db.BeginTx(r.Context(), nil)
	if err != nil {
		fail()
		return
	}
	defer tx.Rollback()
	// Reject a correction if another edit or a newer scan has replaced
	// the evidence the operator was reviewing.
	var name string
	err = tx.QueryRow(`UPDATE devices SET revision=revision+1
  WHERE id=? AND revision=? AND driver LIKE 'linux-%' RETURNING name`, id, *input.Revision).Scan(&name)
	if err == sql.ErrNoRows {
		http.Error(w, "服务器或扫描结果已更新，请刷新后重新核对", 409)
		return
	}
	if err != nil {
		fail()
		return
	}
	var old nodePlan
	var raw []byte
	err = tx.QueryRow("SELECT body FROM node_plans WHERE device=?", id).Scan(&raw)
	if err != sql.ErrNoRows && (err != nil || json.Unmarshal(raw, &old) != nil) {
		fail()
		return
	}
	auditEntry(r).Target = fmt.Sprintf("%s #%d", name, id)
	if !input.confirmed(old) {
		http.Error(w, "请逐个核对并确认要修订的网卡和接线", 409)
		return
	}
	if input.Plan.store(tx, id) != nil || tx.Commit() != nil {
		fail()
		return
	}
	auditEntry(r).Target = fmt.Sprintf("%s #%d · v%d", name, id, *input.Revision+1) + input.Plan.summary()
	if input.ConfirmPort != "" {
		auditEntry(r).Target += " · 人工确认 " + input.ConfirmPort
	}
	w.WriteHeader(http.StatusNoContent)
}
