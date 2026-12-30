package controller

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/luscis/goroce/internal/tokenfile"

	"github.com/luscis/goroce/internal/driver"
)

// Enroll uses the same HTTP endpoints as the browser. Existing devices must match exactly.
func Enroll(fs *flag.FlagSet, args []string) error {
	tokenFile := fs.String("token-file", "", "Controller API token file")
	file := fs.String("file", "", "JSON device inventory file")
	port := fs.Int("port", 8080, "Local controller API port")
	parallel := fs.Int("parallel", 6, "Concurrent scans, from 1 to 6")
	scan := fs.Bool("scan", false, "Scan connected devices, skipping servers awaiting join")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *parallel < 1 || *parallel > 6 {
		return fmt.Errorf("parallel must be 1-6")
	}
	token, err := tokenfile.Load(*tokenFile, *port, false)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(*file)
	if err != nil {
		return err
	}
	var wanted, existing []asset
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&wanted); err != nil {
		return err
	}
	if dec.Decode(new(any)) != io.EOF || len(wanted) == 0 {
		return fmt.Errorf("expected one non-empty JSON array")
	}
	for _, a := range wanted {
		if a.Snapshot != nil {
			return fmt.Errorf("%s: use Plan for expected NICs and connections. Snapshots come from scans", a.Name)
		}
		if a.Plan != nil {
			if err := a.Plan.validate(); err != nil {
				return fmt.Errorf("%s: %s", a.Name, cliMessages.Replace(err.Error()))
			}
		}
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
	byTarget := map[string]string{}
	for _, a := range existing {
		names[a.Name] = a
		byTarget[a.Target] = a.Name
	}
	var failures atomic.Int32
	sem := make(chan struct{}, *parallel)
	var wg sync.WaitGroup
	defer wg.Wait()
	for _, a := range wanted {
		if a.Driver == "" {
			a.Driver = driver.LinuxSSH
			if a.AccessMethod == "" && a.CredentialID == 0 {
				a.AccessMethod = accessJoin
			}
		}
		a.Driver, a.AccessMethod, err = normalizeAccess(a.Driver, a.AccessMethod)
		if err != nil || a.AccessMethod == accessJoin && a.CredentialID != 0 || a.AccessMethod == accessTelnet && a.CredentialID <= 0 {
			return fmt.Errorf("invalid access method or credential for %s", a.Name)
		}
		pending := a.AccessMethod == accessJoin
		if a.CredentialID > 0 || pending {
			a.Target, err = deviceAddress(a.AccessMethod, a.Target)
			if err != nil {
				return err
			}
		}
		if a.Name == "" {
			a.Name = byTarget[a.Target]
		}
		if old, ok := names[a.Name]; ok {
			pending = old.ConnectionStatus == "pending"
			if old.AccessMethod != a.AccessMethod || driver.ModelDriver(old.Driver) != driver.ModelDriver(a.Driver) || old.Target != a.Target || (a.CredentialID != 0 && old.CredentialID != a.CredentialID) {
				return fmt.Errorf("conflict: %s", a.Name)
			}
			a.ID = old.ID
			if a.Plan != nil && (old.Plan == nil || !maps.Equal(old.Plan.ports(), a.Plan.ports())) {
				if old.Plan != nil {
					return fmt.Errorf("%s: plan conflict. Review and confirm each change in Servers > Plan review", a.Name)
				}
				if err = request("PUT", fmt.Sprintf("/%d/plan", a.ID), planEdit{Revision: &old.Revision, Plan: a.Plan}, nil); err != nil {
					return fmt.Errorf("%s: %w", a.Name, err)
				}
				old.Plan = a.Plan
				old.Revision++
				names[a.Name] = old
			}
		} else {
			var result struct{ ID int64 }
			if err = request("POST", "", deviceInput{Plan: a.Plan, Name: a.Name, Driver: a.Driver, AccessMethod: a.AccessMethod, Target: a.Target, CredentialID: a.CredentialID}, &result); err != nil {
				return fmt.Errorf("%s: %w", a.Name, err)
			}
			a.ID = result.ID
			if pending {
				a.ConnectionStatus = "pending"
			}
			if a.Name == "" {
				a.Name = pendingLabel(a.Target)
			}
			names[a.Name] = a
			byTarget[a.Target] = a.Name
		}
		if a.Name == pendingLabel(a.Target) {
			fmt.Printf("%d %s - awaiting hostname\n", a.ID, a.Target)
			if pending {
				fmt.Printf("Run goroce invite -target %s\n", a.Target)
				continue
			}
		} else if pending {
			fmt.Printf("%d %s · awaiting join (download the script in Servers or run goroce invite -name %s -target %s)\n", a.ID, a.Name, a.Name, a.Target)
			continue
		} else {
			fmt.Printf("%d %s\n", a.ID, a.Name)
		}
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
		r.Header.Set("X-GoRoCE-Client", "cli")
		resp, err := client.Do(r)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode/100 != 2 {
			return cliResponseError(resp)
		}
		if resp.StatusCode == 204 {
			return nil
		}
		return json.NewDecoder(resp.Body).Decode(out)
	}

}
