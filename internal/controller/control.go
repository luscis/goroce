package controller

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/luscis/goroce/internal/driver"
)

type change struct {
	NodeID                           int64             `json:",omitempty"`
	BondBefore, BondAfter            *driver.BondState `json:",omitempty"`
	SwitchID                         int64             `json:",omitempty"`
	SwitchBefore, SwitchAfter        portMap           `json:",omitempty"`
	PolicyRevision                   int64             `json:",omitempty"`
	QoSBefore                        *driver.QoS       `json:",omitempty"`
	QoSAfter                         *driver.QoS       `json:",omitempty"`
	ID                               int64
	Name, Port, Plane, State, Detail string
	Before, After, Writes            int
}

// Match only the configuration covered by approval, never live counters.
func (c change) matches(r reading, after bool) bool {
	if c.BondAfter != nil {
		if after {
			return reflect.DeepEqual(c.BondAfter, r.bond)
		}
		return reflect.DeepEqual(c.BondBefore, r.bond)
	}
	if c.SwitchAfter != nil {
		if after {
			return maps.Equal(r.batch, c.SwitchAfter)
		}
		return maps.Equal(r.batch, c.SwitchBefore)
	}
	queue, policy := c.Before, c.QoSBefore
	if after {
		queue, policy = c.After, c.QoSAfter
	}
	return r.Queue == queue && (policy == nil || reflect.DeepEqual(r.QoS, policy))
}

func (m *monitor) save(actor string, c *change) error {
	tx, e := m.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if c.ID == 0 {
		res, e := tx.Exec("INSERT INTO changes DEFAULT VALUES")
		if e != nil {
			return e
		}
		c.ID, e = res.LastInsertId()
		if e != nil {
			return e
		}
	}
	b, _ := json.Marshal(c)
	if _, e = tx.Exec("UPDATE changes SET body=? WHERE id=?", b, c.ID); e != nil {
		return e
	}
	if _, e = tx.Exec("INSERT INTO audit(at,actor,body) VALUES(?,?,?)", time.Now().UTC().Format(time.RFC3339Nano), actor, b); e != nil {
		return e
	}
	return tx.Commit()
}
func (m *monitor) read(ctx context.Context, n, p string) (reading, error) {
	s, e := m.device(ctx, n, nil)
	if e != nil {
		return reading{}, e
	}
	for _, r := range s.Ports {
		if r.Port == p {
			if m.expected[n][p].Expected != r.Peer+" "+r.Remote {
				return reading{}, fmt.Errorf("unexpected peer; change blocked")
			}
			return r, nil
		}
	}
	return reading{}, fmt.Errorf("port unavailable")
}
func (m *monitor) control(w http.ResponseWriter, r *http.Request) {
	var input struct {
		NodeID                    int64
		Bond                      string
		Ports                     []string
		SwitchID, Revision        int64
		QoS                       *driver.QoS
		Action, Name, Port, Fault string
		Duration                  int
		ID                        int64
		Drained, Disconnect       bool
	}
	op := auditEntry(r)
	portPreview := r.URL.Path == "/api/v1/lab/ports/preview"
	bondPreview := r.URL.Path == "/api/v1/lab/bond/preview"
	preview := bondPreview || portPreview || r.URL.Path == "/api/v1/lab/preview"
	actor := ""
	if preview {
		// The inventory router verifies the relevant configuration permission. Never accept a role
		// token on this endpoint or grant a preview caller a lab role.
		if _, ok := r.Context().Value(identityKey{}).(identity); ok {
			actor = op.Actor
		}
	} else if len(r.Header.Values("Authorization")) == 1 {
		actor = m.labRole(r.Header.Get("Authorization"))
	}
	if actor == "" {
		http.Error(w, "unauthorized", 401)
		return
	}
	op.Actor = actor
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || input.QoS != nil && input.Action != "plan" {
		http.Error(w, "invalid request", 400)
		return
	}
	if preview && input.Action != "plan" {
		http.Error(w, "preview only", 403)
		return
	}
	if !bondPreview && (input.Bond != "" || input.NodeID != 0) {
		http.Error(w, "invalid request", 400)
		return
	}
	if bondPreview {
		if input.NodeID <= 0 || input.Revision <= 0 || input.Bond == "" || input.QoS != nil || input.Ports != nil || input.SwitchID != 0 {
			http.Error(w, "请先选择已保存的 Bond", 400)
			return
		}
	} else if portPreview {
		if len(input.Ports) == 0 || input.SwitchID <= 0 || input.Revision <= 0 || input.QoS != nil || input.Port != "" {
			http.Error(w, "请先选择已保存的交换机端口", 400)
			return
		}
		input.Port = input.Ports[0]
	} else if input.Ports != nil || input.SwitchID != 0 || input.Revision != 0 {
		http.Error(w, "invalid request", 400)
		return
	}
	switch input.Action {
	case "approve", "apply", "reconcile", "rollback", "plan", "inject":
		op.Action = "lab." + input.Action
	}
	if input.ID > 0 {
		op.Target = fmt.Sprintf("#%d", input.ID)
	}
	if (input.Action == "approve") != (actor == "reviewer") {
		http.Error(w, "role denied", 403)
		return
	}
	m.change.Lock()
	defer m.change.Unlock()
	ctx := r.Context()
	fail := func(e any) { http.Error(w, fmt.Sprint(e), 409) }
	var c change
	if input.Action == "plan" || input.Action == "inject" {
		x, ok := m.expected[input.Name][input.Port]
		if !ok || x.Plane != "A" {
			fail("only planned lab plane A")
			return
		}
		op.Target = x.Name + " / " + x.Port
		c = change{Name: x.Name, Port: x.Port, Plane: x.Plane, State: "pending", After: 3}
		if input.Action == "inject" {
			body := map[string]any{"port": c.Port}
			switch input.Fault {
			case "drift":
				body["queue"] = 0
				body["expected"] = 3
			case "offline", "normal", "miscable", "queue_drops", "pfc_frames", "congestion":
				body["fault"] = input.Fault
				if input.Duration != 0 {
					if input.Fault != "congestion" || input.Duration < 1 || input.Duration > 3600 {
						fail("invalid congestion duration in seconds")
						return
					}
					body["duration"] = input.Duration
				}
			default:
				fail("unknown lab scenario")
				return
			}
			c.State = "inject"
			c.Detail = input.Fault
			if err := m.save(actor, &c); err != nil {
				fail(err)
				return
			}
			_, err := m.device(ctx, c.Name, body)
			if err != nil && input.Fault != "offline" {
				fail(err)
				return
			}
			json.NewEncoder(w).Encode(c)
			return
		}
		if bondPreview {
			c.NodeID, c.PolicyRevision = input.NodeID, input.Revision
			c.BondAfter = &driver.BondState{Bond: driver.Bond{Name: input.Bond}}
			op.Target = c.Name + " / " + input.Bond
			if err := m.planBond(ctx, &c); err != nil {
				fail(err)
				return
			}
		} else if portPreview {
			c.SwitchID, c.PolicyRevision = input.SwitchID, input.Revision
			op.Target = c.Name + " / " + strings.Join(input.Ports, ", ")
			if err := m.planPorts(ctx, &c, input.Ports); err != nil {
				fail(err)
				return
			}
		} else {
			row, e := m.readChange(ctx, c)
			if e != nil {
				fail(e)
				return
			}
			c.Before = row.Queue
			if input.QoS != nil {
				if err := input.QoS.Validate(x.IsSwitch); err != nil {
					fail(err)
					return
				}
				if row.Queue != 3 {
					fail("请先恢复 DSCP 26 → 队列 3")
					return
				}
				if row.QoS == nil || row.QoS.Validate(x.IsSwitch) != nil || row.QoS.PFC == nil {
					fail("仿真端口未提供完整的无损参数基线，无法生成变更")
					return
				}
				target, rev, err := m.checkedTarget(c.Name, c.Port, x.IsSwitch)
				if err != nil {
					fail(err)
					return
				}
				if !reflect.DeepEqual(input.QoS, target) {
					fail("无损参数须与整机已保存的目标一致")
					return
				}
				c.PolicyRevision = rev
				c.QoSBefore, c.QoSAfter = row.QoS, target
				if c.QoSAfter.PFC == nil {
					c.QoSAfter.PFC = row.QoS.PFC
				}
			}
			if c.matches(row, true) {
				c.State = "no-op"
			}
		}
	} else {
		var b []byte
		if m.db.QueryRow("SELECT body FROM changes WHERE id=?", input.ID).Scan(&b) != nil || json.Unmarshal(b, &c) != nil {
			fail("unknown change")
			return
		}
		op.Target = fmt.Sprintf("#%d · %s / %s", c.ID, c.Name, c.Port)
		if x, ok := m.expected[c.Name][c.Port]; !ok || x.Plane != "A" || c.Plane != x.Plane || c.QoSAfter != nil && c.QoSAfter.Validate(x.IsSwitch) != nil {
			fail("port or plane changed")
			return
		}
		if c.BondAfter != nil {
			op.Target = fmt.Sprintf("#%d · %s / %s", c.ID, c.Name, c.BondAfter.Bond.Name)
			if input.Action == "apply" || input.Action == "approve" {
				if err := m.checkBondChange(ctx, c); err != nil {
					fail(err)
					return
				}
			}
		}
		if c.SwitchAfter != nil {
			op.Target = fmt.Sprintf("#%d · %s / %s", c.ID, c.Name, strings.Join(keys(c.SwitchAfter), ", "))
			if input.Action == "apply" || input.Action == "approve" {
				target, err := m.switchTarget(c)
				if err != nil || !maps.Equal(target, c.SwitchAfter) {
					fail("端口配置已更新，请重新生成变更")
					return
				}
			}
		}
		if c.QoSAfter != nil && (input.Action == "apply" || input.Action == "approve") {
			target, rev, err := m.checkedTarget(c.Name, c.Port, m.expected[c.Name][c.Port].IsSwitch)
			if err != nil || rev != c.PolicyRevision || c.QoSBefore == nil {
				fail("无损参数已更新，请重新生成变更")
				return
			}
			if target.PFC == nil {
				target.PFC = c.QoSBefore.PFC
			}
			if !reflect.DeepEqual(c.QoSAfter, target) {
				fail("变更与整机无损参数不一致")
				return
			}
		}
		switch input.Action {
		case "approve":
			if c.State != "pending" {
				fail("not pending")
				return
			}
			c.State = "approved"
		case "apply", "rollback", "reconcile":
			undo := input.Action == "rollback"
			if !input.Drained && input.Action != "reconcile" {
				fail("confirm plane A drained")
				return
			}
			if input.Action == "apply" && c.State != "approved" && c.State != "applied" || undo && c.State != "applied" && c.State != "rolled-back" || input.Action == "reconcile" && c.State != "applying" && c.State != "reverting" && c.State != "unknown" {
				fail("invalid transition")
				return
			}
			row, e := m.readChange(ctx, c)
			if e != nil {
				fail(e)
				return
			}
			state, progress := "applied", "applying"
			before, target := c.QoSBefore, c.QoSAfter
			if undo {
				before, target, state, progress = target, before, "rolled-back", "reverting"
			}
			c.Writes = 0
			if input.Action == "reconcile" {
				if c.matches(row, true) {
					c.State = "applied"
				} else if c.matches(row, false) {
					c.State = "rolled-back"
				} else {
					fail("unexpected configuration")
					return
				}
			} else if c.matches(row, !undo) {
				c.State = state
			} else {
				if !c.matches(row, undo) || c.State == state {
					fail("baseline changed")
					return
				}
				c.State = progress
				if err := m.save(actor, &c); err != nil {
					fail(err)
					return
				}
				body := map[string]any{"port": c.Port, "disconnect": input.Disconnect}
				if c.BondAfter != nil {
					body["expected_bond"], body["bond"] = c.BondBefore, c.BondAfter
					if undo {
						body["expected_bond"], body["bond"] = c.BondAfter, c.BondBefore
					}
				} else if c.SwitchAfter != nil {
					body["expected_ports"], body["ports"] = c.SwitchBefore, c.SwitchAfter
					if undo {
						body["expected_ports"], body["ports"] = c.SwitchAfter, c.SwitchBefore
					}
				} else if target != nil {
					body["expected_qos"], body["qos"] = before, target
					body["expected"] = 3
				} else if undo {
					body["expected"], body["queue"] = c.After, c.Before
				} else {
					body["expected"], body["queue"] = c.Before, c.After
				}
				_, writeErr := m.device(ctx, c.Name, body)
				c.Writes = 1
				c.State = "unknown"
				c.Detail = ""
				if writeErr != nil {
					c.Detail = "write response lost; read back without retry"
				}
				actual, e := m.readChange(ctx, c)
				if e == nil && c.matches(actual, !undo) {
					c.State = state
				}
			}
		default:
			fail("unknown action")
			return
		}
	}
	if e := m.save(actor, &c); e != nil {
		fail(e)
		return
	}
	json.NewEncoder(w).Encode(c)
}

// Recheck both role files on every change so rotation takes effect without
// restarting the lab. A shared token must never authorize its own review.
func (m *monitor) labRole(header string) string {
	value, ok := strings.CutPrefix(header, "Bearer ")
	if !ok || value == "" {
		return ""
	}
	digest := sha256.Sum256([]byte(value))
	var actor string
	for role, source := range m.roles {
		key, expires := source()
		if subtle.ConstantTimeCompare(key[:], digest[:]) == 1 {
			if actor != "" || expires <= time.Now().Unix() {
				return ""
			}
			actor = role
		}
	}
	return actor
}
