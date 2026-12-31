// Package webui embeds the console templates, scripts and styles.
package webui

import (
	"embed"
	"io"
	"net/http"

	"github.com/luscis/goroce/docs/images"
)

//go:embed mail.js
var mailJS string

//go:embed tasks.js
var tasksJS string

//go:embed access.js
var accessJS string

//go:embed bond.js
var bondJS string

//go:embed capacity.js
var capacityJS string

//go:embed core_map.js
var coreMapJS string

//go:embed credentials.js
var credentialsJS string

//go:embed host_routes.js
var hostRoutesJS string

//go:embed device_routing.js
var deviceRoutingJS string

//go:embed dual_pod.js
var dualPodJS string

//go:embed dashboard.js
var dashboard string

//go:embed terminal.js
var terminalJS string

//go:embed xterm/xterm.mjs
var xtermJS string

//go:embed xterm/addon-fit.mjs
var xtermFitJS string

//go:embed xterm/xterm.css
var xtermCSS string

//go:embed xterm/LICENSE xterm/LICENSE-fit
var terminalLicenses embed.FS

//go:embed devices.js
var devicesJS string

//go:embed diagnostics.js
var diagnosticsJS string

//go:embed index.html
var Index string

//go:embed live.js
var live string

//go:embed login.html
var Login string

//go:embed logo.svg
var logo string

//go:embed navigation.js
var navigationJS string

//go:embed network.js
var networkJS string

//go:embed node_plan.js
var nodePlanJS string

//go:embed qos.js
var qosFormJS string

//go:embed qos_commands.js
var qosCommandsJS string

//go:embed switch_ports.js
var switchPortsJS string

//go:embed theme.css
var themeCSS string

func asset(contentType, data string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", contentType)
		io.WriteString(w, data)
	}
}

func script(data string) http.HandlerFunc {
	return asset("text/javascript; charset=utf-8", data)
}

// Register serves the base console. The controller applies authentication
// to the console as a whole and allows logo requests on the login page.
func Register(m *http.ServeMux) {
	m.HandleFunc("GET /live.js", script(live))
	m.HandleFunc("GET /capacity.js", script(capacityJS))
	m.HandleFunc("GET /core_map.js", script(coreMapJS))
	m.HandleFunc("GET /navigation.js", script(navigationJS))
	m.HandleFunc("GET /dashboard.js", script(hostRoutesJS+"\n"+dualPodJS+"\n"+deviceRoutingJS+"\n"+dashboard))
	m.HandleFunc("GET /theme.css", asset("text/css; charset=utf-8", themeCSS))
	m.HandleFunc("GET /logo.svg", asset("image/svg+xml", logo))
	brand := http.FileServerFS(images.Brand)
	m.Handle("GET /goroce.svg", brand)
	m.Handle("GET /goroce-mark.svg", brand)
}

// RegisterInventory keeps the same URLs and loading order for bundled scripts.
func RegisterInventory(m *http.ServeMux, protect func(http.HandlerFunc) http.HandlerFunc) {
	m.HandleFunc("GET /xterm/xterm.css", protect(asset("text/css; charset=utf-8", xtermCSS)))
	for _, file := range []string{"xterm/LICENSE", "xterm/LICENSE-fit"} {
		data, _ := terminalLicenses.ReadFile(file)
		m.HandleFunc("GET /"+file, protect(asset("text/plain; charset=utf-8", string(data))))
	}
	for path, data := range map[string]string{
		"xterm/xterm.mjs":     xtermJS,
		"xterm/addon-fit.mjs": xtermFitJS,
		"terminal.js":         terminalJS,
		"access.js":           mailJS + "\n" + tasksJS + "\n" + accessJS,
		"credentials.js":      credentialsJS,
		"devices.js":          nodePlanJS + diagnosticsJS + devicesJS,
		"switch_ports.js":     switchPortsJS,
		"network.js":          networkJS,
		"bond.js":             bondJS,
		"qos.js":              qosCommandsJS + "\n" + qosFormJS,
	} {
		m.HandleFunc("GET /"+path, protect(script(data)))
	}
}
