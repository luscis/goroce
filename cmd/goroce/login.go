package main

import (
	_ "embed"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
)

//go:embed login.html
var loginHTML string
var loginTemplate = template.Must(template.New("login").Parse(loginHTML))

type loginConfig struct {
	Port   int
	OS     string
	Custom bool
}

func (c loginConfig) page(w http.ResponseWriter, r *http.Request) {
	next := "/"
	if u, err := url.ParseRequestURI(r.URL.Query().Get("next")); err == nil && u.Host == "" && u.Scheme == "" {
		switch u.Path {
		case "/", "/servers", "/switches", "/topology", "/performance":
			next = (&url.URL{Path: u.Path, RawQuery: u.RawQuery}).RequestURI()
		}
	}
	// Generate instructions from the controller configuration, never from
	// browser-supplied host, port or path values.
	port := strconv.Itoa(c.Port)
	read := "cat \"${XDG_CONFIG_HOME:-$HOME/.config}/GoRoCE/" + port + ".token\""
	if c.OS == "darwin" {
		read = "pbcopy < \"$HOME/Library/Application Support/GoRoCE/" + port + ".token\""
	}
	reset := "./goroce token reset -port " + port
	if c.Custom {
		read = "cat \"$GOROCE_TOKEN_FILE\""
		reset = "./goroce token reset -token-file \"${GOROCE_TOKEN_FILE:?}\""
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if err := loginTemplate.Execute(w, struct {
		Next, Read, Reset string
		Custom            bool
	}{next, read, reset, c.Custom}); err != nil {
		http.Error(w, "Login page unavailable", 500)
	}
}
