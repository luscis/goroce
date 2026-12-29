package maipu

import (
	"context"
	"errors"
	"strings"

	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
)

func addQoS(ports []model.Interface, pfc, ecn string) {
	// A global disable rules out marking on all ports. A global enable
	// does not prove that priority 3 is marked on any particular port.
	disabled := false
	for _, line := range strings.Split(ecn, "\n") {
		if strings.EqualFold(strings.TrimSpace(line), "ecn disenable") {
			disabled = true
		}
	}
	states := map[string]bool{}
	header := false
	for _, line := range strings.Split(strings.ToLower(pfc), "\n") {
		f := strings.Fields(line)
		if len(f) != 9 {
			continue
		}
		if f[0] == "interface" {
			header = strings.Join(f[1:], " ") == "cos0 cos1 cos2 cos3 cos4 cos5 cos6 cos7"
			continue
		}
		if !header {
			continue
		}
		switch f[4] {
		case "on", "enable", "enabled":
			states[short(f[0])] = true
		case "off", "disable", "disabled":
			states[short(f[0])] = false
		}
	}
	for k := range ports {
		p := &ports[k]
		q := &model.QoS{}
		if disabled {
			off := false
			q.Marking = &off
		}
		if state, ok := states[p.Name]; ok {
			q.PFC = &state
		}
		if q.Marking != nil || q.PFC != nil {
			p.QoS = q
		}
	}
}

func (d device) CheckQoS(ctx context.Context, ports []string) ([]model.CommandResult, error) {
	cmd := "show priority-flow-control"
	if len(ports) == 1 {
		if !physical.MatchString(ports[0]) {
			return nil, errors.New("invalid MyPower port")
		}
		kind, num, _ := strings.Cut(ports[0], "0/")
		if kind == "te" {
			kind = "tengigabitethernet"
		}
		cmd += " interface " + kind + " 0/" + num
	}
	return transport.CheckSwitch(ctx, d.address, d.config, startCLI, []string{cmd, "show ecn"})
}
