package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/luscis/goroce/internal/fabric"
)

type environment struct {
	ID, Label string
	Members   []string
	Conflict  bool
}

func memberKey(d asset) string { return "device:" + strconv.FormatInt(d.ID, 10) }

// Explicit labels also group devices before cabling. Walk unlabelled
// components up to their labelled boundaries. Only one distinct boundary
// label may be inherited, even when a host connects several planes.
func environments(list []asset, planned *fabric.Plan, labels map[string]string) []environment {
	edges := map[string][]string{}
	add := func(a, b string) {
		edges[a] = append(edges[a], b)
		edges[b] = append(edges[b], a)
	}
	assets := map[string]*asset{}
	for i := range list {
		d := &list[i]
		assets[d.Name] = d
		d.Environment = labels[memberKey(*d)]
		d.EnvironmentID = ""
		if _, ok := edges[d.Name]; d.Environment != "" && !ok {
			edges[d.Name] = nil
		}
		for _, peer := range d.LLDPPeers {
			if peer.Reciprocal && d.Name < peer.Name {
				add(d.Name, peer.Name)
			}
		}
	}
	if planned == nil {
		p := infer(list)
		planned = &p
	}
	for _, u := range planned.Uplinks {
		add(u.Leaf, u.Spine)
	}
	for _, h := range planned.Hosts {
		for _, c := range h.Connections {
			add(h.Name, c.Leaf)
		}
	}
	groups := []environment{}
	index := map[string]int{}
	visited := map[string]bool{}
	labelOf := func(name string) string {
		if d := assets[name]; d != nil {
			return d.Environment
		}
		return ""
	}
	for _, start := range keys(edges) {
		if visited[start] {
			continue
		}
		g := environment{Members: []string{start}, Label: labelOf(start)}
		visited[start] = true
		if g.Label == "" {
			for j := 0; j < len(g.Members); j++ {
				name := g.Members[j]
				for _, peer := range edges[name] {
					if label := labelOf(peer); label != "" {
						if g.Label != "" && label != g.Label {
							g.Conflict = true
						}
						g.Label = label
					} else if !visited[peer] {
						visited[peer] = true
						g.Members = append(g.Members, peer)
					}
				}
			}
		}
		if g.Conflict {
			g.Label = ""
		}
		var first int64
		for _, name := range g.Members {
			if d := assets[name]; d != nil && (first == 0 || d.ID < first) {
				first = d.ID
				g.ID = memberKey(*d)
			}
		}
		if g.ID == "" {
			g.ID = "plan:" + planned.Name + "/" + start
			if g.Label == "" && !g.Conflict {
				g.Label = labels[g.ID]
			}
		}
		if g.Label != "" && first != 0 {
			g.ID = "label:" + g.Label
		}
		if n, ok := index[g.ID]; ok {
			groups[n].Members = append(groups[n].Members, g.Members...)
		} else {
			index[g.ID] = len(groups)
			groups = append(groups, g)
		}
	}
	// Assign only after traversal. Inherited names must not become new
	// boundaries based on iteration order.
	for _, g := range groups {
		for _, name := range g.Members {
			if d := assets[name]; d != nil {
				d.EnvironmentID = g.ID
				d.Environment = g.Label
			}
		}
	}
	return groups
}

type inventoryQuery interface {
	Query(string, ...any) (*sql.Rows, error)
}

func (i inventory) readEnvironments(db inventoryQuery) ([]asset, []environment, error) {
	list, err := readAssets(db)
	if err != nil {
		return nil, nil, err
	}
	rows, err := db.Query("SELECT anchor,label FROM environment_labels")
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	labels := map[string]string{}
	for rows.Next() {
		var key, value string
		if err = rows.Scan(&key, &value); err != nil {
			return nil, nil, err
		}
		labels[key] = value
	}
	if err = rows.Err(); err != nil {
		return nil, nil, err
	}
	return list, environments(list, i.planned, labels), nil
}

func validEnvironment(label string) bool {
	return utf8.RuneCountInString(label) <= 48 && strings.IndexFunc(label, unicode.IsControl) < 0
}

func setEnvironment(tx *sql.Tx, key, label string) error {
	if label == "" {
		_, err := tx.Exec("DELETE FROM environment_labels WHERE anchor=?", key)
		return err
	}
	_, err := tx.Exec("INSERT INTO environment_labels(anchor,label) VALUES(?,?) ON CONFLICT(anchor) DO UPDATE SET label=excluded.label", key, label)
	return err
}

func (i inventory) environmentLabels(w http.ResponseWriter, r *http.Request) {
	fail := func() { http.Error(w, "Environment labels unavailable", 500) }
	if r.Method == "GET" {
		_, groups, err := i.readEnvironments(i.db)
		if err != nil {
			fail()
			return
		}
		json.NewEncoder(w).Encode(groups)
		return
	}
	var in struct {
		ID      string
		Label   *string
		Count   int
		Devices []int64
	}
	if !readInput(w, r, &in) {
		return
	}
	if in.Label == nil || (in.ID == "") == (len(in.Devices) == 0) {
		http.Error(w, "Missing environment or label", 400)
		return
	}
	label := strings.TrimSpace(*in.Label)
	if !validEnvironment(label) {
		http.Error(w, "Invalid environment label", 400)
		return
	}
	tx, err := i.db.BeginTx(r.Context(), nil)
	if err != nil {
		fail()
		return
	}
	defer tx.Rollback()
	list, groups, err := i.readEnvironments(tx)
	if err != nil {
		fail()
		return
	}
	targets := []string{}
	if in.ID != "" {
		found := false
		for _, g := range groups {
			if g.ID == in.ID && len(g.Members) == in.Count {
				found = true
			}
		}
		if !found {
			http.Error(w, "Topology changed. Refresh the page.", 409)
			return
		}
		for _, d := range list {
			if d.EnvironmentID == in.ID {
				targets = append(targets, memberKey(d))
			}
		}
		if len(targets) == 0 {
			targets = append(targets, in.ID)
		}
	} else {
		requested := map[int64]bool{}
		for _, id := range in.Devices {
			requested[id] = true
		}
		for _, d := range list {
			if requested[d.ID] {
				targets = append(targets, memberKey(d))
			}
		}
		if len(targets) != len(in.Devices) {
			http.Error(w, "Invalid device selection", 409)
			return
		}
		in.ID = "devices"
		in.Count = len(targets)
	}
	for _, key := range targets {
		if err = setEnvironment(tx, key, label); err != nil {
			fail()
			return
		}
	}
	if tx.Commit() != nil {
		fail()
		return
	}
	auditEntry(r).Target = in.ID + " · " + label + " · " + strconv.Itoa(in.Count)
	w.WriteHeader(204)
}
