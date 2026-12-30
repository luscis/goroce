package controller

import (
	"bytes"
	"context"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// A terminal transports bytes, not structured commands. Keep a bounded tail
// of remote output to recognize prompts and edited input. Never persist the transcript.
type cliRecorder struct {
	sync.Mutex
	tail                     []byte
	line                     []byte
	prompt                   string
	pastePrefix              []byte
	pasting                  bool
	useEcho, echoReady       bool
	searching                bool
	echoChanged              chan struct{}
	loginPrompt              bool
	editing, hidden, afterCR bool
}

const hiddenCLI = "[redacted]"
const maxCLI = 2048

var (
	cliEscape = regexp.MustCompile("\x1b" + `(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\))`)
	cliLogin  = regexp.MustCompile(`(?i)(?:user ?name|login|password|用户名|密码)[:：]\s*$`)
	cliEdit   = regexp.MustCompile("^\x1b\\[([0-9]*)([@P])")
	cliPrompt = regexp.MustCompile(`^(?:[^\r\n]*[#$>%❯]|\[[^\[\]\r\n]+\])\s*$`)
	cliSecret = regexp.MustCompile(`(?i)pass(word|phrase|wd|code)?|secret|token|credential|private[ _-]?key|api[ _-]?key|authorization|bearer|community|cipher|authentication|otp\b|verification code|pin\b|口令|密码|密钥|验证码|://[^/\s]+@|(?:^|\s)-(?:p|u|(?-i:H))\S*|\bgr(?:_|1\.[0-9]+\.)[A-Za-z0-9_-]{20,}`)
)

func (c *cliRecorder) output(data []byte) {
	c.Lock()
	defer c.Unlock()
	breaks, limit := "\r\n", maxCLI
	if c.searching {
		// Readline repaints the search prompt with CR, leaving the suffix
		// of the selected command on screen. Bound the redraw history too.
		breaks, limit = "\n", 8*maxCLI
	}
	if j := bytes.LastIndexAny(data, breaks); j >= 0 {
		c.tail = c.tail[:0]
		if !c.editing {
			c.hidden = false
		}
		data = data[j+1:]
	}
	if len(c.tail)+len(data) > limit {
		c.tail = nil
		c.hidden = true
		return
	}
	c.tail = append(c.tail, data...)
	if c.useEcho {
		c.echoReady = true
		if c.echoChanged != nil {
			select {
			case c.echoChanged <- struct{}{}:
			default:
			}
		}
	}
}

func (c *cliRecorder) needsEcho(prefix []byte) bool {
	c.Lock()
	defer c.Unlock()
	return c.useEcho || bytes.ContainsAny(prefix, "\x1b\x10\x0e\x12\t")
}

// Enter can outrun the SSH echo. Wait only for device-edited lines, with a
// short quiet period for split redraws and a hard deadline for silent peers.
func (c *cliRecorder) waitEcho(ctx context.Context) {
	c.Lock()
	if !c.useEcho || c.hidden {
		c.Unlock()
		return
	}
	changed := make(chan struct{}, 1)
	c.echoChanged = changed
	if c.echoReady {
		changed <- struct{}{}
	}
	c.Unlock()
	defer func() {
		c.Lock()
		c.echoChanged = nil
		c.Unlock()
	}()
	limit := time.NewTimer(300 * time.Millisecond)
	defer limit.Stop()
	var quiet <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-limit.C:
			return
		case <-quiet:
			return
		case <-changed:
			quiet = time.After(15 * time.Millisecond)
		}
	}
}

func (c *cliRecorder) visibleLine() string {
	// Remove OSC sequences before their terminating bells. Standalone bells
	// (e.g. ambiguous completion) and Comware NUL padding occupy no columns.
	line := cliEscape.ReplaceAllStringFunc(string(c.tail), func(seq string) string {
		if c.useEcho && strings.HasPrefix(seq, "\x1b[") {
			switch {
			case seq == "\x1b[0K":
				return "\x1b[K"
			case strings.HasSuffix(seq, "m"), strings.HasPrefix(seq, "\x1b[?"):
				return ""
			default:
				// Preserve erase-to-end and reject unsupported cursor edits.
				return seq
			}
		}
		return ""
	})
	return strings.ReplaceAll(strings.ReplaceAll(line, "\x00", ""), "\a", "")
}

// Readline can recall a command by backing up over only the changed suffix.
// A backspace moves the cursor, it doesn't erase the old characters. Only
// accept a complete redraw with a known cursor position at the end.
func cliRedraw(echo string, search bool) (string, bool) {
	if !strings.ContainsAny(echo, "\b\x1b\r") {
		return echo, len(echo) <= maxCLI && strings.IndexFunc(echo, func(r rune) bool { return r < 32 || r == 127 }) < 0
	}
	line := make([]byte, 0, len(echo))
	pos := 0
	for len(echo) > 0 {
		switch {
		case echo[0] == '\r':
			pos = 0
		case echo[0] == '\b':
			if pos == 0 {
				return "", false
			}
			pos--
		case strings.HasPrefix(echo, "\x1b[K"):
			line = line[:pos]
			echo = echo[3:]
			continue
		case echo[0] == 27:
			edit := cliEdit.FindStringSubmatch(echo)
			if edit == nil {
				return "", false
			}
			n := 1
			if edit[1] != "" {
				var err error
				n, err = strconv.Atoi(edit[1])
				if err != nil || n < 1 || n > maxCLI {
					return "", false
				}
			}
			if edit[2] == "@" { // Insert blank cells at the cursor.
				if len(line)+n > maxCLI {
					return "", false
				}
				line = append(line, make([]byte, n)...)
				copy(line[pos+n:], line[pos:])
				for i := pos; i < pos+n; i++ {
					line[i] = ' '
				}
			} else {
				if pos+n > len(line) {
					return "", false
				}
				line = append(line[:pos], line[pos+n:]...)
			}
			echo = echo[len(edit[0]):]
			continue
		case echo[0] < 32 || echo[0] >= 127:
			// Unknown control or display width.
			return "", false
		case pos == len(line):
			if pos == maxCLI {
				return "", false
			}
			line = append(line, echo[0])
			pos++
		default:
			line[pos] = echo[0]
			pos++
		}
		echo = echo[1:]
	}
	return string(line), search || pos == len(line)
}

// Ctrl-R places the cursor on the match, not necessarily at end of line.
// Accept only a successful Readline search or a return to our shell prompt.
func (c *cliRecorder) searchMatch() (string, bool) {
	screen, ok := cliRedraw(c.visibleLine(), true)
	if !ok {
		return "", false
	}
	if line, found := strings.CutPrefix(screen, c.prompt); found {
		return line, true
	}
	match, found := strings.CutPrefix(screen, "(reverse-i-search)\x60")
	query, line, split := strings.Cut(match, "': ")
	return line, found && split && query != "" && strings.Contains(line, query) && !strings.Contains(line, "': ")
}

// Completion and history are evaluated on the device. Resume tracking local
// edits from its echo so a suffix pasted together with Enter isn't lost.
func (c *cliRecorder) resumeEcho() {
	echo, ok := strings.CutPrefix(c.visibleLine(), c.prompt)
	line, complete := cliRedraw(echo, false)
	if !c.echoReady || !ok || !complete || strings.TrimSpace(line) == "" {
		c.hidden = true
	} else {
		c.line = []byte(line)
	}
	c.useEcho = false
}

func (c *cliRecorder) submission() string {
	if c.searching {
		line, ok := c.searchMatch()
		if !c.echoReady || !ok {
			return hiddenCLI
		}
		c.line = []byte(line)
	} else if c.useEcho {
		c.resumeEcho()
	}
	if c.hidden {
		return hiddenCLI
	}
	line := strings.TrimSpace(string(c.line))
	if len(c.line) > maxCLI || !utf8.ValidString(line) || cliSecret.MatchString(line) {
		return hiddenCLI
	}
	return line
}

func (c *cliRecorder) input(data []byte) []string {
	c.Lock()
	defer c.Unlock()
	// Ignore bracketed-paste framing only for audit. Markers can span
	// frames or share a frame with Enter. Never modify the forwarded data.
	if len(c.pastePrefix) != 0 {
		data = append(c.pastePrefix, data...)
		c.pastePrefix = nil
	}
	var submitted []string
	for len(data) > 0 {
		if data[0] == 27 {
			marker := []byte("\x1b[200~")
			if c.pasting {
				marker = []byte("\x1b[201~")
			}
			if bytes.HasPrefix(data, marker) {
				c.pasting = !c.pasting
				data = data[len(marker):]
				continue
			}
			if bytes.HasPrefix(marker, data) {
				c.pastePrefix = bytes.Clone(data)
				break
			}
		}
		b := data[0]
		data = data[1:]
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
			c.editing, c.hidden, c.useEcho, c.searching = false, false, false, false
		case 3: // Ctrl-C cancels an unfinished command.
			c.line = nil
			c.tail = nil
			c.editing, c.hidden, c.useEcho, c.searching = false, false, false, false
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
			if b == 18 || c.searching { // Ctrl-R and its search keys
				c.line = nil
				if b == 7 { // Ctrl-G aborts the search.
					c.tail = nil
					c.editing, c.searching, c.useEcho = false, false, false
					continue
				}
				c.searching, c.useEcho, c.echoReady = true, true, false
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
