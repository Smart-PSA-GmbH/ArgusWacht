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
	"testing"
	"testing/synctest"
	"time"

	"feuerwache.local/monitor/internal/policy"
)

func TestHealthTransitionsPerSource(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		cfg := registry(t, policy.Hosts{"gw": {Name: "gw", Platform: "linux", Collectors: []string{"native", "docker"}}})
		reports := make(chan string, 16)
		handler, contact := Handler(ctx, cfg, nil, slog.New(slog.DiscardHandler), "",
			func(_ context.Context, host, source, status string, at time.Time) {
				if host != "gw" || at.IsZero() || at.Location() != time.UTC {
					t.Errorf("unexpected transition %q %v", host, at)
				}
				reports <- source + "/" + status
			})
		check := func(want ...string) {
			t.Helper()
			synctest.Wait()
			var got []string
			for len(reports) > 0 {
				got = append(got, <-reports)
			}
			if !slices.Equal(got, want) {
				t.Fatalf("got %v, want %v", got, want)
			}
		}
		reportError := func() {
			t.Helper()
			req := httptest.NewRequest(http.MethodPost, "/v1/linux/docker/unavailable", nil)
			cert := &x509.Certificate{Subject: pkix.Name{CommonName: "gw"}, Raw: []byte("test")}
			req.TLS = &tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{{cert}}}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != http.StatusNoContent {
				t.Fatalf("unavailable status %d", w.Code)
			}
		}
		check()
		time.Sleep(lostAfter - time.Second)
		contact("gw", "native")
		check()
		time.Sleep(time.Second)
		check("docker/missing")
		reportError()
		check() // missing -> error remains the same outage
		time.Sleep(lostAfter)
		check("native/offline") // docker error -> offline remains the same outage
		contact("gw", "docker")
		check("docker/online")
		contact("gw", "docker")
		check()
		reportError()
		check("docker/error")
		reportError()
		check()
		setDisabled(t, cfg, "gw/docker")
		check()
		setDisabled(t, cfg)
		check()
		contact("gw", "docker")
		check() // no restoration for a freshly enabled input
		contact("gw", "native")
		check("native/online")
		setDisabled(t, cfg, "gw")
		time.Sleep(3 * lostAfter)
		check()
	})
}

func TestDisabledSourceDropsQueuedHealthChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		cfg := registry(t, policy.Hosts{"gw": {Name: "gw", Platform: "linux", Collectors: []string{"native", "docker"}}})
		hold := make(chan struct{})
		var calls []string
		contact := track(ctx, cfg, slog.New(slog.DiscardHandler), "", func(_ context.Context, _, source, status string, _ time.Time) {
			calls = append(calls, source+"/"+status)
			<-hold
		})
		contact(origin{"gw", "native"}, true)
		synctest.Wait()
		contact(origin{"gw", "docker"}, true)
		synctest.Wait()
		setDisabled(t, cfg, "gw/docker")
		synctest.Wait()
		setDisabled(t, cfg)
		synctest.Wait()
		close(hold)
		synctest.Wait()
		if !slices.Equal(calls, []string{"native/error"}) {
			t.Fatalf("queued notification survived deactivation: %v", calls)
		}
	})
}

func TestHealthDoesNotReuseOldTarget(t *testing.T) {
	now := time.Now()
	active := map[origin]activity{{"gw", "native"}: {enabledAt: now.Add(-time.Hour), seen: now.Add(-time.Minute), period: &activation{5}}}
	cfg := registry(t, policy.Hosts{"gw": {Name: "gw", Platform: "linux", Instance: 6}})
	current := snapshot(cfg, active, now).Hosts["gw"].Sources["native"]
	if current.Status != "waiting" || current.LastSeen != nil || current.period.instance != 6 {
		t.Fatal("new target inherited activity from another target")
	}
}
