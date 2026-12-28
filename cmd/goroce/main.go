package main

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/luscis/goroce/docs/images"
	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/fabric"
	"github.com/luscis/goroce/internal/probe"
	"html/template"
	"log"
	_ "modernc.org/sqlite"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"time"
)

const version = "1.0.1-beta"

//go:embed join_check.py
var joinCheck string

//go:embed index.html
var index string

func load(dbPath, src string) (fabric.Plan, error) {
	var p fabric.Plan
	var err error
	if src != "" {
		f, e := os.Open(src)
		if e != nil {
			return p, e
		}
		defer f.Close()
		p, err = fabric.Parse(f)
		if err != nil {
			return p, err
		}
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return p, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("PRAGMA journal_mode=WAL; CREATE TABLE IF NOT EXISTS pilot_plan(id INTEGER PRIMARY KEY CHECK(id=1), body TEXT NOT NULL)"); err != nil {
		return p, err
	}
	if src != "" {
		b, e := json.Marshal(p)
		if e != nil {
			return p, e
		}
		_, err = db.Exec("INSERT OR REPLACE INTO pilot_plan(id,body) VALUES(1,?)", string(b))
		return p, err
	}
	var raw string
	err = db.QueryRow("SELECT body FROM pilot_plan WHERE id=1").Scan(&raw)
	if err == sql.ErrNoRows {
		return p, fmt.Errorf("no saved plan; specify -inventory")
	}
	if err != nil {
		return p, err
	}
	if err = json.Unmarshal([]byte(raw), &p); err != nil {
		return p, err
	}
	return p, p.Validate()
}

//go:embed logo.svg
var logo string

//go:embed capacity.js
var capacityJS string

//go:embed theme.css
var themeCSS string

//go:embed navigation.js
var navigationJS string

//go:embed dashboard.js
var dashboard string

//go:embed live.js
var live string

func handler(p fabric.Plan) http.Handler       { return web(p, false) }
func web(p fabric.Plan, lab bool) http.Handler { return serveView(p, lab, nil) }
func serveView(p fabric.Plan, lab bool, db *sql.DB) http.Handler {
	return consoleView(p, lab, db, lab)
}
func consoleView(p fabric.Plan, lab bool, db *sql.DB, monitoring bool) http.Handler {
	current := func() (fabric.Plan, error) {
		if db == nil {
			return p, nil
		}
		return discover(db)
	}
	source := "planned"
	if db != nil {
		source = "discovered"
	}
	tpl := template.Must(template.New("topology").Parse(index))
	m := http.NewServeMux()
	m.HandleFunc("GET /live.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Write([]byte(live))
	})
	m.HandleFunc("GET /logo.svg", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write([]byte(logo))
	})
	brand := http.FileServerFS(images.Brand)
	m.Handle("GET /goroce.svg", brand)
	m.Handle("GET /goroce-mark.svg", brand)
	m.HandleFunc("GET /api/v1/topology", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		p, e := current()
		if e != nil {
			http.Error(w, e.Error(), 500)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"source": source, "fabric": p})
	})
	m.HandleFunc("GET /capacity.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Write([]byte(capacityJS))
	})
	m.HandleFunc("GET /theme.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Write([]byte(themeCSS))
	})
	m.HandleFunc("GET /navigation.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Write([]byte(navigationJS))
	})
	m.HandleFunc("GET /dashboard.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Write([]byte(dashboard))
	})
	for _, route := range []string{"/{$}", "/switches", "/servers", "/topology", "/performance"} {
		m.HandleFunc("GET "+route, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			p, e := current()
			if e != nil {
				http.Error(w, e.Error(), 500)
				return
			}
			who, _ := r.Context().Value(identityKey{}).(identity)
			if err := tpl.Execute(w, struct {
				User identity
				fabric.Plan
				Lab, Monitoring bool
				Discovered      bool
				Build           string
			}{who, p, lab, monitoring && permitted(r, "scan"), db != nil, "GoRoCE " + version + " · " + runtime.Version() + " · " + runtime.GOOS + "/" + runtime.GOARCH}); err != nil {
				log.Print(err)
			}
		})
	}
	return m
}

func runCLI(args []string) error {
	if len(args) == 0 {
		return showHelp(nil)
	}
	name, args := args[0], args[1:]
	if helpArg(name) {
		return showHelp(args)
	}
	if name == "--version" {
		name = "version"
	}
	if len(args) == 1 && args[0] == "help" {
		args = []string{"--help"}
	}
	fs := commandFlags(name, args)
	switch name {
	case "version", "collect":
		if err := fs.Parse(args); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return fmt.Errorf("Usage  goroce %s", name)
		}
		if name == "collect" {
			ctx, cancel := context.WithTimeout(context.Background(), 14*time.Second)
			defer cancel()
			return driver.Collect(ctx, os.Stdout)
		}
		fmt.Println("GoRoCE", version)
		return nil
	case "token":
		return tokenCommand(args)
	case "invite":
		return invite(fs, args)
	case "join":
		local := fs.Bool("local-only", false, "Skip controller notification")
		install := fs.Bool("install-lldpd", false, "Install and enable lldpd using yum, dnf, apt-get or apt")
		if err := fs.Parse(args); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return fmt.Errorf("usage: goroce join [--install-lldpd] [--local-only]")
		}
		if runtime.GOOS != "linux" {
			return fmt.Errorf("join checks require a Linux node")
		}
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		cmd := exec.Command("python3", "-I", "-u", "-c", joinCheck, exe, strconv.FormatBool(*install))
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil || *local {
			return err
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		return notifyJoinScan(home)
	case "enroll":
		return enroll(fs, args)
	case "inspect":
		mode := fs.String("driver", "", "linux-ssh, fakenos, onyx-ssh, nxos-ssh or sonic-ssh")
		target := fs.String("target", "", "SSH host or alias, or host:port for FakeNOS")
		if e := fs.Parse(args); e != nil {
			return e
		}
		if *mode == "" || *target == "" || fs.NArg() != 0 {
			return fmt.Errorf("Usage  goroce %s", topics[name].usage)
		}
		d, e := driver.Open(*mode, *target)
		if e != nil {
			return e
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		snap, e := d.Snapshot(ctx)
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"capabilities": d.Capabilities(), "snapshot": snap})
	case "probe":
		count := fs.Int("count", 1, "Number of samples, 0 for continuous sampling")
		interval := fs.Duration("interval", time.Second, "Sampling interval, e.g. 500ms or 2s")
		if err := fs.Parse(args); err != nil {
			return err
		}
		if *count < 0 || *interval <= 0 {
			return fmt.Errorf("invalid sampling options")
		}
		tick := time.NewTicker(*interval)
		defer tick.Stop()
		for i := 0; *count == 0 || i < *count; i++ {
			if i > 0 {
				<-tick.C
			}
			s, err := probe.Collect("/sys")
			if err != nil {
				return err
			}
			if err = json.NewEncoder(os.Stdout).Encode(s); err != nil {
				return err
			}
		}
		return nil
	case "check", "serve":
		src := fs.String("inventory", "", "Path to the planned topology YAML file")
		if name == "check" {
			if err := fs.Parse(args); err != nil {
				return err
			}
			f, err := os.Open(*src)
			if err != nil {
				return err
			}
			defer f.Close()
			p, err := fabric.Parse(f)
			if err != nil {
				return err
			}
			fmt.Printf("%s: %d hosts, %d switches, %d uplinks\n", p.Name, len(p.Hosts), len(p.Switches), len(p.Uplinks))
			return nil
		}
		db := fs.String("db", "goroce.db", "SQLite database file")
		tokenFile := fs.String("token-file", "", "Controller API token file")
		loginSSH := fs.String("login-ssh", "", "Publish an SSH retrieval command on the login page for [user@]host")
		joinAddr := fs.String("join-addr", "", "Node registration address (defaults to -https-addr or 127.0.0.1:0)")
		binDir := fs.String("node-bin-dir", "", "Directory with goroce-linux-amd64 or goroce-linux-arm64 builds. Linux defaults to the running binary")
		keyPath := fs.String("controller-key", "", "Controller identity key (default <db>.controller-key)")
		legacy := fs.Bool("allow-legacy-ssh", false, "Allow direct Linux SSH enrollment for legacy simulators")
		auto := fs.Bool("discover", false, "Infer topology from enrolled device snapshots")
		syncInterval := fs.Duration("sync-interval", 5*time.Minute, "Full device refresh interval (0 disables background scans and diagnostics)")
		diagnosticInterval := fs.Duration("diagnostic-interval", 2*time.Second, "Minimum background diagnostic interval (Onyx at least 8s)")
		syncParallel := fs.Int("sync-parallel", 6, "Maximum concurrent background device reads (1–32)")
		lab := fs.String("lab-dir", "", "Enable telemetry and changes in an isolated lab directory")
		port := fs.Int("port", 8080, "Local console and API port")
		httpsAddr := fs.String("https-addr", "", "HTTPS console, API and node registration on a management IP:port")
		cert := fs.String("tls-cert", "", "HTTPS console certificate chain (PEM)")
		key := fs.String("tls-key", "", "HTTPS console private key (PEM)")
		if err := fs.Parse(args); err != nil {
			return err
		}
		if *diagnosticInterval < 2*time.Second || *diagnosticInterval > 24*time.Hour {
			return fmt.Errorf("diagnostic interval must be between 2s and 24h")
		}
		if *syncInterval < 0 || (*syncInterval > 0 && *syncInterval < time.Second) || *syncParallel < 1 || *syncParallel > 32 {
			return fmt.Errorf("sync interval must be 0 or at least 1s and sync parallelism must be 1–32")
		}
		if *port < 1 || *port > 65535 {
			return fmt.Errorf("invalid port")
		}
		https, err := managementServer(*httpsAddr, *cert, *key)
		if err != nil {
			return err
		}
		login, err := loginInstructions(*tokenFile, *port, runtime.GOOS, *httpsAddr, *loginSSH)
		if err != nil {
			return err
		}
		token, err := deviceToken(*tokenFile, *port, true)
		if err != nil {
			return err
		}
		var p fabric.Plan
		if *auto {
			if *src != "" {
				return fmt.Errorf("choose either -discover or -inventory")
			}
		} else {
			p, err = load(*db, *src)
			if err != nil {
				return err
			}
		}
		store, err := sql.Open("sqlite", *db)
		if err != nil {
			return err
		}
		defer store.Close()
		var source *sql.DB
		if *auto {
			source = store
			if *lab != "" {
				p, err = discover(store)
				if err != nil {
					return err
				}
			}
		}
		var ui http.Handler = consoleView(p, *lab != "", source, *syncInterval > 0 || *lab != "")
		if *keyPath == "" {
			*keyPath = *db + ".controller-key"
		}
		bins, err := nodeBinaries(*binDir)
		if err != nil {
			return err
		}
		if len(bins) == 0 {
			log.Print("No Linux node binary available. Set -node-bin-dir for script onboarding.")
		}
		pool := newDiagnosticPool()
		defer pool.close()
		inv := inventory{diagnosticsPool: pool, db: store, open: driver.Open, legacy: *legacy, bins: bins,
			login: login}
		if *syncInterval > 0 {
			inv.syncer = &deviceSync{interval: *syncInterval, diagnosticInterval: *diagnosticInterval, parallel: *syncParallel}
		}
		if !*auto {
			inv.planned = &p
		}
		joinSrv, inv, err := inv.startJoin(*joinAddr, *keyPath, https)
		if err != nil {
			return err
		}
		if joinSrv != nil {
			defer joinSrv.Close()
		}
		log.Printf("Node registration https://%s", inv.reg.info.Controller)
		if _, err = store.Exec(credentialSchema); err != nil {
			return err
		}
		if *lab != "" || inv.syncer != nil {
			inv.performance = newMonitor(store)
			inv.performance.partitions = &monitorPartitions{}
			if *lab != "" {
				ui, err = startLab(*lab, inv, p, ui)
			} else {
				ui, err = inv.performance.routes(fabric.Plan{}, ui)
			}
			if err != nil {
				return err
			}
		}
		api, err := inv.handler(ui, token)
		if err != nil {
			return err
		}
		if inv.performance != nil {
			stop, err := inv.performance.startPartitions(inv)
			if err != nil {
				return err
			}
			defer stop()
		}
		if inv.syncer != nil {
			stop := inv.startSync()
			defer stop()
		}
		srv := http.Server{Addr: fmt.Sprintf("127.0.0.1:%d", *port), Handler: api, ReadHeaderTimeout: 5 * time.Second}
		log.Printf("GoRoCE at http://%s", srv.Addr)
		if https == nil {
			return srv.ListenAndServe()
		}
		https.Handler = api
		log.Printf("GoRoCE at https://%s", https.Addr)
		defer srv.Close()
		defer https.Close()
		errs := make(chan error, 2)
		go func() { errs <- srv.ListenAndServe() }()
		go func() { errs <- https.ListenAndServeTLS("", "") }()
		return <-errs
	default:
		return fmt.Errorf("unknown command %q. Run goroce help", name)
	}
}
func main() {
	if err := runCLI(os.Args[1:]); err != nil && err != flag.ErrHelp {
		log.Fatal(err)
	}
}
