// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package control

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/flow"
)

func TestMessengerLifecycle(t *testing.T) {
	requests := make(chan string, 3)
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Error("expected a POST")
		}
		select {
		case requests <- r.RequestURI:
		default:
			t.Error("unexpected extra request")
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer relay.Close()
	path := filepath.Join(t.TempDir(), "settings.json")
	open := func(demo bool) *Control {
		t.Helper()
		c, err := Open(path, hosts, relay.URL, demo)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := open(false)
	update := func(p Patch) {
		t.Helper()
		p.Revision = c.View().Revision
		if err := c.Update(p); err != nil {
			t.Fatal(err)
		}
	}
	on, off, cooldown := true, false, 79
	alarm, messenger := relay.URL+"/alarm-secret", relay.URL+"/warning-secret?token=query-secret"
	update(Patch{MessengerEndpoint: &messenger, Cooldown: &cooldown})
	if v := c.View(); c.Messenger() != nil || v.MessengerEnabled || !v.MessengerEndpointSet || v.MessengerEndpointHost != "127.0.0.1" {
		t.Fatal("saving the warning endpoint must not enable delivery")
	}
	update(Patch{MessengerEnabled: &on})
	if send, delay := c.Delivery(); send != nil || delay != 79*time.Second || c.Messenger() == nil || !c.View().MessengerEnabled {
		t.Fatal("messenger-only configuration did not retain the shared cooldown")
	}
	update(Patch{Endpoint: &alarm})
	update(Patch{Enabled: &on})
	c = open(false)
	view := c.View()
	raw, err := json.Marshal(view)
	if err != nil || strings.Contains(string(raw), "-secret") || !view.Enabled || !view.MessengerEnabled {
		t.Fatal("restart lost a switch or dashboard exposed an endpoint")
	}
	demo := open(true)
	if send, _ := demo.Delivery(); send != nil || demo.Messenger() != nil || demo.View().MessengerEnabled ||
		demo.Update(Patch{Revision: demo.View().Revision, MessengerEnabled: &on}) == nil {
		t.Fatal("demo allowed live delivery")
	}
	if len(requests) != 0 {
		t.Fatal("configuration contacted a destination")
	}
	// Only the isolated in-process relay receives test events.
	sendAlarm, _ := c.Delivery()
	sendMessage := c.Messenger()
	if sendAlarm == nil || sendMessage == nil {
		t.Fatal("missing delivery client after restart")
	}
	if err := sendMessage(context.Background(), flow.Alert{}); err != nil {
		t.Fatal(err)
	}
	if err := sendAlarm(context.Background(), flow.Alert{}); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 2 || <-requests != "/warning-secret?token=query-secret" || <-requests != "/alarm-secret" {
		t.Fatal("warning and alarm did not use independent destinations")
	}
	update(Patch{Enabled: &off})
	if send, _ := c.Delivery(); send != nil || c.Messenger() == nil {
		t.Fatal("alarm switch changed messenger delivery")
	}
	update(Patch{Enabled: &on})
	replacement := relay.URL + "/replacement"
	update(Patch{MessengerEndpoint: &replacement})
	if send, _ := c.Delivery(); send == nil || c.Messenger() != nil || c.View().MessengerEnabled {
		t.Fatal("replacement must disable only the changed channel")
	}
	update(Patch{MessengerEnabled: &on})
	update(Patch{MessengerEnabled: &off})
	if send, _ := c.Delivery(); send == nil || c.Messenger() != nil {
		t.Fatal("messenger switch changed alarm delivery")
	}
	empty := ""
	update(Patch{MessengerEndpoint: &empty})
	if v := open(false).View(); v.MessengerEndpointSet || v.MessengerEndpointHost != "" || !v.Enabled {
		t.Fatal("removal was not persisted independently")
	}
}

func TestMessengerDestinationGuards(t *testing.T) {
	const origin = "https://relay.example:9443"
	const base = "https://app.groupalarm.com/api/v1/flows/trigger/web/"
	const id = "abcdef01-2345-4678-90ab-0123456789ab"
	c, err := Open("", hosts, origin, false)
	if err != nil {
		t.Fatal(err)
	}
	reject := func(p Patch) {
		t.Helper()
		before := c.View()
		p.Revision = before.Revision
		err := c.Update(p)
		if err == nil || strings.Contains(err.Error(), "secret") || strings.Contains(strings.ToLower(err.Error()), id) ||
			!reflect.DeepEqual(before, c.View()) {
			t.Fatal("invalid destination accepted, leaked, or partially committed")
		}
	}
	alarm, messenger := base+id+"?token=secret", base+"fedcba98-2345-4678-90ab-0123456789ab"
	on := true
	reject(Patch{MessengerEnabled: &on})
	reject(Patch{Endpoint: &alarm, Enabled: &on})
	reject(Patch{MessengerEndpoint: &messenger, MessengerEnabled: &on})
	for _, invalid := range []string{
		alarm, base + id, base + strings.ToUpper(id) + "?other=secret",
		"HTTPS://APP.GroupAlarm.COM:443/api/v1/flows/trigger/web/" + strings.ToUpper(id),
		"http://app.groupalarm.com/api/v1/flows/trigger/web/" + id,
		"https://other.example/secret", "https://relay.example/secret", "http://relay.example:9443/secret",
		origin + "/secret#fragment", base + "secret",
	} {
		reject(Patch{Endpoint: &alarm, MessengerEndpoint: &invalid})
	}
	relay := origin + "/secret"
	for _, same := range []string{"/secret", "/secret?key=other", "/secret/", "/%73ecret", "/other/%2e%2e/secret", "//secret"} {
		destination := origin + same
		reject(Patch{Endpoint: &relay, MessengerEndpoint: &destination})
	}
	if err := c.Update(Patch{Revision: 1, Endpoint: &alarm, MessengerEndpoint: &messenger}); err != nil {
		t.Fatal(err)
	}
	if c.View().MessengerEndpointHost != "app.groupalarm.com" {
		t.Fatal("missing GroupAlarm host")
	}
	reject(Patch{Endpoint: &messenger})
	reject(Patch{MessengerEndpoint: &alarm})
}

func TestMessengerStoredSettings(t *testing.T) {
	const origin = "https://relay.example"
	path := filepath.Join(t.TempDir(), "settings.json")
	for _, raw := range []string{
		`{"revision":1,"cooldown":300,"messenger_enabled":true}`,
		`{"revision":1,"cooldown":300,"messenger_endpoint":"https://other.example/secret"}`,
		`{"revision":1,"cooldown":300,"endpoint":"https://relay.example/secret","messenger_endpoint":"https://relay.example/secret?a=1"}`,
	} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(path, hosts, origin, false); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("unsafe stored settings accepted or exposed")
		}
	}
	legacy := `{"revision":5,"cooldown":300,"enabled":true,"endpoint":"https://relay.example/alarm"}`
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Open(path, hosts, origin, false)
	if err != nil {
		t.Fatal(err)
	}
	if send, _ := c.Delivery(); send == nil || c.Messenger() != nil || c.View().MessengerEndpointSet {
		t.Fatal("legacy settings changed delivery behavior")
	}
}
