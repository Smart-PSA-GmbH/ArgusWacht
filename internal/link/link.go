// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Package link transports normalized events from authenticated collectors.
package link

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
	"unicode/utf8"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/policy"
	"feuerwache.local/monitor/internal/services"
)

type Process func(context.Context, string, event.Record) error

const heartbeatInterval = 30 * time.Second
const lostAfter = 3 * heartbeatInterval

type origin struct{ host, source string }

type sourceStatus struct {
	Status   string     `json:"status"`
	LastSeen *time.Time `json:"last_seen,omitempty"`
}

type hostStatus struct {
	Platform string                  `json:"platform"`
	Status   string                  `json:"status"`
	Sources  map[string]sourceStatus `json:"sources"`
}

type inventory struct {
	UpdatedAt time.Time             `json:"updated_at"`
	Hosts     map[string]hostStatus `json:"hosts"`
}

type activity struct {
	enabledAt, seen time.Time
	failed          bool
}

func inputEnabled(reg Registry, h policy.Host, input string) bool {
	services := []string{input}
	switch input {
	case "native":
		services = h.Native()
	case "json":
		services = h.Applications
	}
	return slices.ContainsFunc(services, func(service string) bool { return reg.Enabled(h.Name, service) })
}

// Each enabled input gets its own grace period. Dropping disabled and removed
// inputs also keeps a previous heartbeat from surviving a later activation.
func snapshot(reg Registry, active map[origin]activity, now time.Time) inventory {
	hosts := reg.Hosts()
	result := inventory{UpdatedAt: now.UTC(), Hosts: make(map[string]hostStatus, len(hosts))}
	for name, h := range hosts {
		host := hostStatus{Platform: h.Platform, Status: "waiting", Sources: make(map[string]sourceStatus)}
		enabled, online := 0, 0
		for _, input := range h.Inputs() {
			if !inputEnabled(reg, h, input) {
				host.Sources[input] = sourceStatus{Status: "disabled"}
				continue
			}
			enabled++
			key := origin{name, input}
			a := active[key]
			if a.enabledAt.IsZero() {
				a.enabledAt = now
				active[key] = a
			}
			source := sourceStatus{Status: "waiting"}
			if !a.seen.IsZero() {
				stamp := a.seen.UTC()
				source.LastSeen = &stamp
				if now.Sub(a.seen) >= lostAfter {
					source.Status, host.Status = "offline", "offline"
				} else if a.failed {
					source.Status, host.Status = "error", "error"
				} else {
					source.Status = "online"
					online++
				}
			} else if now.Sub(a.enabledAt) >= lostAfter {
				source.Status = "missing"
				if host.Status != "offline" {
					host.Status = "missing"
				}
			}
			host.Sources[input] = source
		}
		switch {
		case enabled == 0:
			host.Status = "disabled"
		case online == enabled:
			host.Status = "online"
		case online > 0:
			host.Status = "partial"
		}
		result.Hosts[name] = host
	}
	maps.DeleteFunc(active, func(key origin, _ activity) bool {
		state := result.Hosts[key.host].Sources[key.source].Status
		return state == "" || state == "disabled"
	})
	return result
}

func track(ctx context.Context, hosts Registry, log *slog.Logger, path string) func(origin, bool) {
	var mu sync.Mutex
	active := make(map[origin]activity)
	changed := make(chan struct{}, 1)
	var previous inventory
	report := func() {
		mu.Lock()
		current := snapshot(hosts, active, time.Now())
		mu.Unlock()
		for name, h := range current.Hosts {
			for input, s := range h.Sources {
				if previous.Hosts[name].Sources[input].Status == s.Status {
					continue
				}
				level := slog.LevelInfo
				if s.Status == "missing" || s.Status == "offline" || s.Status == "error" {
					level = slog.LevelError
				}
				log.Log(ctx, level, "Sammlerstatus", "host", name, "source", input, "status", s.Status)
			}
		}
		previous = current
		if path != "" {
			data, err := json.MarshalIndent(current, "", "  ")
			if err == nil {
				err = WriteAtomic(path, append(data, '\n'))
			}
			if err != nil {
				log.Error("Sammlerstatus konnte nicht gespeichert werden", "error", err)
			}
		}
	}
	configChanged := hosts.Changes()
	report()
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			case <-changed:
			case <-configChanged:
				configChanged = hosts.Changes()
			}
			report()
		}
	}()
	return func(key origin, failed bool) {
		mu.Lock()
		a, ok := active[key]
		if !ok {
			h, exists := hosts.Hosts()[key.host]
			if !exists || !slices.Contains(h.Inputs(), key.source) || !inputEnabled(hosts, h, key.source) {
				mu.Unlock()
				return
			}
		}
		prev, changedState := a.seen, a.failed != failed
		a.failed = failed
		a.seen = time.Now()
		active[key] = a
		mu.Unlock()
		if changedState || prev.IsZero() || a.seen.Sub(prev) >= lostAfter {
			select {
			case changed <- struct{}{}:
			default:
			}
		}
	}
}

// The collector protocol has exact, single-use keys. In particular, a missing
// or null success must never turn a successful access into a failed attempt.
func decodeEvent(body io.Reader) (event.Record, bool) {
	var e event.Record
	data, err := io.ReadAll(body)
	if err != nil || !utf8.Valid(data) || !json.Valid(data) {
		return e, false
	}
	d := json.NewDecoder(bytes.NewReader(data))
	if t, _ := d.Token(); t != json.Delim('{') {
		return e, false
	}
	fields := map[string]any{
		"id": &e.ID, "time": &e.Time, "service": &e.Service, "action": &e.Action,
		"user": &e.User, "ip": &e.IP, "scope": &e.Scope, "success": &e.Success,
		"device": &e.Device, "client_id": &e.ClientID, "observed": &e.Observed,
		"ssh_key": &e.SSHKey, "session": &e.Session, "ssh_process": &e.SSHProcess, "sudo_failures": &e.SudoFailures,
	}
	for d.More() {
		token, _ := d.Token()
		key, _ := token.(string)
		dst := fields[key]
		var raw json.RawMessage
		if dst == nil || d.Decode(&raw) != nil || bytes.Equal(raw, []byte("null")) || json.Unmarshal(raw, dst) != nil {
			return e, false
		}
		delete(fields, key)
	}
	return e, fields["success"] == nil
}

type Registry interface {
	Hosts() policy.Hosts
	Enabled(host, service string) bool
	Changes() <-chan struct{}
	Collector(string, []byte) (policy.Host, bool)
}

// Handler derives the machine identity exclusively from a verified client certificate.
func Handler(ctx context.Context, hosts Registry, process Process, log *slog.Logger, statusPath string) (http.Handler, func(string, string)) {
	contact := track(ctx, hosts, log, statusPath)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/{platform}/sources", sourcePlan(hosts))
	mux.HandleFunc("POST /v1/{platform}/{source}/{action}", func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 || len(r.TLS.VerifiedChains[0]) == 0 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		cert := r.TLS.VerifiedChains[0][0]
		name := cert.Subject.CommonName
		source := r.PathValue("source")
		h, ok := hosts.Collector(name, cert.Raw)
		if !ok || h.Platform != r.PathValue("platform") || !slices.Contains(h.Inputs(), source) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.PathValue("action") {
		case "services":
			reporter, ok := hosts.(serviceReporter)
			if !ok || source != "native" || !inputEnabled(hosts, h, source) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			names, failed, err := decodeServices(http.MaxBytesReader(w, r.Body, 1<<20))
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if !reporter.ReportCollectorServices(name, cert.Raw, names, failed) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			// Inventory alone does not establish that the event reader is alive.
			w.WriteHeader(http.StatusNoContent)
			return
		case "heartbeat", "unavailable":
			if r.ContentLength != 0 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
		case "event":
			limit := int64(8192)
			if source == "mqtt" || source == "kubernetes" {
				limit = 16 << 10
			}
			e, ok := decodeEvent(http.MaxBytesReader(w, r.Body, limit))
			if !ok {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if !h.Accepts(source, e) {
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			if _, err := h.Evaluate(e); err != nil {
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			// Finish recording the incident even if the collector disconnects.
			if err := process(context.WithoutCancel(r.Context()), name, e); err != nil {
				log.Error("Ereignis konnte nicht verarbeitet werden", "host", name, "source", source, "error", err)
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
		default:
			w.WriteHeader(http.StatusNotFound)
			return
		}
		contact(origin{name, source}, r.PathValue("action") == "unavailable")
		w.WriteHeader(http.StatusNoContent)
	})
	return mux, func(name, input string) { contact(origin{name, input}, false) }
}

type Client struct {
	http         *http.Client
	base         string
	serviceProbe func(context.Context) ([]string, error)
}

func NewClient(addr, platform, source string, config *tls.Config) (*Client, error) {
	host, port, err := net.SplitHostPort(addr)
	u := url.URL{Scheme: "https", Host: addr, Path: "/v1/" + platform + "/" + source + "/"}
	switch source {
	case "native", "ipban", "fail2ban", "json", "keycloak", "mqtt", "docker", "kubernetes":
	default:
		return nil, errors.New("unbekannte Ereignisquelle")
	}
	if err != nil || host == "" || port == "" || !u.IsAbs() || config == nil || (platform != "windows" && platform != "linux") {
		return nil, errors.New("Ziel als Host:Port und gültige Plattform erforderlich")
	}
	client := &Client{base: u.String(), http: &http.Client{
		Timeout:       12 * time.Second,
		Transport:     &http.Transport{TLSClientConfig: config},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	if source == "native" {
		client.serviceProbe = services.Local
	}
	return client, nil
}

func (c *Client) post(ctx context.Context, e *event.Record) (bool, error) {
	action := "heartbeat"
	var data []byte
	if e != nil {
		action = "event"
		var err error
		data, err = json.Marshal(e)
		if err != nil {
			return false, err
		}
	}
	return c.postJSON(ctx, action, data)
}

func (c *Client) postJSON(ctx context.Context, action string, data []byte) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+action, bytes.NewReader(data))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return true, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return resp.StatusCode >= 500 || resp.StatusCode == 429, fmt.Errorf("Zentrale antwortet mit HTTP %d", resp.StatusCode)
	}
	return false, nil
}

type Watch func(context.Context, string, func(string, *event.Record) error) error

func (c *Client) Collect(ctx context.Context, path string, watch Watch, log *slog.Logger) error {
	return c.collect(ctx, path, watch, log, 0)
}

func (c *Client) collect(ctx context.Context, path string, watch Watch, log *slog.Logger, firstHeartbeat time.Duration) error {
	var raw []byte
	if path != "" {
		var err error
		raw, err = os.ReadFile(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err == nil && len(raw) == 0 {
			return errors.New("leere Leseposition, lokalen Zustand prüfen")
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	var background sync.WaitGroup
	defer func() {
		cancel()
		background.Wait()
		c.http.CloseIdleConnections()
	}()
	if c.serviceProbe != nil {
		background.Go(func() { c.collectServices(ctx, log) })
	}
	background.Go(func() {
		if firstHeartbeat > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(firstHeartbeat):
			}
		}
		ticker := time.NewTicker(heartbeatInterval)
		defer ticker.Stop()
		for {
			if _, err := c.post(ctx, nil); err != nil && ctx.Err() == nil {
				log.Warn("Verbindung zur Zentrale prüfen", "error", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
	return watch(ctx, string(raw), func(next string, e *event.Record) error {
		if e != nil {
			for delay := time.Second; ; delay = min(delay*2, 30*time.Second) {
				retry, err := c.post(ctx, e)
				if err == nil {
					break
				}
				if !retry {
					return err
				}
				if ctx.Err() != nil {
					return ctx.Err()
				}
				log.Warn("Übertragung fehlgeschlagen, Leseposition bleibt erhalten", "error", err, "wait", delay)
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(delay):
				}
			}
		}
		if next == "" || path == "" {
			return nil
		}
		return WriteAtomic(path, []byte(next))
	})
}

func WriteAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".monitor-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
