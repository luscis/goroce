package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// enroll uses the same HTTP endpoints as the browser. Existing devices must match exactly.
func enroll(fs *flag.FlagSet) error {
	tokenFile := fs.String("token-file", "", "private device API bearer token file")
	file := fs.String("file", "", "JSON array of Name, Driver, Target and optional CredentialID")
	port := fs.Int("port", 8080, "local API port")
	parallel := fs.Int("parallel", 6, "concurrent scans (1-6)")
	scan := fs.Bool("scan", false, "scan after enrollment")
	if err := fs.Parse(os.Args[2:]); err != nil {
		return err
	}
	if *parallel < 1 || *parallel > 6 {
		return fmt.Errorf("parallel must be 1-6")
	}
	token, err := deviceToken(*tokenFile, *port, false)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(*file)
	if err != nil {
		return err
	}
	var wanted, existing []asset
	if err = json.Unmarshal(data, &wanted); err != nil {
		return err
	}
	api := localAPI(*port, token)
	request := func(method, path string, in, out any) error { return api(method, "/devices"+path, in, out) }
	if err = request("GET", "", nil, &existing); err != nil {
		return err
	}
	if err = request("POST", "/auth", nil, nil); err != nil {
		return err
	}
	names := map[string]asset{}
	for _, a := range existing {
		names[a.Name] = a
	}
	var failures atomic.Int32
	sem := make(chan struct{}, *parallel)
	var wg sync.WaitGroup
	defer wg.Wait()
	for _, a := range wanted {
		if a.CredentialID > 0 {
			a.Target, err = managementAddress(a.Target)
			if err != nil {
				return err
			}
		}
		if old, ok := names[a.Name]; ok {
			if old.Driver != a.Driver || old.Target != a.Target || (a.CredentialID != 0 && old.CredentialID != a.CredentialID) {
				return fmt.Errorf("conflict: %s", a.Name)
			}
			a.ID = old.ID
		} else {
			var result struct{ ID int64 }
			if err = request("POST", "", deviceInput{Name: a.Name, Driver: a.Driver, Target: a.Target, CredentialID: a.CredentialID}, &result); err != nil {
				return fmt.Errorf("%s: %w", a.Name, err)
			}
			a.ID = result.ID
			names[a.Name] = a
		}
		fmt.Printf("%d %s\n", a.ID, a.Name)
		if !*scan {
			continue
		}
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			var snap json.RawMessage
			if e := request("POST", fmt.Sprintf("/%d/scan", a.ID), nil, &snap); e != nil {
				fmt.Fprintf(os.Stderr, "%s: %v\n", a.Name, e)
				failures.Add(1)
			}
		}()
	}
	wg.Wait()
	if n := failures.Load(); n != 0 {
		return fmt.Errorf("%d scans failed", n)
	}
	return nil
}

func localAPI(port int, token string) func(string, string, any, any) error {
	base := fmt.Sprintf("http://127.0.0.1:%d/api/v1", port)
	client := http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return func(method, path string, in, out any) error {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		r, err := http.NewRequest(method, base+path, bytes.NewReader(b))
		if err != nil {
			return err
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+token)
		resp, err := client.Do(r)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode/100 != 2 {
			msg, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
			return fmt.Errorf("%s %s", resp.Status, msg)
		}
		if resp.StatusCode == 204 {
			return nil
		}
		return json.NewDecoder(resp.Body).Decode(out)
	}

}
