package transport

import (
	"bufio"
	"context"
	"errors"
	"net"
	"strings"
	"time"
)

// Telnet is only used for explicit plaintext connections. Filter negotiation
// even when a control sequence is split between reads or embedded in a prompt.
type Telnet struct {
	net.Conn
	reader *bufio.Reader
}

func DialTelnet(ctx context.Context, address string) (*Telnet, error) {
	conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	context.AfterFunc(ctx, func() { conn.Close() })
	return &Telnet{conn, bufio.NewReader(conn)}, nil
}

func (t *Telnet) WriteLine(line string) error {
	_, err := t.Write([]byte(strings.ReplaceAll(line, "\xff", "\xff\xff") + "\r\n"))
	return err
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
			if _, err = t.Write([]byte{iac, reply, opt}); err != nil {
				return 0, err
			}
		}
	}
}

// ReadUntil matches the last (unterminated) line. Never include a transcript
// in errors because the peer might echo login details.
func (t *Telnet) ReadUntil(match func([]byte) bool) (string, string, error) {
	data := make([]byte, 0, 1024)
	start := 0
	for len(data) < 2<<20 {
		b, err := t.readByte()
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
	return "", "", errors.New("Telnet response too large")
}
