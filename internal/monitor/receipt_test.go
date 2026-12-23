// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/flow"
	"feuerwache.local/monitor/internal/incidents"
	"feuerwache.local/monitor/internal/policy"
)

func TestReceiptFailureReportedLiveAndAfterRestartWithoutResend(t *testing.T) {
	dir := t.TempDir()
	var alerts []flow.Alert
	var logs bytes.Buffer
	cfg := testRules{&fakeSettings{send: captureAlerts(&alerts), messenger: captureAlerts(&alerts)},
		policy.Rules{string(policy.OutsideNetwork): {Route: "both"}}}
	start := func() *Monitor {
		t.Helper()
		m, err := New(testHosts, slog.New(slog.NewJSONHandler(&logs, nil)), filepath.Join(dir, "alerts"), cfg, nil)
		if err != nil {
			t.Fatal(err)
		}
		s, err := incidents.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		if err := s.Receipts(m.dir, time.Now()); err != nil {
			t.Fatal(err)
		}
		if err := m.Attach(s); err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := start()
	if err := os.Remove(m.dir); err != nil {
		t.Fatal(err)
	}
	e := example(1)
	e.Time = time.Now().UTC()
	if err := m.Process(t.Context(), "host", e); err == nil {
		t.Fatal("missing receipt directory did not fail before send")
	}
	p, err := m.archive.List(t.Context(), incidents.Filter{Level: "pending"})
	if err != nil || p.Pending != 1 || len(p.Items) != 1 {
		t.Fatalf("missing archived decision %+v, %v", p, err)
	}
	first := p.Items[0]
	check := func(message string) {
		t.Helper()
		for _, channel := range []string{"Alarm", "Messenger"} {
			var count int
			for line := range strings.SplitSeq(logs.String(), "\n") {
				if strings.Contains(line, message) && strings.Contains(line, `"channel":"`+channel+`"`) && strings.Contains(line, `"incident_id":"`+first.ID+`"`) {
					count++
				}
			}
			if count != 1 {
				t.Fatalf("expected one warning for %s: %s", channel, logs.String())
			}
		}
		logs.Reset()
	}
	check("vor HTTP-Aufruf abgebrochen")
	m.WarnMissingReceipts(time.Now().Add(-time.Minute))
	if logs.Len() != 0 {
		t.Fatal("daily check raced a recent send", logs.String())
	}
	if err := m.archive.Close(); err != nil {
		t.Fatal(err)
	}
	m = start()
	check("Versandbeleg fehlt")
	emitArchived(t, m, "host", e)
	p, err = m.archive.List(t.Context(), incidents.Filter{Level: "pending"})
	if err != nil || p.Pending != 1 || len(p.Items) != 1 || p.Items[0].Reason != first.Reason ||
		p.Items[0].Alarm != "pending" || p.Items[0].Messenger != "pending" || len(alerts) != 0 {
		t.Fatalf("replayed or changed decision: %+v %+v %v", p, alerts, err)
	}
	if entries, err := os.ReadDir(m.dir); err != nil || len(entries) != 0 {
		t.Fatalf("unexpected replacement receipts: %v %v", entries, err)
	}
}
