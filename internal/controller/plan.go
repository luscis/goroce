package controller

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"

	"github.com/luscis/goroce/internal/fabric"

	_ "modernc.org/sqlite"
)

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
