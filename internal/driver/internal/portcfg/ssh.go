package portcfg

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
	"golang.org/x/crypto/ssh"
)

// SSHProfile describes the two platforms with a running-config interface view.
type SSHProfile struct {
	Join       func(*transport.CLI, *Session)
	EnableLLDP string
	ReadPorts  func(*transport.CLI, string, []string) (model.PortPlan, error)
	Start      func(*transport.CLI) error
	Valid      func(string) bool
	Interface  func(string) string
	Prompt     func(string) string
	Global     func(*transport.CLI) (bool, error)
	Parse      func(string, []string) (model.PortSettings, error)
	Changes    func(model.PortSettings, model.PortSettings) ([]string, error)
}

func (p SSHProfile) Run(ctx context.Context, address string, config *ssh.ClientConfig, req model.PortRequest) (model.PortPlan, error) {
	cli, closeCLI, err := transport.ConnectSwitch(ctx, address, config)
	if err != nil {
		return model.PortPlan{}, errors.New("交换机连接失败")
	}
	defer closeCLI()
	if err := p.Start(cli); err != nil {
		return model.PortPlan{}, errors.New("无法核实交换机型号或命令权限")
	}
	s := Session{PVID: true, LACP: true, EnableLLDP: p.EnableLLDP, Address: address, Host: cli.Hostname, Platform: cli.ProductModel, Valid: p.Valid, Enter: "configure terminal", Leave: "exit"}
	p.Join(cli, &s)
	if !req.MigrateVLAN {
		s.PrepareGroup = nil
	}
	s.Read = func(feature string, ports []string) (model.PortPlan, error) {
		plan := model.PortPlan{Global: true, Ports: map[string]model.PortSettings{}}
		if feature == "lldp" {
			plan.Global, err = p.Global(cli)
			if err != nil || !plan.Global {
				return plan, err
			}
		}
		if p.ReadPorts != nil {
			return p.ReadPorts(cli, feature, ports)
		}
		vlans := map[string]model.PortSettings{}
		for _, name := range ports {
			port := p.Interface(name)
			raw, err := cli.Run("show running-config interface " + port)
			if err != nil {
				return plan, fmt.Errorf("%s 配置读取失败", name)
			}
			lines, err := InterfaceLines(raw, port)
			if err != nil {
				return plan, err
			}
			goal, err := p.Parse(feature, lines)
			if err != nil {
				return plan, fmt.Errorf("%s: %w", name, err)
			}
			plan.Ports[name] = goal
			if feature == "lacp" && goal.LACP == "off" {
				if v, e := p.Parse("vlan", lines); e == nil {
					vlans[name] = v
				}
			}
		}
		if feature == "lacp" {
			MemberVLANs(&plan, vlans)
		}
		return plan, nil
	}
	s.Changes = func(name string, from, to model.PortSettings) ([]string, error) {
		lines, err := p.Changes(from, to)
		if err != nil {
			return nil, err
		}
		return append(append([]string{"interface " + p.Interface(name)}, lines...), "exit"), nil
	}
	s.Apply = func(commands []string) error {
		mode := "(config)#"
		if err := cli.ConfigureStep(s.Enter, mode); err != nil {
			return err
		}
		for _, line := range commands {
			if name, ok := strings.CutPrefix(line, "interface "); ok {
				mode = p.Prompt(name)
			}
			if line == "exit" {
				mode = "(config)#"
			}
			if err := cli.ConfigureStep(line, mode); err != nil {
				return err
			}
		}
		return cli.ConfigureStep(s.Leave, "#")
	}
	return s.Run(req)
}
