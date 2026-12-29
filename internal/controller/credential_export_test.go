package controller

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"io"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/yeka/zip"
)

func TestCredentialExport(t *testing.T) {
	inv, h := testController(t)
	save := func(c credentialInput) int64 {
		t.Helper()
		var result struct{ ID int64 }
		qosCall(t, h, "POST", "credentials", scenarioToken, c, 201, &result)
		return result.ID
	}
	key, err := generateSSHKey()
	if err != nil {
		t.Fatal(err)
	}
	secret := "=sample,\"测试\""
	a := save(credentialInput{Name: "@机柜,一", User: "collector", Kind: "password", Secret: secret})
	b := save(credentialInput{Name: "device-key", User: "ops", Kind: "key", Secret: key})
	c := save(credentialInput{Name: "controller-ref", User: "ops", Kind: "controller"})
	save(credentialInput{Name: "not-selected", User: "other", Kind: "password", Secret: "must-not-export"})
	login := func(token string) string {
		t.Helper()
		var session identity
		qosCall(t, h, "POST", "session", token, nil, 200, &session)
		return "Session " + session.Session
	}
	admin := login(scenarioToken)
	var delegated accessKey
	qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "admin", "Days": 1, "Permissions": []string{"credentials"}}, 201, &delegated)
	const passphrase = "825193"
	download := func(auth, token, pass string, ids []int64, status int) []byte {
		t.Helper()
		data, err := json.Marshal(credentialExport{IDs: ids, Token: token, Passphrase: pass})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "http://127.0.0.1:8080/api/v1/credentials/export", bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", auth)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("got status %d, want %d with no-store", w.Code, status)
		}
		if status == 200 {
			if w.Header().Get("Content-Type") != "application/zip" || !strings.Contains(w.Header().Get("Content-Disposition"), "attachment;") {
				t.Fatal("missing attachment headers")
			}
		} else if w.Header().Get("Content-Disposition") != "" || bytes.HasPrefix(w.Body.Bytes(), []byte("PK")) {
			t.Fatal("partial archive on failure")
		}
		for _, v := range []string{secret, key, scenarioToken, passphrase, "must-not-export"} {
			if bytes.Contains(w.Body.Bytes(), []byte(v)) {
				t.Fatal("sensitive response")
			}
		}
		return w.Body.Bytes()
	}
	ids := []int64{a, b, c}
	download("Bearer "+scenarioToken, scenarioToken, passphrase, ids, 403)
	download(login(delegated.Token), scenarioToken, passphrase, ids, 403)
	manager := login(delegated.Token)
	download(manager, delegated.Token, passphrase, ids, 403)
	qosCall(t, h, "GET", "credentials/export", delegated.Token, nil, 403, nil)
	var exporter accessKey
	qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{
		"Name": "backup", "Days": 1, "Permissions": []string{"credential_export"},
	}, 201, &exporter)
	var choices []map[string]any
	qosCall(t, h, "GET", "credentials/export", exporter.Token, nil, 200, &choices)
	if len(choices) != 4 {
		t.Fatal("missing credential choices")
	}
	for _, item := range choices {
		if len(item) != 4 || item["ID"] == nil || item["Name"] == nil || item["Kind"] == nil || item["User"] == nil {
			t.Fatal("unexpected credential metadata")
		}
	}
	qosCall(t, h, "GET", "credentials", exporter.Token, nil, 403, nil)
	qosCall(t, h, "POST", "credentials", exporter.Token, credentialInput{}, 403, nil)
	download("Bearer "+exporter.Token, exporter.Token, passphrase, ids, 403)
	session := login(exporter.Token)
	download(session, scenarioToken, passphrase, ids, 403)
	download(session, exporter.Token, passphrase, ids, 200)
	tokenPath := "tokens/" + strconv.FormatInt(exporter.ID, 10)
	qosCall(t, h, "PATCH", tokenPath, scenarioToken, map[string]any{"Permissions": []string{"credentials"}}, 204, nil)
	download(session, exporter.Token, passphrase, ids, 403)
	qosCall(t, h, "PATCH", tokenPath, scenarioToken, map[string]any{"Permissions": []string{"credentials", "credential_export"}}, 204, nil)
	download(session, exporter.Token, passphrase, ids, 200)
	qosCall(t, h, "DELETE", tokenPath, scenarioToken, nil, 204, nil)
	download(session, exporter.Token, passphrase, ids, 401)
	download(admin, "wrong", passphrase, ids, 403)
	download(admin, scenarioToken, scenarioToken, ids, 400)
	download(admin, scenarioToken, "82519", ids, 400)
	download(admin, scenarioToken, " 82519 ", ids, 400)
	download(admin, scenarioToken, passphrase, nil, 400)
	download(admin, scenarioToken, passphrase, []int64{a, a}, 400)
	download(admin, scenarioToken, passphrase, []int64{a, 99999}, 409)
	data := download(admin, scenarioToken, passphrase, ids, 200)
	download(admin, "", passphrase, ids, 403)
	unpack := func(password string) ([]byte, error) {
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		if len(z.File) != 1 || z.File[0].Name != "credentials.csv" || !z.File[0].IsEncrypted() {
			t.Fatal("missing encrypted CSV")
		}
		f := z.File[0]
		f.SetPassword(password)
		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer r.Close()
		return io.ReadAll(r)
	}
	if _, err := unpack("incorrect-file-password"); err == nil {
		t.Fatal("wrong passphrase accepted")
	}
	plain, err := unpack(passphrase)
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(plain, []byte("\xef\xbb\xbf")))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"Name", "User", "Kind", "Secret", "EscapedFields"},
		{"'@机柜,一", "collector", "password", "'" + secret, "Name,Secret"},
		{"device-key", "ops", "key", key, ""},
		{"controller-ref", "ops", "controller", "", ""},
	}
	if !reflect.DeepEqual(records, want) {
		t.Fatal("CSV selection, escaping or multiline key mismatch")
	}
	var count int
	if err := inv.db.QueryRow("SELECT count(*) FROM operations WHERE action='credential.export' AND actor='admin' AND status=200 AND target='CSV × 3'").Scan(&count); err != nil || count != 1 {
		t.Fatal("missing export audit")
	}
	for _, v := range []string{secret, key, scenarioToken, passphrase} {
		if err := inv.db.QueryRow("SELECT count(*) FROM operations WHERE instr(actor||action||target,?)>0", v).Scan(&count); err != nil || count != 0 {
			t.Fatal("sensitive audit data")
		}
	}
	for range 4 {
		download(admin, "wrong", passphrase, ids, 403)
	}
	download(admin, scenarioToken, passphrase, ids, 403)
}
