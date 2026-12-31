package transport

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
)

// The peer accepts only a fixed sample request. Never pass request data to a shell.
// Run each collector with closed stdin so it cannot consume the next request.
func SamplingCommand(command string) string {
	return `while IFS= read -r request; do
[ "$request" = sample ] || exit 1
` + command + ` </dev/null
printf '\n__GOROCE_END__%d\n' "$?"
done`
}

func (d Shell) OpenSampler(ctx context.Context, collector string) (func() ([]byte, error), error) {
	if d.telnet != nil {
		return d.telnet.openShell(ctx, d.Address, collector)
	}
	return d.OpenFramedSampler(ctx, SamplingCommand(collector))
}

// OpenFramedSampler exchanges fixed sample requests with a persistent collector.
func (d Shell) OpenFramedSampler(ctx context.Context, command string) (func() ([]byte, error), error) {
	var in io.Writer
	var out io.Reader
	if d.Config != nil {
		conn, w, r, err := SSHStream(ctx, d.Address, d.Config, command)
		if err != nil {
			return nil, err
		}
		context.AfterFunc(ctx, func() { conn.Close() })
		in, out = w, r
	} else {
		w, r, closeStream, err := d.openSSH.aliasStream(ctx, d.Target, command, d.publicKeyOnly)
		if err != nil {
			return nil, err
		}
		context.AfterFunc(ctx, closeStream)
		in, out = w, r
	}
	reader := bufio.NewReader(out)
	return func() ([]byte, error) {
		if _, err := io.WriteString(in, "sample\n"); err != nil {
			return nil, err
		}
		return readSample(reader)
	}, nil
}

func readSample(r *bufio.Reader) ([]byte, error) {
	var result bytes.Buffer
	for result.Len() <= 8<<20 {
		line, err := r.ReadSlice('\n')
		if err == bufio.ErrBufferFull {
			result.Write(line)
			continue
		}
		if err != nil {
			return nil, err
		}
		if bytes.HasPrefix(line, []byte("__GOROCE_END__")) {
			if !bytes.Equal(line, []byte("__GOROCE_END__0\n")) && !bytes.Equal(line, []byte("__GOROCE_END__0\r\n")) {
				return nil, errors.New("remote collector failed")
			}
			return result.Bytes(), nil
		}
		result.Write(line)
	}
	return nil, errors.New("collector output exceeds 8 MiB")
}
