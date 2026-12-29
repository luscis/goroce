package transport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/luscis/goroce/internal/driver/model"
	"golang.org/x/crypto/ssh"
)

type CLI struct {
	in               io.Writer
	out              io.Reader
	Hostname         string
	ProductModel     string
	ProductVersion   string
	ReportedHostname string
}

// MyPower overwrites the pager with 13 spaces. Preserve any indentation
// that follows, since the LLDP table uses fixed-width columns.
var myPowerPage = regexp.MustCompile(`(?m)^---MORE---(?: {13})?`)
var switchPrompt = regexp.MustCompile(`^([A-Za-z0-9_.-]+)(?:\s*\[[^\]\r\n]+\])?\s*(\(config(?: interface (?:ethernet|port-channel) [0-9/]+|-link-aggregation[0-9]+|-if(?:-[a-zA-Z0-9/]+)?)?\)\s*#|[>#])$`)
var switchEscape = regexp.MustCompile("\x1b" + `\[[0-9;?]*[a-zA-Z~]`)

func (cli *CLI) Read() (string, string, error) {
	return cli.read(1)
}

func (cli *CLI) read(pageBatch int) (string, string, error) {
	var text strings.Builder
	sent := 0
	buf := make([]byte, 8192)
	for text.Len() < 8<<20 {
		n, err := cli.out.Read(buf)
		text.Write(buf[:n])
		s := text.String()
		last := strings.LastIndexByte(s, '\n') + 1
		tail := strings.TrimSpace(switchEscape.ReplaceAllString(s[last:], ""))
		if match := switchPrompt.FindStringSubmatch(tail); match != nil && (cli.Hostname == "" || cli.Hostname == match[1]) {
			cli.Hostname = match[1]
			return strings.ReplaceAll(switchEscape.ReplaceAllString(s[:last], ""), "\r", ""), match[2], nil
		}
		if strings.HasSuffix(strings.ToLower(tail), "[y/n]") || strings.HasSuffix(strings.ToLower(tail), "(y/n)") {
			return "", "", errors.New("switch requires interactive confirmation")
		}
		if strings.HasSuffix(strings.ToLower(tail), "password:") {
			return "", "", errors.New("switch enable requires a separate password")
		}
		// MyPower accepts queued spaces. Count actual markers since a
		// single SSH read can contain multiple pages or a partial page.
		if tail == "---MORE---" && strings.Count(s, "---MORE---") > sent {
			if _, e := io.WriteString(cli.in, strings.Repeat(" ", pageBatch)); e != nil {
				return "", "", e
			}
			sent += pageBatch
		} else if tail != "---MORE--" && strings.HasSuffix(strings.ToLower(tail), "--more--") {
			if _, e := io.WriteString(cli.in, " "); e != nil {
				return "", "", e
			}
			text.WriteByte('\n')
		}
		if err != nil {
			return "", "", fmt.Errorf("missing switch prompt: %w", err)
		}
	}
	return "", "", errors.New("switch CLI output exceeds limit")
}

func (cli *CLI) Run(command string) (string, error) {
	return cli.run(command, 1)
}

// RunMyPowerTable batches page advances for long read-only tables on
// MyPower, where a single statistics command can span over 80 screens.
func (cli *CLI) RunMyPowerTable(command string) (string, error) {
	return cli.run(command, 16)
}

func (cli *CLI) run(command string, pageBatch int) (string, error) {
	if _, err := io.WriteString(cli.in, command+"\n"); err != nil {
		return "", err
	}
	raw, mode, err := cli.read(pageBatch)
	if err != nil {
		return "", fmt.Errorf("%s: %w", command, err)
	}
	if mode != "#" {
		return "", errors.New("switch privileged mode unavailable")
	}
	if strings.Contains(raw, "---MORE---") {
		raw = myPowerPage.ReplaceAllString(raw, "")
	}
	return raw, nil
}

// Only return known device diagnostics. Never forward the full terminal
// transcript, which may include unrelated configuration or credentials.
func configReplyError(command, reply string) error {
	for _, line := range strings.Split(reply, "\n") {
		line = strings.TrimSpace(line)
		diagnostic := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(line, "%")))
		switch strings.TrimSuffix(diagnostic, ".") {
		case "you may not be authorized to perform this operation, please check it",
			"permission denied", "authorization failed", "access denied", "command authorization failed":
			return fmt.Errorf("交换机拒绝执行「%s」，请核对登录账号的角色和命令授权。已停止下发，请重新回读\n%s", command, line)
		case "invalid input detected at '^' marker", "incomplete command", "ambiguous command", "unknown command", "invalid command":
			return fmt.Errorf("已停止于「%s」，请核对设备型号和命令语法，重新回读配置\n%s", command, line)
		}
	}
	return fmt.Errorf("已停止于「%s」，设备响应或提示符与预期不符，请重新回读", command)
}

// ConfigureStep requires the expected prompt and a clean response. Never
// answer confirmations or continue sending commands after an unexpected reply.
func (cli *CLI) ConfigureStep(command, want string) error {
	if strings.ContainsAny(command, "\r\n?") {
		return errors.New("invalid configuration line")
	}
	if _, err := io.WriteString(cli.in, command+"\n"); err != nil {
		return fmt.Errorf("无法发送「%s」，请检查连接并重新回读", command)
	}
	raw, mode, err := cli.Read()
	if err != nil {
		return fmt.Errorf("已停止于「%s」，未收到完整的设备响应，请检查连接并重新回读", command)
	}
	reply := strings.TrimSpace(raw)
	// Onyx accepts the member configuration even when negotiation is
	// globally disabled. The preview reports this state separately.
	if strings.HasPrefix(want, "(config interface ethernet ") && strings.HasPrefix(command, "channel-group ") {
		reply = strings.TrimSuffix(reply, "\nPlease note that LACP is disabled in the switch. You might want to enable it")
	}
	if strings.ReplaceAll(mode, " ", "") != strings.ReplaceAll(want, " ", "") || (reply != "" && reply != command) {
		return configReplyError(command, reply)
	}
	return nil
}

// ConfigHelp ends an interactive session with a context help request.
// Never submit the partial command or reuse the terminal with it pending.
func (cli *CLI) ConfigHelp(prefix string) (io.Reader, error) {
	if strings.ContainsAny(prefix, "\r\n?") {
		return nil, errors.New("invalid CLI help prefix")
	}
	if _, err := io.WriteString(cli.in, "configure terminal\n"); err != nil {
		return nil, err
	}
	_, mode, err := cli.Read()
	if err != nil || !strings.HasPrefix(mode, "(config)") {
		return nil, errors.New("configuration help unavailable")
	}
	in := cli.in
	cli.in = io.Discard
	if _, err := io.WriteString(in, prefix+" ?"); err != nil {
		return nil, err
	}
	return io.LimitReader(cli.out, 8192), nil
}

func ConnectSwitch(ctx context.Context, address string, config *ssh.ClientConfig) (*CLI, func(), error) {
	in, out, closeStream, err := OpenSwitchTerminal(ctx, address, config)
	if err != nil {
		return nil, nil, err
	}
	return &CLI{in: in, out: out}, closeStream, nil
}

// OpenSwitchTerminal shares host verification and authentication across
// privileged CLI and Comware user-view prompt formats.
func OpenSwitchTerminal(ctx context.Context, address string, config *ssh.ClientConfig) (io.Writer, io.Reader, func(), error) {
	if config != nil {
		conn, in, out, err := SSHStream(ctx, address, config, "")
		if err != nil {
			return nil, nil, nil, err
		}
		stop := context.AfterFunc(ctx, func() { conn.Close() })
		return in, out, func() { stop(); conn.Close() }, nil
	}
	in, out, closeStream, err := aliasStream(ctx, address, "", true)
	if err != nil {
		return nil, nil, nil, err
	}
	return in, out, closeStream, nil
}

type ReadMode int

const (
	Full ReadMode = iota
	Sample
	ReadQoS
)

// OpenSwitchSampler reuses the same terminal until its owner cancels ctx.
func OpenSwitchSampler(ctx context.Context, address string, config *ssh.ClientConfig, collect func(*CLI, string, ReadMode) (model.Snapshot, error)) (func() (model.Snapshot, error), error) {
	cli, closeCLI, err := ConnectSwitch(ctx, address, config)
	if err != nil {
		return nil, err
	}
	context.AfterFunc(ctx, closeCLI)
	return func() (model.Snapshot, error) { return collect(cli, address, Sample) }, nil
}
