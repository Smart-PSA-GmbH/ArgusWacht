// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"strings"
	"testing"

	"feuerwache.local/monitor/internal/console"
)

func TestServiceLogsOmitPersonalAttributes(t *testing.T) {
	var out bytes.Buffer
	log := serviceLogger(&out, &console.Logs{})
	log.With("account", "test-sensitive", "ip", "192.0.2.5", "device", "test-sensitive", "scope", "test-sensitive").
		With("ip_public", true, "ip_country", "NL", "ip_country_edition", "test-sensitive").
		Warn("warning", "event_id", "abc123", "rule", "brute_force", "ssh_key", "test-sensitive", "client_id", "test-sensitive", "payload", map[string]string{"value": "test-sensitive"})
	got := out.String()
	if strings.Contains(got, "test-sensitive") || strings.Contains(got, "192.0.2.5") || strings.Contains(got, "ip_") || !strings.Contains(got, "abc123") || !strings.Contains(got, "brute_force") {
		t.Fatal(got)
	}
}
