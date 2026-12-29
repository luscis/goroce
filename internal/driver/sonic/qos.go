package sonic

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
)

// Restrict the query to QoS tables. Some SONiC accounts only expose counters.
const sonicQoSCommand = "sonic-cfggen -d --var-json PORT_QOS_MAP && sonic-cfggen -d --var-json QUEUE && sonic-cfggen -d --var-json WRED_PROFILE"

// STATE_DB publishes total available buffer in bytes (sonic-swss BufferOrch).
const mmuCommand = "sonic-db-cli STATE_DB HGET 'BUFFER_MAX_PARAM_TABLE|global' mmu_size"

func (d device) sonicQoS(ctx context.Context, s *model.Snapshot) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	interfaces := s.Interfaces
	raw, err := d.shell.Run(ctx, d.shell.Target, sonicQoSCommand)
	if err != nil {
		return
	}
	if size, err := d.shell.Run(ctx, d.shell.Target, mmuCommand); err == nil {
		if n, err := strconv.ParseUint(strings.TrimSpace(string(size)), 10, 53); err == nil {
			s.MMUBytes = n
		}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	var ports map[string]struct {
		PFC *string `json:"pfc_enable"`
	}
	var queues map[string]struct {
		Profile string `json:"wred_profile"`
	}
	var profiles map[string]map[string]string
	if dec.Decode(&ports) != nil || dec.Decode(&queues) != nil || dec.Decode(&profiles) != nil {
		return
	}
	for j := range interfaces {
		nic := &interfaces[j]
		q := model.QoS{}
		if mask := ports[nic.Name].PFC; mask != nil {
			enabled, valid := false, true
			if *mask != "" {
				for _, item := range strings.Split(*mask, ",") {
					n, e := strconv.Atoi(strings.TrimSpace(item))
					if e != nil || n < 0 || n > 7 {
						valid = false
						break
					}
					enabled = enabled || n == 3
				}
			}
			if valid {
				q.PFC = &enabled
			}
		}
		ref := queues[nic.Name+"|3"].Profile
		if strings.HasPrefix(ref, "[WRED_PROFILE|") {
			ref = strings.TrimSuffix(strings.TrimPrefix(ref, "[WRED_PROFILE|"), "]")
		}
		profile := profiles[ref]
		// Report the green curve only when it can be expressed exactly in KiB.
		switch profile["ecn"] {
		case "ecn_none":
			off := false
			q.Marking = &off
		case "ecn_all", "ecn_green":
			min, e1 := strconv.Atoi(profile["green_min_threshold"])
			max, e2 := strconv.Atoi(profile["green_max_threshold"])
			prob, e3 := strconv.Atoi(profile["green_drop_probability"])
			if e1 == nil && e2 == nil && e3 == nil && min%1024 == 0 && max%1024 == 0 {
				on := true
				curve := model.QoS{Marking: &on, MinKiB: min / 1024, MaxKiB: max / 1024, Probability: prob, PFC: q.PFC}
				if curve.Validate(true) == nil {
					q = curve
				}
			}
		}
		if q.Marking != nil || q.PFC != nil {
			nic.QoS = &q
		}
	}
}

func (d device) CheckQoS(ctx context.Context, _ []string) ([]model.CommandResult, error) {
	return transport.RunChecks(append(strings.Split(sonicQoSCommand, " && "), mmuCommand), func(cmd string) (string, error) {
		raw, err := d.shell.Run(ctx, d.shell.Target, cmd)
		return string(raw), err
	}), nil
}
