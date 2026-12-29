package controller

import (
	"database/sql"
	"encoding/json"
)

const pfcPredicate = `status = 'PFC 事件' OR json_extract(CAST(data AS TEXT), '$.PFC') = 1`

// Status and Congested describe the sample. The incident state is computed
// when reading history and must never be written back into the frozen sample.
type archivedEvent struct {
	metric
	PFCInferred     bool   `json:",omitempty"`
	CongestionState string `json:",omitempty"`
	RecoveredAt     string `json:",omitempty"`
}

// Look past invalid samples and copies of this incident, but never borrow a
// recovery from the next incident on the same port. The port index also
// covers events outside the most recent page. Legacy samples lack a clear
// marker, so only accept a valid, non-congested observation for those rows.
const eventQuery = `SELECT e.id, e.data,
 CASE WHEN json_extract(CAST(e.data AS TEXT), '$.Congested') = 1 THEN (
   SELECT CASE WHEN json_extract(CAST(n.data AS TEXT), '$.Congested') = 0
     AND coalesce(json_extract(CAST(n.data AS TEXT), '$.ClearedCongestion'), 1) = 1
     THEN n.at END
   FROM events n WHERE n.device=e.device AND n.port=e.port AND n.id>e.id
     AND json_extract(CAST(n.data AS TEXT), '$.EnvironmentID') IS json_extract(CAST(e.data AS TEXT), '$.EnvironmentID')
     AND json_extract(CAST(n.data AS TEXT), '$.DeviceID') IS json_extract(CAST(e.data AS TEXT), '$.DeviceID')
     AND json_extract(CAST(n.data AS TEXT), '$.Valid') = 1
     AND (json_extract(CAST(n.data AS TEXT), '$.Congested') = 0
       OR coalesce(json_extract(CAST(n.data AS TEXT), '$.Snapshot.At'), n.at) = n.at)
   ORDER BY n.id LIMIT 1
 ) END FROM events e`

func (m *monitor) readEvent(row interface{ Scan(...any) error }) (archivedEvent, error) {
	var event archivedEvent
	var data []byte
	var id int64
	var cleared sql.NullString
	if err := row.Scan(&id, &data, &cleared); err != nil {
		return event, err
	}
	if err := json.Unmarshal(data, &event.metric); err != nil {
		return event, err
	}
	event.EventID = id
	event.checkArchivedRates()
	if event.Status == "PFC 事件" || event.PFC {
		event.PFCEventID = id
		if event.PFCDetail == nil {
			event.PFCDetail = pfcDetails(event.metric)
		}
		if event.PFCDirection == "" {
			event.PFCDirection = "unknown"
			if b := event.PFCDetail.Buckets; len(b) >= preSlots {
				event.PFCDirection = b[preSlots-1].direction()
			}
			if event.PFCDirection == "unknown" && event.PFCSend != nil {
				event.PFCDirection = "TX"
			}
			if event.PFCDirection == "unknown" && len(event.PFCDetail.Buckets) == 0 {
				event.PFCDirection, event.PFCInferred = event.inferPFCDirection()
			}
		}
	}
	if !event.Congested {
		return event, nil
	}
	if cleared.Valid {
		event.CongestionState, event.RecoveredAt = "recovered", cleared.String
		return event, nil
	}
	// A sampling gap keeps the incident open but cannot confirm congestion.
	event.CongestionState = "unknown"
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, x := range m.latest[event.Name] {
		if x.EnvironmentID == event.EnvironmentID && x.DeviceID == event.DeviceID && x.Port == event.Port && x.Valid && (x.Physical == nil || x.Physical.CongestionKnown) && x.Congested && (x.EventID == id ||
			(x.Snapshot != nil && event.Snapshot != nil && x.Snapshot.At.Equal(event.Snapshot.At))) {
			event.CongestionState = "active"
			break
		}
	}
	return event, nil
}

// Older records did not retain deltas. Offer a labelled inference only
// when both frame totals are known, the opposite side is explicitly zero
// and the directional counts account for every frame in the aggregate.
func (e archivedEvent) inferPFCDirection() (string, bool) {
	d := e.PFCDetail
	total, ok := e.Counters["pfc_frames"]
	if !ok || total == 0 || d.RXTotal == nil || d.TXTotal == nil {
		return "unknown", false
	}
	if *d.RXTotal == total && *d.TXTotal == 0 && !positivePFC(d.TXDurationTotalUS) && !positivePFC(d.TXDurationTotalRaw) {
		return "RX", true
	}
	if *d.TXTotal == total && *d.RXTotal == 0 {
		return "TX", true
	}
	return "unknown", false
}
