package controller

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/driver"
)

func TestSwitchModelAliases(t *testing.T) {
	inv, h := testController(t)
	for k, tc := range []struct{ legacy, model string }{{"onyx-ssh", driver.NvidiaSN2010}, {"nxos-ssh", driver.Cisco93180}} {
		id := k + 1
		name := fmt.Sprintf("leaf-%d", id)
		if _, err := inv.db.Exec(`INSERT INTO devices(id,name,driver,target,snapshot) VALUES(?,?,?,?,'{"Interfaces":[{"Name":"Eth1/1"}]}')`, id, name, tc.legacy, name); err != nil {
			t.Fatal(err)
		}
		if _, err := inv.db.Exec(`INSERT INTO switch_ports(asset,body) VALUES(?,'{"Revision":4}')`, id); err != nil {
			t.Fatal(err)
		}
		qosCall(t, h, "PUT", fmt.Sprintf("devices/%d", id), scenarioToken, deviceInput{Name: name, Driver: tc.model, Target: name}, 200, nil)
		var stored string
		if err := inv.db.QueryRow(`SELECT driver FROM devices JOIN switch_ports ON asset=id WHERE id=? AND snapshot IS NOT NULL`, id).Scan(&stored); err != nil || stored != tc.legacy {
			t.Fatal("editing a legacy driver detached the existing snapshot or port policy", stored, err)
		}
		a := deviceInput{Driver: tc.model, Target: "leaf"}
		if err := a.validateDirect(); err != nil {
			t.Fatal(err)
		}
	}
	a := deviceInput{Driver: driver.MaipuNSS5820, Target: "leaf"}
	if err := a.validateDirect(); err != nil || a.Target != "leaf:22" {
		t.Fatal(a, err)
	}
	if period, timeout := inv.diagnosticTiming(a.Driver); period != 5*time.Second || timeout <= period {
		t.Fatal(period, timeout)
	}
	a.Driver = "maipu-ssh"
	if a.validateDirect() == nil {
		t.Fatal("accepted generic vendor driver")
	}
}

func TestHuaweiCredentials(t *testing.T) {
	inv, h := testController(t)
	c := credentialInput{Name: "ge", User: "reader", Kind: "password", Secret: "test-only"}
	a := deviceInput{Name: "leaf-1", Driver: driver.HuaweiS5720S, Target: "leaf", Credential: &c}
	qosCall(t, h, "POST", "devices", scenarioToken, a, 400, nil)
	qosCall(t, h, "POST", "devices/test", scenarioToken, a, 400, nil)
	var profile struct{ ID int64 }
	qosCall(t, h, "POST", "credentials", scenarioToken, c, 201, &profile)
	a.Credential, a.CredentialID = nil, profile.ID
	var saved struct{ ID int64 }
	qosCall(t, h, "POST", "devices", scenarioToken, a, 200, &saved)
	var target string
	var id int64
	if err := inv.db.QueryRow("SELECT target,credential FROM devices JOIN device_credentials ON id=device WHERE id=?", saved.ID).Scan(&target, &id); err != nil || target != "leaf:23" {
		t.Fatal(target, err)
	}
	d, err := inv.openDevice(a.Driver, target, id)
	if err != nil || d.Capabilities().Transport != "telnet" || driver.HasSwitchQoS(a.Driver) {
		t.Fatal(err)
	}
	a.Name, a.Target, a.Driver = "leaf-2", "leaf2", driver.MaipuNSS5820
	qosCall(t, h, "POST", "devices", scenarioToken, a, 200, nil)
	d, err = inv.openDevice(a.Driver, "leaf2:22", id)
	if err != nil || d.Capabilities().Transport != "ssh" {
		t.Fatal("shared password did not select SSH", err)
	}
	var list struct{ Items []credentialInfo }
	qosCall(t, h, "GET", "credentials", scenarioToken, nil, 200, &list)
	if len(list.Items) != 1 || list.Items[0].Kind != "password" || list.Items[0].Uses != 2 {
		t.Fatal(list)
	}
	path := fmt.Sprintf("credentials/%d", id)
	c.Secret = "rotated"
	qosCall(t, h, "PUT", path, scenarioToken, c, 200, nil)
	c.Secret = "bad\rline"
	qosCall(t, h, "PUT", path, scenarioToken, c, 400, nil)
	c.Kind, c.Secret = "controller", ""
	qosCall(t, h, "PUT", path, scenarioToken, c, 400, nil)
	if current, err := inv.readCredential(inv.db, id); err != nil || current.Secret != "rotated" {
		t.Fatal("invalid edit replaced shared password")
	}
	c.Name = "ssh-only"
	qosCall(t, h, "POST", "credentials", scenarioToken, c, 201, &profile)
	a.Name, a.Target, a.Driver, a.CredentialID = "leaf-3", "leaf3", driver.HuaweiS5720S, profile.ID
	qosCall(t, h, "POST", "devices", scenarioToken, a, 400, nil)
	qosCall(t, h, "POST", "devices/test", scenarioToken, a, 400, nil)
	if _, err = driver.Open(driver.HuaweiS5720S, "leaf"); err == nil {
		t.Fatal("accepted SSH alias")
	}
	if v, err := deviceAddress(driver.HuaweiS5720S, "leaf:2323"); err != nil || v != "leaf:2323" {
		t.Fatal(v, err)
	}
	prefix, err := driver.PortPrefix(driver.HuaweiS5720S)
	if err != nil || portNumber(prefix+"28") != 28 || portNumber(prefix+"29") != 0 || portNumber("MEth0/0/1") != 0 {
		t.Fatal(prefix, err)
	}
}

func TestLegacyTelnetPassword(t *testing.T) {
	inv, h := testController(t)
	old := credentialInput{Name: "legacy", Kind: "telnet-password", User: "reader", Secret: "test-only"}
	nonce := make([]byte, inv.vault.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		t.Fatal(err)
	}
	raw := inv.vault.Seal(nonce, nonce, []byte(old.Secret), old.aad(17))
	if _, err := inv.db.Exec("INSERT INTO ssh_credentials(id,name,username,kind,encrypted) VALUES(17,?,?,?,?)", old.Name, old.User, old.Kind, raw); err != nil {
		t.Fatal(err)
	}
	var list struct{ Items []credentialInfo }
	qosCall(t, h, "GET", "credentials", scenarioToken, nil, 200, &list)
	if len(list.Items) != 1 || list.Items[0].Kind != "password" || list.Items[0].ID != 17 {
		t.Fatal(list)
	}
	for _, mode := range []string{driver.HuaweiS5720S, driver.MaipuNSS5820} {
		if _, err := inv.openDevice(mode, "leaf:23", 17); err != nil {
			t.Fatal(mode, err)
		}
	}
	edit := credentialInput{Name: "renamed", Kind: "password", User: old.User}
	qosCall(t, h, "PUT", "credentials/17", scenarioToken, edit, 200, nil)
	got, err := inv.readCredential(inv.db, 17)
	if err != nil || got.Kind != "password" || got.Secret != old.Secret || got.Name != edit.Name {
		t.Fatal("legacy edit failed", err)
	}
}

func TestReadOnlyNetworkModels(t *testing.T) {
	inv, h := testController(t)
	for i, tc := range []struct{ mode, chassis string }{{driver.H3CComware, "MSR36-40"}, {driver.H3CComware, "WX2510H"}, {driver.NetworkOSE550, "E550 24T16X"}} {
		name := fmt.Sprintf("edge-%d", i)
		a := deviceInput{Name: name, Driver: tc.mode, Target: name}
		if err := a.validateDirect(); err != nil || a.Target != name+":22" {
			t.Fatal(a, err)
		}
		snap := fmt.Sprintf(`{"ProductModel":%q,"Interfaces":[{"Name":"port1"}]}`, tc.chassis)
		if _, err := inv.db.Exec("INSERT INTO devices(id,name,driver,target,snapshot) VALUES(?,?,?,?,?)", i+1, name, tc.mode, a.Target, snap); err != nil {
			t.Fatal(err)
		}
		path := fmt.Sprintf("devices/%d/ports?name=%s", i+1, name)
		qosCall(t, h, "GET", path, scenarioToken, nil, 200, nil)
		qosCall(t, h, "PUT", path, scenarioToken, map[string]any{"Ports": []string{"port1"}, "Settings": switchPort{LLDP: "on"}}, 400, nil)
	}
}

func TestSwitchConnectionIdentity(t *testing.T) {
	const expected = driver.UnsupportedModel("H3C Comware 7")
	for _, tc := range []struct {
		name, mode, product, version, match string
		err                                 error
		code                                int
	}{
		{"supported", driver.H3CComware, "S7503E-M", "7.1.070, Release 7596P07", "matched", nil, 200},
		{"wrong model", driver.H3CComware, "MSR-other", "7.1.064", "mismatch", expected.Detected("MSR-other", "7.1.064"), 502},
		{"missing model", driver.H3CComware, "", "7.1.064", "unknown", expected.Detected("", "7.1.064"), 502},
		{"unrecognized", driver.H3CComware, "", "", "unknown", expected, 502},
		{"partial read", driver.NetworkOSE550, "E550 24T16X", "7.2.5.r1", "matched", errors.New("sensitive output"), 502},
		{"simulator", "fakenos", "", "", "generic", nil, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inv, h := syncController(t, ":memory:", func(context.Context) (driver.Snapshot, error) {
				var unsupported driver.UnsupportedModel
				if errors.As(tc.err, &unsupported) {
					return driver.Snapshot{}, tc.err
				}
				return driver.Snapshot{Hostname: "leaf1", ProductModel: tc.product, ProductVersion: tc.version, Interfaces: []driver.Interface{{Name: "port1"}}}, tc.err
			})
			var result connectionTestResult
			qosCall(t, h, "POST", "devices/test", scenarioToken, deviceInput{Driver: tc.mode, Target: "lab"}, tc.code, &result)
			if result.ProductModel != tc.product || result.ProductVersion != tc.version || result.DriverMatch != tc.match {
				t.Fatal(result)
			}
			if tc.err == nil && (result.Interfaces != 1 || result.Hostname != "leaf1" || result.Error != "") {
				t.Fatal(result)
			}
			if tc.err != nil && (result.Error == "" || result.Error == "sensitive output" || result.Interfaces != 0) {
				t.Fatal(result)
			}
			var n int
			if err := inv.db.QueryRow("SELECT count(*) FROM devices").Scan(&n); err != nil || n != 0 {
				t.Fatal(err, n)
			}
		})
	}
}
