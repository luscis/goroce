package driver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"golang.org/x/crypto/ssh"
)

type switchCLI struct {
	in       io.Writer
	out      io.Reader
	hostname string
}

var switchPrompt = regexp.MustCompile(`^([A-Za-z0-9_.-]+)(?:\s*\[[^\]\r\n]+\])?\s*([>#])$`)
var switchEscape = regexp.MustCompile("\x1b" + `\[[0-9;?]*[a-zA-Z~]`)

func (cli *switchCLI) read() (string, string, error) {
	var text strings.Builder
	buf := make([]byte, 8192)
	for text.Len() < 8<<20 {
		n, err := cli.out.Read(buf)
		text.Write(buf[:n])
		s := text.String()
		last := strings.LastIndexByte(s, '\n') + 1
		tail := strings.TrimSpace(switchEscape.ReplaceAllString(s[last:], ""))
		if match := switchPrompt.FindStringSubmatch(tail); match != nil && (cli.hostname == "" || cli.hostname == match[1]) {
			cli.hostname = match[1]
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

func (cli *switchCLI) run(command string) (string, error) {
	if _, err := io.WriteString(cli.in, command+"\n"); err != nil {
		return "", err
	}
	raw, mode, err := cli.read()
	if err != nil {
		return "", fmt.Errorf("%s: %w", command, err)
	}
	if mode != "#" {
		return "", errors.New("switch privileged mode unavailable")
	}
	return raw, nil
}

func connectSwitch(ctx context.Context, address string, config *ssh.ClientConfig) (*switchCLI, func(), error) {
	if config != nil {
		conn, in, out, err := sshStream(ctx, address, config, "")
		if err != nil {
			return nil, nil, err
		}
		stop := context.AfterFunc(ctx, func() { conn.Close() })
		return &switchCLI{in: in, out: out}, func() { stop(); conn.Close() }, nil
	}
	in, out, closeStream, err := aliasStream(ctx, address, "")
	if err != nil {
		return nil, nil, err
	}
	return &switchCLI{in: in, out: out}, closeStream, nil
}

type switchReadMode int

const (
	switchFull switchReadMode = iota
	switchSample
	switchReadQoS
)
