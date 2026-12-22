// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/policy"
)

func dashboard(t *testing.T, demo bool, password, path string, lanHost ...string) (http.Handler, *Logs) {
	t.Helper()
	hosts := policy.Hosts{"win": {Name: "win", Platform: "windows"}, "lin": {Name: "lin", Platform: "linux"}}
	cfg, err := control.Open("", hosts, "", demo)
	if err != nil {
		t.Fatal(err)
	}
	var logs Logs
	return Handler(nil, cfg, &logs, path, password, slog.New(slog.NewJSONHandler(&logs, nil)), lanHost...), &logs
}

func request(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestInstallationAddressInAuthenticatedDashboard(t *testing.T) {
	cfg, err := control.Open("", nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	const addr = "wache.example:9443"
	h := HandlerWithLearning(nil, cfg, new(Logs), "", adminPassword, slog.Default(), Learning{}, addr)
	r := httptest.NewRequest("GET", "http://localhost/api/state", nil)
	if got := request(h, r); got.Code != 401 || strings.Contains(got.Body.String(), addr) {
		t.Fatal("collector endpoint disclosed before authentication")
	}
	r.SetBasicAuth("admin", adminPassword)
	got := request(h, r)
	var state struct {
		Address string `json:"collector_address"`
	}
	if got.Code != 200 || json.Unmarshal(got.Body.Bytes(), &state) != nil || state.Address != addr {
		t.Fatal("missing collector endpoint")
	}
}

func TestLANRequiresExactHostTLSAndPassword(t *testing.T) {
	const addr = "10.40.0.10:8787"
	lan, _ := dashboard(t, false, "secret", "", addr)
	unprotected, _ := dashboard(t, true, "", "", addr)
	local, _ := dashboard(t, true, "", "", "")
	ambiguous, _ := dashboard(t, false, "secret", "", addr, addr)
	for _, tc := range []struct {
		handler       http.Handler
		url, password string
		want          int
	}{
		{lan, "https://" + addr, "secret", 200},
		{lan, "https://" + addr, "", 401},
		{lan, "https://" + addr, "wrong", 401},
		{lan, "http://" + addr, "secret", 403},
		{lan, "https://10.40.0.10:8790", "secret", 403},
		{lan, "https://10.40.0.11:8787", "secret", 403},
		{lan, "https://localhost:8787", "secret", 403},
		{unprotected, "https://" + addr, "", 403},
		{ambiguous, "https://" + addr, "secret", 403},
		{local, "http://localhost:8787", "", 200},
		{local, "https://" + addr, "", 403},
	} {
		r := httptest.NewRequest("GET", tc.url+"/api/state", nil)
		if tc.password != "" {
			r.SetBasicAuth("admin", tc.password)
		}
		if got := request(tc.handler, r).Code; got != tc.want {
			t.Errorf("%s got %d, want %d", tc.url, got, tc.want)
		}
	}
}

func TestAccessAndDownload(t *testing.T) {
	live, _ := dashboard(t, false, "secret", "")
	demo, _ := dashboard(t, true, "", "")
	unconfigured, _ := dashboard(t, false, "", "")
	get := func(path string) *http.Request { return httptest.NewRequest("GET", "http://127.0.0.1:9100"+path, nil) }
	for _, host := range []string{"127.0.0.1.evil", "127.0.0.2", "[::1]", "localhost:", "localhost:65536", "localhost:80:80", ""} {
		r := get("/")
		r.Host = host
		if w := request(demo, r); w.Code != 403 {
			t.Errorf("accepted host %q", host)
		}
	}
	if w := request(unconfigured, get("/")); w.Code != 503 {
		t.Error("empty password accepted outside demo")
	}
	for _, path := range []string{"/", "/app.css", "/app.js", "/api/state", "/downloads/groupalarm-flow.json"} {
		r := get(path)
		if w := request(live, r); w.Code != 401 || w.Header().Get("WWW-Authenticate") == "" {
			t.Errorf("unprotected %s", path)
		}
		r.SetBasicAuth("admin", "bad")
		if w := request(live, r); w.Code != 401 {
			t.Errorf("accepted wrong password for %s", path)
		}
		r.SetBasicAuth("admin", "secret")
		w := request(live, r)
		hdr := w.Header()
		if w.Code != 200 || hdr.Get("Cache-Control") != "no-store" || hdr.Get("Access-Control-Allow-Origin") != "" || hdr.Get("Content-Security-Policy") == "" {
			t.Errorf("%s: %d %v", path, w.Code, hdr)
		}
		if strings.HasPrefix(path, "/downloads/") && (hdr.Get("Content-Type") != "application/json" || !strings.Contains(hdr.Get("Content-Disposition"), "groupalarm-flow.json") || !json.Valid(w.Body.Bytes())) {
			t.Errorf("invalid flow download")
		}
	}
}

func TestStateAndRing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "status.json")
	h, logs := dashboard(t, true, "", path)
	state := func() string {
		return request(h, httptest.NewRequest("GET", "http://localhost/api/state", nil)).Body.String()
	}
	if s := state(); !strings.Contains(s, `"inventory":null`) || !strings.Contains(s, `"logs":[]`) {
		t.Fatalf("initial state %s", s)
	}
	if err := os.WriteFile(path, []byte(`{"hosts":{"lin":{"status":"online"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewJSONHandler(logs, nil))
	for i := range 307 {
		log.Info("event", "n", i)
	}
	_, _ = logs.Write([]byte("not json"))
	var got struct {
		Hosts []struct {
			Name                 string
			Services, Collectors []string
		}
		Inventory struct {
			Hosts map[string]struct{ Status string }
		}
		Logs []struct{ N int }
	}
	if err := json.Unmarshal([]byte(state()), &got); err != nil {
		t.Fatal(err)
	}
	if got.Inventory.Hosts["lin"].Status != "online" || len(got.Hosts) != 2 || got.Hosts[0].Name != "lin" || got.Hosts[0].Services[0] != "ssh" || got.Hosts[1].Collectors[0] != "native" {
		t.Errorf("invalid state %+v", got.Hosts)
	}
	if len(got.Logs) != 300 || got.Logs[0].N != 7 || got.Logs[299].N != 306 {
		t.Error("incorrect ring order")
	}
}

func TestSettingsGuardsAndSecret(t *testing.T) {
	h, _ := dashboard(t, false, "password", "")
	const origin = "http://localhost:9000"
	const token = "abcdef01-2345-4678-90ab-0123456789ab"
	const valid = `{"revision":1,"cooldown":90,"endpoint":"https://app.groupalarm.com/api/v1/flows/trigger/web/` + token + `"}`
	for _, tc := range []struct {
		key, value, body string
		want             int
	}{
		{"X-Monitor", "", valid, 403},
		{"Origin", "http://localhost:9001", valid, 403},
		{"Origin", "https://localhost:9000", valid, 403},
		{"Sec-Fetch-Site", "same-site", valid, 403},
		{"Content-Type", "text/plain", valid, 415},
		{"", "", strings.Repeat("x", 16385), 413},
		{"", "", valid + " {}", 400},
		{"", "", "null", 400},
		{"", "", `{"revision":1,"enabled":false,"enabled":true}`, 400},
		{"", "", `{"revision":1,"Enabled":true}`, 400},
		{"", "", `{"revision":1,"disabled":null}`, 400},
		{"", "", `{"revision":1,"` + token + `":true}`, 400},
		{"", "", `{"revision":1,"endpoint":"` + token + `"}`, 422},
		{"", "", valid, 200},
		{"", "", valid, 409},
	} {
		r := httptest.NewRequest("POST", origin+"/api/settings", strings.NewReader(tc.body))
		r.SetBasicAuth("admin", "password")
		r.Header.Set("Content-Type", "application/json; charset=utf-8")
		r.Header.Set("X-Monitor", "1")
		r.Header.Set("Origin", origin)
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		if tc.key != "" {
			r.Header.Set(tc.key, tc.value)
		}
		w := request(h, r)
		if w.Code != tc.want || strings.Contains(w.Body.String(), token) || !json.Valid(w.Body.Bytes()) {
			t.Errorf("want %d got %d: %s", tc.want, w.Code, w.Body.String())
		}
	}
	r := httptest.NewRequest("GET", origin+"/api/state", nil)
	r.SetBasicAuth("admin", "password")
	state := request(h, r).Body.String()
	if strings.Contains(state, token) || !strings.Contains(state, `"endpoint_set":true`) || !strings.Contains(state, `"cooldown":90`) || !strings.Contains(state, "Einstellungen aktualisiert") {
		t.Error("state or audit log leaked secret or missed update")
	}
}
