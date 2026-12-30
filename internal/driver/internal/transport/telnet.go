package transport

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"regexp"
	"strings"
	"time"
)

// Filter negotiation even when control sequences split a prompt.
type Telnet struct {
	net.Conn
	reader *bufio.Reader
}

func DialTelnet(ctx context.Context, address string) (*Telnet, error) {
	t, err := dialTelnet(ctx, address)
	if err == nil {
		context.AfterFunc(ctx, func() { t.Close() })
	}
	return t, err
}

func dialTelnet(ctx context.Context, address string) (*Telnet, error) {
	conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	return &Telnet{conn, bufio.NewReader(conn)}, nil
}

var loginPrompt = regexp.MustCompile(`(?i)^(?:(?:[a-z0-9_.-]+\s+)?login|user\s*name|user|password)\s*:$`)

func (l *telnetLogin) connect(ctx context.Context, address string) (net.Conn, io.Writer, io.Reader, error) {
	t, err := dialTelnet(ctx, address)
	if err != nil {
		return nil, nil, nil, err
	}
	stop := context.AfterFunc(ctx, func() { t.Close() })
	defer stop()
	reader := bufio.NewReader(t)
	if err = t.SetDeadline(time.Now().Add(12 * time.Second)); err == nil {
		err = l.login(t, reader)
	}
	if err == nil {
		err = t.SetDeadline(time.Time{})
	}
	if err != nil {
		t.Close()
		return nil, nil, nil, err
	}
	return t.Conn, t, reader, nil
}

// Send each credential once, only after the corresponding prompt.
// Leave the device prompt to the driver's own terminal parser.
func (l *telnetLogin) login(w io.Writer, r *bufio.Reader) error {
	for i, value := range []string{l.user, l.password} {
		var prompt string
		_, _, err := ReadUntil(r, func(b []byte) bool {
			if b[len(b)-1] != ':' || len(b) > 256 {
				return false
			}
			prompt = strings.TrimSpace(switchEscape.ReplaceAllString(string(b), ""))
			return loginPrompt.MatchString(prompt)
		})
		if err != nil {
			return err
		}
		password := strings.HasPrefix(strings.ToLower(prompt), "password")
		if password != (i == 1) {
			return errors.New("Telnet login failed")
		}
		if _, err := io.WriteString(w, value+"\n"); err != nil {
			return err
		}
	}
	return nil
}

// The CLI writes LF-terminated commands and raw pager keystrokes.
func (t *Telnet) Write(p []byte) (int, error) {
	s := strings.ReplaceAll(string(p), "\xff", "\xff\xff")
	if _, err := io.WriteString(t.Conn, strings.ReplaceAll(s, "\n", "\r\n")); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (t *Telnet) Read(p []byte) (int, error) {
	for i := range p {
		// Return a complete prompt without waiting for more bytes, even
		// when the following negotiation is still in flight.
		if i > 0 {
			if t.reader.Buffered() == 0 {
				return i, nil
			}
			if b, _ := t.reader.Peek(1); b[0] == 255 {
				return i, nil
			}
		}
		b, err := t.readByte()
		if err != nil {
			return i, err
		}
		p[i] = b
	}
	return len(p), nil
}

func (t *Telnet) readByte() (byte, error) {
	const (
		iac             = 255
		do              = 253
		dont            = 254
		will            = 251
		wont            = 252
		sb              = 250
		se              = 240
		echo            = 1
		suppressGoAhead = 3
	)
	for {
		b, err := t.reader.ReadByte()
		if err != nil || b != iac {
			return b, err
		}
		cmd, err := t.reader.ReadByte()
		if err != nil || cmd == iac {
			return cmd, err
		}
		switch cmd {
		case sb:
			// No client options with subnegotiation are advertised.
			for {
				b, err = t.reader.ReadByte()
				if err != nil {
					return 0, err
				}
				if b == iac {
					b, err = t.reader.ReadByte()
					if err != nil {
						return 0, err
					}
					if b == se {
						break
					}
				}
			}
		case do, dont, will, wont:
			opt, err := t.reader.ReadByte()
			if err != nil {
				return 0, err
			}
			var reply byte
			switch cmd {
			case will:
				reply = dont
				if opt == echo || opt == suppressGoAhead {
					reply = do
				}
			case do:
				reply = wont
				if opt == suppressGoAhead {
					reply = will
				}
			default:
				continue
			}
			if _, err = t.Conn.Write([]byte{iac, reply, opt}); err != nil {
				return 0, err
			}
		}
	}
}

// ReadUntil matches the last (unterminated) line. Never include a transcript
// in errors because the peer might echo login details.
func ReadUntil(r *bufio.Reader, match func([]byte) bool) (string, string, error) {
	data := make([]byte, 0, 1024)
	start := 0
	for len(data) < 2<<20 {
		b, err := r.ReadByte()
		if err != nil {
			return "", "", err
		}
		if b == '\r' || b == 0 {
			continue
		}
		data = append(data, b)
		if b == '\n' {
			start = len(data)
			continue
		}
		if match(data[start:]) {
			return string(data[:start]), string(data[start:]), nil
		}
	}
	return "", "", errors.New("terminal response too large")
}

// SONiC provides a POSIX shell. Frame each fixed command so that login
// banners, terminal echo and the next prompt stay out of JSON and tables.
func (l *telnetLogin) openShell(ctx context.Context, address, command string) (func() ([]byte, error), error) {
	conn, w, out, err := l.connect(ctx, address)
	if err != nil {
		return nil, err
	}
	context.AfterFunc(ctx, func() { conn.Close() })
	r := bufio.NewReader(out)
	return func() ([]byte, error) {
		_, prompt, err := ReadUntil(r, func(b []byte) bool {
			last := b[len(b)-1]
			return last == '$' || last == '#' || last == ':' && loginPrompt.Match(b)
		})
		if err != nil {
			return nil, err
		}
		if strings.HasSuffix(prompt, ":") {
			return nil, errors.New("Telnet login failed")
		}
		line := `printf '\n__GOROCE_BEGIN__\n'; ( ` + command + ` ) </dev/null; printf '\n__GOROCE_END__%d\n' "$?"`
		if _, err := io.WriteString(w, line+"\n"); err != nil {
			return nil, err
		}
		for total := 0; total < 2<<20; {
			part, err := r.ReadSlice('\n')
			total += len(part)
			if err != nil && err != bufio.ErrBufferFull {
				return nil, err
			}
			if bytes.Equal(bytes.TrimSpace(part), []byte("__GOROCE_BEGIN__")) {
				data, err := readSample(r)
				if err != nil {
					return nil, err
				}
				data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
				return bytes.TrimSuffix(data, []byte("\n")), nil
			}
		}
		return nil, errors.New("missing Telnet command marker")
	}, nil
}
