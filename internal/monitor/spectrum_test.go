// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"feuerwache.local/monitor/internal/flow"
	"feuerwache.local/monitor/internal/incidents"
	"feuerwache.local/monitor/internal/policy"
	"feuerwache.local/monitor/internal/spectrum"
)

// Exercise the actual timer, detector, notification worker and archive. Only
// RF readings and the last hop to GroupAlarm are synthetic.
func TestSpectrumEndToEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var alarms, messages []flow.Alert
		cfg := &fakeSettings{send: captureAlerts(&alarms), messenger: captureAlerts(&messages)}
		cfg.mode = "both"
		m := archivedMonitor(t, t.TempDir(), testHosts, cfg)
		local := new(localCapture)
		m.Local = local
		radio, err := spectrum.Open(t.TempDir(), false, nil, logger)
		if err != nil {
			t.Fatal(err)
		}
		b := spectrum.Band{Name: "TETRA Nord", Node: spectrum.Central, Port: "usb-1-3", Profile: "downlink", Mode: "adaptive", Enabled: true,
			StartHz: 390012500, EndHz: 390037500, StepHz: 25000, ThresholdDBM: -85, DeltaDB: 12, WarnSeconds: 5, AlarmSeconds: 10}
		if _, err := radio.Apply(spectrum.Edit{Action: "save", Revision: 1, Band: b}); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go radio.Run(ctx, m.SpectrumStatus)
		report := spectrum.Report{Ports: []string{b.Port}}
		plan, err := radio.Exchange(spectrum.Central, 0, report)
		if err != nil || !plan.Valid() || len(plan.Jobs) != 1 {
			t.Fatal(plan, err)
		}
		measure := func(db float64) {
			t.Helper()
			time.Sleep(time.Second)
			report.Token = plan.Token
			report.Samples = []spectrum.Sample{{Key: plan.Jobs[0].Key, SweepMS: 50, Levels: []float64{db, -108}}}
			plan, err = radio.Exchange(spectrum.Central, 0, report)
			if err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
		}
		for range 30 {
			measure(-60)
		}
		for range 5 {
			measure(-115)
		}
		if len(messages)+len(alarms) != 0 {
			t.Fatal("early alert")
		}
		measure(-115)
		if len(messages) != 1 || len(alarms) != 0 || messages[0].Reason != "spectrum_warning" ||
			!strings.Contains(messages[0].Message, "TETRA Nord") || !strings.Contains(messages[0].Message, "Referenzsignal") {
			t.Fatal(messages, alarms)
		}
		for range 9 {
			measure(-115)
		}
		if len(alarms) != 1 || alarms[0].Reason != "spectrum_escalation" || alarms[0].IncidentID == messages[0].IncidentID ||
			!strings.Contains(alarms[0].Message, "390,0125 MHz") {
			t.Fatal(alarms)
		}
		for range 8 {
			measure(-61)
		}
		if len(messages) != 1 || len(alarms) != 1 {
			t.Fatal(messages, alarms)
		}
		p, err := m.archive.List(ctx, incidents.Filter{Level: "all"})
		if err != nil || len(p.Items) != 3 || p.Items[0].Rule != "spectrum_recovered" || p.Items[1].Alarm != "accepted" ||
			p.Items[1].Risk != "critical" || p.Items[2].Messenger != "accepted" || p.Pending != 0 || len(m.paths) != 0 || len(m.history) != 0 {
			t.Fatal(p, err)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if len(messages) != 2 || messages[1].Reason != "spectrum_missing" || len(alarms) != 1 {
			t.Fatal("loss of receiver confused with loss of signal", messages, alarms)
		}
		cancel()
		synctest.Wait()
		if len(local.ids) != 3 || local.critical[0] || !local.critical[1] || local.critical[2] ||
			local.ids[0] != messages[0].IncidentID || local.ids[1] != alarms[0].IncidentID || local.ids[2] != messages[1].IncidentID ||
			p.Items[0].LocalAlarm != "" || p.Items[1].LocalAlarm != "queued" || p.Items[2].LocalAlarm != "queued" {
			t.Fatalf("unexpected local spectrum sequence: %+v", local)
		}
	})
}

func TestSpectrumCustomRoutesAndPreview(t *testing.T) {
	var messages []flow.Alert
	cfg := testRules{&fakeSettings{messenger: captureAlerts(&messages)}, policy.Rules{"spectrum_escalation": {Route: "both"}, "spectrum_warning": {Route: "local"}}}
	m := archivedMonitor(t, t.TempDir(), testHosts, cfg)
	b := spectrum.Band{Name: "Einsatz", Node: "client:host", Port: "usb-1-7", Enabled: true}
	for i, s := range []string{"warning", "escalated", "invalid"} {
		m.SpectrumStatus(t.Context(), spectrum.Change{Band: b, At: time.Now().Add(time.Duration(i) * time.Second), Stage: s, Reason: "Messwert prüfen."})
	}
	p, err := m.archive.List(t.Context(), incidents.Filter{Level: "all"})
	if err != nil || len(messages) != 1 || messages[0].Host != "host" || len(p.Items) != 2 || p.Items[0].Alarm != "preview" || p.Items[0].Messenger != "accepted" || p.Items[1].Route != "local" {
		t.Fatal(p, err, messages)
	}
}
