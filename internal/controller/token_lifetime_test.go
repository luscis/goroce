package controller

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/tokenfile"
)

func checkLoginSession(t *testing.T, h http.Handler, session string, status int) {
	t.Helper()
	req := httptest.NewRequest("GET", "http://127.0.0.1:8080/api/v1/session", nil)
	req.Header.Set("Authorization", "Session "+session)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != status {
		t.Fatalf("session status %d, want %d", w.Code, status)
	}
}

func TestAdminLifetimeAndRecovery(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	file := filepath.Join(t.TempDir(), "admin.token")
	legacy := strings.Repeat("t", 43)
	if err = os.WriteFile(file, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	inv := inventory{db: db, admin: fileAdministrator(file, 30)}
	h, err := inv.handler(http.NotFoundHandler(), "")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	backdate := func(remaining time.Duration) {
		stamp := now.Add(-30*24*time.Hour + remaining)
		if err := os.Chtimes(file, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	backdate(time.Minute)
	var session identity
	qosCall(t, h, "POST", "session", legacy, nil, 200, &session)
	if session.Expires != now.Unix()+60 || session.TokenExpires != session.Expires {
		t.Fatal("session must end with administrator token")
	}
	var delegated accessKey
	qosCall(t, h, "POST", "tokens", legacy, map[string]any{"Name": "test", "Days": 1, "Permissions": []string{"scan"}}, 201, &delegated)
	backdate(-time.Minute)
	qosCall(t, h, "GET", "tokens", legacy, nil, 401, nil)
	checkLoginSession(t, h, session.Session, 401)
	qosCall(t, h, "POST", "devices/auth", delegated.Token, nil, 204, nil)
	var previous string
	for range 2 {
		if err = tokenfile.Reset(file); err != nil {
			t.Fatal(err)
		}
		token, issued, err := tokenfile.Read(file)
		if err != nil || token == previous {
			t.Fatal("expected a new administrator token")
		}
		if previous != "" {
			qosCall(t, h, "GET", "tokens", previous, nil, 401, nil)
			checkLoginSession(t, h, session.Session, 401)
		}
		qosCall(t, h, "POST", "session", token, nil, 200, &session)
		if session.TokenExpires != issued.Unix()+30*86400 || session.Expires >= session.TokenExpires {
			t.Fatal("invalid recovered token lifetime")
		}
		checkLoginSession(t, h, session.Session, 200)
		previous = token
	}
	backdate(-time.Minute)
	qosCall(t, h, "GET", "tokens", previous, nil, 200, nil)
	if err = os.Remove(file); err != nil {
		t.Fatal(err)
	}
	qosCall(t, h, "GET", "tokens", previous, nil, 401, nil)
	qosCall(t, h, "POST", "devices/auth", delegated.Token, nil, 204, nil)
}

func TestRotateAccessToken(t *testing.T) {
	inv, h := testController(t)
	var old, next accessKey
	qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "operator", "Days": 7, "Permissions": []string{"scan", "credential_export"}}, 201, &old)
	var session identity
	qosCall(t, h, "POST", "session", old.Token, nil, 200, &session)
	if session.TokenExpires != old.Expires {
		t.Fatal("token expiry missing")
	}
	path := "tokens/" + strconv.FormatInt(old.ID, 10)
	qosCall(t, h, "POST", path+"/rotate", old.Token, nil, 403, nil)
	if _, err := inv.db.Exec("UPDATE access_tokens SET created=created-3600, expires=expires-3600 WHERE id=?", old.ID); err != nil {
		t.Fatal(err)
	}
	qosCall(t, h, "POST", path+"/rotate", scenarioToken, nil, 200, &next)
	if next.ID != old.ID || next.Name != old.Name || next.Token == old.Token || next.Expires-next.Created != 7*86400 || next.Expires < old.Expires || !reflect.DeepEqual(next.Permissions, old.Permissions) {
		t.Fatal("invalid rotation")
	}
	qosCall(t, h, "POST", "devices/auth", old.Token, nil, 401, nil)
	checkLoginSession(t, h, session.Session, 401)
	qosCall(t, h, "GET", "credentials/export", next.Token, nil, 200, nil)
	var count int
	if err := inv.db.QueryRow("SELECT count(*) FROM operations WHERE action='token.rotate' AND status=200 AND instr(target,?)=0 AND instr(target,?)=0", old.Token, next.Token).Scan(&count); err != nil || count != 1 {
		t.Fatal("invalid rotation audit")
	}
	qosCall(t, h, "DELETE", path, scenarioToken, nil, 204, nil)
	qosCall(t, h, "POST", path+"/rotate", scenarioToken, nil, 409, nil)
}

func TestLabRoleLifetime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "operator")
	old := strings.Repeat("o", 43)
	if err := os.WriteFile(path, []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	m := monitor{roles: map[string]tokenSource{
		"operator": fileTokenSource(path, tokenfile.DefaultDays),
		"reviewer": staticTokenSource("review"),
	}}
	if m.labRole("Bearer "+old) != "operator" {
		t.Fatal("active lab token refused")
	}
	expired := time.Now().Add(-31 * 24 * time.Hour)
	if err := os.Chtimes(path, expired, expired); err != nil {
		t.Fatal(err)
	}
	if m.labRole("Bearer "+old) != "" || m.labRole("Bearer review") != "reviewer" {
		t.Fatal("incorrect role expiry")
	}
	if err := tokenfile.Reset(path); err != nil {
		t.Fatal(err)
	}
	next, _, err := tokenfile.Read(path)
	if err != nil || m.labRole("Bearer "+next) != "operator" || m.labRole("Bearer "+old) != "" {
		t.Fatal("incorrect role rotation")
	}
	m.roles["reviewer"] = staticTokenSource(next)
	if m.labRole("Bearer "+next) != "" {
		t.Fatal("accepted a token shared between roles")
	}
}

func TestRotateDefaultToken(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	path := filepath.Join(t.TempDir(), "admin.token")
	original, err := tokenfile.Load(path, 8080, true)
	if err != nil {
		t.Fatal(err)
	}
	inv := inventory{db: db, admin: fileAdministrator(path, 14)}
	h, err := inv.handler(http.NotFoundHandler(), "")
	if err != nil {
		t.Fatal(err)
	}
	var first, second identity
	for _, dest := range []*identity{&first, &second} {
		qosCall(t, h, "POST", "session", original, nil, 200, dest)
	}
	var delegated accessKey
	qosCall(t, h, "POST", "tokens", original, map[string]any{"Name": "download", "Days": 5, "Permissions": []string{"credential_export"}}, 201, &delegated)
	var list []accessKey
	qosCall(t, h, "GET", "tokens", original, nil, 200, &list)
	if len(list) != 2 || !list[0].Default || list[0].Token != "" || list[0].Expires != first.TokenExpires || list[0].Expires-list[0].Created != 14*86400 {
		t.Fatal("bad default metadata")
	}
	for _, route := range []string{"tokens/0", "tokens/default"} {
		qosCall(t, h, "PATCH", route, original, map[string]any{"Permissions": []string{"scan"}}, 400, nil)
		qosCall(t, h, "DELETE", route, original, nil, 400, nil)
	}
	const route = "tokens/default/rotate"
	qosCall(t, h, "POST", route, delegated.Token, nil, 403, nil)
	qosCall(t, h, "POST", route, original, nil, 403, nil)
	rotate := func(token string, status int) accessKey {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"Token": token})
		req := httptest.NewRequest("POST", "http://127.0.0.1:8080/api/v1/"+route, strings.NewReader(string(body)))
		req.Header.Set("Authorization", "Session "+first.Session)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("rotation returned %d, want %d", w.Code, status)
		}
		var result accessKey
		if status == 200 && (w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &result) != nil) {
			t.Fatal("invalid rotation response")
		}
		return result
	}
	rotate("wrong", 403)
	checkLoginSession(t, h, first.Session, 200)
	next := rotate(original, 200)
	actual, issued, err := tokenfile.Read(path)
	if err != nil || actual == original || actual != next.Token || !next.Default || next.Created != issued.Unix() || next.Expires-next.Created != 14*86400 {
		t.Fatal("wrong default token or TTL")
	}
	for _, session := range []identity{first, second} {
		checkLoginSession(t, h, session.Session, 401)
	}
	qosCall(t, h, "GET", "tokens", original, nil, 401, nil)
	qosCall(t, h, "GET", "tokens", next.Token, nil, 200, &list)
	if len(list) != 2 || list[0].Token != "" || list[0].Expires != next.Expires || list[1].ID != delegated.ID {
		t.Fatal("bad list after rotation")
	}
	qosCall(t, h, "GET", "credentials/export", delegated.Token, nil, 200, nil)
	var count int
	if err := db.QueryRow("SELECT count(*) FROM operations WHERE action='token.rotate' AND target='Default administrator token' AND status=200").Scan(&count); err != nil || count != 1 {
		t.Fatal("missing default rotation audit")
	}
}
