// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package link

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/policy"
)

type reportingRegistry struct {
	Registry
	names  []string
	failed bool
}

func (r *reportingRegistry) ReportCollectorServices(name string, der []byte, names []string, failed bool) bool {
	if name != "web" || string(der) != "fixture" {
		return false
	}
	r.names, r.failed = names, failed
	return true
}

func TestCollectorServiceReports(t *testing.T) {
	cfg := registry(t, policy.Hosts{"web": {Name: "web", Platform: "linux", Collectors: []string{"native", "mqtt"}}})
	reg := &reportingRegistry{Registry: cfg}
	handler, _ := Handler(t.Context(), reg, nil, slog.New(slog.DiscardHandler), "")
	check := func(source, der, body string, want int) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/v1/linux/"+source+"/services", strings.NewReader(body))
		if der != "" {
			cert := &x509.Certificate{Subject: pkix.Name{CommonName: "web"}, Raw: []byte(der)}
			r.TLS = &tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{{cert}}}
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("got %d for source %q (%d bytes), want %d", w.Code, source, len(body), want)
		}
	}
	const valid = `{"names":["ssh.service","nginx.service","ssh.service"]}`
	check("native", "fixture", valid, 204)
	if reg.failed || !slices.Equal(reg.names, []string{"nginx.service", "ssh.service"}) {
		t.Fatal("wrong inventory", reg.names)
	}
	check("native", "fixture", `{"failed":true}`, 204)
	if !reg.failed || len(reg.names) > 0 {
		t.Fatal("error not reported")
	}
	check("native", "fixture", `{"names":[]}`, 204)
	if reg.failed || len(reg.names) > 0 {
		t.Fatal("empty list is not an error")
	}
	for _, bad := range []string{
		`{}`, `{"names":null}`, `{"names":["bad\nname"]}`, `{"names":[null]}`, `{"Names":[]}`, `{"names":[],"names":[]}`, `{"failed":false}`,
		`{"failed":true,"names":["ignored"]}`, `{"failed":true,"error":"private"}`, valid + strings.Repeat(" ", 1<<20),
	} {
		check("native", "fixture", bad, 400)
	}
	check("native", "", valid, 403)
	check("native", "outdated", valid, 403)
	check("mqtt", "fixture", valid, 403)
	setDisabled(t, cfg, "web/ssh")
	check("native", "fixture", valid, 403)
	if len(reg.names) != 0 || reg.failed {
		t.Error("rejected report changed inventory")
	}
}

func TestServiceProbeIndependentOfHeartbeat(t *testing.T) {
	client, err := NewClient("localhost:9443", "windows", "native", &tls.Config{})
	if err != nil || client.serviceProbe == nil {
		t.Fatalf("missing service probe: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	heartbeat := make(chan struct{})
	result := make(chan string, 1)
	client.serviceProbe = func(ctx context.Context) ([]string, error) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-heartbeat:
			return []string{"private"}, errors.New("private")
		}
	}
	client.http.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/v1/windows/native/heartbeat":
			close(heartbeat)
		case "/v1/windows/native/services":
			data, _ := io.ReadAll(r.Body)
			result <- string(data)
			return &http.Response{StatusCode: 503, Body: http.NoBody}, nil
		default:
			t.Errorf("wrong endpoint %v", r.URL)
		}
		return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
	})
	err = client.Collect(ctx, "", func(ctx context.Context, _ string, _ func(string, *event.Record) error) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case got := <-result:
			if got != `{"failed":true}` {
				t.Error("unexpected error body", got)
			}
			return nil
		}
	}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
}

func TestSupervisedInventorySurvivesUnreadableLog(t *testing.T) {
	for _, platform := range []string{"linux", "windows"} {
		t.Run(platform, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				client, err := NewClient("localhost:9443", platform, "native", &tls.Config{})
				if err != nil {
					t.Fatal(err)
				}
				var probes, reports, failures int
				probeStopped := make(chan struct{})
				client.serviceProbe = func(ctx context.Context) ([]string, error) {
					probes++
					select {
					case <-ctx.Done():
						close(probeStopped)
						return nil, ctx.Err()
					case <-time.After(2 * time.Second):
						return []string{"example"}, nil
					}
				}
				client.http.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
					switch r.URL.Path {
					case "/v1/" + platform + "/native/unavailable":
						failures++
					case "/v1/" + platform + "/native/services":
						data, _ := io.ReadAll(r.Body)
						if string(data) != `{"names":["example"]}` {
							t.Errorf("unexpected inventory %s", data)
						}
						reports++
					default:
						t.Errorf("unexpected contact during log outage: %s", r.URL.Path)
					}
					return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
				})
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				stopped := make(chan struct{})
				go func() {
					defer close(stopped)
					client.Supervise(ctx, "", 0, func(context.Context, string, func(string, *event.Record) error) error {
						return errors.New("unreadable log")
					}, slog.New(slog.DiscardHandler))
				}()
				// Reader retries every 30 s. The third inventory is still running.
				time.Sleep(121 * time.Second)
				synctest.Wait()
				if failures != 5 || probes != 3 || reports != 2 {
					t.Fatalf("reader failures=%d, probes=%d, inventories=%d", failures, probes, reports)
				}
				cancel()
				<-stopped
				select {
				case <-probeStopped:
				default:
					t.Fatal("supervisor returned before the probe stopped")
				}
				time.Sleep(time.Minute)
				synctest.Wait()
				if probes != 3 || reports != 2 || failures != 5 {
					t.Fatal("contact after deactivation")
				}
			})
		})
	}
}
