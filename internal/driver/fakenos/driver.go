package fakenos

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/luscis/goroce/internal/driver/internal/ethernet"
	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/model"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

type fakeNOS struct {
	addr   string
	config transport.SwitchConfig
}

func New(address string, config transport.SwitchConfig) model.Driver { return fakeNOS{address, config} }

func (f fakeNOS) OpenInterfaceSampler(ctx context.Context) (func() (model.Snapshot, error), error) {
	session, err := f.connect(ctx)
	if err != nil {
		return nil, err
	}
	context.AfterFunc(ctx, func() { session.Close() })
	return func() (model.Snapshot, error) { return f.readSession(session) }, nil
}

func Open(addr string) (model.Driver, error) {
	host, port, err := net.SplitHostPort(addr)
	n, e := strconv.Atoi(port)
	if err != nil || host == "" || e != nil || n < 1 || n > 65535 {
		return nil, fmt.Errorf("FakeNOS needs host:port")
	}
	user, password, known := os.Getenv("GOROCE_FAKENOS_USER"), os.Getenv("GOROCE_FAKENOS_PASSWORD"), os.Getenv("GOROCE_FAKENOS_KNOWN_HOSTS")
	if user == "" || password == "" || known == "" {
		return nil, fmt.Errorf("set GOROCE_FAKENOS_USER, GOROCE_FAKENOS_PASSWORD and GOROCE_FAKENOS_KNOWN_HOSTS")
	}
	verify, err := knownhosts.New(known)
	if err != nil {
		return nil, err
	}
	return fakeNOS{addr, transport.SwitchConfig{SSH: &ssh.ClientConfig{User: user, Auth: []ssh.AuthMethod{ssh.Password(password)}, HostKeyCallback: verify}}}, nil
}

func (f fakeNOS) Capabilities() model.Capabilities {
	return model.Capabilities{Kind: "switch", Transport: f.config.Protocol()}
}

var prompt = regexp.MustCompile(`^[A-Za-z0-9_.-]+[>#]$`)

func readCLI(r io.Reader, expected string) (string, string, error) {
	buf := make([]byte, 8192)
	var text strings.Builder
	for text.Len() < 2<<20 {
		n, e := r.Read(buf)
		text.Write(buf[:n])
		s := text.String()
		i := strings.LastIndexByte(s, '\n')
		tail := strings.TrimSpace(s[i+1:])
		if (expected == "" && prompt.MatchString(tail)) || expected != "" && expected == tail {
			return s[:i+1], tail, nil
		}
		if e != nil {
			return "", "", fmt.Errorf("missing terminal prompt: %w", e)
		}
	}
	return "", "", fmt.Errorf("CLI response exceeds limit")
}

// NXSession is owned by one poller. Reconnect after a timeout or incomplete response.
type NXSession struct {
	hostname string
	conn     net.Conn
	run      func(string) (string, error)
}

func (n *NXSession) Close() error { return n.conn.Close() }

func OpenNXSession(ctx context.Context, d model.Driver) (*NXSession, error) {
	f, ok := d.(fakeNOS)
	if !ok {
		return nil, fmt.Errorf("expected FakeNOS driver")
	}
	return f.connect(ctx)
}

func (n *NXSession) LabTelemetry(deadline time.Time) ([]byte, error) {
	if err := n.conn.SetDeadline(deadline); err != nil {
		return nil, err
	}
	// The terminal reader stays active while idle between samples.
	defer n.conn.SetDeadline(time.Time{})
	data, err := n.run("show goroce telemetry")
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(data, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "{") {
			return []byte(line), nil
		}
	}
	return nil, fmt.Errorf("missing FakeNOS telemetry")
}

func (f fakeNOS) connect(ctx context.Context) (*NXSession, error) {
	conn, in, out, err := f.config.Stream(ctx, f.addr)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	_, base, err := readCLI(out, "")
	if err != nil {
		conn.Close()
		return nil, err
	}
	run := func(command string) (string, error) {
		if _, e := io.WriteString(in, command+"\n"); e != nil {
			return "", e
		}
		data, _, e := readCLI(out, base)
		return data, e
	}
	return &NXSession{conn: conn, run: run, hostname: strings.TrimRight(base, "#>")}, nil
}

func (f fakeNOS) Snapshot(ctx context.Context) (model.Snapshot, error) {
	s := model.Snapshot{Target: f.addr, Time: time.Now().UTC()}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	session, err := f.connect(ctx)
	if err != nil {
		return s, err
	}
	defer session.Close()
	stop := context.AfterFunc(ctx, func() { session.Close() })
	defer stop()
	return f.readSession(session)
}

func (f fakeNOS) readSession(session *NXSession) (model.Snapshot, error) {
	s := model.Snapshot{Target: f.addr, Time: time.Now().UTC(), Hostname: session.hostname}
	run := session.run
	raw, err := run("show interface status")
	if err != nil {
		return s, err
	}
	s.Interfaces, err = nxInterfaces(raw)
	if err != nil {
		return s, err
	}
	raw, err = run("show lldp neighbors")
	if err != nil {
		return s, err
	}
	s.Neighbors, err = nxNeighbors(raw)
	if err != nil {
		return s, err
	}
	s.LLDP = "fakenos-nxos"
	if os.Getenv("GOROCE_FAKENOS_LAB") == "1" && f.addr != os.Getenv("GOROCE_STANDARD_FAKENOS") {
		raw, err = run("show interface counters")
		if err != nil {
			return s, err
		}
		var counters map[string]map[string]*uint64
		for _, line := range strings.Split(raw, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "{") {
				if err = json.Unmarshal([]byte(line), &counters); err != nil {
					return s, err
				}
			}
		}
		if len(counters) == 0 {
			return s, fmt.Errorf("missing lab counters")
		}
		for i, nic := range s.Interfaces {
			s.Interfaces[i].Counters = counters[nic.Name]
		}
	}
	return s, nil
}

func nxInterfaces(raw string) ([]model.Interface, error) {
	var rows []model.Interface
	index := -1
	seen := map[string]bool{}
	for _, line := range strings.Split(raw, "\n") {
		if strings.HasPrefix(line, "Port ") {
			index = strings.Index(line, "Status")
			continue
		}
		cols := strings.Fields(line)
		if len(cols) == 0 || !ethernet.Valid(cols[0]) {
			continue
		}
		if index < 1 || len(line) <= index {
			return nil, fmt.Errorf("invalid NX-OS status table")
		}
		tail := strings.Fields(line[index:])
		name := ethernet.Short(cols[0])
		if len(tail) < 4 || seen[name] {
			return nil, fmt.Errorf("invalid or duplicate interface %s", name)
		}
		seen[name] = true
		rows = append(rows, model.Interface{Name: name, State: tail[0]})
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("missing NX-OS interface rows")
	}
	return rows, nil
}

func nxNeighbors(raw string) ([]model.Neighbor, error) {
	rows := []model.Neighbor{}
	pending := ""
	header := false
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Device ID") {
			header = true
			continue
		}
		if !header || line == "" {
			continue
		}
		if strings.HasPrefix(line, "Total entries displayed:") {
			count, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "Total entries displayed:")))
			if err == nil && count == len(rows) && pending == "" {
				return rows, nil
			}
			break
		}
		cols := strings.Fields(line)
		if len(cols) == 1 && pending == "" {
			pending = line
			continue
		}
		if pending != "" {
			cols = append([]string{pending}, cols...)
			pending = ""
		}
		if len(cols) < 4 || !ethernet.Valid(cols[1]) {
			return nil, fmt.Errorf("invalid LLDP row")
		}
		rows = append(rows, model.Neighbor{Local: ethernet.Short(cols[1]), Remote: cols[0], Port: ethernet.Short(cols[len(cols)-1])})
	}
	return nil, fmt.Errorf("incomplete NX-OS LLDP table")
}
