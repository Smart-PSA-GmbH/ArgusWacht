// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/users"
)

const appTestHost = "station.example:8787"

func newAppTest(t *testing.T) (*AppAccess, users.User) {
	t.Helper()
	store, err := users.Open(filepath.Join(t.TempDir(), "users"), "Chief", testLoginSecret)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	actor, err := store.Lookup("chief")
	if err != nil {
		t.Fatal(err)
	}
	a := NewAppAccess(store, appTestHost, []byte("server-test-cert"))
	now := time.Now().UTC().Truncate(time.Second)
	a.now = func() time.Time { return now }
	return a, actor
}

func appTestRequest(path, body, token string) *http.Request {
	method := http.MethodPost
	if body == "" {
		method = http.MethodGet
	}
	r := httptest.NewRequest(method, "https://"+appTestHost+"/api/v1/app/"+path, strings.NewReader(body))
	r.Header.Set("X-Monitor", "1")
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	return r
}

func appResponse(t *testing.T, a *AppAccess, u users.User, r *http.Request, want int) []byte {
	t.Helper()
	w := httptest.NewRecorder()
	a.Serve(w, r, u)
	if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || len(w.Result().Cookies()) != 0 {
		t.Fatalf("%s got %d, want %d with no caching or cookie", r.URL.Path, w.Code, want)
	}
	return w.Body.Bytes()
}

func TestAppInvitation(t *testing.T) {
	a, actor := newAppTest(t)
	for _, bad := range []string{"", "no host", "https://station.example", "name@station.example", "host/extra", "host?secret", "host:"} {
		if NewAppAccess(a.store, bad, []byte("cert")) != nil {
			t.Error("accepted invalid authority")
		}
	}
	if NewAppAccess(nil, a.host, []byte("cert")) != nil || NewAppAccess(a.store, a.host, nil) != nil {
		t.Error("incomplete app configuration")
	}
	appResponse(t, a, actor, appTestRequest("invite", "{}", ""), 403)
	r := accountRequest("POST", "/api/v1/app/invite", "{}", &http.Cookie{Name: "arguswacht_8788", Value: "browser"})
	var out struct {
		QR      string    `json:"qr"`
		URL     string    `json:"url"`
		Pin     string    `json:"pin"`
		Expires time.Time `json:"expires_at"`
	}
	raw := appResponse(t, a, actor, r, 200)
	if err := json.Unmarshal(raw, &out); err != nil || !out.Expires.Equal(a.now().Add(2*time.Minute)) ||
		out.URL != "https://"+a.host || out.Pin != a.pin || bytes.Contains(raw, []byte(`"code"`)) {
		t.Fatal("invalid invitation response")
	}
	data, ok := strings.CutPrefix(out.QR, "data:image/png;base64,")
	image, err := base64.StdEncoding.DecodeString(data)
	if !ok || err != nil {
		t.Fatal("missing data URL")
	}
	if _, err := png.Decode(bytes.NewReader(image)); err != nil {
		t.Error("invalid QR image")
	}
	code, _, err := a.issue(actor)
	if err != nil || !validAppSecret(code) || len(a.invites) != 1 {
		t.Fatal("invite replacement")
	}
	var payload map[string]any
	if json.Unmarshal(a.qrPayload(code), &payload) != nil || len(payload) != 4 || payload["v"] != float64(2) || payload["code"] != code ||
		payload["pin"] != fmt.Sprintf("%x", sha256.Sum256([]byte("server-test-cert"))) || payload["url"] != "https://"+a.host {
		t.Fatal("wrong QR contents")
	}
	code2, expires, err := a.issue(actor)
	if err != nil || code == code2 {
		t.Fatal("code reuse")
	}
	if _, err := a.take(code); err != users.ErrCredentials {
		t.Error("replaced code valid")
	}
	a.now = func() time.Time { return expires }
	if _, err := a.take(code2); err != users.ErrCredentials {
		t.Error("code valid at deadline")
	}
}

func TestAppPersonalAccess(t *testing.T) {
	a, owner := newAppTest(t)
	if err := a.store.Apply(owner, users.Change{Operation: "create", Role: users.Viewer, Username: "Watch", Password: testLoginSecret}); err != nil {
		t.Fatal(err)
	}
	viewer, err := a.store.Lookup("watch")
	if err != nil {
		t.Fatal(err)
	}
	claim := func() (string, string) {
		t.Helper()
		code, _, err := a.issue(viewer)
		if err != nil {
			t.Fatal(err)
		}
		body := fmt.Sprintf(`{"name":"Wache Süd","code":%q}`, code)
		raw := appResponse(t, a, users.User{}, appTestRequest("claim", body, ""), 200)
		appResponse(t, a, users.User{}, appTestRequest("claim", body, ""), 401)
		var out struct {
			Token   string
			ID      string    `json:"device_id"`
			Expires time.Time `json:"expires_at"`
			User    map[string]string
		}
		if json.Unmarshal(raw, &out) != nil || !validAppSecret(out.Token) || len(out.ID) == 0 ||
			!out.Expires.Equal(a.now().Add(30*24*time.Hour)) || len(out.User) != 2 || out.User["username"] != viewer.Username || out.User["role"] != users.Viewer {
			t.Fatal("invalid claim response")
		}
		return out.Token, out.ID
	}
	token, id := claim()
	second, _ := claim()
	alarms := new(testAppAlarmHub)
	a.alarms = alarms
	if raw := appResponse(t, a, viewer, appTestRequest("alarm", "{}", token), 200); !bytes.Contains(raw, []byte(`"status":"forbidden"`)) || bytes.Contains(raw, []byte(`"alarm"`)) {
		t.Fatal("viewer can enroll a receiver")
	}
	if alarms.invited != "" {
		t.Fatal("viewer obtained an alarm invitation")
	}
	devices := func(actor users.User) []users.AppDevice {
		t.Helper()
		raw := appResponse(t, a, actor, appTestRequest("devices", "", ""), 200)
		var list struct {
			Devices []users.AppDevice `json:"devices"`
		}
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		if d.Decode(&list) != nil || list.Devices == nil || bytes.Contains(raw, []byte(token)) {
			t.Fatal("invalid device list")
		}
		return list.Devices
	}
	if got := devices(viewer); len(got) != 2 || got[0].ID != id || got[0].Name != "Wache Süd" || len(devices(owner)) != 0 {
		t.Fatal("wrong account scope")
	}
	revoke := fmt.Sprintf(`{"id":%q}`, id)
	appResponse(t, a, owner, appTestRequest("revoke", revoke, ""), 403)
	if alarms.unlinked != "" {
		t.Fatal("foreign device unlinked")
	}
	get := func(token string) *http.Request { return appTestRequest("devices", "", token) }
	if u, err := a.Authenticate(get(token)); err != nil || u != viewer {
		t.Fatal("account not restored")
	}
	for _, change := range []func(*http.Request){
		func(r *http.Request) { r.TLS = nil; r.Header.Set("X-Forwarded-Proto", "https") },
		func(r *http.Request) { r.Host = "another.example:8787" },
		func(r *http.Request) { r.Header.Add("Authorization", "Bearer "+token) },
		func(r *http.Request) { r.Header.Set("Cookie", "other=1") },
		func(r *http.Request) { r.SetBasicAuth("user", "password") },
	} {
		r := get(token)
		change(r)
		if _, err := a.Authenticate(r); err != users.ErrCredentials {
			t.Error("unsafe authorization")
		}
	}
	appResponse(t, a, viewer, appTestRequest("invite", "{}", token), 403)
	appResponse(t, a, viewer, appTestRequest("logout", "{}", ""), 401)
	appResponse(t, a, viewer, appTestRequest("revoke", revoke, ""), 200)
	if alarms.unlinked != id {
		t.Fatal("device revoke did not unlink receiver")
	}
	if _, err := a.Authenticate(get(token)); err != users.ErrCredentials {
		t.Fatal("revoked session still active")
	}
	if _, err := a.Authenticate(get(second)); err != nil {
		t.Fatal("other device lost")
	}
	appResponse(t, a, viewer, appTestRequest("logout", "{}", second), 200)
	if _, err := a.Authenticate(get(second)); err != users.ErrCredentials || len(devices(viewer)) != 0 {
		t.Fatal("logged-out token or device still active")
	}
}

func TestAppClaimValidationAndConcurrency(t *testing.T) {
	a, actor := newAppTest(t)
	code, _, err := a.issue(actor)
	if err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"code":%q,"name":"Phone"}`, code)
	for _, c := range []struct {
		path, body string
		status     int
	}{
		{"claim", "", 405}, {"claim", "null", 400}, {"claim", `{"name":"x","name":"y"}`, 400},
		{"claim", `{"name":"x","extra":1}`, 400}, {"claim", `{"name":"\t"}`, 422},
		{"claim", `{"name":"x","code":"short"}`, 401}, {"claim?x=1", body, 403}, {"devices", "{}", 405},
	} {
		appResponse(t, a, users.User{}, appTestRequest(c.path, c.body, ""), c.status)
	}
	for _, edit := range []func(*http.Request){
		func(r *http.Request) { r.Header.Del("X-Monitor") },
		func(r *http.Request) { r.Header.Set("Origin", "https://invalid.example") },
		func(r *http.Request) { r.Header.Set("Cookie", "a=1") },
		func(r *http.Request) { r.Host = "another.example" },
		func(r *http.Request) { r.TLS = nil },
	} {
		r := appTestRequest("claim", body, "")
		edit(r)
		appResponse(t, a, users.User{}, r, 403)
	}
	status := make(chan int, 8)
	for range cap(status) {
		go func() {
			w := httptest.NewRecorder()
			a.Serve(w, appTestRequest("claim", body, ""), users.User{})
			status <- w.Code
		}()
	}
	won := 0
	for range cap(status) {
		switch <-status {
		case 200:
			won++
		case 401:
		default:
			t.Error("unexpected concurrent response")
		}
	}
	if won != 1 {
		t.Fatal("invitation was not single use")
	}
	code, _, err = a.issue(actor)
	if err != nil || a.store.ResetPassword(actor, testLoginSecret) != nil {
		t.Fatal("password reset")
	}
	appResponse(t, a, users.User{}, appTestRequest("claim", fmt.Sprintf(`{"code":%q,"name":"Phone"}`, code), ""), 401)
}
