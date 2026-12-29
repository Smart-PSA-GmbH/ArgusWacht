// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package link

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"feuerwache.local/monitor/internal/policy"
)

func TestDockerMQTTHeartbeat(t *testing.T) {
	for _, pair := range [][2]string{{"linux", "mqtt"}, {"linux", "native"}, {"windows", "docker"}} {
		c, err := NewClient("localhost:9443", pair[0], pair[1], &tls.Config{})
		if err != nil || c.dockerMQTTProbe != nil {
			t.Fatalf("unexpected probe for %v: %v", pair, err)
		}
	}
	synctest.Test(t, func(t *testing.T) {
		c, err := NewClient("localhost:9443", "linux", "docker", &tls.Config{})
		if err != nil || c.dockerMQTTProbe == nil {
			t.Fatalf("missing Linux Docker probe: %v", err)
		}
		for _, tc := range []struct {
			action                            string
			running, known, slow, probe, send bool
		}{
			{"heartbeat", true, true, false, true, true},
			{"unavailable", true, true, false, true, true},
			{"event", true, true, false, false, false},
			{"heartbeat", true, false, false, true, false},
			{"heartbeat", false, true, false, true, false},
			{"heartbeat", true, true, true, true, false},
		} {
			var probed, posted bool
			c.dockerMQTTProbe = func(ctx context.Context) (bool, bool) {
				probed = true
				if tc.slow {
					deadline, ok := ctx.Deadline()
					if !ok || time.Until(deadline) > time.Second {
						t.Fatal("optional probe is unbounded")
					}
					<-ctx.Done()
				}
				return tc.running, tc.known
			}
			c.http.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
				posted = true
				var want []string
				if tc.send {
					want = []string{"1"}
				}
				if !slices.Equal(r.Header.Values(dockerMQTTHeader), want) || r.ContentLength != 0 || r.Context().Err() != nil {
					t.Errorf("unexpected request for %+v: %v", tc, r.Header)
				}
				return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
			})
			if _, err := c.postJSON(t.Context(), tc.action, nil); err != nil || !posted || probed != tc.probe {
				t.Fatalf("%+v posted=%v probed=%v err=%v", tc, posted, probed, err)
			}
		}
	})
}

type dockerHintRegistry struct {
	hostRegistry
	reports int
	t       *testing.T
}

func (r *dockerHintRegistry) ReportCollectorDockerMQTT(name string, der []byte) bool {
	if name != "web" || string(der) != "fixture" {
		r.t.Error("unverified report")
		return false
	}
	r.reports++
	return true
}

func TestDockerMQTTHeaderAuthorization(t *testing.T) {
	cfg := registry(t, policy.Hosts{
		"web": {Name: "web", Platform: "linux", Collectors: []string{"native", "docker"}},
		"win": {Name: "win", Platform: "windows", Collectors: []string{"docker"}},
	})
	reg := &dockerHintRegistry{t: t}
	reg.Registry = cfg
	handler, _ := Handler(t.Context(), reg, nil, slog.New(slog.DiscardHandler), "")
	check := func(name, path, der, body string, status, reports int, headers ...string) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/v1/"+path, strings.NewReader(body))
		if der != "" {
			cert := &x509.Certificate{Subject: pkix.Name{CommonName: name}, Raw: []byte(der)}
			r.TLS = &tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{{cert}}}
		}
		for _, value := range headers {
			r.Header.Add(dockerMQTTHeader, value)
		}
		reg.reports = 0
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status || reg.reports != reports {
			t.Errorf("%s status=%d reports=%d", path, w.Code, reg.reports)
		}
	}
	const path = "linux/docker/heartbeat"
	check("web", path, "fixture", "", 204, 1, "1")
	check("web", "linux/docker/unavailable", "fixture", "", 204, 1, "1")
	check("web", path, "fixture", "", 204, 0)
	check("web", path, "fixture", "", 204, 0, "1", "1")
	check("web", path, "fixture", "", 204, 0, "1, 0")
	check("web", path, "fixture", "data", 400, 0, "1")
	check("web", path, "", "", 403, 0, "1")
	check("web", path, "retired", "", 403, 0, "1")
	check("win", "windows/docker/heartbeat", "fixture", "", 204, 0, "1")
	check("web", "linux/native/heartbeat", "fixture", "", 204, 0, "1")
	setDisabled(t, cfg, "web/docker")
	check("web", path, "fixture", "", 204, 0, "1")
}
