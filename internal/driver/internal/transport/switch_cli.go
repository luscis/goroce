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
	in       io.Writer
	out      io.Reader
	Hostname string
}

var switchPrompt = regexp.MustCompile(`^([A-Za-z0-9_.-]+)(?:\s*\[[^\]\r\n]+\])?\s*([>#])$`)
var switchEscape = regexp.MustCompile("\x1b" + `\[[0-9;?]*[a-zA-Z~]`)

func (cli *CLI) Read() (string, string, error) {
	var text strings.Builder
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
		if strings.HasSuffix(strings.ToLower(tail), "password:") {
			return "", "", errors.New("switch enable requires a separate password")
		}
		if strings.HasSuffix(strings.ToLower(tail), "--more--") {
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
	if _, err := io.WriteString(cli.in, command+"\n"); err != nil {
		return "", err
	}
	raw, mode, err := cli.Read()
	if err != nil {
		return "", fmt.Errorf("%s: %w", command, err)
	}
	if mode != "#" {
		return "", errors.New("switch privileged mode unavailable")
	}
	return raw, nil
}

func ConnectSwitch(ctx context.Context, address string, config *ssh.ClientConfig) (*CLI, func(), error) {
	if config != nil {
		conn, in, out, err := SSHStream(ctx, address, config, "")
		if err != nil {
			return nil, nil, err
		}
		stop := context.AfterFunc(ctx, func() { conn.Close() })
		return &CLI{in: in, out: out}, func() { stop(); conn.Close() }, nil
	}
	in, out, closeStream, err := aliasStream(ctx, address, "")
	if err != nil {
		return nil, nil, err
	}
	return &CLI{in: in, out: out}, closeStream, nil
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
