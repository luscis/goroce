package controller

import (
	"database/sql"
	"flag"
	"fmt"
	"log"
	"net/http"
	"runtime"
	"time"

	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/fabric"
	"github.com/luscis/goroce/internal/tokenfile"
)

// Serve starts the controller, the API and any enabled background collectors.
func Serve(fs *flag.FlagSet, args []string) error {
	src := fs.String("inventory", "", "Path to the planned topology YAML file")
	db := fs.String("db", "goroce.db", "SQLite database file")
	tokenFile := fs.String("token-file", "", "Controller API token file")
	adminDays := fs.Int("admin-token-days", tokenfile.DefaultDays, "Administrator token lifetime in days (1-365)")
	loginSSH := fs.String("login-ssh", "", "Publish an SSH retrieval command on the login page for [user@]host")
	joinAddr := fs.String("join-addr", "", "Node registration address (defaults to -https-addr or 127.0.0.1:0)")
	binDir := fs.String("node-bin-dir", "", "Directory with goroce-linux-amd64 or goroce-linux-arm64 builds. Linux defaults to the running binary")
	keyPath := fs.String("controller-key", "", "Controller identity key (default <db>.controller-key)")
	legacy := fs.Bool("allow-legacy-ssh", false, "Allow direct Linux SSH enrollment for legacy simulators")
	auto := fs.Bool("discover", false, "Infer topology from enrolled device snapshots")
	syncInterval := fs.Duration("sync-interval", 5*time.Minute, "Full device refresh interval (0 disables background scans and diagnostics)")
	diagnosticInterval := fs.Duration("diagnostic-interval", 2*time.Second, "Diagnostic interval (minimum 1s; Linux batches three samples at 1s)")
	syncParallel := fs.Int("sync-parallel", 6, "Maximum concurrent reads in the shared background queue (1–32)")
	switchCollection := fs.Bool("switch-collection", true, "Use a separate staggered collector for up to 128 Onyx switches during background sync")
	lab := fs.String("lab-dir", "", "Enable telemetry and changes in an isolated lab directory")
	port := fs.Int("port", 8080, "Local console and API port")
	httpAll := fs.Bool("http-all", false, "Listen for plain HTTP on all interfaces for container port forwarding. Publish only to host loopback")
	httpsAddr := fs.String("https-addr", "", "HTTPS console, API and node registration on a management IP:port")
	cert := fs.String("tls-cert", "", "HTTPS console certificate chain (PEM)")
	key := fs.String("tls-key", "", "HTTPS console private key (PEM)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *diagnosticInterval < time.Second || *diagnosticInterval > 24*time.Hour {
		return fmt.Errorf("diagnostic interval must be between 1s and 24h")
	}
	if *switchCollection && *syncInterval == 0 {
		// Respect the global off switch unless the caller explicitly
		// requested two contradictory settings.
		explicit := false
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "switch-collection" {
				explicit = true
			}
		})
		if explicit {
			return fmt.Errorf("switch collection requires background sync")
		}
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
	if *adminDays < 1 || *adminDays > 365 {
		return fmt.Errorf("admin-token-days must be between 1 and 365")
	}
	tokenPath, err := tokenfile.Path(*tokenFile, *port)
	if err != nil {
		return err
	}
	_, err = tokenfile.Load(tokenPath, *port, true)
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
	inv := inventory{mailer: newMailNotifier(), diagnosticsPool: pool, db: store, open: driver.Open, legacy: *legacy, bins: bins,
		admin: fileAdministrator(tokenPath, *adminDays), login: login}
	if *syncInterval > 0 {
		inv.syncer = &deviceSync{interval: *syncInterval, diagnosticInterval: *diagnosticInterval, parallel: *syncParallel}
		if *switchCollection {
			inv.syncer.switches = newSwitchCollection()
		}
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
		inv.performance.mailer = inv.mailer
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
	api, err := inv.handler(ui, "")
	if err != nil {
		return err
	}
	stopMail := inv.mailer.start()
	defer stopMail()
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
	host := "127.0.0.1"
	if *httpAll {
		host = "0.0.0.0"
	}
	srv := http.Server{Addr: fmt.Sprintf("%s:%d", host, *port), Handler: api, ReadHeaderTimeout: 5 * time.Second}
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
}
