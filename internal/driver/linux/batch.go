package linux

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/luscis/goroce/internal/driver/model"
)

//go:embed batch.py
var batchLoop string

func batchCommand() string {
	return pythonCommand("collector = compile(" + strconv.Quote(linuxInventory) + ", '<interfaces>', 'exec')\n" + batchLoop)
}

// OpenDiagnosticBatch sends one baseline, then three one-second observations
// per request. Use monotonic ages so an incorrect node clock cannot move the
// controller's event timeline.
func (d device) OpenDiagnosticBatch(ctx context.Context) (func() ([]model.Snapshot, error), error) {
	read, err := d.shell.OpenFramedSampler(ctx, batchCommand())
	if err != nil {
		return nil, err
	}
	first := true
	return func() ([]model.Snapshot, error) {
		data, err := read()
		if err != nil {
			return nil, err
		}
		now := time.Now().UTC()
		var rows []struct {
			AgeUS    int64
			Snapshot json.RawMessage
		}
		if err := json.Unmarshal(data, &rows); err != nil {
			return nil, err
		}
		if (first && len(rows) != 1) || (!first && len(rows) != 3) {
			return nil, errors.New("unexpected diagnostic batch size")
		}
		out := make([]model.Snapshot, len(rows))
		for k, r := range rows {
			if r.AgeUS < 0 || r.AgeUS > 10000000 || (k > 0 && r.AgeUS >= rows[k-1].AgeUS) {
				return nil, errors.New("invalid diagnostic sample age")
			}
			s, err := d.inventory(ctx, func() ([]byte, error) { return r.Snapshot, nil }, false)
			if err != nil {
				return nil, err
			}
			s.Time = now.Add(-time.Duration(r.AgeUS) * time.Microsecond)
			out[k] = s
		}
		first = false
		return out, nil
	}, nil
}
