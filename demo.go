// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/monitor"
)

func demo(ctx context.Context, m *monitor.Monitor, log *slog.Logger) error {
	log.Info("Demo mit Beispieldaten, Versand deaktiviert")
	now := time.Now().UTC().Truncate(time.Second)
	tests := []struct {
		host, service, action, user, ip, scope string
		success                                bool
	}{
		{"linux-01", "ssh", "", "wartung", "10.40.0.5", "", true},
		{"linux-01", "ssh", "", "wartung", "203.0.113.8", "", false},
		{"linux-01", "ssh", "", "wartung", "203.0.113.8", "", true},
		{"linux-01", "ssh", "", "wartung", "203.0.113.8", "", true},
		{"linux-01", "ssh", "", "lesekonto", "192.0.2.31", "", false},
		{"linux-01", "ssh", "", "lesekonto", "192.0.2.31", "", false},
		{"linux-01", "ssh", "", "lesekonto", "192.0.2.31", "", false},
		{"linux-01", "fail2ban", "ban", "", "192.0.2.24", "sshd", true},
		{"windows-01", "network", "", `WACHE\backup$`, "10.50.0.8", "", true},
		{"windows-01", "interactive", "", `WACHE\Leitstelle`, "", "", true},
		{"portal-01", "html", "asset_verified", "deployment", "", "", true},
		{"portal-01", "docker", "start", "", "", "portal-api", true},
		{"portal-01", "docker", "exec_start", "", "", "portal-api", true},
		{"portal-01", "kubernetes", "patch", "deployment", "10.40.0.5", "wache/deployments/portal/-", true},
		{"portal-01", "mqtt", "connect", "anzeige", "10.40.0.7", "", true},
		{"portal-01", "mqtt", "subscribe", "anzeige", "10.40.0.7", "wache/status/#", true},
		{"sso-01", "keycloak", "login", "u-41", "10.40.0.3", "wache", true},
		{"portal-01", "java", "roster_export", "portal-41", "10.40.0.3", "", true},
		{"windows-01", "rdp", "", `WACHE\extern`, "192.0.2.24", "", false},
		{"windows-01", "rdp", "", `WACHE\extern`, "192.0.2.24", "", true},
	}
	for i, t := range tests {
		e := event.Record{ID: fmt.Sprintf("demo-%d", i), Time: now.Add(time.Duration(i-len(tests)+1) * 13 * time.Second), Service: t.service, User: t.user, IP: t.ip, Success: t.success, Action: t.action, Scope: t.scope}
		if t.service == "mqtt" {
			e.ClientID = "display-01"
		}
		if err := m.Process(ctx, t.host, e); err != nil {
			return err
		}
	}
	return nil
}

// The web demo has its own adaptive server and never touches persistent state.
func adaptiveDemo(ctx context.Context, m *monitor.Monitor) error {
	events := []event.Record{
		{Service: "rdp", User: `WACHE\Disposition`, Device: "platz-01", IP: "10.40.1.23", Success: true},
		{Service: "network", User: `WACHE\Sicherung$`, Device: "backup-01", IP: "10.40.2.7", Success: true},
		{Service: "mqtt", Action: "connect", User: "anzeige", ClientID: "halle-01", IP: "10.40.3.15", Success: true},
		{Service: "mqtt", Action: "subscribe", User: "anzeige", ClientID: "halle-01", Scope: "#", IP: "10.40.3.15", Success: true},
		{Service: "nginx", Action: "web_denied", Scope: "portal", IP: "192.0.2.13", Count: 12},
		{Service: "apache", Action: "web_server_error", Scope: "intern", Count: 10},
	}
	for i := range 5 {
		action := "login"
		if i == 4 {
			action = "role_assign"
		}
		events = append(events, event.Record{Service: "keycloak", Action: action, Scope: "demo", User: "u-23", IP: "192.0.2.13", Success: i >= 3})
	}
	now := time.Now().UTC().Truncate(time.Second)
	for i, e := range events {
		e.ID = fmt.Sprintf("learning-%d", i)
		e.Time = now.Add(time.Duration(i-len(events)) * time.Second)
		if err := m.Process(ctx, "wache-demo", e); err != nil {
			return err
		}
	}
	return nil
}
