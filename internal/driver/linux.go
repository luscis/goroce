package driver

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"github.com/luscis/goroce/internal/probe"
	"strings"
	"time"
)

//go:embed hardware.py
var linuxHardware string

//go:embed linux.py
var linuxInventory string

func pythonCommand(script string) string {
	return "python3 -c '" + strings.ReplaceAll(script, "'", "'\\''") + "'"
}

func (d device) hardware(ctx context.Context) *Hardware {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	data, err := d.ssh(ctx, d.target, pythonCommand(linuxHardware+"\nprint(json.dumps(hardware()))"))
	var hw Hardware
	if err != nil || json.Unmarshal(data, &hw) != nil || hw.CPUs == 0 {
		return nil
	}
	return &hw
}

func (d device) inventory(ctx context.Context) (Snapshot, error) {
	s := Snapshot{Target: d.target, Time: time.Now().UTC()}
	command := pythonCommand(linuxHardware + "\n" + linuxInventory)
	if d.mode == "linux-managed" {
		command = `"$HOME/.local/bin/goroce" collect`
	}
	data, err := d.ssh(ctx, d.target, command)
	if err != nil {
		return s, fmt.Errorf("linux SSH inventory: %w", err)
	}
	if err = json.Unmarshal(data, &s); err != nil {
		return s, err
	}
	if s.Interfaces == nil {
		return s, fmt.Errorf("missing Linux interfaces")
	}
	for _, iface := range s.Interfaces {
		if iface.RDMA != nil {
			iface.RDMA.Model = probe.Model(iface.RDMA.PCIID)
		}
	}
	return s, nil
}
