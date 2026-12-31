package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/luscis/goroce/internal/buildinfo"
)

const overview = `GoRoCE %s · RoCE network automation and diagnostics

Usage
  goroce <command> [options]
  goroce help [command]

Controller
  api       List and call controller API operations
  serve     Start the console and API for discovery or a planned fabric
  check     Validate a topology YAML file and count devices and uplinks
  token     Locate or rotate the administrator token
  invite    Issue one-time scripts to register or upgrade Linux nodes
  enroll    Prepare Linux nodes for join or add devices from JSON
  inspect   Read a remote device snapshot as JSON

Linux node
  join      Check local RoCE ports and request a scan of this registered node
  probe     Sample RDMA ports and counters
  restore-lossless  Restore the node’s verified lossless settings at boot
  collect   Print a hardware, interface and neighbor snapshot as JSON

Other
  version   Show the GoRoCE version
  help      Show command usage, options and examples

Examples
  goroce check -inventory examples/pilot.yaml
  goroce serve -discover -db direct.db -port 8080
  goroce token path -port 8080
  goroce help serve

Run goroce <command> --help for details.
`

type commandHelp struct {
	usage, description, examples string
}

var topics = map[string]commandHelp{
	"api": {
		"api list | api OPERATION [ID|NAME] [options]",
		"Run goroce api list to see available operations. Use -file for JSON requests.\nUse GOROCE_TOKEN or a private token file. Remote controllers require HTTPS.",
		`goroce api list
  goroce api list-devices
  goroce api get-qos -q id=51 -q name=leaf-15-1
  goroce api test-device -file -`,
	},
	"serve": {
		"serve [-discover | -inventory FILE] [options]",
		"Start the controller. The console defaults to 127.0.0.1.\nOmit both -discover and -inventory to load the last saved plan.",
		`goroce serve -discover -db direct.db -port 8080
  goroce serve -inventory examples/pilot.yaml -db plan.db
  goroce serve -db plan.db -https-addr 10.20.0.10:8082 -tls-cert console.crt -tls-key console.key
  goroce serve -discover -db direct.db -https-addr 10.20.0.10:8082 -tls-cert console.crt -tls-key console.key -node-bin-dir ./node-binaries`,
	},
	"check": {
		"check -inventory FILE",
		"Validate the YAML plan and print the server, switch and uplink counts.",
		"goroce check -inventory examples/pilot.yaml",
	},
	"token": {
		"token <path|rotate> [options]",
		"path    Print the administrator token file path.\nrotate  Replace the token, including after loss or expiry.\n        The aliases recover and reset do the same thing.",
		"goroce token path -port 8080\n  goroce help token rotate",
	},
	"token path": {
		"token path [options]",
		"Print the administrator token file path. GoRoCE checks -token-file, then\nGOROCE_TOKEN_FILE, then the current user’s configuration directory.",
		"goroce token path -port 8080",
	},
	"token rotate": {
		"token rotate [options]",
		"Run as the controller service user to replace the administrator token.\nUse the same port or token file as serve. Only the path is printed.\nThe old token and its sessions stop working on the next request.\nAliases: token recover, token reset.",
		"goroce token rotate -port 8080",
	},
	"invite": {
		"invite (-target HOST[:PORT] [-name NAME] | -file FILE) [options]",
		"Issue a Python 3 script per Linux node, valid once for one hour.\nTransfer each script securely and run it as the collection user on that node.\nManaged nodes verify the registered SSH host key before upgrading GoRoCE.",
		"goroce invite -name node-001 -target 10.20.0.21\n  goroce invite -file nodes.json -out nodes.zip",
	},
	"enroll": {
		"enroll -file FILE [options]",
		"Use a JSON array of Name and Target to prepare Linux nodes without SSH credentials.\nOptionally include Plan.Interfaces and Plan.Connections for comparison only.\nReview conflicting plans per port under Servers > Plan review.\nDownload Join scripts in Servers or run invite with the same file. Registration\ntriggers the first scan for RoCE ports and LLDP neighbors. For direct SSH access,\nspecify Driver and optionally CredentialID. For switches, set AccessMethod to\nssh or telnet. Telnet requires a password CredentialID. Use -scan to scan connected devices.",
		"goroce enroll -file examples/enroll-nodes.json\n  goroce invite -file examples/enroll-nodes.json\n  goroce enroll -file switches.json -scan -parallel 4",
	},
	"inspect": {
		"inspect -driver DRIVER -target TARGET [-protocol ssh|telnet] [options]",
		"Print device capabilities and a JSON snapshot without changing the inventory.\nSwitches default to SSH except for legacy Huawei Telnet.\nUse OpenSSH aliases for key login. For password login use a host or IP,\noptionally with a port. Verify host keys before connecting.\nFor Telnet, set GOROCE_TELNET_USER and\nGOROCE_TELNET_PASSWORD. Telnet sends credentials in plaintext.",
		"goroce inspect -driver linux-ssh -target collector@node-001\n  goroce inspect -driver nvidia-msn2010-cb2f -target leaf-a0\n  goroce inspect -driver nvidia-msn2010-cb2f -target 192.0.2.10 -ssh-user admin -ssh-password -known-hosts ./known",
	},
	"join": {
		"join [--install-lldpd] [--local-only] [--install-service]",
		"Check network.service, NetworkManager and lldpd, then list RoCE ports and LLDP neighbors.\nJoin installs goroce.service if neither it nor roce-checker.service exists.\n--local-only skips installation and controller notification. --install-service\nincludes installation in the local check.\nFor first-time registration or to enable scans on older installations,\nrun the Python 3 script issued by goroce invite. Service changes require admin privileges.",
		"goroce join\n  goroce join --install-lldpd",
	},
	"probe": {
		"probe [-count N] [-interval DURATION]",
		"Sample RDMA ports and counters on Linux. Each sample produces one JSON line.",
		"goroce probe -count 30 -interval 1s",
	},
	"restore-lossless": {
		"restore-lossless",
		"Run by goroce.service at boot. Checks the saved PF identities before applying /etc/goroce/lossless.json.",
		"goroce restore-lossless",
	},
	"collect": {
		"collect",
		"Use Python 3 to print a single JSON snapshot of local Linux hardware,\ninterfaces, RDMA ports, network.service, NetworkManager, lldpd and LLDP neighbors.",
		"goroce collect",
	},
	"version": {"version", "Print the GoRoCE version. Also available as goroce --version.", "goroce version"},
}

func canonicalCommand(name string) string {
	switch name {
	case "--version":
		return "version"
	case "token recover", "token reset":
		return "token rotate"
	}
	return name
}

func helpArg(s string) bool {
	return s == "help" || s == "-h" || s == "--help" || s == "-help"
}

func commandFlags(name string, args []string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	if len(args) > 0 && helpArg(args[0]) {
		fs.SetOutput(os.Stdout)
	}
	fs.Usage = func() {
		h := topics[name]
		out := fs.Output()
		fmt.Fprintf(out, "Usage  goroce %s\n\n%s\n", h.usage, h.description)
		first := true
		fs.VisitAll(func(f *flag.Flag) {
			if first {
				fmt.Fprintln(out, "\nOptions")
				first = false
			}
			kind, usage := flag.UnquoteUsage(f)
			option := "-" + f.Name
			if kind != "" {
				option += " " + kind
			}
			if f.DefValue != "" && f.DefValue != "false" {
				usage += " (default " + f.DefValue + ")"
			}
			fmt.Fprintf(out, "  %-23s %s\n", option, usage)
		})
		fmt.Fprintf(out, "\nExamples\n  %s\n", h.examples)
	}
	return fs
}

// Resolve help to the same flag declarations as normal execution. Only known
// topics can be dispatched, and arguments never pass through as operations.
func showHelp(args []string) error {
	if len(args) == 0 || (len(args) == 1 && helpArg(args[0])) {
		fmt.Printf(overview, buildinfo.Version)
		return nil
	}
	name := canonicalCommand(strings.Join(args, " "))
	if _, ok := topics[name]; !ok {
		return fmt.Errorf("unknown help topic %q. Run goroce help", name)
	}
	return runCLI(append(strings.Fields(name), "--help"))
}
