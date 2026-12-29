package controller

import (
	"database/sql"
	"encoding/json"
	"slices"
	"strconv"
	"time"

	"github.com/luscis/goroce/internal/driver"
)

const (
	qosMismatch    = "无损配置不一致"
	qosCleared     = "无损配置告警解除"
	qosAlertSchema = `
 CREATE TABLE IF NOT EXISTS switch_qos_alerts(device INTEGER PRIMARY KEY, body BLOB NOT NULL);
 CREATE TRIGGER IF NOT EXISTS forget_qos_alert AFTER DELETE ON devices BEGIN
 DELETE FROM switch_qos_alerts WHERE device=OLD.id;
 END;
 CREATE TRIGGER IF NOT EXISTS reset_qos_alert AFTER UPDATE OF driver,target ON devices
 WHEN OLD.driver<>NEW.driver OR OLD.target<>NEW.target BEGIN
 DELETE FROM switch_qos_alerts WHERE device=OLD.id;
 END;`
)

type qosDifference struct {
	Field, Observed, Target string
}

// Only priority 3 is observable. Keep each previously confirmed mismatch
// through missing readings, provided that field still has the same target.
func (p policy) scanDifferences(port, mode string, observed *driver.QoS, previous []qosDifference) []qosDifference {
	goal := p.target(port, true)
	if goal == nil {
		return nil
	}
	if observed == nil {
		observed = &driver.QoS{}
	}
	var out []qosDifference
	compare := func(field, actual, target string) {
		if actual == "" {
			for _, old := range previous {
				if old.Field == field && old.Target == target {
					out = append(out, old)
				}
			}
		} else if actual != target {
			out = append(out, qosDifference{field, actual, target})
		}
	}
	flag := func(b *bool) string {
		if b == nil {
			return ""
		}
		return strconv.FormatBool(*b)
	}
	if *p.RDMAPriority == rdmaPriority && goal.Marking != nil {
		compare("ECN", flag(observed.Marking), flag(goal.Marking))
		if *goal.Marking && (observed.Marking == nil || *observed.Marking) {
			number := func(field string, known bool, value, target int) {
				actual := ""
				if known {
					actual = strconv.Itoa(value)
				}
				compare(field, actual, strconv.Itoa(target))
			}
			known := observed.Marking != nil && observed.MaxKiB > 0
			number("Kmin", known, observed.MinKiB, goal.MinKiB)
			number("Kmax", known, observed.MaxKiB, goal.MaxKiB)
			if driver.ModelDriver(mode) != driver.NvidiaSN2010 {
				number("Probability", observed.Marking != nil && observed.Probability > 0, observed.Probability, goal.Probability)
			}
		}
	}
	if goal.PFC != nil && p.PFCPriority != nil && *p.PFCPriority == rdmaPriority {
		compare("PFC", flag(observed.PFC), flag(goal.PFC))
	}
	return out
}

// Publish the scan, active alarms and history atomically. Diagnostics and
// command previews are not full inventory scans and never clear alarms.
func (i inventory) reconcileSwitchQoS(tx *sql.Tx, a asset, s driver.Snapshot) error {
	if s.LLDP == "simulated" || !driver.HasSwitchQoS(a.Driver) && a.Driver != "sonic-ssh" {
		return nil
	}
	d := policyDevice{name: a.Name, scope: assetPolicyScope(a.ID, a.Driver, a.Target), sw: true, ports: map[string]bool{}}
	readings := map[string]*driver.QoS{}
	for _, nic := range s.Interfaces {
		d.ports[nic.Name] = true
		readings[nic.Name] = nic.QoS
	}
	p, err := d.read(tx)
	if err != nil {
		return err
	}
	var old map[string][]qosDifference
	var raw []byte
	err = tx.QueryRow("SELECT body FROM switch_qos_alerts WHERE device=?", a.ID).Scan(&raw)
	if err == nil {
		if err = json.Unmarshal(raw, &old); err != nil {
			return err
		}
	} else if err != sql.ErrNoRows {
		return err
	}
	if p.QoS == nil && len(old) == 0 {
		return nil
	}
	for port := range old {
		d.ports[port] = true
	}
	next := map[string][]qosDifference{}
	var changed []string
	for port := range d.ports {
		diff := p.scanDifferences(port, a.Driver, readings[port], old[port])
		if len(diff) > 0 {
			next[port] = diff
		}
		if !slices.Equal(old[port], diff) {
			changed = append(changed, port)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	view, err := i.readEnvironments(tx)
	if err != nil {
		return err
	}
	for _, dev := range view.Devices {
		if dev.ID == a.ID {
			a.EnvironmentID = dev.EnvironmentID
			break
		}
	}
	slices.Sort(changed)
	for _, port := range changed {
		event := metric{Name: a.Name, DeviceID: a.ID, EnvironmentID: a.EnvironmentID, IsSwitch: true, Time: s.Time,
			reading: reading{Port: port}, Status: qosMismatch, QoSDifferences: next[port]}
		if len(event.QoSDifferences) == 0 {
			event.Status = qosCleared
			event.QoSDifferences = old[port]
		}
		data, err := json.Marshal(event)
		if err != nil {
			return err
		}
		if _, err = tx.Exec("INSERT INTO events(at,device,port,status,data) VALUES(?,?,?,?,?)", s.Time.Format(time.RFC3339Nano), a.Name, port, event.Status, data); err != nil {
			return err
		}
	}
	if len(next) == 0 {
		_, err = tx.Exec("DELETE FROM switch_qos_alerts WHERE device=?", a.ID)
		return err
	}
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	_, err = tx.Exec("INSERT OR REPLACE INTO switch_qos_alerts(device,body) VALUES(?,?)", a.ID, data)
	return err
}
