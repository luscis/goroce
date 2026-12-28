package linux

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/luscis/goroce/internal/driver/model"
)

//go:embed lossless.py
var losslessScript string

type NICResult struct {
	Status    string
	Changed   int
	Refreshed bool
}

func ApplyNIC(ctx context.Context, dev model.Driver, interfaces []model.Interface, tags map[string][]int, q model.QoS) (NICResult, error) {
	var result NICResult
	d, ok := dev.(device)
	if !ok || q.Validate(false) != nil {
		return result, errors.New("仅支持使用 SSH 凭据接入的 Linux 采集节点")
	}
	type nic struct {
		Name, Bond, PCI, IB string
		VLANs               []int
	}
	var ports []nic
	for _, p := range interfaces {
		if p.RDMA == nil {
			continue
		}
		parent := p.Name
		if p.Bond != "" {
			parent = p.Bond
		}
		ports = append(ports, nic{p.Name, p.Bond, p.PCI, p.RDMA.Device, tags[parent]})
	}
	if len(ports) == 0 {
		return result, errors.New("未找到可配置的网卡")
	}
	data, _ := json.Marshal(struct {
		Ports []nic
		QoS   model.QoS
	}{ports, q})
	cmd := pythonCommand(losslessScript + "\nmain('" + base64.StdEncoding.EncodeToString(data) + "')")
	ctx, cancel := context.WithTimeout(ctx, 85*time.Second)
	defer cancel()
	out, err := d.shell.Run(ctx, d.shell.Target, cmd)
	if err == nil && json.Unmarshal(out, &result) == nil {
		switch result.Status {
		case "verified":
			return result, nil
		case "preflight":
			return result, errors.New("预检失败，请核对 VLAN、物理网卡、mlx5 工具及权限")
		case "rolled_back":
			return result, errors.New("下发失败，已回滚并核验原配置")
		}
	}
	return result, errors.New("无法确认下发结果，请重扫并核对网卡配置")
}
