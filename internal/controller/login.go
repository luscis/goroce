package controller

import (
	"fmt"
	"html/template"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/luscis/goroce/internal/tokenfile"
	"github.com/luscis/goroce/internal/webui"
)

var loginTemplate = template.Must(template.New("login").Parse(webui.Login))

type loginConfig struct {
	Controller, Read, SSH, Reset string
	Clipboard                    bool
}

var sshDestination = regexp.MustCompile(`^([a-zA-Z0-9_][a-zA-Z0-9_.-]*@)?[a-zA-Z0-9_:][a-zA-Z0-9_.:-]*$`)
var plainWord = regexp.MustCompile(`^[/a-zA-Z0-9_.-]+$`)

func shellWord(s string) string {
	if plainWord.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Only use deployment settings for commands. A browser may reach this server
// via a forwarded port, and its Host header is not an SSH destination.
func loginInstructions(file string, port int, platform, addr, ssh string) (loginConfig, error) {
	var c loginConfig
	if ssh != "" && !sshDestination.MatchString(ssh) {
		return c, fmt.Errorf("-login-ssh requires a host or user@host")
	}
	c.Controller, _, _ = net.SplitHostPort(addr)
	path, err := tokenfile.Path(file, port)
	if err != nil {
		return c, err
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return c, err
	}
	// Do not turn control characters or invisible formatting into pasted commands.
	if strings.IndexFunc(path, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return c, nil
	}
	arg := shellWord(path)
	// Keep the service user's home private for standard per-user installs.
	if file == "" && os.Getenv("GOROCE_TOKEN_FILE") == "" && ssh == "" {
		name := strconv.Itoa(port) + ".token"
		if platform == "darwin" {
			arg = `"$HOME/Library/Application Support/GoRoCE/` + name + `"`
		} else if platform == "linux" && os.Getenv("XDG_CONFIG_HOME") == "" {
			arg = `"$HOME/.config/GoRoCE/` + name + `"`
		}
	}
	c.Read = "cat " + arg
	if ssh != "" {
		c.SSH = "ssh " + ssh + " " + shellWord(c.Read)
	} else if platform == "darwin" && addr == "" {
		c.Read = "pbcopy < " + arg
		c.Clipboard = true
	}
	c.Reset = "./goroce token recover -token-file " + arg
	return c, nil
}

func (c loginConfig) page(w http.ResponseWriter, r *http.Request) {
	next := "/"
	if u, err := url.ParseRequestURI(r.URL.Query().Get("next")); err == nil && u.Host == "" && u.Scheme == "" {
		switch u.Path {
		case "/", "/servers", "/switches", "/topology", "/performance":
			next = (&url.URL{Path: u.Path, RawQuery: u.RawQuery}).RequestURI()
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if err := loginTemplate.Execute(w, struct {
		Next string
		loginConfig
	}{next, c}); err != nil {
		http.Error(w, "Login page unavailable", 500)
	}
}
