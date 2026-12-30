package controller

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/luscis/goroce/internal/driver"
)

// A nil scope retains the original inventory-wide access. Never derive grants
// from environment membership, which can change through LLDP or cabling plans.
type deviceScope struct {
	Kind             string   `json:",omitempty"` // Read-only for legacy grants.
	All              bool     `json:",omitempty"`
	IDs              []int64  `json:",omitempty"`
	PermissionLabels []string `json:",omitempty"`
	legacyUntyped    bool
}

func migrateDeviceScope(tx *sql.Tx) error {
	for _, c := range []struct{ table, name, definition string }{
		{"devices", "permission_labels", "TEXT NOT NULL DEFAULT '[]'"},
		{"access_tokens", "device_scope", "TEXT NOT NULL DEFAULT ''"},
		{"config_tasks", "device_id", "INTEGER NOT NULL DEFAULT 0"},
	} {
		var exists bool
		if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info(?) WHERE name=?)", c.table, c.name).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			if _, err := tx.Exec("ALTER TABLE " + c.table + " ADD COLUMN " + c.name + " " + c.definition); err != nil {
				return err
			}
		}
	}
	return nil
}

func normalizePermissionLabels(labels []string) bool {
	for j, label := range labels {
		label = strings.TrimSpace(label)
		if label == "" || !validEnvironment(label) || strings.ContainsAny(label, ",，") {
			return false
		}
		labels[j] = label
	}
	slices.Sort(labels)
	return len(slices.Compact(labels)) == len(labels)
}

func deviceKind(mode string) string {
	if mode == driver.LinuxSSH {
		return "server"
	}
	if driver.IsSwitch(mode) {
		return "switch"
	}
	return ""
}

func validDeviceIDs(tx *sql.Tx, ids []int64) bool {
	slices.Sort(ids)
	for j, id := range ids {
		var mode string
		if id <= 0 || j > 0 && id == ids[j-1] ||
			tx.QueryRow("SELECT driver FROM devices WHERE id=?", id).Scan(&mode) != nil || deviceKind(mode) == "" {
			return false
		}
	}
	return true
}

func (s *deviceScope) encode() string {
	if s == nil || s.All {
		return ""
	}
	// Mark shared scopes in storage only. Preserve the original encoding
	// of legacy scopes for queued jobs and console reauthorization.
	stored := *s
	if stored.legacyUntyped {
		stored.Kind = ""
	} else if stored.Kind == "" {
		stored.Kind = "shared"
	}
	b, _ := json.Marshal(stored)
	return string(b)
}

func decodeScope(raw string) (*deviceScope, error) {
	if raw == "" {
		return nil, nil
	}
	var s deviceScope
	if json.Unmarshal([]byte(raw), &s) != nil || s.All || len(s.IDs)+len(s.PermissionLabels) == 0 {
		return nil, fmt.Errorf("invalid stored device scope")
	}
	switch s.Kind {
	case "shared":
		s.Kind = ""
	case "":
		s.Kind, s.legacyUntyped = "switch", true
	case "switch", "server":
	default:
		return nil, fmt.Errorf("invalid stored device scope")
	}
	return &s, nil
}

func (s *deviceScope) matches(d asset) bool {
	if kind := deviceKind(d.Driver); kind == "" || s.Kind != "" && kind != s.Kind {
		return false
	}
	if slices.Contains(s.IDs, d.ID) {
		return true
	}
	for _, label := range d.PermissionLabels {
		if slices.Contains(s.PermissionLabels, label) {
			return true
		}
	}
	return false
}

func (s *deviceScope) allows(ctx context.Context, db *sql.DB, id int64, serverOnly bool) bool {
	var d asset
	var labels []byte
	return id > 0 && db.QueryRowContext(ctx, "SELECT id,driver,permission_labels FROM devices WHERE id=?", id).Scan(&d.ID, &d.Driver, &labels) == nil &&
		(!serverOnly || d.Driver == driver.LinuxSSH) && json.Unmarshal(labels, &d.PermissionLabels) == nil && s.matches(d)
}

func requestScope(r *http.Request) *deviceScope {
	who, _ := r.Context().Value(identityKey{}).(identity)
	return who.DeviceScope
}

// Check the matched route, never an arbitrary id in the request. Global
// facilities (including credentials, lab previews and telemetry) are outside
// a device grant. Collection and page handlers filter their own output.
func (s *deviceScope) permits(db *sql.DB, r *http.Request) bool {
	_, path, _ := strings.Cut(r.Pattern, " ")
	switch {
	case path == "/api/v1/devices/{id}/plan":
		return false // Plans can reference devices beyond the token's scope.
	case strings.HasPrefix(path, "/api/v1/devices/{id}"), path == "/console/devices/{id}":
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		return err == nil && s.allows(r.Context(), db, id, false)
	case path == "/api/v1/qos", path == "/api/v1/network", path == "/api/v1/network/bond", path == "/api/v1/qos/apply":
		id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
		return err == nil && s.allows(r.Context(), db, id, path != "/api/v1/qos")
	case path == "/api/v1/session", path == "/api/v1/devices/auth":
		return true
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		return false
	}
	switch r.URL.Path {
	case "/api/v1/devices", "/api/v1/navigation", "/api/v1/topology", "/api/v1/topology/labels", "/api/v1/tasks":
		return true
	}
	return path == "/api/v1/tasks/{id}" || !strings.HasPrefix(r.URL.Path, "/api/")
}

func (v *inventoryView) restrict(s *deviceScope) {
	if s == nil {
		return
	}
	visible := map[string]bool{}
	v.Devices = slices.DeleteFunc(v.Devices, func(d asset) bool {
		if !s.matches(d) {
			return true
		}
		visible[d.Name] = true
		return false
	})
	for _, d := range v.Devices {
		for port, peer := range d.LLDPPeers {
			if !visible[peer.Name] {
				delete(d.LLDPPeers, port)
			}
		}
		if d.Plan != nil {
			d.Plan.Connections = slices.DeleteFunc(d.Plan.Connections, func(n driver.Neighbor) bool {
				return !visible[n.Remote]
			})
		}
		if d.Snapshot != nil {
			d.Snapshot.Neighbors = slices.DeleteFunc(d.Snapshot.Neighbors, func(n driver.Neighbor) bool {
				return !visible[d.LLDPPeers[n.Local].Name]
			})
		}
	}
	for j := range v.Environments {
		g := &v.Environments[j]
		g.Members = slices.DeleteFunc(g.Members, func(name string) bool { return !visible[name] })
	}
	v.Environments = slices.DeleteFunc(v.Environments, func(g environment) bool { return len(g.Members) == 0 })
	p := infer(v.Devices)
	v.Fabric = &p
}

func (i inventory) permissionLabels(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Devices          []int64
		PermissionLabels []string
	}
	if !readInput(w, r, &in) {
		return
	}
	if len(in.Devices) == 0 || in.PermissionLabels == nil || !normalizePermissionLabels(in.PermissionLabels) {
		http.Error(w, "请选择设备并填写有效的权限标签", 400)
		return
	}
	fail := func() { http.Error(w, "无法保存权限标签", 500) }
	tx, err := i.db.BeginTx(r.Context(), nil)
	if err != nil {
		fail()
		return
	}
	defer tx.Rollback()
	if !validDeviceIDs(tx, in.Devices) {
		http.Error(w, "请选择有效且不重复的设备", 400)
		return
	}
	raw, _ := json.Marshal(in.PermissionLabels)
	for _, id := range in.Devices {
		if _, err = tx.Exec("UPDATE devices SET permission_labels=? WHERE id=?", string(raw), id); err != nil {
			fail()
			return
		}
	}
	if tx.Commit() != nil {
		fail()
		return
	}
	auditEntry(r).Target = fmt.Sprintf("%v · %s", in.Devices, raw)
	w.WriteHeader(http.StatusNoContent)
}
