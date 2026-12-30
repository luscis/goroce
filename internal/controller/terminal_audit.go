package controller

import (
	"bytes"
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"
)

// A terminal transports bytes, not structured commands. Keep a bounded tail
// of remote output to recognize prompts and edited input. Never persist the transcript.
type cliRecorder struct {
	sync.Mutex
	tail                     []byte
	line                     []byte
	prompt                   string
	useEcho, echoReady       bool
	loginPrompt              bool
	editing, hidden, afterCR bool
}

const hiddenCLI = "[redacted]"
const maxCLI = 2048

var (
	cliEscape = regexp.MustCompile("\x1b" + `(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\))`)
	cliLogin  = regexp.MustCompile(`(?i)(?:user ?name|login|password|用户名|密码)[:：]\s*$`)
	cliPrompt = regexp.MustCompile(`^(?:[^\r\n]*[#$>%❯]|\[[^\[\]\r\n]+\])\s*$`)
	cliSecret = regexp.MustCompile(`(?i)pass(word|phrase|wd|code)?|secret|token|credential|private[ _-]?key|api[ _-]?key|authorization|bearer|community|cipher|authentication|otp\b|verification code|pin\b|口令|密码|密钥|验证码|://[^/\s]+@|(?:^|\s)-(?:p|u|(?-i:H))\S*|\bgr(?:_|1\.[0-9]+\.)[A-Za-z0-9_-]{20,}`)
)

func (c *cliRecorder) output(data []byte) {
	c.Lock()
	defer c.Unlock()
	if j := bytes.LastIndexAny(data, "\r\n"); j >= 0 {
		c.tail = c.tail[:0]
		if !c.editing {
			c.hidden = false
		}
		data = data[j+1:]
	}
	if len(c.tail)+len(data) > maxCLI {
		c.tail = nil
		c.hidden = true
		return
	}
	c.tail = append(c.tail, data...)
	if c.useEcho {
		c.echoReady = true
	}
}

func (c *cliRecorder) visibleLine() string {
	// Comware sometimes places NUL padding before or after a prompt.
	return strings.ReplaceAll(cliEscape.ReplaceAllString(string(c.tail), ""), "\x00", "")
}

// Completion and history are evaluated on the device. Resume tracking local
// edits from its echo so a suffix pasted together with Enter isn't lost.
func (c *cliRecorder) resumeEcho() {
	echo, ok := strings.CutPrefix(c.visibleLine(), c.prompt)
	if !c.echoReady || !ok || strings.TrimSpace(echo) == "" ||
		strings.IndexFunc(echo, func(r rune) bool { return r < 32 || r == 127 }) >= 0 {
		c.hidden = true
	} else {
		c.line = []byte(echo)
	}
	c.useEcho = false
}

func (c *cliRecorder) submission() string {
	if c.useEcho {
		c.resumeEcho()
	}
	if c.hidden {
		return hiddenCLI
	}
	line := strings.TrimSpace(string(c.line))
	if !utf8.ValidString(line) || cliSecret.MatchString(line) {
		return hiddenCLI
	}
	return line
}

func (c *cliRecorder) input(data []byte) []string {
	c.Lock()
	defer c.Unlock()
	// xterm sends a bracketed paste as one data event. Strip only its
	// framing for audit. The original bytes still reach the remote PTY.
	if bytes.HasPrefix(data, []byte("\x1b[200~")) && bytes.HasSuffix(data, []byte("\x1b[201~")) {
		data = data[6 : len(data)-6]
	}
	var submitted []string
	for _, b := range data {
		cr := c.afterCR
		c.afterCR = b == '\r'
		if b == '\n' && cr {
			continue
		}
		switch b {
		case '\r', '\n':
			if c.editing && !c.loginPrompt {
				if line := c.submission(); line != "" {
					submitted = append(submitted, line)
				}
			}
			// Require a fresh remote prompt before recording another line.
			c.tail = nil
			c.line = nil
			c.editing, c.hidden, c.useEcho = false, false, false
		case 3: // Ctrl-C cancels an unfinished command.
			c.line = nil
			c.tail = nil
			c.editing, c.hidden, c.useEcho = false, false, false
		default:
			if !c.editing {
				c.prompt = c.visibleLine()
				c.loginPrompt = cliLogin.MatchString(c.prompt)
				c.hidden = c.hidden || !cliPrompt.MatchString(c.prompt) || cliSecret.MatchString(c.prompt)
				c.editing = true
			}
			if c.hidden {
				continue
			}
			if b == '\t' || b == 27 || b == 16 || b == 14 { // Tab, escape sequence, Ctrl-P/N
				// A second history key replaces the first selection. Wait for
				// the new echo before interpreting any more printable input.
				c.useEcho, c.echoReady = true, false
				c.line = nil
				continue
			}
			if c.useEcho && c.echoReady {
				c.resumeEcho()
			}
			if c.hidden || c.useEcho {
				continue
			}
			switch {
			case b == 8 || b == 127:
				_, n := utf8.DecodeLastRune(c.line)
				c.line = c.line[:len(c.line)-n]
			case b == 21: // Ctrl-U
				c.line = c.line[:0]
			case b < 32 || len(c.line) >= maxCLI:
				c.hidden = true
				c.line = nil
			default:
				c.line = append(c.line, b)
			}
		}
	}
	return submitted
}
