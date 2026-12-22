// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package control

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/policy"
)

var hosts = policy.Hosts{
	"web": {Name: "web", Platform: "linux", Collectors: []string{"native", "json"}, Applications: []string{"portal"}},
	"win": {Name: "win", Platform: "windows"},
}

func TestControl(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("configuration triggered a request")
	}))
	defer s.Close()
	path := filepath.Join(t.TempDir(), "state", "settings.json")
	open := func(demo bool) *Control {
		t.Helper()
		c, err := Open(path, hosts, s.URL, demo)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := open(false)
	if send, delay := c.Delivery(); send != nil || delay != 5*time.Minute || c.View().Revision != 1 || !c.Enabled("web", "portal") {
		t.Fatal("invalid default state")
	}
	endpoint, delay, on := s.URL+"/flow-secret-marker?token=flow-secret-marker", 1, true
	disabled := []string{"web/portal", "win"}
	if err := c.Update(Patch{Revision: 1, Endpoint: &endpoint, Disabled: &disabled, Cooldown: &delay}); err != nil {
		t.Fatal(err)
	}
	disabled[0] = "web"
	v := c.View()
	v.Disabled[0] = "web"
	if !c.Enabled("web", "ssh") || c.Enabled("web", "portal") || c.Enabled("win", "rdp") || c.Enabled("web", "unknown") || c.Enabled("unknown", "") {
		t.Fatal("incorrect host or service switches")
	}
	if send, d := c.Delivery(); send != nil || d != time.Second || v.Enabled || !v.EndpointSet || v.EndpointHost != "127.0.0.1" || v.AllowedOrigin != s.URL {
		t.Fatal("setting the endpoint must leave delivery disabled")
	}
	if data, err := json.Marshal(v); err != nil || strings.Contains(string(data), "flow-secret-marker") {
		t.Fatal("view exposed secret data")
	}
	if err := c.Update(Patch{Revision: 2, Enabled: &on}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0600) {
		t.Fatal("settings not private")
	}
	c = open(false)
	if send, d := c.Delivery(); send == nil || d != time.Second || !c.View().Enabled || c.Enabled("web", "portal") || c.Enabled("win", "network") {
		t.Fatal("settings were lost on restart")
	}
	demo := open(true)
	if send, _ := demo.Delivery(); send != nil || demo.View().Enabled || !demo.View().Demo || demo.Update(Patch{Revision: 3, Enabled: &on}) == nil {
		t.Fatal("demo allowed live delivery")
	}
	endpoint = s.URL + "/replacement"
	if err := c.Update(Patch{Revision: 3, Endpoint: &endpoint}); err != nil || c.View().Enabled {
		t.Fatal("new endpoint needs explicit activation")
	}
	endpoint = ""
	if err := c.Update(Patch{Revision: 4, Endpoint: &endpoint}); err != nil || open(false).View().EndpointSet {
		t.Fatal("endpoint removal failed")
	}
}

func TestRejectInvalidSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	if _, err := Open(path, hosts, "https://example.org/secret", false); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatal("invalid origin accepted or exposed")
	}
	c, err := Open(path, hosts, "", false)
	if err != nil {
		t.Fatal(err)
	}
	before := c.View()
	on, low, high, bad := true, 0, 3601, "https://example.org/secret"
	for _, p := range []Patch{
		{}, {Revision: 2}, {Revision: 1, Enabled: &on}, {Revision: 1, Endpoint: &bad},
		{Revision: 1, Cooldown: &low}, {Revision: 1, Cooldown: &high},
		{Revision: 1, Disabled: &[]string{"web/rdp"}}, {Revision: 1, Disabled: &[]string{"secret"}},
		{Revision: 1, Disabled: &[]string{"web", "web"}},
	} {
		err := c.Update(p)
		if err == nil || strings.Contains(err.Error(), "secret") || !reflect.DeepEqual(before, c.View()) {
			t.Fatal("invalid patch accepted, exposed, or partially committed")
		}
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if c.Update(Patch{Revision: 1, Disabled: &[]string{"web"}}) == nil || !reflect.DeepEqual(before, c.View()) {
		t.Fatal("failed save changed the active settings")
	}
	if files, err := os.ReadDir(filepath.Dir(path)); err != nil || len(files) != 1 {
		t.Fatal("temporary settings left on disk")
	}
}

func TestConcurrentControlUpdates(t *testing.T) {
	c, err := Open("", hosts, "", false)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			delay := 3600
			if err := c.Update(Patch{Revision: 1, Cooldown: &delay}); err != nil && !errors.Is(err, ErrConflict) {
				t.Error(err)
			}
			c.View()
			c.Enabled("web", "ssh")
			c.Delivery()
		}()
	}
	wg.Wait()
	if v := c.View(); v.Revision != 2 || v.Cooldown != 3600 {
		t.Fatal("expected exactly one committed update")
	}
}

func TestRejectInvalidStoredSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	for _, raw := range []string{
		`{"secret":true}`, `{"revision":1,"cooldown":300}{}`,
		`{"revision":1,"cooldown":300,"endpoint":"https://example.org/secret","enabled":true}`,
		`{"revision":1,"cooldown":300,"disabled":["secret"]}`,
	} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(path, hosts, "", false); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("invalid stored settings accepted or exposed")
		}
	}
	if runtime.GOOS != "windows" {
		if err := os.WriteFile(path, []byte(`{"revision":1,"cooldown":300}`), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(path, hosts, "", false); err == nil {
			t.Fatal("publicly readable settings accepted")
		}
	}
}
