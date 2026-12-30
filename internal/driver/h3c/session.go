package h3c

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

var userPrompt = regexp.MustCompile(`^<[A-Za-z0-9_.-]{1,128}>$`)
var escape = regexp.MustCompile("\x1b" + `\[[0-9;?]*[a-zA-Z~]`)

// Only the initial login banner may establish the hostname. Every subsequent
// command must end at its expected view on the same switch.
func (s *session) receive(want string) (string, error) {
	var text strings.Builder
	buf := make([]byte, 8192)
	for text.Len() < 8<<20 {
		n, err := s.out.Read(buf)
		chunk := buf[:n]
		if bytes.IndexByte(chunk, 0) >= 0 {
			chunk = bytes.ReplaceAll(chunk, []byte{0}, nil)
		}
		text.Write(chunk)
		raw := text.String()
		start := strings.LastIndexByte(raw, '\n') + 1
		line := strings.TrimSpace(escape.ReplaceAllString(raw[start:], ""))
		if want == "" && userPrompt.MatchString(line) {
			s.prompt = line
			return "", nil
		}
		if want != "" && line == want {
			return strings.ReplaceAll(escape.ReplaceAllString(raw[:start], ""), "\r", ""), nil
		}
		if strings.HasSuffix(strings.ToLower(line), "[y/n]") || strings.HasSuffix(strings.ToLower(line), "(y/n)") || strings.HasSuffix(strings.ToLower(line), "password:") {
			return "", errors.New("Comware 需要交互确认，已停止")
		}
		if err != nil {
			return "", fmt.Errorf("Comware 未返回预期提示符: %w", err)
		}
	}
	return "", errors.New("Comware 返回内容过长")
}

func (s *session) command(line, want string) (string, error) {
	if strings.ContainsAny(line, "\r\n?") {
		return "", errors.New("无效命令")
	}
	if _, err := io.WriteString(s.in, line+"\n"); err != nil {
		return "", err
	}
	return s.receive(want)
}

func (s *session) configure(commands []string) error {
	host := strings.Trim(s.prompt, "<>")
	system := "[" + host + "]"
	want := system
	for _, cmd := range append(append([]string{"system-view"}, commands...), "return") {
		if name, ok := strings.CutPrefix(cmd, "interface "); ok {
			want = "[" + host + "-" + name + "]"
		}
		if cmd == "quit" {
			want = system
		}
		if cmd == "return" {
			want = s.prompt
		}
		reply, err := s.command(cmd, want)
		if err != nil {
			return fmt.Errorf("无法确认 %s，已停止，请重新回读", cmd)
		}
		for _, line := range strings.Split(reply, "\n") {
			line = strings.TrimSpace(line)
			if line != "" && line != cmd && !(cmd == "system-view" && strings.HasPrefix(line, "System View: return to User View")) {
				return fmt.Errorf("设备未确认 %s，部分配置可能已生效，请回读核对", cmd)
			}
		}
	}
	return nil
}
