package linux

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"github.com/luscis/goroce/internal/driver/model"
)

//go:embed lossless.py
var nicScript string

var losslessScript = dscpScript + "\n" + nicScript

type NICResult struct {
	Status    string
	Changed   int
	Refreshed bool
}

func ApplyNIC(ctx context.Context, dev model.Driver, interfaces []model.Interface, q model.QoS) (NICResult, error) {
	var result NICResult
	d, ok := dev.(device)
	if !ok || q.Validate(false) != nil {
		return result, errors.New("仅支持使用 SSH 凭据接入的 Linux 采集节点")
	}
	ports := nicTargets(interfaces)
	if len(ports) == 0 {
		return result, errors.New("未找到可配置的网卡")
	}
	data, _ := json.Marshal(struct {
		Ports []nicTarget
		QoS   model.QoS
	}{ports, q})
	cmd := pythonCommand(losslessScript + "\nmain('" + base64.StdEncoding.EncodeToString(data) + "')")
	ctx, cancel := context.WithTimeout(ctx, 85*time.Second)
	defer cancel()
	out, err := d.shell.Run(ctx, d.shell.Target, cmd)
	var reply struct {
		NICResult
		nicFailure
	}
	if err == nil && json.Unmarshal(out, &reply) == nil {
		result = reply.NICResult
		if result.Status == "verified" {
			return result, nil
		}
		return result, reply.err(result.Status, ports)
	}
	return result, errors.New("未收到有效的网卡下发结果，无法确认是否写入，请重新扫描核对")
}

func nicTargets(interfaces []model.Interface) []nicTarget {
	var ports []nicTarget
	for _, p := range interfaces {
		if !p.IsRDMAPF() {
			continue
		}
		ports = append(ports, nicTarget{p.Name, p.Bond, p.PCI, p.RDMA.Device})
	}
	return ports
}

type nicTarget struct {
	Name, Bond, PCI, IB string
}

// The remote helper returns only a one-based PF index and fixed codes.
// Never forward raw SSH output or exception messages to task history.
type nicFailure struct {
	Port                 int
	Stage, Phase, Reason string
}

var nicName = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.:-]{0,14}$`)

var nicStages = map[string]string{
	"name": "网口名称无效", "pci": "PCI 地址与扫描结果不符，请重新扫描",
	"pf": "当前接口为 VF，只能配置物理口 PF", "driver": "未绑定 mlx5_core 驱动",
	"ib": "未找到对应的 mlx5 RDMA 设备，请重新扫描", "bond": "Bond 成员关系已变化，请重新扫描",
	"persist": "保存已验证的开机无损配置",
	"qos":     "mlnx_qos 的信任模式或 PFC 位图", "trust": "mlnx_qos 信任模式",
	"dscp26": "mlnx_qos 的 DSCP 26 映射", "dscp48": "mlnx_qos 的 DSCP 48 映射",
	"pfc": "mlnx_qos 优先级 3 的 PFC 位图", "tos": "cma_roce_tos 的 RoCE ToS",
	"NP": "优先级 3 的 ECN NP 开关", "RP": "优先级 3 的 ECN RP 开关", "cnp": "CNP DSCP",
}

func (f nicFailure) err(status string, ports []nicTarget) error {
	prefix, suffix := "下发失败", "无法确认回滚结果，请重新扫描核对"
	switch status {
	case "preflight":
		prefix, suffix = "预检失败", "未写入任何网卡配置"
	case "rolled_back":
		suffix = "已回滚并核验原配置"
	}
	name := ""
	if f.Port > 0 && f.Port <= len(ports) && nicName.MatchString(ports[f.Port-1].Name) {
		name = ports[f.Port-1].Name
		prefix = name + " " + prefix
	}
	step := nicStages[f.Stage]
	if step == "" {
		return errors.New(prefix + "，未返回具体检查项。" + suffix)
	}
	path := map[string]string{"NP": "roce_np/enable/3", "RP": "roce_rp/enable/3", "cnp": "roce_np/cnp_dscp"}[f.Stage]
	if name != "" && path != "" {
		step += "（/sys/class/net/" + name + "/ecn/" + path + "）"
	}
	switch f.Reason {
	case "missing":
		switch f.Stage {
		case "NP", "RP", "cnp":
			step = "缺少" + step + "，请检查网卡驱动是否提供该接口"
		case "qos", "trust", "dscp26", "dscp48", "pfc":
			step = "找不到 mlnx_qos，请检查节点是否已安装该工具及 SSH 用户的 PATH"
		case "tos":
			step = "找不到 cma_roce_tos，请检查节点是否已安装该工具及 SSH 用户的 PATH"
		}
	case "denied":
		step += "，SSH 用户权限不足"
	case "timeout":
		step += "，命令执行超过 6 秒"
	case "command":
		step += "，命令返回非零退出码"
	case "io":
		step += "，设备读写错误"
	default:
		switch f.Phase {
		case "stale":
			step += "在写入前已变化，请重新读取"
		case "verify":
			step += "回读失败或与目标不符"
		case "write":
			step += "写入失败"
		default:
			if path != "" || f.Stage == "qos" || f.Stage == "tos" || f.Stage == "dscp26" || f.Stage == "dscp48" || f.Phase == "compare" {
				step += "缺失或格式无效"
			}
		}
	}
	return errors.New(prefix + "，" + step + "。" + suffix)
}
