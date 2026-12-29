package onyx

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
)

// Only change the mapped TC for priority 3. Never change the global PFC
// mask, overwrite a RED curve, or answer a port shutdown confirmation.
func portChanges(ports []model.Interface, targets map[string]model.QoS) ([]string, error) {
	if len(ports) != len(targets) || len(ports) == 0 {
		return nil, errors.New("交换机端口已变化，请重新扫描")
	}
	var plan []string
	for _, p := range ports {
		goal, ok := targets[p.Name]
		q, d := p.QoS, p.OnyxQoS
		if !ok || !onyxPort.MatchString(p.Name) || goal.Validate(true) != nil || d == nil || d.TrafficClass == nil || q == nil || q.Marking == nil {
			return nil, fmt.Errorf("%s 缺少有效目标、TC 映射或 ECN 回读", p.Name)
		}
		var lines []string
		tc := fmt.Sprintf("traffic-class %d congestion-control", *d.TrafficClass)
		if *goal.Marking != *q.Marking || (*goal.Marking && (q.MinKiB != goal.MinKiB || q.MaxKiB != goal.MaxKiB)) {
			if d.Mode != "none" && d.Mode != "ecn" || d.Mode == "ecn" && q.MaxKiB == 0 {
				return nil, fmt.Errorf("%s 存在 RED、相对阈值或未知配置，请手动核对", p.Name)
			}
			if *goal.Marking {
				lines = append(lines, fmt.Sprintf("%s ecn minimum-absolute %d maximum-absolute %d", tc, goal.MinKiB, goal.MaxKiB))
			} else {
				lines = append(lines, "no "+tc)
			}
		}
		if goal.PFC != nil {
			if q.PFC == nil {
				return nil, fmt.Errorf("%s 缺少 PFC 回读", p.Name)
			}
			if *q.PFC != *goal.PFC {
				mode := "off"
				if *goal.PFC {
					mode = "on"
				}
				if strings.EqualFold(d.PFCAdmin, mode) {
					return nil, fmt.Errorf("%s 请先核对全局 PFC 和优先级 3", p.Name)
				}
				lines = append(lines, "dcb priority-flow-control mode "+mode)
			}
		}
		if len(lines) > 0 {
			plan = append(plan, "interface ethernet "+strings.TrimPrefix(p.Name, "Eth"))
			plan = append(plan, lines...)
			plan = append(plan, "exit")
		}
	}
	return plan, nil
}

// An empty confirmation is always a preview. The terminal receives only
// locally generated commands from fresh readback and saved target data.
func (d device) SwitchQoS(ctx context.Context, targets map[string]model.QoS, confirmation string) ([]string, string, error) {
	cli, closeCLI, err := transport.ConnectSwitch(ctx, d.address, d.config)
	if err != nil {
		return nil, "", errors.New("交换机连接失败")
	}
	defer closeCLI()
	s, err := collect(cli, d.address, transport.ReadQoS)
	if err != nil {
		var mismatch model.UnsupportedModel
		if errors.As(err, &mismatch) {
			return nil, "", mismatch
		}
		return nil, "", errors.New("无法读取交换机当前配置")
	}
	plan, err := portChanges(s.Interfaces, targets)
	if err != nil {
		return nil, "", err
	}
	raw, err := json.Marshal([]any{d.address, s.Hostname, s.Interfaces, targets, plan})
	if err != nil {
		return nil, "", err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	if confirmation == "" {
		return plan, digest, nil
	}
	if digest != confirmation || len(plan) == 0 {
		return nil, "", errors.New("端口配置或目标已变更，请重新预览")
	}
	if err = applyPortCommands(cli, plan); err != nil {
		return nil, "", err
	}
	s, err = collect(cli, d.address, transport.ReadQoS)
	if err == nil {
		remaining, e := portChanges(s.Interfaces, targets)
		if e == nil && len(remaining) == 0 {
			return plan, digest, nil
		}
	}
	return nil, "", errors.New("已执行命令，回读未通过，请核对端口配置")
}

// Plans contain only locally generated interface commands.
func applyPortCommands(cli *transport.CLI, plan []string) error {
	if err := cli.ConfigureStep("configure terminal", "(config)#"); err != nil {
		return errors.New("无法进入交换机配置模式")
	}
	mode := "(config)#"
	for _, line := range plan {
		if strings.HasPrefix(line, "interface ethernet ") {
			mode = "(config " + line + ")#"
		}
		if line == "exit" {
			mode = "(config)#"
		}
		if err := cli.ConfigureStep(line, mode); err != nil {
			return fmt.Errorf("已停止于 %s，部分配置可能已生效，请重新回读", line)
		}
	}
	if err := cli.ConfigureStep("exit", "#"); err != nil {
		return errors.New("未能确认退出配置模式，请重新回读")
	}
	return nil
}
