// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/behavior"
	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/lanalarm"
)

func apiRequest(t *testing.T, h http.Handler, cookie *http.Cookie, token, method, path, body string, want int) []byte {
	t.Helper()
	r := accountRequest(method, apiPrefix+path, body, cookie)
	r.RemoteAddr = "127.0.0.1:56000"
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	res := request(h, r)
	if res.Code != want || res.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%s %s returned %d (want %d)", method, path, res.Code, want)
	}
	return res.Body.Bytes()
}

type testToken struct {
	Token  string `json:"token"`
	Access struct {
		ID      string     `json:"id"`
		Scope   string     `json:"scope"`
		Expires *time.Time `json:"expires_at"`
	} `json:"access"`
}

func TestIntegrationTokens(t *testing.T) {
	site := newUserConsole(t)
	owner := site.login("Leitung")
	call := func(cookie *http.Cookie, tok, m, p, b string, code int) []byte {
		t.Helper()
		return apiRequest(t, site.h, cookie, tok, m, p, b, code)
	}
	create := func(cookie *http.Cookie, body string) testToken {
		t.Helper()
		var x testToken
		response := call(cookie, "", "POST", "tokens", body, 201)
		if json.Unmarshal(response, &x) != nil || len(x.Access.ID) != 26 || !strings.HasPrefix(x.Token, tokenPrefix) || !validAppSecret(x.Token[len(tokenPrefix):]) {
			t.Fatal("bad token or metadata")
		}
		return x
	}
	site.check(owner, "POST", "/api/users", `{"operation":"create","username":"Leser","role":"viewer","password":"`+testLoginSecret+`"}`, 200)
	reader := site.login("Leser")
	call(reader, "", "POST", "tokens", `{"name":"Unzulässig","scope":"write"}`, 403)
	for _, invalid := range []string{`{"name":" " }`, `{"name":"a","days":-1}`, `{"name":"a","days":366}`, `{"name":"a","scope":"owner"}`} {
		call(owner, "", "POST", "tokens", invalid, 422)
	}
	call(owner, "", "POST", "tokens", `{"name":"a","scope":"read","scope":"write"}`, 400)
	ro := create(owner, `{"name":"Dashboard"}`)
	if ro.Access.Scope != "read" || ro.Access.Expires == nil || time.Until(*ro.Access.Expires) < 29*24*time.Hour || time.Until(*ro.Access.Expires) > 30*24*time.Hour {
		t.Fatal("missing safe defaults")
	}
	rw := create(owner, `{"name":"Leitstelle","scope":"write","days":0}`)
	if rw.Access.Expires != nil {
		t.Fatal("unexpected expiry")
	}
	list := call(owner, "", "GET", "tokens", "", 200)
	if !bytes.Contains(list, []byte(`"expires_at":null`)) || bytes.Contains(list, []byte(rw.Token)) || bytes.Contains(list, []byte("hash")) {
		t.Fatal("invalid token list")
	}
	disk, err := os.ReadFile(filepath.Join(site.dir, "app-devices.json"))
	if err != nil || bytes.Contains(disk, []byte(rw.Token)) || bytes.Contains(disk, []byte(ro.Token)) {
		t.Fatal("credential storage")
	}
	if bytes.Contains(call(reader, "", "GET", "tokens", "", 200), []byte(rw.Access.ID)) {
		t.Fatal("foreign token visible")
	}
	call(reader, "", "DELETE", "tokens/"+rw.Access.ID, "", 404)
	for _, tc := range []struct{ token, role string }{{ro.Token, "viewer"}, {rw.Token, "owner"}} {
		result := call(nil, tc.token, "GET", "state", "", 200)
		if !bytes.Contains(result, []byte(`"role":"`+tc.role+`"`)) {
			t.Fatal("wrong projection")
		}
		call(nil, tc.token, "GET", "users", "", 403)
		call(nil, tc.token, "POST", "app/invite", "{}", 401)
		call(nil, tc.token, "POST", "app/alarm", "{}", 401)
		call(nil, tc.token, "POST", "tokens", `{"name":"nested"}`, 401)
		call(nil, tc.token, "DELETE", "tokens/"+ro.Access.ID, "", 401)
		call(owner, tc.token, "GET", "state", "", 403)
	}
	call(nil, ro.Token, "GET", "groupalarm", "", 403)
	call(nil, ro.Token, "POST", "settings", "{}", 403)
	call(nil, rw.Token, "GET", "groupalarm", "", 200)
	call(owner, "", "DELETE", "tokens/"+ro.Access.ID, "", 204)
	call(nil, ro.Token, "GET", "state", "", 401)
	call(nil, rw.Token, "GET", "state", "", 200)
	site.check(owner, "POST", "/api/users", `{"operation":"password","username":"Leitung","current_password":"`+testLoginSecret+`","password":"changed-local-password-only"}`, 200)
	call(nil, rw.Token, "GET", "state", "", 401)
}

func TestVersionedRoutes(t *testing.T) {
	site := newUserConsole(t)
	owner := site.login("Leitung")
	for _, path := range []string{"state", "groupalarm", "learning", "users", "downloads/groupalarm-flow.json", "downloads/groupalarm-messenger-flow.json", "downloads/arguswacht-docker-events.service"} {
		v1 := apiRequest(t, site.h, owner, "", "GET", path, "", 200)
		legacy := "/api/" + path
		if strings.HasPrefix(path, "downloads/") {
			legacy = "/" + path
		}
		resp := site.check(owner, "GET", legacy, "", 200)
		if !bytes.Equal(v1, resp.Body.Bytes()) {
			t.Errorf("different responses for %s", path)
		}
	}
	for _, p := range []string{"state/", "../state", "tokens/invalid", "unknown", "tokens/foo/bar"} {
		apiRequest(t, site.h, owner, "", "GET", p, "", 404)
	}
	apiRequest(t, site.h, owner, "", "POST", "state", "{}", 405)
	apiRequest(t, site.h, nil, "", "GET", "state", "", 401)
	for _, mutate := range []func(*http.Request){
		func(r *http.Request) { r.RemoteAddr = "203.0.113.1:443"; r.Header.Set("X-Forwarded-For", "127.0.0.1") },
		func(r *http.Request) { r.Header.Del("X-Monitor") },
		func(r *http.Request) { r.Header.Set("Origin", "https://somewhere.invalid") },
		func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		func(r *http.Request) { r.URL.RawPath = "/api/v1/%74okens" },
		func(r *http.Request) {
			r.Header.Add("Authorization", "Bearer abc")
			r.Header.Add("Authorization", "Basic xyz")
		},
	} {
		r := accountRequest("POST", apiPrefix+"tokens", `{"name":"notallowed"}`, owner)
		r.RemoteAddr = "127.0.0.1:8788"
		mutate(r)
		if w := request(site.h, r); w.Code != 403 {
			t.Fatalf("expected 403, got %d", w.Code)
		}
	}
	for _, p := range []string{"/apidoc/", "/apidoc/portal.js", "/apidoc/portal.css", "/apidoc/openapi.json", "/api/v1/openapi.json"} {
		r := accountRequest("GET", p, "", nil)
		r.RemoteAddr = "[::1]:59000"
		w := request(site.h, r)
		if w.Code != 200 || w.Body.Len() < 100 || strings.Contains(w.Body.String(), testLoginSecret) || strings.Contains(w.Body.String(), "Leitung") {
			t.Errorf("portal response %s", p)
		}
	}
}

// Stand in for the native alarm listener without opening a socket. The real
// listener's ticket exchange and polling are covered in internal/lanalarm.
type testAppAlarmHub struct {
	invited, unlinked string
}

func (h *testAppAlarmHub) InviteApp(id string) (*lanalarm.AppTicket, string) {
	h.invited = id
	return &lanalarm.AppTicket{
		Version: 1, URL: "https://192.168.10.17:9643", Pin: strings.Repeat("ab", 32), Code: appSecret(),
	}, "ready"
}

func (h *testAppAlarmHub) UnlinkApp(id string) {
	h.unlinked = id
}

func TestV1DeviceAccess(t *testing.T) {
	a, u := newAppTest(t)
	cfg, err := control.Open("", nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := behavior.Open("")
	if err != nil {
		t.Fatal(err)
	}
	hub, err := lanalarm.OpenBridge(t.TempDir(), slog.New(slog.DiscardHandler), "192.168.10.17")
	if err != nil {
		t.Fatal(err)
	}
	defer hub.Close()
	h := HandlerWithLearning(nil, cfg, new(Logs), "", "", nil, Learning{Users: a.store, Store: profiles, AppAccess: a, Mobile: hub}, "", appTestHost)
	code, _, err := a.issue(u)
	if err != nil {
		t.Fatal(err)
	}
	call := func(path, body, token string, want int) []byte {
		t.Helper()
		r := appTestRequest("claim", body, token)
		r.URL.Path = apiPrefix + path
		r.RemoteAddr = "192.168.10.8:31000"
		w := request(h, r)
		if w.Code != want {
			t.Fatalf("%s: %d != %d", path, w.Code, want)
		}
		return w.Body.Bytes()
	}
	var login struct {
		Token string `json:"token"`
		ID    string `json:"device_id"`
	}
	body := `{"name":"App","code":"` + code + `"}`
	if err = json.Unmarshal(call("app/claim", body, "", 200), &login); err != nil || !validAppSecret(login.Token) {
		t.Fatal("claim failed")
	}
	call("app/claim", body, "", 401)
	call("state", "", login.Token, 200)
	call("users", "", login.Token, 200)
	call("tokens", "", login.Token, 401)
	call("app/invite", "{}", login.Token, 401)
	call("mobile", `{"revision":1,"operation":"pair","name":"extra"}`, login.Token, 403)
	call("mobile", `{"revision":1,"operation":"cancel"}`, login.Token, 403)
	call("app/alarm", "{}", "", 401)
	call("app/alarm", "", login.Token, 405)
	call("app/alarm", `{"device_id":"other"}`, login.Token, 400)
	checkAlarm := func(want string) {
		t.Helper()
		var data map[string]string
		if json.Unmarshal(call("app/alarm", "{}", login.Token, 200), &data) != nil ||
			len(data) != 2 || data["status"] != want || data["device_id"] != login.ID || len(login.ID) != 26 {
			t.Fatal("invalid alarm setup response")
		}
	}
	checkAlarm("unavailable")
	a.BindAlarms(hub)
	checkAlarm("disabled")
	call("state", "", login.Token, 200)
	receiver := new(testAppAlarmHub)
	a.alarms = receiver
	var response struct {
		Status string
		ID     string `json:"device_id"`
		Alarm  lanalarm.AppTicket
	}
	raw := call("app/alarm", "{}", login.Token, 200)
	if json.Unmarshal(raw, &response) != nil || response.Status != "ready" ||
		response.ID != login.ID || receiver.invited != login.ID || response.Alarm.Version != 1 ||
		response.Alarm.URL != "https://192.168.10.17:9643" || response.Alarm.Pin != strings.Repeat("ab", 32) ||
		!validAppSecret(response.Alarm.Code) || bytes.Contains(raw, []byte(login.Token)) || bytes.Contains(raw, []byte(code)) {
		t.Fatal("invalid personal alarm ticket")
	}
	call("app/alarm", "{}", response.Alarm.Code, 401)
	call("app/logout", "{}", login.Token, 200)
	if receiver.unlinked != login.ID {
		t.Fatal("linked receiver not removed")
	}
	call("app/alarm", "{}", login.Token, 401)
	call("state", "", login.Token, 401)
}

func TestNotificationSettingsV1(t *testing.T) {
	site := newUserConsole(t)
	owner := site.login("Leitung")
	check := func(want string) {
		t.Helper()
		var state struct {
			Config control.View
			Local  string `json:"local_notifications"`
		}
		raw := apiRequest(t, site.h, owner, "", "GET", "state", "", 200)
		if err := json.Unmarshal(raw, &state); err != nil || state.Config.DeliveryMode != want || state.Local != "unavailable" {
			t.Fatalf("delivery_mode = %q, local_notifications = %q, err = %v", state.Config.DeliveryMode, state.Local, err)
		}
	}
	post := func(body string, code int) {
		t.Helper()
		apiRequest(t, site.h, owner, "", "POST", "settings", body, code)
	}
	check("app")
	post(`{"revision":1,"delivery_mode":null}`, 400)
	post(`{"revision":1,"delivery_mode":"app","delivery_mode":"both"}`, 400)
	post(`{"revision":1,"delivery_mode":"both"}`, 422)
	post(`{"revision":1,"delivery_mode":"invalid"}`, 422)
	post(`{"revision":1,"enabled":true,"endpoint":"https://app.groupalarm.com/api/v1/flows/trigger/web/abcdef01-2345-4678-90ab-0123456789ab","confirm_alarm":true}`, 200)
	check("fallback")
	post(`{"revision":2,"delivery_mode":"both"}`, 200)
	check("both")
	post(`{"revision":3,"delivery_mode":"groupalarm"}`, 200)
	check("groupalarm")
	post(`{"revision":4,"delivery_mode":"app","enabled":false}`, 200)
	check("app")
}
