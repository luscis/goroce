package driver

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
)

// OpenInterfaceSampler binds one read-only SSH session to ctx. The owner
// serializes reads and cancels ctx on timeout, protocol error or shutdown.
func OpenInterfaceSampler(ctx context.Context, d Driver) (func() (Snapshot, error), error) {
	switch dev := d.(type) {
	case nxos:
		cli, closeCLI, err := connectSwitch(ctx, dev.address, dev.config)
		if err != nil {
			return nil, err
		}
		context.AfterFunc(ctx, closeCLI)
		return func() (Snapshot, error) { return cli.collectNXOS(dev.address, switchSample) }, nil
	case onyx:
		cli, closeCLI, err := connectSwitch(ctx, dev.address, dev.config)
		if err != nil {
			return nil, err
		}
		context.AfterFunc(ctx, closeCLI)
		return func() (Snapshot, error) { return cli.collectOnyx(dev.address, switchSample) }, nil
	case fakeNOS:
		session, err := dev.connect(ctx)
		if err != nil {
			return nil, err
		}
		context.AfterFunc(ctx, func() { session.Close() })
		return func() (Snapshot, error) { return dev.readSession(session) }, nil
	case device:
		if dev.mode != "linux-local" {
			return dev.openSampler(ctx)
		}
	}
	return func() (Snapshot, error) { return SampleInterfaces(ctx, d) }, nil
}

// The peer reads only fixed verbs. Never pass request data to a shell.
// Run each collector with closed stdin so it cannot consume the next request.
func samplingCommand(mode string) string {
	command := pythonCommand("interfaces_only = True\n" + linuxInventory)
	if mode == "sonic-ssh" {
		command = "show interfaces counters"
	}
	branches := "sample) " + command + " </dev/null ;;"
	if mode == "linux-ssh" {
		branches += "\nprobe) goroce probe -count 1 </dev/null ;;"
	}
	return `while IFS= read -r request; do
case "$request" in
` + branches + `
*) exit 1 ;;
esac
printf '\n__GOROCE_END__%d\n' "$?"
done`
}

func (d device) openSampler(ctx context.Context) (func() (Snapshot, error), error) {
	command := samplingCommand(d.mode)
	var in io.Writer
	var out io.Reader
	if d.config != nil {
		conn, w, r, err := sshStream(ctx, d.address, d.config, command)
		if err != nil {
			return nil, err
		}
		context.AfterFunc(ctx, func() { conn.Close() })
		in, out = w, r
	} else {
		w, r, closeStream, err := aliasStream(ctx, d.target, command)
		if err != nil {
			return nil, err
		}
		context.AfterFunc(ctx, closeStream)
		in, out = w, r
	}
	reader := bufio.NewReader(out)
	// Reuse the one-shot parsers, including the legacy linux-ssh probe fallback.
	d.ssh = func(_ context.Context, _, cmd string) ([]byte, error) {
		verb := "sample\n"
		if cmd == "goroce probe -count 1" {
			verb = "probe\n"
		}
		if _, err := io.WriteString(in, verb); err != nil {
			return nil, err
		}
		return readSample(reader)
	}
	return func() (Snapshot, error) { return d.snapshot(ctx, true) }, nil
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
			if !bytes.Equal(line, []byte("__GOROCE_END__0\n")) {
				return nil, errors.New("remote collector failed")
			}
			return result.Bytes(), nil
		}
		result.Write(line)
	}
	return nil, errors.New("SSH output exceeds 8 MiB")
}
