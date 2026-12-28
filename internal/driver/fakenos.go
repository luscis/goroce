package driver

import (
	"context"
	"encoding/json"
	"fmt"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
	"io"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type fakeNOS struct {
	addr   string
	config *ssh.ClientConfig
}

func openFakeNOS(addr string) (Driver, error) {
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
	return fakeNOS{addr, &ssh.ClientConfig{User: user, Auth: []ssh.AuthMethod{ssh.Password(password)}, HostKeyCallback: verify}}, nil
}
func (f fakeNOS) Capabilities() Capabilities { return Capabilities{Kind: "switch", Transport: "ssh"} }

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

func OpenNXSession(ctx context.Context, d Driver) (*NXSession, error) {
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
	// The SSH reader stays active while idle between samples.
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
	conn, err := new(net.Dialer).DialContext(ctx, "tcp", f.addr)
	if err != nil {
		return nil, err
	}
	ready := false
	defer func() {
		if !ready {
			conn.Close()
		}
	}()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	conn.SetDeadline(deadline)
	c, ch, req, err := ssh.NewClientConn(conn, f.addr, f.config)
	if err != nil {
		return nil, err
	}
	client := ssh.NewClient(c, ch, req)

	session, err := client.NewSession()
	if err != nil {
		return nil, err
	}

	in, err := session.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := session.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = session.RequestPty("vt100", 48, 256, ssh.TerminalModes{}); err != nil {
		return nil, err
	}
	if err = session.Shell(); err != nil {
		return nil, err
	}
	_, base, err := readCLI(out, "")
	if err != nil {
		return nil, err
	}
	run := func(command string) (string, error) {
		if _, e := io.WriteString(in, command+"\n"); e != nil {
			return "", e
		}
		data, _, e := readCLI(out, base)
		return data, e
	}
	ready = true
	return &NXSession{conn: conn, run: run, hostname: strings.TrimRight(base, "#>")}, nil
}
func (f fakeNOS) Snapshot(ctx context.Context) (Snapshot, error) {
	s := Snapshot{Target: f.addr, Time: time.Now().UTC()}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	session, err := f.connect(ctx)
	if err != nil {
		return s, err
	}
	defer session.Close()
	stop := context.AfterFunc(ctx, func() { session.Close() })
	defer stop()
	s.Hostname = session.hostname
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

var ethernet = regexp.MustCompile(`^Eth(ernet)?[0-9]+/[0-9]+(/[0-9]+)?$`)

func short(port string) string { return strings.Replace(port, "Ethernet", "Eth", 1) }
func nxInterfaces(raw string) ([]Interface, error) {
	var rows []Interface
	index := -1
	seen := map[string]bool{}
	for _, line := range strings.Split(raw, "\n") {
		if strings.HasPrefix(line, "Port ") {
			index = strings.Index(line, "Status")
			continue
		}
		cols := strings.Fields(line)
		if len(cols) == 0 || !ethernet.MatchString(cols[0]) {
			continue
		}
		if index < 1 || len(line) <= index {
			return nil, fmt.Errorf("invalid NX-OS status table")
		}
		tail := strings.Fields(line[index:])
		name := short(cols[0])
		if len(tail) < 4 || seen[name] {
			return nil, fmt.Errorf("invalid or duplicate interface %s", name)
		}
		seen[name] = true
		rows = append(rows, Interface{Name: name, State: tail[0]})
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("missing NX-OS interface rows")
	}
	return rows, nil
}
func nxNeighbors(raw string) ([]Neighbor, error) {
	rows := []Neighbor{}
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
		if len(cols) < 4 || !ethernet.MatchString(cols[1]) {
			return nil, fmt.Errorf("invalid LLDP row")
		}
		rows = append(rows, Neighbor{Local: short(cols[1]), Remote: cols[0], Port: short(cols[len(cols)-1])})
	}
	return nil, fmt.Errorf("incomplete NX-OS LLDP table")
}
