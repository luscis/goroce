package linux

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"

	"github.com/luscis/goroce/internal/driver/model"
)

//go:embed bond.py
var bondScript string

type BondRequest struct {
	Action   string
	Revision int64
	Scope    string
	Target   model.BondState
	PCI      map[string]string
}

func ApplyBond(ctx context.Context, dev model.Driver, req BondRequest) (NICResult, error) {
	var result NICResult
	d, ok := dev.(device)
	if !ok {
		return result, errors.New("需要已认证的 Linux 节点")
	}
	raw, err := json.Marshal(req)
	if err != nil || len(raw) > 49152 {
		return result, errors.New("Bond 配置过大")
	}
	out, err := d.shell.Run(ctx, d.shell.Target, pythonCommand(bondScript+"\nmain('"+base64.StdEncoding.EncodeToString(raw)+"')"))
	if err == nil && json.Unmarshal(out, &result) == nil {
		switch result.Status {
		case "verified":
			return result, nil
		case "unowned":
			return result, errors.New("仅可修改或解除由本控制器创建的 NetworkManager Bond")
		case "busy":
			return result, errors.New("请检查成员口是否已有连接、地址、路由或正在承载管理流量")
		case "rollback_missing":
			return result, errors.New("此版本没有可回滚的 Bond 变更")
		case "nm_unavailable":
			return result, errors.New("无法通过 nmcli 读取 NetworkManager 连接，未修改 Bond。当前下发和回滚不支持仅使用 network.service 的节点")
		case "preflight":
			return result, errors.New("预检失败，请核对 root 权限、NetworkManager、PCI 和当前配置")
		case "rolled_back":
			return result, errors.New("Bond 变更失败，已恢复并核验之前的配置")
		}
	}
	return result, errors.New("无法确认 Bond 变更结果，请从独立管理通道核对节点")
}
