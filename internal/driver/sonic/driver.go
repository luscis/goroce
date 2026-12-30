package sonic

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/luscis/goroce/internal/driver/internal/ethernet"
	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
)

// Keep one request per sample. A missing PFC command must not suppress
// the interface counters or turn an interface failure into a success.
const sampleCommand = `(show interfaces counters && { printf '\n__PFC__\n'; show pfc counters 2>/dev/null || :; })`

type device struct{ shell transport.Shell }

func New(shell transport.Shell) model.Driver { return device{shell: shell} }

func (d device) Capabilities() model.Capabilities {
	return model.Capabilities{Kind: "switch", Transport: d.shell.Protocol()}
}

func (d device) Snapshot(ctx context.Context) (model.Snapshot, error) {
	s, err := d.SampleInterfaces(ctx)
	if err == nil {
		d.sonicQoS(ctx, &s)
		if raw, err := d.shell.Run(ctx, d.shell.Target, "ip -j link show"); err == nil {
			var links []struct {
				Name    string `json:"ifname"`
				Address string `json:"address"`
			}
			if json.Unmarshal(raw, &links) == nil {
				addresses := make(map[string]string, len(links))
				for _, link := range links {
					addresses[link.Name] = ethernet.MAC(link.Address)
				}
				for i := range s.Interfaces {
					s.Interfaces[i].MAC = addresses[s.Interfaces[i].Name]
				}
			}
		}
		if raw, e := d.shell.Run(ctx, d.shell.Target, "show version"); e == nil {
			for _, line := range strings.Split(string(raw), "\n") {
				k, v, ok := strings.Cut(line, ":")
				if !ok {
					continue
				}
				switch strings.TrimSpace(k) {
				case "SONiC Software Version":
					s.ProductVersion = strings.TrimSpace(v)
				case "HwSKU":
					s.ProductModel = strings.TrimSpace(v)
				}
			}
		}
		if host, err := d.shell.Run(ctx, d.shell.Target, "hostname"); err == nil {
			s.Hostname = strings.TrimSpace(string(host))
		}
	}
	return s, err
}

func (d device) SampleInterfaces(ctx context.Context) (model.Snapshot, error) {
	return d.sample(ctx, func() ([]byte, error) { return d.shell.Run(ctx, d.shell.Target, sampleCommand) })
}

func (d device) OpenInterfaceSampler(ctx context.Context) (func() (model.Snapshot, error), error) {
	read, err := d.shell.OpenSampler(ctx, sampleCommand)
	if err != nil {
		return nil, err
	}
	return func() (model.Snapshot, error) { return d.sample(ctx, read) }, nil
}

func (d device) sample(ctx context.Context, read func() ([]byte, error)) (model.Snapshot, error) {
	s := model.Snapshot{Target: d.shell.Target, Time: time.Now().UTC(), Interfaces: []model.Interface{}}
	if err := ctx.Err(); err != nil {
		return s, err
	}
	b, err := read()
	if err != nil {
		return s, err
	}
	ports, pfc, _ := strings.Cut(string(b), "__PFC__")
	s.Interfaces, err = parseSONiC(ports)
	if err == nil {
		addPFCCounters(s.Interfaces, pfc)
	}
	return s, err
}

// SONiC aligns columns with two or more spaces. Preserve spaces within rates.
var columns = regexp.MustCompile(`[ \t]{2,}`)

func parseSONiC(raw string) ([]model.Interface, error) {
	var result []model.Interface
	var fields []string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "IFACE ") {
			fields = columns.Split(line, -1)
			continue
		}
		if !strings.HasPrefix(line, "Ethernet") {
			continue
		}
		values := columns.Split(line, -1)
		if len(values) != len(fields) || len(fields) < 3 {
			return nil, fmt.Errorf("unsupported SONiC columns")
		}
		row := model.Interface{Name: values[0], Counters: map[string]*uint64{}}
		for i, k := range fields {
			switch k {
			case "STATE":
				row.State = values[i]
			case "RX_OK", "TX_OK", "RX_ERR", "TX_ERR", "RX_DRP", "TX_DRP":
				row.Counters[k] = nil
				if v, e := strconv.ParseUint(strings.ReplaceAll(values[i], ",", ""), 10, 64); e == nil {
					row.Counters[k] = &v
				}
			}
		}
		if row.State == "" || len(row.Counters) == 0 {
			return nil, fmt.Errorf("missing SONiC state or counters")
		}
		result = append(result, row)
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("no SONiC Ethernet interfaces")
	}
	return result, nil
}

// Read only the PFC3 column in the Port Rx and Port Tx tables.
func addPFCCounters(ports []model.Interface, raw string) {
	byName := map[string]*model.Interface{}
	for i := range ports {
		byName[ports[i].Name] = &ports[i]
	}
	var key string
	var index, width int
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if fields[0] == "Port" {
			key = ""
			dir := strings.ToLower(fields[1])
			if dir == "rx" || dir == "tx" {
				for i, label := range fields[2:] {
					if label == "PFC3" {
						key = dir + "_prio3_pause"
						index = i + 1
						width = len(fields) - 1
					}
				}
			}
			continue
		}
		if p := byName[fields[0]]; p != nil && key != "" && len(fields) == width {
			n, err := strconv.ParseUint(strings.ReplaceAll(fields[index], ",", ""), 10, 64)
			if err == nil {
				p.Counters[key] = &n
			}
		}
	}
}
