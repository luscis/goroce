package controller

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/fabric"
)

// One revision per device. An empty port key distinguishes shared parameters
// from legacy per-interface entries in the same database.
// A traffic priority is independent from PFC and from the physical queue.
// Data and switch queue targets use priority 3. CNP feedback uses priority 6.
const rdmaPriority = 3

type qosReading struct {
	Revision int64
	Time     time.Time
	Cached   bool `json:",omitempty"`
	Ports    map[string]*driver.QoS
	RoCE     map[string]*driver.RoCEQoS `json:",omitempty"`
	Onyx     map[string]*driver.OnyxQoS `json:",omitempty"`
	NXOS     map[string]*driver.NXQoS   `json:",omitempty"`
}

// Read the device without replacing the inventory snapshot or the saved policy.
func (i inventory) readDeviceQoS(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	refresh := r.URL.Query().Get("refresh") == "1"
	if i.syncer != nil && refresh {
		i.syncer.gate.RLock()
		defer i.syncer.gate.RUnlock()
		key, _ := strconv.ParseInt(id, 10, 64)
		release := i.syncer.claimManual(r.Context(), key)
		if release == nil {
			return
		}
		defer release()
	}
	a, code, err := i.scanAsset(id)
	if err != nil {
		http.Error(w, err.Error(), code)
		return
	}
	sw := driver.HasSwitchQoS(a.Driver)
	if !sw && a.Driver != driver.LinuxSSH {
		http.Error(w, "当前驱动不支持无损参数回读", http.StatusBadRequest)
		return
	}
	if i.syncer != nil && !refresh {
		var raw, override []byte
		var snap driver.Snapshot
		var q qosReading
		err = i.db.QueryRow(`SELECT d.snapshot,s.qos FROM devices d LEFT JOIN device_sync s ON s.device=d.id
 WHERE d.id=? AND d.revision=?`, a.ID, a.Revision).Scan(&raw, &override)
		if err != nil {
			http.Error(w, "Device changed", 409)
			return
		}
		if json.Unmarshal(override, &q) != nil || q.Revision != a.Revision {
			if json.Unmarshal(raw, &snap) != nil || snap.BeforeJoin || snap.Time.IsZero() {
				http.Error(w, "Waiting for first scan", 503)
				return
			}
			q = qosFrom(snap, a.Revision, sw)
		} else if !sw && json.Unmarshal(raw, &snap) == nil {
			// Older cached reads may include VFs alongside the physical ports.
			for _, nic := range snap.Interfaces {
				if nic.VirtualFunction {
					delete(q.Ports, nic.Name)
					delete(q.RoCE, nic.Name)
				}
			}
		}
		q.Cached = true
		json.NewEncoder(w).Encode(q)
		return
	}
	d, err := i.scanDriver(a)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	read := d.Snapshot
	if reader, ok := d.(interface {
		ReadQoS(context.Context) (driver.Snapshot, error)
	}); ok {
		read = reader.ReadQoS
	}
	s, err := read(ctx)
	if err != nil {
		http.Error(w, connectionError(err).Error(), http.StatusBadGateway)
		return
	}
	s.Time = time.Now().UTC()
	q := qosFrom(s, a.Revision, sw)
	if i.syncer != nil {
		raw, err := json.Marshal(q)
		if err == nil {
			_, err = i.db.Exec(`UPDATE device_sync SET qos=? WHERE device=? AND EXISTS
 (SELECT 1 FROM devices WHERE id=? AND revision=?)`, raw, a.ID, a.ID, a.Revision)
		}
		if err != nil {
			http.Error(w, "Could not cache QoS", 500)
			return
		}
	}
	json.NewEncoder(w).Encode(q)
}

func qosFrom(s driver.Snapshot, revision int64, sw bool) qosReading {
	ports := make(map[string]*driver.QoS)
	details := map[string]*driver.OnyxQoS{}
	nx := map[string]*driver.NXQoS{}
	roce := map[string]*driver.RoCEQoS{}
	for _, nic := range s.Interfaces {
		if nic.OnyxQoS != nil {
			details[nic.Name] = nic.OnyxQoS
		}
		if nic.NXQoS != nil {
			nx[nic.Name] = nic.NXQoS
		}
		if !sw && nic.IsRDMAPF() && nic.RoCEQoS != nil {
			roce[nic.Name] = nic.RoCEQoS
		}
		if sw || nic.IsRDMAPF() {
			ports[nic.Name] = nic.QoS
		}
	}
	return qosReading{Revision: revision, Time: s.Time, Ports: ports, RoCE: roce, Onyx: details, NXOS: nx}
}

type policy struct {
	RDMAPriority *int
	PFCPriority  *int
	PFCPorts     []string
	Revision     int64
	QoS          *driver.QoS
	EnabledPorts []string
	Conflict     bool `json:",omitempty"`
}

type policyDevice struct {
	platform      string
	nics          []driver.Interface
	name, scope   string
	sw            bool
	readOnlyPorts bool
	ports         map[string]bool
	network       map[string]bool
	observed      []driver.Network
}

func assetPolicyScope(id int64, mode, target string) string {
	return fmt.Sprintf("asset/%d/%s/%s", id, mode, target)
}

func resolvePolicy(tx *sql.Tx, id int64, planName, name string) (policyDevice, error) {
	d := policyDevice{name: name, ports: map[string]bool{}, network: map[string]bool{}}
	missing := fmt.Errorf("设备不存在或未发现可配置接口，请刷新后重试")
	var blob []byte
	if id > 0 && planName == "" {
		var mode, target string
		var snap driver.Snapshot
		if tx.QueryRow("SELECT driver,target,snapshot FROM devices WHERE id=? AND name=?", id, name).Scan(&mode, &target, &blob) != nil || json.Unmarshal(blob, &snap) != nil {
			return d, missing
		}
		d.platform = driver.ModelDriver(mode)
		d.scope = assetPolicyScope(id, mode, target)
		d.sw = !strings.HasPrefix(mode, "linux")
		d.readOnlyPorts = driver.ReadOnlyPorts(mode, snap.ProductModel)
		d.observed = snap.Networks
		d.nics = snap.Interfaces
		for _, nic := range snap.Interfaces {
			if !d.sw {
				name := nic.Name
				if nic.Bond != "" {
					name = nic.Bond
				}
				d.network[name] = true
			}
			if d.sw || nic.IsRDMAPF() {
				d.ports[nic.Name] = true
			}
		}
	} else if id == 0 && planName != "" {
		var plan fabric.Plan
		if tx.QueryRow("SELECT body FROM pilot_plan WHERE id=1").Scan(&blob) != nil || json.Unmarshal(blob, &plan) != nil || planName != plan.Name {
			return d, missing
		}
		for _, s := range plan.Switches {
			if name == s.Name {
				d.scope = "switch/" + planName
				d.sw = true
				for n := 1; n <= s.Ports; n++ {
					d.ports[s.PortName(n)] = true
				}
				break
			}
		}
		for _, h := range plan.Hosts {
			if name != h.Name {
				continue
			}
			d.scope = "server/" + planName
			for _, c := range h.Connections {
				port := c.Netdev
				if port == "" {
					port = fmt.Sprintf("%s/P%d", c.Card, c.Port)
				}
				d.ports[port] = true
				if c.Bond != "" {
					port = c.Bond
				}
				d.network[port] = true
			}
			break
		}
	}
	if len(d.ports) == 0 && len(d.network) == 0 {
		return d, missing
	}
	return d, nil
}

func (d policyDevice) read(tx *sql.Tx) (policy, error) {
	priority := rdmaPriority
	current := policy{RDMAPriority: &priority}
	rows, err := tx.Query("SELECT port,body FROM port_policy WHERE scope=? AND device=? ORDER BY port", d.scope, d.name)
	if err != nil {
		return current, err
	}
	defer rows.Close()
	for rows.Next() {
		var port string
		var raw []byte
		var p policy
		if err = rows.Scan(&port, &raw); err != nil {
			return current, err
		}
		if err = json.Unmarshal(raw, &p); err != nil {
			return current, err
		}
		if port == "" {
			if p.RDMAPriority == nil {
				p.RDMAPriority = current.RDMAPriority
			}
			if d.sw {
				p.switchDefaults()
			}
			return p, nil
		}
		// Do not pick an arbitrary interface if old configurations disagree.
		if !d.ports[port] {
			continue
		}
		if current.QoS != nil && !reflect.DeepEqual(p.QoS, current.QoS) {
			current.Conflict = true
		}
		current.Revision = max(current.Revision, p.Revision)
		current.QoS = p.QoS
		if d.sw {
			current.EnabledPorts = append(current.EnabledPorts, port)
		}
	}
	if current.Conflict {
		current.QoS = nil
	}
	if d.sw {
		current.switchDefaults()
	}
	return current, rows.Err()
}

// RDMA/ECN scope and PFC scope are independent. An unselected PFC port
// retains its baseline even when it is newly selected for RDMA.
func (p policy) target(port string, sw bool) *driver.QoS {
	if !sw || p.QoS == nil {
		return p.QoS
	}
	q := *p.QoS
	if !slices.Contains(p.EnabledPorts, port) {
		off := false
		q = driver.QoS{Marking: &off}
	}
	if slices.Contains(p.PFCPorts, port) {
		q.PFC = p.QoS.PFC
	} else {
		q.PFC = nil
	}
	return &q
}

// Older explicit PFC settings applied to the RDMA ports at the time of saving.
func (p *policy) switchDefaults() {
	if p.QoS == nil || p.QoS.PFC == nil {
		return
	}
	if p.PFCPriority == nil {
		v := *p.RDMAPriority
		p.PFCPriority = &v
	}
	if p.PFCPorts == nil {
		p.PFCPorts = slices.Clone(p.EnabledPorts)
	}
}

func (i inventory) qos(w http.ResponseWriter, r *http.Request) {
	args := r.URL.Query()
	var id int64
	var err error
	if raw := args.Get("id"); raw != "" {
		id, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || id < 1 {
			http.Error(w, "无效设备 ID", 400)
			return
		}
	}
	var next policy
	if r.Method == "PUT" {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
		dec.DisallowUnknownFields()
		if dec.Decode(&next) != nil || dec.Decode(new(any)) != io.EOF || next.QoS == nil || next.Conflict {
			http.Error(w, "缺少有效的无损参数", 400)
			return
		}
	}
	tx, err := i.db.BeginTx(r.Context(), nil)
	if err != nil {
		http.Error(w, "配置数据库不可用", 500)
		return
	}
	defer tx.Rollback()
	d, err := resolvePolicy(tx, id, args.Get("plan"), args.Get("name"))
	port := args.Get("port")
	if err != nil || len(d.ports) == 0 || port != "" && !d.ports[port] {
		http.Error(w, "设备或接口不存在，请刷新后重试", 404)
		return
	}
	auditEntry(r).Target = d.name
	current, err := d.read(tx)
	if err != nil {
		http.Error(w, "无法读取无损参数", 500)
		return
	}
	if r.Method == "GET" {
		json.NewEncoder(w).Encode(current)
		return
	}
	if next.RDMAPriority == nil {
		// Older clients omit this field. Preserve the device's saved priority.
		next.RDMAPriority = current.RDMAPriority
	}
	if *next.RDMAPriority != rdmaPriority {
		http.Error(w, "RDMA 数据优先级固定为 3，请重新保存目标", 400)
		return
	}
	if err = next.QoS.Validate(d.sw); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	if current.Revision != next.Revision {
		http.Error(w, "无损参数已更新，请重新读取", 409)
		return
	}
	if d.sw {
		if next.EnabledPorts == nil {
			// Older clients send the interface as a query parameter.
			if port == "" {
				http.Error(w, "请选择启用端口", 400)
				return
			}
			next.EnabledPorts = current.EnabledPorts
			if !slices.Contains(next.EnabledPorts, port) {
				next.EnabledPorts = append(next.EnabledPorts, port)
			}
		}
		if next.QoS.PFC == nil {
			next.PFCPorts = nil
			next.PFCPriority = nil
		} else {
			if next.PFCPriority == nil {
				next.PFCPriority = current.PFCPriority
			}
			if next.PFCPorts == nil {
				next.PFCPorts = current.PFCPorts
			}
			next.switchDefaults()
			if *next.PFCPriority < 0 || *next.PFCPriority > 7 || len(next.PFCPorts) == 0 {
				http.Error(w, "请指定 0–7 的 PFC 优先级和至少一个 PFC 端口", 400)
				return
			}
		}
		for _, ports := range [][]string{next.EnabledPorts, next.PFCPorts} {
			slices.Sort(ports)
			for j, p := range ports {
				if !d.ports[p] || j > 0 && ports[j-1] == p {
					http.Error(w, "端口不存在或重复", 400)
					return
				}
			}
		}
	} else if next.EnabledPorts != nil || next.PFCPorts != nil || next.PFCPriority != nil {
		http.Error(w, "服务器全部 RoCE 物理口（PF）共用无损参数，不支持单卡例外", 400)
		return
	}
	next.Revision++
	data, _ := json.Marshal(next)
	if _, err = tx.Exec("INSERT OR REPLACE INTO port_policy(scope,device,port,body) VALUES(?,?,'',?)", d.scope, d.name, data); err != nil || tx.Commit() != nil {
		http.Error(w, "保存无损参数失败", 500)
		return
	}
	auditEntry(r).Target += " · v" + strconv.FormatInt(int64(next.Revision), 10)
	json.NewEncoder(w).Encode(next)
}

// The lab stages individual links for approval, but cannot override the
// device-wide profile or apply a stale preview after the profile changes.
func (m *monitor) checkedTarget(name, port string, sw bool) (*driver.QoS, int64, error) {
	tx, err := m.db.Begin()
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()
	var id int64
	missing := fmt.Errorf("请先保存本设备的无损参数")
	if tx.QueryRow("SELECT id FROM devices WHERE name=?", name).Scan(&id) != nil {
		return nil, 0, missing
	}
	d, err := resolvePolicy(tx, id, "", name)
	if err != nil || d.sw != sw || !d.ports[port] {
		return nil, 0, fmt.Errorf("请核对设备类型和接口")
	}
	p, err := d.read(tx)
	if err != nil || p.QoS == nil {
		return nil, 0, missing
	}
	if *p.RDMAPriority != rdmaPriority || p.PFCPriority != nil && *p.PFCPriority != rdmaPriority {
		return nil, 0, fmt.Errorf("仿真仅支持 RDMA 与 PFC 优先级 %d，当前目标只可保存", rdmaPriority)
	}
	return p.target(port, sw), p.Revision, nil
}
