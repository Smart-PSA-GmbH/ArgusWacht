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
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/policy"
	"feuerwache.local/monitor/internal/services"
)

type Process func(context.Context, string, event.Record) error

// HostReport records a verified contact using the server's receipt time.
// Callbacks run on the reader's goroutine and must not perform I/O.
type HostReport func(host string, instance int, at time.Time)

// HealthHandler receives one change per outage and one on recovery.
type HealthHandler func(ctx context.Context, host, source, status string, at time.Time)

const heartbeatInterval = 30 * time.Second
const lostAfter = 3 * heartbeatInterval
const dockerMQTTHeader = "X-ArgusWacht-Docker-MQTT"

type origin struct{ host, source string }

type sourceStatus struct {
	Status   string     `json:"status"`
	LastSeen *time.Time `json:"last_seen,omitempty"`
	period   *activation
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

// A new activation must be distinguishable even with identical clock readings.
type activation struct{ instance int }

type activity struct {
	enabledAt, seen time.Time
	failed          bool
	period          *activation
}

func unavailable(status string) bool {
	return status == "missing" || status == "offline" || status == "error"
}

// Switching between failure reasons is still one outage. A fresh activation
// has no previous outage, even when reusing an existing server alias.
func healthTransition(old, current sourceStatus) bool {
	down := old.period == current.period && unavailable(old.Status)
	return !down && unavailable(current.Status) || down && current.Status == "online"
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
			if a.period != nil && a.period.instance != h.Instance {
				a = activity{}
			}
			if a.period == nil {
				a.period = &activation{h.Instance}
			}
			if a.enabledAt.IsZero() {
				a.enabledAt = now
			}
			active[key] = a
			source := sourceStatus{Status: "waiting", period: a.period}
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

func track(ctx context.Context, hosts Registry, log *slog.Logger, path string, health ...HealthHandler) func(origin, bool) {
	var mu sync.Mutex
	active := make(map[origin]activity)
	changed := make(chan struct{}, 1)
	type transition struct {
		key    origin
		source sourceStatus
		at     time.Time
	}
	// Slow outbound flows must not block heartbeats or reorder a recovery
	// ahead of its outage. One bounded worker also limits concurrent sends.
	var queue chan transition
	if len(health) != 0 {
		queue = make(chan transition, 256)
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case change := <-queue:
					key := change.key
					mu.Lock()
					a, activeNow := active[key]
					mu.Unlock()
					h, exists := hosts.Hosts()[key.host]
					if !activeNow || a.period != change.source.period || !exists ||
						a.period.instance != h.Instance || !slices.Contains(h.Inputs(), key.source) || !inputEnabled(hosts, h, key.source) {
						continue
					}
					for _, notify := range health {
						if notify != nil && ctx.Err() == nil {
							notify(ctx, key.host, key.source, change.source.Status, change.at)
						}
					}
				}
			}
		}()
	}
	var previous inventory
	report := func() {
		mu.Lock()
		current := snapshot(hosts, active, time.Now())
		mu.Unlock()
		var changes []transition
		for name, h := range current.Hosts {
			for input, s := range h.Sources {
				old := previous.Hosts[name].Sources[input]
				if old.Status == s.Status && old.period == s.period {
					continue
				}
				level := slog.LevelInfo
				if unavailable(s.Status) {
					level = slog.LevelError
				}
				log.Log(ctx, level, "Sammlerstatus", "host", name, "source", input, "status", s.Status)
				if queue != nil && healthTransition(old, s) {
					changes = append(changes, transition{origin{name, input}, s, current.UpdatedAt})
				}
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
		warned := false
		for i, change := range changes {
			select {
			case queue <- change:
				continue
			default:
				if !warned {
					log.Warn("Warteschlange der Selbstüberwachung voll, weitere Statusmeldungen verzögern sich", "capacity", cap(queue), "waiting", len(changes)-i)
					warned = true
				}
			}
			select {
			case queue <- change:
			case <-ctx.Done():
				return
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
		h, exists := hosts.Hosts()[key.host]
		if !ok || !exists || a.period.instance != h.Instance {
			if !exists || !slices.Contains(h.Inputs(), key.source) || !inputEnabled(hosts, h, key.source) {
				mu.Unlock()
				return
			}
			a = activity{period: &activation{h.Instance}}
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
		"user": &e.User, "ip": &e.IP, "scope": &e.Scope, "success": &e.Success, "count": &e.Count,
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
	return e, fields["success"] == nil && (fields["count"] == nil) == event.IsWeb(e.Service)
}

type Registry interface {
	Hosts() policy.Hosts
	Enabled(host, service string) bool
	WebStart(host, service string) int
	Changes() <-chan struct{}
	Collector(string, []byte) (policy.Host, bool)
}

type dockerMQTTReporter interface {
	ReportCollectorDockerMQTT(name string, der []byte) bool
}

// Handler derives the machine identity exclusively from a verified client certificate.
func Handler(ctx context.Context, hosts Registry, process Process, log *slog.Logger, statusPath string, health ...HealthHandler) (http.Handler, func(string, string)) {
	return HandlerWithHost(ctx, hosts, process, log, statusPath, nil, health...)
}

// HandlerWithHost tracks machine reachability independently of reader health.
func HandlerWithHost(ctx context.Context, hosts Registry, process Process, log *slog.Logger, statusPath string, hostReport HostReport, health ...HealthHandler) (http.Handler, func(string, string)) {
	contact := track(ctx, hosts, log, statusPath, health...)
	observe := func(h policy.Host, der []byte, input, service string) {
		if hostReport == nil || ctx.Err() != nil {
			return
		}
		// A slow request can outlive a registration or a source activation.
		current, ok := hosts.Collector(h.Name, der)
		if !ok || current.Instance != h.Instance || !slices.Contains(current.Inputs(), input) || !inputEnabled(hosts, current, input) {
			return
		}
		if service == "" || hosts.Enabled(h.Name, service) {
			hostReport(h.Name, h.Instance, time.Now().UTC())
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/{platform}/sources", sourcePlan(hosts, observe))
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
		var start int
		if event.IsWeb(source) {
			start = hosts.WebStart(name, source)
			headers := r.Header.Values(webStartHeader + source)
			if start < 1 || len(headers) != 1 || headers[0] != strconv.Itoa(start) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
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
			observe(h, cert.Raw, source, "")
			w.WriteHeader(http.StatusNoContent)
			return
		case "heartbeat", "unavailable":
			if r.ContentLength != 0 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			// A positive hint is independent of whether the event log is readable.
			// Ignore absent or malformed hints without disrupting the heartbeat.
			if source == "docker" && h.Platform == "linux" && slices.Equal(r.Header.Values(dockerMQTTHeader), []string{"1"}) {
				if reporter, ok := hosts.(dockerMQTTReporter); ok && ctx.Err() == nil && inputEnabled(hosts, h, source) {
					reporter.ReportCollectorDockerMQTT(name, cert.Raw)
				}
			}
			observe(h, cert.Raw, source, "")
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
			// A slow upload may span a pause and a new activation.
			if start != 0 && start != hosts.WebStart(name, source) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			observe(h, cert.Raw, source, e.Service)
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
	http            *http.Client
	base            string
	webSource       string
	webStart        int
	serviceProbe    func(context.Context) ([]string, error)
	dockerMQTTProbe func(context.Context) (running, known bool)
}

func NewClient(addr, platform, source string, config *tls.Config) (*Client, error) {
	host, port, err := net.SplitHostPort(addr)
	u := url.URL{Scheme: "https", Host: addr, Path: "/v1/" + platform + "/" + source + "/"}
	switch source {
	case "native", "ipban", "fail2ban", "json", "keycloak", "mqtt", "docker", "kubernetes", "nginx", "apache":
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
	if source == "docker" && platform == "linux" {
		client.dockerMQTTProbe = services.LocalDockerMQTT
	}
	if event.IsWeb(source) {
		client.webSource = source
	}
	return client, nil
}

func (c *Client) post(ctx context.Context, e *event.Record) (bool, error) {
	action := "heartbeat"
	var data []byte
	if e != nil {
		if c.webSource != "" && (e.Service != c.webSource || !e.ValidWeb()) {
			return false, errors.New("Ungültiges Webereignis, Übertragung abgebrochen")
		}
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
	if c.webSource != "" {
		req.Header.Set(webStartHeader+c.webSource, strconv.Itoa(c.webStart))
	}
	if c.dockerMQTTProbe != nil && (action == "heartbeat" || action == "unavailable") {
		probe, cancel := context.WithTimeout(ctx, time.Second)
		if running, known := c.dockerMQTTProbe(probe); running && known && probe.Err() == nil {
			req.Header.Set(dockerMQTTHeader, "1")
		}
		cancel()
	}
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
	defer c.http.CloseIdleConnections()
	stop := c.startServices(ctx, log)
	defer stop()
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
	cursor, prefix := string(raw), ""
	if c.webSource != "" {
		if c.webStart < 1 {
			return errors.New("Freigabe für Webprotokolle fehlt")
		}
		prefix = strconv.Itoa(c.webStart) + "/"
		if cursor != "" {
			revision, value, ok := strings.Cut(cursor, "/")
			start, err := strconv.Atoi(revision)
			if !ok || err != nil || start < 1 || value == "" {
				return errors.New("Ungültige Leseposition für Webprotokolle")
			}
			cursor = ""
			if start == c.webStart {
				cursor = value
			}
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	var background sync.WaitGroup
	defer func() {
		cancel()
		background.Wait()
	}()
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
	return watch(ctx, cursor, func(next string, e *event.Record) error {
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
		return WriteAtomic(path, []byte(prefix+next))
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
