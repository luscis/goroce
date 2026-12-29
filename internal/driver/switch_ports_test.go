package driver

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Exercise both interactive CLIs through the OpenSSH alias path. Each login
// starts with the same running config until the confirmed commands arrive.
func TestSSHPortSessions(t *testing.T) {
	dir := t.TempDir()
	const ssh = `#!/bin/sh
case " $* " in *" -oPreferredAuthentications=publickey "*) ;; *) exit 2;; esac
prompt='#'
state='no lldp transmit'
tags='switchport mode access'
printf 'leaf#'
while IFS= read -r cmd; do
  printf '%s\r\n' "$cmd"
  if [ -n "$DENY" ]; then
    printf '%s\n' "$cmd" >> "$TRACE"
    if [ "$cmd" = "$DENY" ]; then
      printf 'You may not be authorized to perform this operation, please check it.\r\nleaf%s' "$prompt"
      continue
    fi
  fi
  case "$cmd" in
    'terminal length 0') ;;
    'show version | json') echo '{"chassis_id":"N9K-C93180YC-FX3"}';;
    'show version') echo 'Hardware Model : NSS5820-54XQFP(V1)'; state='no lldp enable';;
    'show feature | include lldp') echo "lldp 1 ${GLOBAL:-enabled}";;
    'show lldp') echo "Global status of LLDP : ${GLOBAL:-enabled}";;
    'feature lldp'|'lldp run') GLOBAL=enabled;;
    'lldp receive') ;;
    'show interface switchport brief') printf 'Interface Status Link ActSpeed ActDuplex Type Pvid Desc\nte0/1     Enabled Up   10000    Full      Nni  1\n';;
    'show running-config interface switchport') printf 'Building Configuration...\ninterface %s\n %s\n %s\n %s\nexit\n' "$PORT" "$state" "$tags" "$AGG";;
    "show running-config interface $PORT") printf 'interface %s\n %s\n %s\n %s\n' "$PORT" "$state" "$tags" "$AGG";;
    'configure terminal') prompt='(config)#';;
    "interface $PORT") prompt="$PROMPT";;
    'lldp transmit'|'lldp enable') state="$cmd";;
    'switchport mode trunk') tags="$cmd";;
    'switchport trunk allowed vlan '*)
      tags="$tags
 $cmd";;
    'exit') if [ "$prompt" = '(config)#' ]; then prompt='#'; else prompt='(config)#'; fi;;
    *) echo '% Unknown command';;
  esac
  printf 'leaf%s' "$prompt"
done
`
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(ssh), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	for _, tc := range []struct {
		driver, port, name, prompt, enable string
		trunk                              []string
	}{
		{Cisco93180, "Eth1/1", "Ethernet1/1", "(config-if)#", "lldp transmit", []string{"switchport trunk allowed vlan 10-12,100"}},
		{MaipuNSS5820, "te0/1", "tengigabitethernet0/1", "(config-if-tengigabitethernet0/1)#", "lldp enable", []string{"switchport trunk allowed vlan add 10-12,100", "switchport trunk allowed vlan remove 1"}},
	} {
		t.Run(tc.driver, func(t *testing.T) {
			t.Setenv("PORT", tc.name)
			t.Setenv("PROMPT", tc.prompt)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			d, err := Open(tc.driver, "leaf")
			if err != nil {
				t.Fatal(err)
			}
			sw := d.(interface {
				SwitchPorts(context.Context, PortRequest) (PortPlan, error)
			})
			if tc.driver == Cisco93180 {
				t.Setenv("AGG", "channel-group 4 mode active")
			} else {
				t.Setenv("AGG", "link-aggregation 4 active")
			}
			result, err := sw.SwitchPorts(ctx, PortRequest{Feature: "lacp", Ports: []string{tc.port}})
			if err != nil || result.Ports[tc.port] != (PortSettings{LACP: "active", Group: 4}) || len(result.Commands) > 0 {
				t.Fatal(result, err)
			}
			t.Setenv("AGG", "")
			for feature, goal := range map[string]PortSettings{"lldp": {LLDP: "on"}, "vlan": {Mode: "trunk", VLANs: "10-12,100"}} {
				req := PortRequest{Feature: feature, Ports: []string{tc.port}, Targets: map[string]PortSettings{tc.port: goal}}
				preview, err := sw.SwitchPorts(ctx, req)
				want := []string{"configure terminal", "interface " + tc.name}
				if feature == "lldp" {
					want = append(want, tc.enable)
				} else {
					want = append(want, "switchport mode trunk")
					want = append(want, tc.trunk...)
				}
				want = append(want, "exit", "exit")
				if err != nil || preview.Digest == "" || !slices.Equal(preview.Commands, want) {
					t.Fatal(preview, err)
				}
				req.Digest = preview.Digest
				result, err := sw.SwitchPorts(ctx, req)
				if err != nil || result.Ports[tc.port] != goal {
					t.Fatal(result, err)
				}
			}
			t.Setenv("GLOBAL", "disabled")
			req := PortRequest{Feature: "lldp", Ports: []string{tc.port}, Targets: map[string]PortSettings{tc.port: {LLDP: "on"}}}
			preview, err := sw.SwitchPorts(ctx, req)
			want := []string{"configure terminal", "lldp run", "interface " + tc.name, "lldp enable", "exit", "exit"}
			if tc.driver == Cisco93180 {
				want = []string{"configure terminal", "feature lldp", "interface " + tc.name, "lldp receive", "lldp transmit", "exit", "exit"}
			}
			if err != nil || preview.Global || len(preview.Ports) != 0 || !slices.Equal(preview.Commands, want) {
				t.Fatal(preview, err)
			}
			req.Digest = preview.Digest
			result, err = sw.SwitchPorts(ctx, req)
			if err != nil || !result.Global || result.Ports[tc.port].LLDP != "on" {
				t.Fatal(result, err)
			}
			if tc.driver == MaipuNSS5820 {
				for _, denied := range []string{"lldp run", "lldp enable"} {
					trace := filepath.Join(dir, denied)
					t.Setenv("TRACE", trace)
					t.Setenv("DENY", denied)
					_, err = sw.SwitchPorts(ctx, req)
					if err == nil || !strings.Contains(err.Error(), "「"+denied+"」") || !strings.Contains(err.Error(), "命令授权") || !strings.Contains(err.Error(), "You may not be authorized to perform this operation, please check it.") {
						t.Fatal(denied, err)
					}
					raw, e := os.ReadFile(trace)
					if e != nil || !strings.HasSuffix(string(raw), "\n"+denied+"\n") {
						t.Fatalf("expected stop at %q, got %q: %v", denied, raw, e)
					}
				}
			}
		})
	}
}
