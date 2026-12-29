package driver

import (
	"context"
	"os"
	"path/filepath"
	"slices"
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
  case "$cmd" in
    'terminal length 0') ;;
    'show version | json') echo '{"chassis_id":"N9K-C93180YC-FX3"}';;
    'show version') echo 'Hardware Model : NSS5820-54XQFP(V1)'; state='no lldp enable';;
    'show feature | include lldp') echo 'lldp 1 enabled';;
    'show lldp') echo 'Global status of LLDP : Enable';;
    "show running-config interface $PORT") printf 'interface %s\n %s\n %s\n' "$PORT" "$state" "$tags";;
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
		})
	}
}
