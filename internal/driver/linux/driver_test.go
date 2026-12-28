package linux

import (
	"context"
	"testing"

	"github.com/luscis/goroce/internal/driver/internal/transport"
)

func TestInventory(t *testing.T) {
	d := New(transport.Shell{Target: "device-01", Run: func(ctx context.Context, h, cmd string) ([]byte, error) {
		if cmd != pythonCommand(linuxHardware+"\n"+linuxInventory) || h != "device-01" {
			t.Fatal(cmd, h)
		}
		return []byte(`{"Interfaces":[{"Name":"eth0"}],"Hardware":{"CPUs":16,"CPUBusy":0,"MemTotal":1048576,"MemAvailable":0,"Disks":[{"Mount":"/","Total":4096,"Free":1024}]}}`), nil
	}})
	s, err := d.Snapshot(context.Background())
	if err != nil || len(s.Interfaces) != 1 || s.Interfaces[0].Name != "eth0" || s.Hardware == nil || s.Hardware.CPUs != 16 || *s.Hardware.CPUBusy != 0 || *s.Hardware.MemAvailable != 0 || s.Hardware.Disks[0].Free != 1024 {
		t.Fatal(s, err)
	}
}
