// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package spectrum

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/meshstick"
)

func TestReceiverHints(t *testing.T) {
	for _, tc := range []struct {
		fault meshstick.Fault
		want  string
	}{
		{meshstick.BusHidden, "nicht sichtbar"},
		{meshstick.AccessDenied, "Zugriff verweigert"},
		{meshstick.PortBusy, "belegt"},
		{meshstick.Disconnected, "getrennt"},
		{meshstick.Timeout, "Zeitüberschreitung"},
		{meshstick.RadioFault, "Funkchip"},
		{meshstick.DriverMissing, "libusb"},
	} {
		hint := receiverHint(tc.fault, "linux")
		setup := tc.fault == meshstick.BusHidden || tc.fault == meshstick.AccessDenied
		if !strings.Contains(hint, tc.want) || strings.Contains(hint, "./install.sh --enable-meshstick") != setup {
			t.Errorf("fault %d: %s", tc.fault, hint)
		}
	}
	for _, platform := range []string{"windows", "darwin"} {
		for _, fault := range []meshstick.Fault{meshstick.BusHidden, meshstick.AccessDenied} {
			if strings.Contains(receiverHint(fault, platform), "install.sh") {
				t.Fatalf("Linux command on %s", platform)
			}
		}
	}
	for _, fault := range []meshstick.Fault{meshstick.DriverMissing, meshstick.Unsupported} {
		hint := receiverHint(fault, "windows")
		if !strings.Contains(hint, "1a86:5512") || !strings.Contains(hint, "WinUSB") || !strings.Contains(hint, "libusb") {
			t.Fatalf("missing driver instructions: %s", hint)
		}
	}
}

func TestReceiverFaultStaysLocal(t *testing.T) {
	report := Report{Failed: true, fault: meshstick.BusHidden, Samples: []Sample{{Key: "test", Failed: true, fault: meshstick.AccessDenied}}}
	raw, err := json.Marshal(report)
	if err != nil || string(raw) != `{"token":"","ports":null,"failed":true,"samples":[{"key":"test","sweep_ms":0,"levels":null,"failed":true}]}` {
		t.Fatal("wire format changed", err, string(raw))
	}
	target := Target{ID: "client:alpha", Instance: 1}
	m := openRF(t, t.TempDir(), func() []Target { return []Target{target} })
	b := testBand()
	b.Node = target.ID
	applyBand(t, m, b)
	if _, err := m.Exchange(target.ID, target.Instance, Report{Failed: true, fault: meshstick.BusHidden}); err != nil {
		t.Fatal(err)
	}
	if reason := m.View().Bands[0].Reading.Reason; !strings.Contains(reason, "Geräteliste") || strings.Contains(reason, "install.sh") {
		t.Fatalf("unexpected client diagnosis: %s", reason)
	}
}

func TestReceiverFaultRecovery(t *testing.T) {
	m := openRF(t, t.TempDir(), nil)
	b := applyBand(t, m, testBand())
	now := time.Now()
	var plan Plan
	send := func(delay time.Duration, r Report) View {
		t.Helper()
		now = now.Add(delay)
		r.Token = plan.Token
		var err error
		plan, err = m.exchange(Central, 0, r, now)
		if err != nil {
			t.Fatal(err)
		}
		m.audit(now)
		return m.view(now)
	}
	for range 2 {
		v := send(25*time.Second, Report{Failed: true, fault: meshstick.BusHidden})
		if !strings.Contains(v.Nodes[0].Error, "nicht sichtbar") || v.Bands[0].Reading.Reason != v.Nodes[0].Error {
			t.Fatal("local diagnosis lost", v)
		}
	}
	if !m.cfg.Bands[0].Missing {
		t.Fatal("diagnosis suppressed missing measurement alert")
	}
	r := Report{Ports: []string{b.Port}}
	v := send(time.Second, r)
	if v.Nodes[0].Error != "" || strings.Contains(v.Bands[0].Reading.Reason, "install.sh") {
		t.Fatal("stale bus diagnosis", v)
	}
	key := plan.Jobs[0].Key
	r.Samples = []Sample{{Key: key, Failed: true, fault: meshstick.PortBusy}}
	v = send(time.Second, r)
	if !strings.Contains(v.Bands[0].Reading.Reason, "belegt") || v.Nodes[0].Error != "" {
		t.Fatal("wrong port diagnosis", v)
	}
	r.Samples = []Sample{{Key: key, Levels: Powers{-100, -110}}}
	v = send(time.Second, r)
	if v.Bands[0].Reading.Status == "offline" || m.cfg.Bands[0].Missing || len(v.Bands[0].Levels) != 2 {
		t.Fatal("measurement did not recover", v)
	}
}

func TestReceiverRedactsScanError(t *testing.T) {
	const secret = "private-device-path"
	var logs bytes.Buffer
	m := openRF(t, t.TempDir(), nil)
	b := applyBand(t, m, testBand())
	r := receiver{
		devices: func() ([]string, error) { return []string{b.Port}, nil },
		scan: func(context.Context, string, []int64, bool, func() []int, func([]float64) error) error {
			return fmt.Errorf("%s: %w", secret, os.ErrPermission)
		},
		poll: time.Millisecond, idle: time.Second, retry: time.Second,
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	r.run(ctx, func(_ context.Context, report Report) (Plan, error) {
		plan, err := m.Exchange(Central, 0, report)
		if len(report.Samples) > 0 {
			cancel()
		}
		return plan, err
	}, slog.New(slog.NewTextHandler(&logs, nil)))
	reason := m.View().Bands[0].Reading.Reason
	if !strings.Contains(reason, "Zugriff verweigert") || strings.Contains(reason+logs.String(), secret) {
		t.Fatal("incorrect or unsafe scan diagnosis", reason, logs.String())
	}
}
