package sonic

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
)

const sampleCommand = "show interfaces counters"

type device struct{ shell transport.Shell }

func New(shell transport.Shell) model.Driver { return device{shell: shell} }

func (d device) Capabilities() model.Capabilities {
	return model.Capabilities{Kind: "switch", Transport: "ssh"}
}

func (d device) Snapshot(ctx context.Context) (model.Snapshot, error) {
	s, err := d.SampleInterfaces(ctx)
	if err == nil {
		d.sonicQoS(ctx, s.Interfaces)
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
	s.Interfaces, err = parseSONiC(string(b))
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
