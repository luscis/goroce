package controller

import (
	"database/sql"
	"encoding/json"
	"html/template"
	"log"
	"net/http"
	"runtime"

	"github.com/luscis/goroce/internal/buildinfo"
	"github.com/luscis/goroce/internal/fabric"
	"github.com/luscis/goroce/internal/webui"
)

func handler(p fabric.Plan) http.Handler       { return web(p, false) }
func web(p fabric.Plan, lab bool) http.Handler { return serveView(p, lab, nil) }
func serveView(p fabric.Plan, lab bool, db *sql.DB) http.Handler {
	return consoleView(p, lab, db, lab)
}
func consoleView(p fabric.Plan, lab bool, db *sql.DB, monitoring bool) http.Handler {
	current := func(r *http.Request) (fabric.Plan, error) {
		if scope := requestScope(r); scope != nil {
			// Static plans may describe devices outside the grant. Navigation
			// will supply a filtered fabric from the live inventory as well.
			list, err := readAssets(db)
			if err != nil {
				return fabric.Plan{}, err
			}
			v := inventoryView{Devices: list}
			v.restrict(scope)
			return *v.Fabric, nil
		}
		if db == nil {
			return p, nil
		}
		return discover(db)
	}
	source := "planned"
	if db != nil {
		source = "discovered"
	}
	tpl := template.Must(template.New("topology").Parse(webui.Index))
	m := http.NewServeMux()
	webui.Register(m)
	m.HandleFunc("GET /api/v1/topology/hpn", hostRouteView(current))
	m.HandleFunc("GET /api/v1/topology", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		p, e := current(r)
		if e != nil {
			http.Error(w, e.Error(), 500)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"source": source, "fabric": p})
	})
	for _, route := range []string{"/{$}", "/switches", "/servers", "/topology", "/performance"} {
		m.HandleFunc("GET "+route, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			p, e := current(r)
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
			}{who, p, lab, monitoring && permitted(r, "scan"), db != nil, "GoRoCE " + buildinfo.Version + " · " + runtime.Version() + " · " + runtime.GOOS + "/" + runtime.GOARCH}); err != nil {
				log.Print(err)
			}
		})
	}
	return m
}
