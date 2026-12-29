package controller

import (
	"crypto/rand"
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
