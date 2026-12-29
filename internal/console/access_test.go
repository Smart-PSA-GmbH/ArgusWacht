// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/behavior"
	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/policy"
	"feuerwache.local/monitor/internal/users"
)

const testLoginSecret = "first-test-password-123"

type userConsole struct {
	t       *testing.T
	h       http.Handler
	log     *slog.Logger
	dir     string
	retired int
}

func newUserConsole(t *testing.T) *userConsole {
	t.Helper()
	return newLoginConsole(t, users.Open, testLoginSecret)
}

func newLoginConsole(t *testing.T, open func(string, string, string) (*users.Store, error), secret string) *userConsole {
	t.Helper()
	site := &userConsole{t: t, dir: filepath.Join(t.TempDir(), "users")}
	store, err := open(site.dir, "Leitung", secret)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	cfg, err := control.Open("", nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := behavior.Open("")
	if err != nil {
		t.Fatal(err)
	}
	logs := new(Logs)
	site.log = slog.New(slog.NewJSONHandler(logs, nil))
	learning := Learning{Users: store, Store: profiles, RetirePassword: func() error { site.retired++; return nil }}
	site.h = HandlerWithLearning(nil, cfg, logs, "", "unused-login-password", site.log, learning, "collector.example:9443")
	return site
}

func accountRequest(method, path, body string, cookie *http.Cookie) *http.Request {
	r := httptest.NewRequest(method, "http://localhost:8788"+path, strings.NewReader(body))
	r.Header.Set("X-Monitor", "1")
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		r.AddCookie(cookie)
	}
	return r
}

func (site *userConsole) check(cookie *http.Cookie, method, path, body string, want int) *httptest.ResponseRecorder {
	site.t.Helper()
	w := request(site.h, accountRequest(method, path, body, cookie))
	if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), testLoginSecret) {
		site.t.Fatalf("%s %s: got %d, want %d, length %d", method, path, w.Code, want, w.Body.Len())
	}
	return w
}

func (site *userConsole) login(name string) *http.Cookie {
	site.t.Helper()
	w := site.check(nil, "POST", "/api/login", fmt.Sprintf(`{"username":%q,"password":%q}`, name, testLoginSecret), 200)
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].Path != "/" || cookies[0].Value == "" {
		site.t.Fatal("unsafe or missing session cookie")
	}
	return cookies[0]
}

func TestBrowserLoginAndOrigin(t *testing.T) {
	site := newUserConsole(t)
	h := site.h
	r := httptest.NewRequest("GET", "http://localhost:8788/", nil)
	w := request(h, r)
	if w.Code != 401 || !strings.HasPrefix(w.Header().Get("WWW-Authenticate"), "Basic ") {
		t.Fatal("missing container health challenge")
	}
	r.Header.Set("Accept", "text/html")
	r.SetBasicAuth("Leitung", testLoginSecret)
	if w = request(h, r); w.Code != 200 || !strings.Contains(w.Body.String(), `id="login"`) || w.Header().Get("WWW-Authenticate") != "" {
		t.Fatal("missing browser login")
	}
	site.check(nil, "GET", "/login.js", "", 200)
	site.check(nil, "GET", "/login.css", "", 200)
	site.check(nil, "GET", "/app.js", "", 401)
	site.check(nil, "GET", "/ssh-setup.json", "", 401)
	for _, path := range []string{"/api/state", "/api/users", "/api/settings"} {
		site.check(nil, "GET", path, "", 401)
	}
	r = accountRequest("GET", "/api/state", "", nil)
	r.SetBasicAuth("admin", "unused-login-password")
	if request(h, r).Code != 401 {
		t.Fatal("single password fallback active")
	}
	r.SetBasicAuth("Leitung", testLoginSecret)
	if request(h, r).Code != 200 {
		t.Fatal("script access failed")
	}
	r.Header.Set("Sec-Fetch-Mode", "cors")
	if request(h, r).Code != 401 {
		t.Fatal("browser reused cached credentials")
	}
	for _, path := range []string{"/api/login", "/api/logout", "/api/users"} {
		cookie := site.login("Leitung")
		r = accountRequest("POST", path, "{}", cookie)
		r.Header.Set("Origin", "http://localhost:8787")
		if request(h, r).Code != 403 {
			t.Fatal("accepted wrong origin", path)
		}
		r.Header.Del("Origin")
		r.Header.Del("X-Monitor")
		if request(h, r).Code != 403 {
			t.Fatal("accepted request without marker", path)
		}
		site.check(cookie, "GET", "/api/state", "", 200)
	}
	for _, body := range []string{`{"username":"bad","username":"other"}`, `{"Password":"bad"}`, `{"extra":"x"}`} {
		site.check(nil, "POST", "/api/login", body, 400)
	}
	tls := httptest.NewRequest("POST", "https://localhost:8788/api/login", strings.NewReader(`{"username":"Leitung","password":"`+testLoginSecret+`"}`))
	tls.Header.Set("X-Monitor", "1")
	tls.Header.Set("Content-Type", "application/json")
	w = request(h, tls)
	if w.Code != 200 || !strings.Contains(w.Header().Get("Set-Cookie"), "Secure") || !strings.Contains(w.Header().Get("Set-Cookie"), "__Host-") {
		t.Fatal("TLS cookie lacks host protection")
	}
}

func TestUserRolesAndRevocation(t *testing.T) {
	site := newUserConsole(t)
	owner := site.login("Leitung")
	for _, role := range []string{"admin", "viewer"} {
		body := fmt.Sprintf(`{"operation":"create","username":"%s1","role":%q,"password":%q}`, role, role, testLoginSecret)
		w := site.check(owner, "POST", "/api/users", body, 200)
		for _, secret := range []string{"digest", "salt", "version", "password"} {
			if strings.Contains(w.Body.String(), secret) {
				t.Fatal("private account data exposed")
			}
		}
	}
	site.log.Info("Alarmprobe", "payload", map[string]string{"value": "secret-preview"})
	viewer, admin := site.login("viewer1"), site.login("admin1")
	site.check(viewer, "GET", "/ssh-setup.json", "", 403)
	site.check(admin, "GET", "/ssh-setup.json", "", 200)
	site.check(owner, "GET", "/ssh-setup.json", "", 200)
	for _, cookie := range []*http.Cookie{viewer, admin} {
		site.check(cookie, "POST", "/api/users", `{"operation":"disable","username":"admin1"}`, 403)
		if strings.Contains(site.check(cookie, "GET", "/api/users", "", 200).Body.String(), "Leitung") {
			t.Fatal("user list disclosed")
		}
		state := site.check(cookie, "GET", "/api/state", "", 200).Body.String()
		if strings.Contains(state, "Leitung") || !strings.Contains(state, `"user":{`) {
			t.Fatal("wrong actor or visible account log")
		}
		if cookie == viewer && (strings.Contains(state, "secret-preview") || strings.Contains(state, "collector.example")) {
			t.Fatal("viewer could read restricted settings")
		}
	}
	state := site.check(owner, "GET", "/api/state", "", 200).Body.String()
	if !strings.Contains(state, "secret-preview") || !strings.Contains(state, "Benutzerverwaltung") {
		t.Fatal("owner logs modified")
	}
	for _, path := range []string{"/", "/app.css", "/app.js", "/api/learning", "/api/incidents"} {
		site.check(viewer, "GET", path, "", 200)
	}
	for _, path := range []string{"/api/settings", "/api/servers", "/api/learning", "/api/providers", "/api/spectrum", "/api/incidents/feedback", "/api/updates", "/api/mobile", "/api/pairing", "/api/learning/ai", "/api/learning/gpu", "/api/groupalarm", "/api/future"} {
		site.check(viewer, "POST", path, "{}", 403)
	}
	for _, path := range []string{"/api/pairing/events", "/api/updates", "/api/mobile", "/api/groupalarm", "/downloads/groupalarm-flow.json", "/api/future"} {
		site.check(viewer, "GET", path, "", 403)
	}
	site.check(admin, "POST", "/api/settings", `{"revision":1,"cooldown":90}`, 200)
	site.check(owner, "POST", "/api/users", `{"operation":"role","username":"Leitung","role":"admin"}`, 403)
	site.check(owner, "POST", "/api/users", `{"operation":"role","username":"admin1","role":"viewer"}`, 200)
	site.check(admin, "GET", "/api/state", "", 401)
	site.check(owner, "POST", "/api/users", `{"operation":"disable","username":"viewer1"}`, 200)
	site.check(viewer, "GET", "/api/state", "", 401)
	site.check(nil, "POST", "/api/login", `{"username":"viewer1","password":"`+testLoginSecret+`"}`, 401)
	site.check(owner, "POST", "/api/users", `{"operation":"enable","username":"viewer1"}`, 200)
	site.check(viewer, "GET", "/api/state", "", 401)
	viewer = site.login("viewer1")
	site.check(viewer, "POST", "/api/users", `{"operation":"password","username":"viewer1","current_password":"`+testLoginSecret+`","password":"new-passphrase-for-viewer"}`, 200)
	site.check(viewer, "GET", "/api/state", "", 401)
	if site.retired != 0 {
		t.Fatal("deleted bootstrap password for non-owner")
	}
	site.check(owner, "POST", "/api/users", `{"operation":"password","username":"Leitung","current_password":"wrong","password":"new-passphrase-for-owner"}`, 403)
	w := site.check(owner, "POST", "/api/users", `{"operation":"password","username":"Leitung","current_password":"`+testLoginSecret+`","password":"new-passphrase-for-owner"}`, 200)
	if site.retired != 1 || !strings.Contains(w.Body.String(), `"reauthenticate":true`) {
		t.Fatal("password change incomplete")
	}
	site.check(owner, "GET", "/api/state", "", 401)
}

func TestLogoutExternalResetAndThrottle(t *testing.T) {
	site := newUserConsole(t)
	one, two := site.login("Leitung"), site.login("Leitung")
	site.check(one, "POST", "/api/logout", "{}", 200)
	site.check(one, "GET", "/api/state", "", 401)
	site.check(two, "GET", "/api/state", "", 200)
	other, err := users.Open(site.dir, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	selected, err := other.ResetTarget("")
	if err != nil {
		t.Fatal(err)
	}
	if err := other.ResetPassword(selected, testLoginSecret); err != nil {
		t.Fatal(err)
	}
	site.check(two, "GET", "/api/state", "", 401)
	a := newAccess(other, nil, site.log)
	user, err := other.Lookup("Leitung")
	if err != nil {
		t.Fatal(err)
	}
	a.sessions["expired"] = session{user, time.Now().Add(-time.Minute)}
	if _, err := a.session("expired"); err != users.ErrCredentials {
		t.Fatal("expired session accepted")
	}
	for range 8 {
		site.check(nil, "POST", "/api/login", `{"username":"unknown","password":"wrong"}`, 401)
	}
	r := accountRequest("GET", "/api/state", "", nil)
	r.SetBasicAuth("Leitung", testLoginSecret)
	if request(site.h, r).Code != 429 {
		t.Fatal("Basic does not share rate limit")
	}
	r.RemoteAddr = "192.0.2.55:3555"
	if request(site.h, r).Code != 200 {
		t.Fatal("other address locked out")
	}
}

func TestReadOnlyServerFiltering(t *testing.T) {
	hosts := []control.ServerView{{Registration: control.Registration{Host: policy.Host{Name: "station", Allow: []policy.Grant{{User: "private-login"}}}, Method: "ssh", Address: "private-address", Account: "private-reader", Fingerprint: "private-key"}, PublicKey: "private-metadata", PasswordSet: true}}
	readOnlyServers(hosts)
	b, err := json.Marshal(hosts)
	if err != nil || strings.Contains(string(b), "private-") || !strings.Contains(string(b), "station") {
		t.Fatal("server filtering failed")
	}
}
