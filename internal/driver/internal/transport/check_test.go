package transport

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestConfigHelp(t *testing.T) {
	for _, mode := range []string{"(config) #", "#"} {
		var in bytes.Buffer
		pr, pw := io.Pipe()
		cli := CLI{Hostname: "leaf", in: &in, out: pr}
		go func() {
			defer pw.Close()
			io.WriteString(pw, "configure terminal\r\nleaf [standalone: master] "+mode+" ")
			if mode != "#" {
				io.WriteString(pw, "12 - 12111 KBs value\n")
			}
		}()
		help, err := cli.ConfigHelp("example maximum-absolute")
		if mode == "#" {
			if err == nil || in.String() != "configure terminal\n" {
				t.Fatal(in.String(), err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		line, _ := bufio.NewReader(help).ReadString('\n')
		if !strings.Contains(line, "12111") || in.String() != "configure terminal\nexample maximum-absolute ?" {
			t.Fatal(in.String(), line)
		}
	}
}
func TestCheckOutput(t *testing.T) {
	results := RunChecks([]string{"show qos", "show pfc", "show port", "more"}, func(cmd string) (string, error) {
		switch cmd {
		case "show qos":
			return "show qos\nTC 3\n", nil
		case "show pfc":
			return "% Permission denied", nil
		}
		return "", errors.New("private data")
	})
	if len(results) != 3 || results[0].Output != "TC 3" || results[0].Failed || !results[1].Failed || !results[2].Failed || strings.Contains(results[2].Output, "private") {
		t.Fatal(results)
	}
}

func TestConfigFailureDetails(t *testing.T) {
	const denied = "You may not be authorized to perform this operation, please check it."
	const invalid = "% Invalid input detected at '^' marker"
	for _, tc := range []struct{ reply, want string }{
		{denied + "\r\nleaf(config)#", denied},
		{"% Permission denied\r\nleaf(config)#", "% Permission denied"},
		{"        ^\r\n" + invalid + "\r\nleaf(config)#", invalid},
		{"unknown response\r\nleaf(config)#", "设备响应或提示符与预期不符"},
		{"", "未收到完整的设备响应"},
	} {
		var input bytes.Buffer
		raw := "lldp run\r\nprivate transcript\r\n" + tc.reply
		cli := CLI{Hostname: "leaf", in: &input, out: strings.NewReader(raw)}
		err := cli.ConfigureStep("lldp run", "(config)#")
		if err == nil || !strings.Contains(err.Error(), "lldp run") || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private transcript") {
			t.Errorf("reply %q: %v", tc.reply, err)
		}
	}
}

func TestOnyxMemberWarning(t *testing.T) {
	const cmd = "channel-group 9 mode active"
	const prompt = "(config interface ethernet 1/21)#"
	for _, msg := range []string{"", "% Cannot assign port to port-channel which does not exist!\r\n"} {
		raw := cmd + "\r\n" + msg + "Please note that LACP is disabled in the switch. You might want to enable it\r\nleaf (config interface ethernet 1/21) #"
		cli := CLI{Hostname: "leaf", in: io.Discard, out: strings.NewReader(raw)}
		if err := cli.ConfigureStep(cmd, prompt); (err == nil) != (msg == "") {
			t.Fatal(msg, err)
		}
	}
}

func TestAggregatePrompt(t *testing.T) {
	for _, mode := range []string{"(config-link-aggregation12)#", "(config interface port-channel 12)#", "(config-if)#"} {
		c := CLI{in: io.Discard, out: strings.NewReader("leaf" + mode)}
		if err := c.ConfigureStep("switchport mode access", mode); err != nil {
			t.Fatal(err)
		}
	}
}
