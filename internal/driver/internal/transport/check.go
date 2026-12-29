package transport

import (
	"context"
	"regexp"
	"strings"

	"github.com/luscis/goroce/internal/driver/model"
	"golang.org/x/crypto/ssh"
)

var cliFailure = regexp.MustCompile(`(?im)^\s*(?:%\s*(?:invalid|error|incomplete|ambiguous|unrecognized|authorization|access|permission|unknown|failed|not allowed)|error:|permission denied|access denied|you may not be authorized)`)

// RunChecks receives only driver-built commands. Preserve partial output on
// transport errors, but never attempt another command on a lost terminal.
func RunChecks(commands []string, run func(string) (string, error)) []model.CommandResult {
	var out []model.CommandResult
	left := 8 << 20
	for _, cmd := range commands {
		raw, err := run(cmd)
		raw = strings.TrimSpace(strings.TrimPrefix(raw, cmd+"\n"))
		failed := err != nil || cliFailure.MatchString(raw)
		if len(raw) > left {
			out = append(out, model.CommandResult{Command: cmd, Output: raw[:left] + "\n[output limit reached]", Failed: true})
			break
		}
		left -= len(raw)
		if err != nil && raw == "" {
			raw = "Command failed or timed out"
		}
		out = append(out, model.CommandResult{Command: cmd, Output: raw, Failed: failed})
		if err != nil {
			break
		}
	}
	return out
}

func CheckSwitch(ctx context.Context, address string, config *ssh.ClientConfig, start func(*CLI) error, commands []string) ([]model.CommandResult, error) {
	cli, closeCLI, err := ConnectSwitch(ctx, address, config)
	if err != nil {
		return nil, err
	}
	defer closeCLI()
	if err := start(cli); err != nil {
		return nil, err
	}
	return RunChecks(commands, cli.Run), nil
}
