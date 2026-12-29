// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Package console serves the local monitor dashboard and its settings API.
package console

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"feuerwache.local/monitor/internal/behavior"
	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/gpu"
	"feuerwache.local/monitor/internal/incidents"
	"feuerwache.local/monitor/internal/lanalarm"
	"feuerwache.local/monitor/internal/localai"
	"feuerwache.local/monitor/internal/pairing"
	"feuerwache.local/monitor/internal/policy"
	"feuerwache.local/monitor/internal/provider"
	"feuerwache.local/monitor/internal/remote"
	"feuerwache.local/monitor/internal/spectrum"
	"feuerwache.local/monitor/internal/updates"
	"feuerwache.local/monitor/internal/users"
)

//go:embed index.html app.css app.js
var assets embed.FS

//go:embed groupalarm-flow.json
var flowTemplate []byte

//go:embed groupalarm-messenger-flow.json
var messengerTemplate []byte

//go:embed arguswacht-docker-events.service
var dockerUnit []byte

//go:embed ssh-account.sh
var sshAccountTemplate string

//go:embed ssh-logs.sh
var sshLogsTemplate string

//go:embed ssh-docker.sh
var sshDockerTemplate string

// Logs accepts one complete slog.JSONHandler record per Write.
type Logs struct {
	mu          sync.Mutex
	entries     [300]json.RawMessage
	received    [300]time.Time
	next, count int
}

func (l *Logs) Write(p []byte) (int, error) {
	line := bytes.TrimSpace(p)
	if len(line) > 0 && line[0] == '{' && json.Valid(line) {
		l.mu.Lock()
		l.entries[l.next] = bytes.Clone(line)
		l.received[l.next] = time.Now()
		l.next = (l.next + 1) % len(l.entries)
		l.count = min(len(l.entries), l.count+1)
		l.mu.Unlock()
	}
	return len(p), nil
}

// Do not keep sensitive diagnostic fields indefinitely on quiet systems.
// The persistent incident history has its own operator-defined retention.
func (l *Logs) Prune(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for l.count > 0 {
		i := (l.next + len(l.entries) - l.count) % len(l.entries)
		if now.Sub(l.received[i]) < time.Hour {
			break
		}
		l.entries[i], l.received[i] = nil, time.Time{}
		l.count--
	}
}

func (l *Logs) snapshot() []json.RawMessage {
	l.mu.Lock()
	defer l.mu.Unlock()
	messages := make([]json.RawMessage, l.count)
	start := (l.next + len(l.entries) - l.count) % len(l.entries)
	n := copy(messages, l.entries[start:])
	copy(messages[n:], l.entries[:l.next])
	return messages
}

// Keep account administration private to the owner and omit delivery
// previews from read-only dashboards. Never mutate the shared log entries.
func (l *Logs) visible(role string) []json.RawMessage {
	entries := l.snapshot()
	if role == "" || role == users.Owner {
		return entries
	}
	out := entries[:0]
	for _, entry := range entries {
		if bytes.Contains(entry, []byte(`"Benutzerverwaltung"`)) {
			continue
		}
		if role == users.Viewer && bytes.Contains(entry, []byte(`"payload"`)) {
			var fields map[string]json.RawMessage
			if json.Unmarshal(entry, &fields) != nil {
				continue
			}
			delete(fields, "payload")
			entry, _ = json.Marshal(fields)
		}
		out = append(out, entry)
	}
	return out
}

func readOnlyServers(hosts []control.ServerView) {
	for i := range hosts {
		host := &hosts[i]
		host.Allow, host.Identities = nil, nil
		host.Registration = control.Registration{Host: host.Host, Method: host.Method}
		host.PublicKey, host.PasswordSet = "", false
	}
}

func localHost(host string) bool {
	name, port, hasPort := strings.Cut(host, ":")
	if name != "localhost" && name != "127.0.0.1" {
		return false
	}
	if !hasPort {
		return true
	}
	n, err := strconv.ParseUint(port, 10, 16)
	return err == nil && n > 0 && len(port) <= 5
}

func sameOrigin(r *http.Request) bool {
	scheme := "http://"
	if r.TLS != nil {
		scheme = "https://"
	}
	for key, want := range map[string]string{"Origin": scheme + r.Host, "Sec-Fetch-Site": "same-origin"} {
		if values := r.Header.Values(key); len(values) > 0 && (len(values) != 1 || values[0] != want) {
			return false
		}
	}
	return true
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func reject(w http.ResponseWriter, code int, message string) {
	reply(w, code, map[string]string{"error": message})
}

// Decode exact, unique keys. encoding/json normally accepts duplicate and
// case-insensitive field names, which can make a change ambiguous.
func readPatch(raw []byte) *control.Patch {
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if t, _ := d.Token(); t != json.Delim('{') {
		return nil
	}
	var p control.Patch
	fields := map[string]any{
		"confirm_alarm": &p.ConfirmAlarm, "confirm_messenger": &p.ConfirmMessenger,
		"revision": &p.Revision, "disabled": &p.Disabled, "enabled": &p.Enabled, "rules": &p.Rules,
		"cooldown": &p.Cooldown, "endpoint": &p.Endpoint, "delivery_mode": &p.DeliveryMode,
		"messenger_enabled": &p.MessengerEnabled, "messenger_endpoint": &p.MessengerEndpoint,
	}
	for d.More() {
		t, _ := d.Token()
		key, _ := t.(string)
		var value json.RawMessage
		if fields[key] == nil || d.Decode(&value) != nil || string(value) == "null" || json.Unmarshal(value, fields[key]) != nil {
			return nil
		}
		delete(fields, key)
	}
	return &p
}

type Learning struct {
	DockerRotation []byte
	Users          *users.Store
	RetirePassword func() error
	AI             *localai.Manager
	AIError        bool
	GPU            *gpu.Engine
	Providers      *provider.Monitor
	Spectrum       *spectrum.Monitor
	Mobile         *lanalarm.Hub
	AppAccess      *AppAccess
	Pairing        *pairing.Hub
	Updates        *updates.Hub
	ServerUpdates  ServerUpdater
	Outages        func() []policy.Outage
	Archive        *incidents.Store
	Store          *behavior.Store
	Model          string
	Directory      bool
}

func (l Learning) view(cfg *control.Control) behavior.View {
	v := l.Store.View(cfg.Hosts)
	v.Model = l.Model
	if l.AI != nil {
		v.Model = l.AI.Name()
	}
	v.Directory = l.Directory
	return v
}

func consoleRequest(r *http.Request) bool {
	return sameOrigin(r) && len(r.Header.Values("X-Monitor")) == 1 && r.Header.Get("X-Monitor") == "1"
}

func jsonBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, bool) {
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "application/json" || len(r.Header.Values("Content-Type")) != 1 {
		reject(w, 415, "JSON erwartet")
		return nil, false
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		reject(w, 413, "Anfrage zu groß oder unvollständig")
		return nil, false
	}
	return raw, true
}

// A label change must never carry connection settings, grants or passwords.
func renameServer(w http.ResponseWriter, raw []byte, cfg *control.Control, log *slog.Logger) {
	var change struct {
		Revision    int     `json:"revision"`
		Operation   string  `json:"operation"`
		DisplayName *string `json:"display_name"`
		Server      struct {
			Name string `json:"name"`
		} `json:"server"`
	}
	if policy.DecodeJSON(raw, &change) != nil || change.Operation != "rename" || change.DisplayName == nil || change.Server.Name == "" {
		reject(w, 400, "Ungültige Änderung des Anzeigenamens")
		return
	}
	if err := cfg.RenameServer(change.Revision, change.Server.Name, *change.DisplayName); err != nil {
		if errors.Is(err, control.ErrConflict) {
			reject(w, 409, "Einstellungen haben sich geändert. Bitte neu laden.")
		} else {
			reject(w, 422, err.Error())
		}
		return
	}
	log.Info("Serververwaltung", "host", change.Server.Name, "operation", change.Operation, "revision", change.Revision+1)
	reply(w, 200, cfg.View())
}

func update(w http.ResponseWriter, r *http.Request, cfg *control.Control, log *slog.Logger, serverCA []byte, learning Learning) {
	if !consoleRequest(r) {
		reject(w, 403, "Anfrage nicht zugelassen")
		return
	}
	limit := int64(16 << 10)
	if r.URL.Path == "/api/servers" {
		limit = 64 << 10
	}
	raw, ok := jsonBody(w, r, limit)
	if !ok {
		return
	}
	if r.URL.Path == "/api/learning" {
		var c behavior.Change
		if policy.DecodeJSON(raw, &c) != nil {
			reject(w, 400, "Ungültige Auswahl")
			return
		}
		if err := learning.Store.Review(cfg.Hosts, c); err != nil {
			if errors.Is(err, behavior.ErrReview) {
				reject(w, 409, err.Error())
			} else {
				reject(w, 500, "Lernprofile konnten nicht gespeichert werden")
			}
			return
		}
		log.Info("Lernprofile geprüft", "operation", c.Operation, "count", len(c.IDs))
		reply(w, 200, learning.view(cfg))
		return
	}
	if r.URL.Path == "/api/servers" {
		defer clear(raw)
		var op struct{ Operation string }
		if json.Unmarshal(raw, &op) == nil && op.Operation == "rename" {
			renameServer(w, raw, cfg, log)
			return
		}
		var change control.ServerChange
		if policy.DecodeJSON(raw, &change) != nil || change.Server.Name == "" {
			reject(w, 400, "Ungültige Serverkonfiguration")
			return
		}
		if change.Operation == "test" {
			target, err := cfg.BeginSSHTest(change)
			if errors.Is(err, control.ErrConflict) {
				reject(w, 409, err.Error())
				return
			}
			if err != nil {
				reject(w, 422, err.Error())
				return
			}
			state, message := "tested", "SSH-Anmeldung erfolgreich · Systemprotokoll lesbar"
			if err := remote.Check(r.Context(), target); err != nil {
				state, message = "error", remote.AccessError(err)
			}
			result, err := cfg.ReportSSH(target, true, state, message)
			if err != nil {
				reject(w, 409, err.Error())
				return
			}
			if state == "error" {
				log.Error("SSH-Test fehlgeschlagen", "host", target.Name, "error", message)
			} else {
				log.Info(message, "host", target.Name)
			}
			reply(w, 200, result)
			return
		}
		if change.Operation == "identify" {
			endpoint, err := cfg.PendingSSH(change)
			if errors.Is(err, control.ErrConflict) {
				reject(w, 409, err.Error())
				return
			}
			if err != nil {
				reject(w, 422, err.Error())
				return
			}
			identify := remote.Identify
			if endpoint.Public {
				identify = remote.IdentifyPublic
			}
			fingerprint, err := identify(r.Context(), endpoint.Address, endpoint.Port)
			if err != nil {
				reject(w, 502, "SSH-Hostschlüssel nicht abrufbar. "+err.Error())
				return
			}
			reply(w, 200, map[string]string{"fingerprint": fingerprint})
			return
		}
		bundle, err := cfg.Configure(change, serverCA)
		if errors.Is(err, control.ErrConflict) {
			reject(w, 409, "Einstellungen haben sich geändert. Bitte neu laden.")
			return
		}
		if err != nil {
			reject(w, 422, err.Error())
			return
		}
		if change.Operation == "probe_source" {
			log.Info("Leserechte zur Prüfung angefordert", "host", change.Server.Name, "source", change.Source)
			reply(w, 200, cfg.View())
			return
		}
		if err := learning.Store.Flush(cfg.Hosts); err != nil {
			log.Error("Änderungen an Lernprofilen konnten nicht gespeichert werden")
		}
		log.Info("Serververwaltung", "host", change.Server.Name, "operation", change.Operation, "revision", change.Revision+1)
		if bundle != nil {
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Disposition", `attachment; filename="identity-`+change.Server.Name+`.zip"`)
			_, _ = w.Write(bundle)
			return
		}
		reply(w, 200, cfg.View())
		return
	}
	patch := readPatch(raw)
	if patch == nil {
		reject(w, 400, "Ungültige Einstellungen")
		return
	}
	if err := cfg.Update(*patch); err != nil {
		if errors.Is(err, control.ErrConflict) {
			reject(w, 409, "Einstellungen haben sich geändert. Bitte neu laden.")
		} else {
			reject(w, 422, err.Error())
		}
		return
	}
	view := cfg.View()
	log.Info("Einstellungen aktualisiert", "revision", view.Revision, "delivery_mode", view.DeliveryMode, "enabled", view.Enabled, "cooldown", view.Cooldown, "disabled_count", len(view.Disabled), "endpoint_changed", patch.Endpoint != nil, "messenger_enabled", view.MessengerEnabled, "messenger_endpoint_changed", patch.MessengerEndpoint != nil, "rules_count", len(patch.Rules))
	reply(w, 200, view)
}

// Handler accepts loopback hosts by default or one explicit LAN address over HTTPS.
func Handler(serverCA []byte, cfg *control.Control, logs *Logs, statusPath, password string, log *slog.Logger, lanHost ...string) http.Handler {
	store, _ := behavior.Open("")
	return HandlerWithLearning(serverCA, cfg, logs, statusPath, password, log, Learning{Store: store}, "", lanHost...)
}

func HandlerWithLearning(serverCA []byte, cfg *control.Control, logs *Logs, statusPath, password string, log *slog.Logger, learning Learning, collectorAddress string, lanHost ...string) http.Handler {
	required := password != "" || learning.Users != nil
	access := newAccess(learning.Users, learning.RetirePassword, log)
	expected := sha256.Sum256([]byte(password))
	files := http.FileServer(http.FS(assets))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; base-uri 'none'; frame-ancestors 'none'; object-src 'none'; form-action 'self'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		w.Header().Set("Cache-Control", "no-store")
		allowed := localHost(r.Host)
		if len(lanHost) == 1 && lanHost[0] != "" {
			allowed = r.Host == lanHost[0] && r.TLS != nil && required
		}
		if len(lanHost) > 1 || !allowed {
			reject(w, 403, "Ungültiger Host")
			return
		}
		var actor users.User
		if strings.HasPrefix(r.URL.Path, "/api/v1/") || r.URL.Path == "/api/v1" || r.URL.Path == "/apidoc" || strings.HasPrefix(r.URL.Path, "/apidoc/") {
			if access == nil || cfg.View().Demo {
				reject(w, 404, "Nur in der eingerichteten Zentrale verfügbar")
				return
			}
			r = r.Clone(r.Context())
			var ok bool
			actor, ok = access.versioned(w, r, learning.AppAccess)
			if !ok {
				return
			}
		} else if access != nil {
			var ok bool
			actor, ok = access.authorize(w, r)
			if !ok {
				return
			}
		} else if required {
			user, pw, ok := r.BasicAuth()
			actual := sha256.Sum256([]byte(pw))
			if !ok || user != "admin" || subtle.ConstantTimeCompare(expected[:], actual[:]) != 1 {
				w.Header().Set("WWW-Authenticate", `Basic realm="Monitor", charset="UTF-8"`)
				reject(w, 401, "Anmeldung erforderlich")
				return
			}
		} else if !cfg.View().Demo {
			reject(w, 503, "Zugriff ohne Passwort gesperrt")
			return
		}
		if r.URL.Path == "/api/spectrum" {
			spectrumSettings(w, r, learning.Spectrum, cfg.View().Demo)
			return
		}
		if r.URL.Path == "/api/providers" {
			providerSettings(w, r, learning.Providers, cfg.View().Demo)
			return
		}
		if r.URL.Path == "/api/mobile" {
			if learning.Mobile == nil || cfg.View().Demo {
				reject(w, 404, "Lokale Alarmierung ist in dieser Ansicht nicht verfügbar")
				return
			}
			mobileSettings(w, r, learning.Mobile)
			return
		}
		if r.URL.Path == "/api/server-update" {
			if learning.ServerUpdates == nil || cfg.View().Demo {
				reject(w, 404, "Server-Updates nicht verfügbar")
				return
			}
			if actor.Role != users.Owner && actor.Role != users.Admin {
				reject(w, 403, "Keine Berechtigung für Server-Updates")
				return
			}
			serverUpdates(w, r, learning.ServerUpdates, log)
			return
		}
		if r.URL.Path == "/api/updates" {
			if !required || learning.Updates == nil || cfg.View().Demo {
				reject(w, 404, "Client-Updates nicht verfügbar")
				return
			}
			clientUpdates(w, r, learning.Updates, log, actor.Role == users.Owner || actor.Role == users.Admin)
			return
		}
		if r.URL.Path == "/api/pairing" || r.URL.Path == "/api/pairing/events" {
			if !required || learning.Pairing == nil || cfg.View().Demo {
				reject(w, 404, "Client-Kopplung nicht verfügbar")
				return
			}
			if r.URL.Path == "/api/pairing/events" {
				pairingEvents(w, r, learning.Pairing)
			} else {
				pairClient(w, r, learning.Pairing, log)
			}
			return
		}
		if r.URL.Path == "/api/incidents/feedback" || r.URL.Path == "/api/incidents/feedback/models" {
			incidentFeedback(w, r, learning.Archive, cfg.View().Demo)
			return
		}
		if r.URL.Path == "/api/learning/gpu" {
			gpuSettings(w, r, learning.GPU, cfg.View().Demo)
			return
		}
		if r.URL.Path == "/api/learning/ai" {
			if learning.AIError {
				reject(w, 503, "Lokales Modell nicht lesbar. Datei site-model.json und Zugriffsrechte prüfen. Die Alarmregeln bleiben aktiv.")
				return
			}
			siteModel(w, r, learning.AI, cfg.View().Demo)
			return
		}
		if r.URL.Path == "/api/learning" && r.Method == http.MethodGet {
			reply(w, 200, learning.view(cfg))
			return
		}
		if r.URL.Path == "/api/settings" || r.URL.Path == "/api/servers" || r.URL.Path == "/api/learning" {
			if r.Method != http.MethodPost {
				reject(w, 405, "POST erforderlich")
				return
			}
			update(w, r, cfg, log, serverCA, learning)
			return
		}
		if r.Method != http.MethodGet {
			reject(w, 405, "GET erforderlich")
			return
		}
		switch r.URL.Path {
		case "/", "/app.css", "/app.js":
			files.ServeHTTP(w, r)
		case "/ssh-setup.json":
			if cfg.View().Demo {
				reject(w, 404, "Die Demo richtet keine SSH-Konten ein.")
				return
			}
			// No credentials or host data leave the form to build the preview.
			rotation := strings.ReplaceAll(strings.TrimSpace(string(learning.DockerRotation)), "root arguswacht-logs", "root @ACCOUNT@")
			var checks, docker string
			if strings.Contains(rotation, "create 0640 root @ACCOUNT@") {
				checks, docker, _ = strings.Cut(sshDockerTemplate, "# Install after account creation\n")
				docker = strings.NewReplacer("@UNIT@", strings.TrimSpace(string(dockerUnit)), "@ROTATION@", rotation).Replace(docker)
			}
			reply(w, 200, map[string]string{"account": sshAccountTemplate, "logs": sshLogsTemplate, "docker": docker, "checks": checks})
		case "/downloads/arguswacht-docker-events.service", "/downloads/smart-psa-docker-events.service":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Content-Disposition", `attachment; filename="arguswacht-docker-events.service"`)
			_, _ = w.Write(dockerUnit)
		case "/downloads/groupalarm-messenger-flow.json":
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Disposition", `attachment; filename="groupalarm-messenger-flow.json"`)
			_, _ = w.Write(messengerTemplate)
		case "/downloads/groupalarm-flow.json":
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Disposition", `attachment; filename="groupalarm-flow.json"`)
			_, _ = w.Write(flowTemplate)
		case "/api/incidents":
			archive := learning.Archive
			if cfg.View().Demo {
				archive = nil
			}
			listIncidents(w, r, archive)
		case "/api/groupalarm":
			if !consoleRequest(r) {
				reject(w, 403, "Anfrage nicht zugelassen")
				return
			}
			reply(w, 200, cfg.FlowSettings())
		case "/api/state":
			var inventory json.RawMessage
			if statusPath != "" {
				if raw, err := os.ReadFile(statusPath); err == nil && json.Valid(raw) {
					inventory = raw
				}
			}
			var outages []policy.Outage
			if learning.Outages != nil {
				outages = learning.Outages()
			}
			var pending *pairing.View
			if required && actor.Role != users.Viewer && learning.Pairing != nil && !cfg.View().Demo {
				v := learning.Pairing.View()
				pending = &v
			}
			config, hosts, address := cfg.View(), cfg.Servers(), collectorAddress
			if actor.Role == users.Viewer {
				readOnlyServers(hosts)
				config.AllowedOrigin, config.EndpointHost, config.MessengerEndpointHost, address = "", "", "", ""
			}
			local := "off"
			if learning.Mobile != nil && !config.Demo {
				local = learning.Mobile.NotificationStatus()
			} else if !config.Demo {
				local = "unavailable"
			}
			data := map[string]any{
				"local_notifications": local,
				"config":              config, "hosts": hosts, "inventory": inventory, "logs": logs.visible(actor.Role),
				"collector_address": address, "outages": outages, "pairing": pending,
			}
			if access != nil {
				data["user"] = actor
			}
			reply(w, 200, data)
		default:
			reject(w, 404, "Unbekannter Pfad")
		}
	})
}

// The event stream carries no host data or codes. The authenticated dashboard
// reloads the same snapshot used by its periodic refresh.
func pairingEvents(w http.ResponseWriter, r *http.Request, hub *pairing.Hub) {
	if r.Method != http.MethodGet {
		reject(w, 405, "GET erforderlich")
		return
	}
	if !sameOrigin(r) {
		reject(w, 403, "Anfrage nicht zugelassen")
		return
	}
	v, changed := hub.Watch()
	if !v.Requests {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)
	rc.SetWriteDeadline(v.Expires.Add(5 * time.Second))
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	send := func(message string) bool {
		_, err := io.WriteString(w, message+"\n\n")
		return err == nil && rc.Flush() == nil
	}
	if !send(": connected") || v.Code != "" && !send("data: changed") {
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ping.C:
			if !send(": ping") {
				return
			}
		case <-changed:
			v, changed = hub.Watch()
			if !send("data: changed") || !v.Requests {
				return
			}
		}
	}
}

func pairClient(w http.ResponseWriter, r *http.Request, hub *pairing.Hub, log *slog.Logger) {
	if r.Method != http.MethodPost {
		reject(w, 405, "POST erforderlich")
		return
	}
	if !consoleRequest(r) {
		reject(w, 403, "Anfrage nicht zugelassen")
		return
	}
	raw, ok := jsonBody(w, r, 1024)
	if !ok {
		return
	}
	var change pairing.Change
	if policy.DecodeJSON(raw, &change) != nil ||
		(change.Name == "" && change.Operation != "listen" && change.Operation != "cancel") ||
		(change.Operation == "listen" && change.Name != "") {
		reject(w, 400, "Ungültige Kopplungsanfrage")
		return
	}
	if err := hub.Change(change); err != nil {
		reject(w, 409, err.Error())
		return
	}
	log.Info("Client-Kopplung", "host", change.Name, "operation", change.Operation)
	reply(w, 200, struct{}{})
}

func clientUpdates(w http.ResponseWriter, r *http.Request, hub *updates.Hub, log *slog.Logger, mayRefresh bool) {
	if !consoleRequest(r) || r.URL.RawQuery != "" {
		reject(w, 403, "Anfrage nicht zugelassen")
		return
	}
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		raw, ok := jsonBody(w, r, 1024)
		if !ok {
			return
		}
		var change updates.Change
		if policy.DecodeJSON(raw, &change) != nil {
			reject(w, 400, "Ungültige Updateaktion")
			return
		}
		if change.Operation == "refresh" {
			if !mayRefresh {
				reject(w, 403, "Keine Berechtigung für den Paketabruf")
				return
			}
			if policy.DecodeJSON(raw, &struct{ Operation string }{}) != nil {
				reject(w, 400, "Für den Paketabruf nur die Aktion angeben")
				return
			}
		} else if change.Name == "" || change.Build <= 0 || (change.Operation != "approve" && change.Operation != "cancel") {
			reject(w, 400, "Ungültige Updateaktion")
			return
		}
		if err := hub.Change(change); err != nil {
			reject(w, 409, err.Error())
			return
		}
		log.Info("Client-Update", "host", change.Name, "operation", change.Operation, "build", change.Build)
	default:
		reject(w, 405, "GET oder POST erforderlich")
		return
	}
	reply(w, 200, hub.View())
}

func mobileSettings(w http.ResponseWriter, r *http.Request, h *lanalarm.Hub) {
	if !consoleRequest(r) {
		reject(w, 403, "Anfrage nicht zugelassen")
		return
	}
	switch r.Method {
	case http.MethodGet:
		reply(w, 200, h.View())
	case http.MethodPost:
		raw, ok := jsonBody(w, r, 2048)
		if !ok {
			return
		}
		var c lanalarm.Change
		if policy.DecodeJSON(raw, &c) != nil {
			reject(w, 400, "Ungültige App-Einstellungen")
			return
		}
		// A revocable bearer must not mint a standalone alarm credential.
		if (c.Operation == "pair" || c.Operation == "cancel") && strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			reject(w, 403, "Für den Alarmempfang die persönliche App-Anmeldung verwenden")
			return
		}
		v, err := h.Change(c)
		if errors.Is(err, lanalarm.ErrConflict) {
			reject(w, 409, err.Error())
			return
		}
		if err != nil {
			reject(w, 422, err.Error())
			return
		}
		reply(w, 200, v)
	default:
		reject(w, 405, "Methode nicht erlaubt")
	}
}
