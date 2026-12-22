// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/event"
)

const (
	mqttStamp  = "1767225600: "
	mqttLogin  = "New client connected from 192.0.2.7:3030 as watch-1 (p2, c1, k60, u'reader')."
	mqttPacket = " PUBLISH from watch-1 (d0, q1, r0, m32, 'wache/Öl und Wasser', ... (17 bytes))"
)

func TestMosquittoMetadata(t *testing.T) {
	var p mosquittoParser
	connected := event.Record{
		ID: "id", Time: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Service: "mqtt",
		ClientID: "watch-1", User: "reader", IP: "192.0.2.7", Action: "connect", Success: true,
	}
	sub := connected
	sub.Action, sub.Scope = "subscribe", "wache/+/alarm/#"
	observed := connected
	observed.Action, observed.Scope = "publish", "wache/Öl und Wasser"
	observed.Success, observed.Observed = false, true
	denied := observed
	denied.Observed = false
	for _, step := range []struct {
		message string
		want    event.Record
	}{
		{mqttLogin + "\r", connected},
		{"watch-1 0 wache/+/alarm/#", sub},
		{"Received" + mqttPacket, observed},
		{"Denied" + mqttPacket, denied},
	} {
		got := p.parse(mqttStamp+step.message, "id")
		if got == nil || *got != step.want {
			t.Fatalf("got %+v, want %+v", got, step.want)
		}
	}
	// No identity inference from an unrelated pending TCP connection.
	p.parse(mqttStamp+"New connection from 198.51.100.1:1024 on port 1883.", "id")
	if got := p.parse(mqttStamp+"Client <unknown> disconnected, not authorised.", "id"); got == nil ||
		got.Success || got.Observed || got.Action != "connect" || got.ClientID != "" || got.IP != "" || got.User != "" {
		t.Fatal("unknown denial invented client identity")
	}
	if got := p.parse(mqttStamp+"Client watch-1 disconnected, not authorised.", "id"); got == nil ||
		got.Success || got.ClientID != "watch-1" || got.User != "" || got.IP != "" {
		t.Fatal("denied connection inherited prior credentials")
	}
}

func TestMosquittoSessionLifecycle(t *testing.T) {
	for _, reset := range []string{
		"Client watch-1 disconnected.",
		"Client watch-1 already connected, closing old connection.",
		"Client watch-1 closed its connection.",
		"Client watch-1 has exceeded timeout, disconnecting.",
		"Client watch-1 disconnected due to protocol error.",
		"Client watch-1 disconnected: Broken pipe.",
		"Client watch-1 been disconnected by administrative action.",
		"Bad socket read/write on client watch-1: Unknown error.",
		"mosquitto version 2.0.22 starting",
		"mosquitto version 2.0.22 terminating",
		strings.Replace(mqttLogin, "New client", "New bridge", 1),
		strings.Replace(mqttLogin, "u'reader'", "u'reader', u'other'", 1),
		strings.Replace(mqttLogin, "reader", strings.Repeat("x", 1000), 1),
	} {
		var p mosquittoParser
		p.parse(mqttStamp+mqttLogin, "1")
		if got := p.parse(mqttStamp+reset, "2"); got != nil {
			t.Fatalf("unexpected event for %q", reset)
		}
		if got := p.parse(mqttStamp+"watch-1 1 alarms/#", "3"); got == nil || got.User != "" || got.IP != "" {
			t.Fatalf("stale session or lost record after %q", reset)
		}
	}
	var p mosquittoParser
	p.parse(mqttStamp+mqttLogin, "1")
	anon := p.parse(mqttStamp+"New client connected from 2001:0db8::8:5050 as watch-1 (p5, c0, k0).", "2")
	if anon == nil || anon.User != "" || anon.IP != "2001:db8::8" || !anon.Success {
		t.Fatal("anonymous client inherited a previous account or lost IPv6 address")
	}
	if got := p.parse(mqttStamp+"Received"+mqttPacket, "3"); got == nil || got.User != "" || got.IP != anon.IP {
		t.Fatal("anonymous activity attributed to an earlier user")
	}
}

func TestMosquittoIgnoresAmbiguousOrUnrelatedLines(t *testing.T) {
	var p mosquittoParser
	for _, line := range []string{
		mqttLogin, "2026-01-01: " + mqttLogin, "unrelated " + mqttStamp + mqttLogin,
		mqttStamp + "Received SUBSCRIBE from watch-1",
		mqttStamp + "\twache/# (QoS 1)",
		mqttStamp + "Sending SUBACK to watch-1",
		mqttStamp + "Client 0 connected with too large Will payload",
		mqttStamp + "Received UNSUBSCRIBE from watch-1",
		mqttStamp + "watch-1 0 looks/like/a/subscription",
		mqttStamp + "Sending UNSUBACK to watch-1",
		mqttStamp + "watch-1 2 ambiguous 0 injected",
		mqttStamp + "watch-1 0 a/#/bad",
		mqttStamp + "watch-1 3 invalid/qos",
		mqttStamp + "watch-1 0 a\x00b",
		mqttStamp + "watch-1 0 invalid\xff",
		mqttStamp + "watch-1 0 a\n" + mqttStamp + "watch-1 1 b",
		mqttStamp + "watch-1 0 " + strings.Repeat("a", 513),
		mqttStamp + strings.Repeat("c", 257) + " 1 filter",
		mqttStamp + strings.Replace(mqttLogin, "reader", strings.Repeat("u", 513), 1),
		mqttStamp + strings.Replace(mqttLogin, "reader", "reader', u'admin", 1),
		mqttStamp + strings.Replace(mqttLogin, "watch-1", "watch-1 spoofed", 1),
		mqttStamp + strings.Replace(mqttLogin, "192.0.2.7", "999.0.0.1", 1),
		mqttStamp + strings.Replace(mqttLogin, "3030", "99999", 1),
		mqttStamp + strings.Replace(mqttLogin, "k60", "k99999", 1),
		mqttStamp + "Sending" + mqttPacket,
		mqttStamp + "Received" + mqttPacket + " extra payload",
		mqttStamp + "Received" + strings.Replace(mqttPacket, "17 bytes", "actual payload", 1),
		mqttStamp + "Received" + strings.Replace(mqttPacket, "Wasser", "Wasser'", 1),
		mqttStamp + "Received" + strings.Replace(mqttPacket, "Wasser", "#", 1),
		mqttStamp + "Denied" + strings.Replace(mqttPacket, "m32", "m65536", 1),
	} {
		if got := p.parse(line, "id"); got != nil {
			t.Errorf("unexpected event for %q: %+v", line, got)
		}
	}
}

func TestMosquittoBounds(t *testing.T) {
	var p mosquittoParser
	client, user, topic := strings.Repeat("c", 256), strings.Repeat("u", 512), strings.Repeat("t", 512)
	login := strings.NewReplacer("watch-1", client, "reader", user).Replace(mqttLogin)
	p.parse(mqttStamp+login, "1")
	got := p.parse(mqttStamp+client+" 2 "+topic, "2")
	if got == nil || got.ClientID != client || got.User != user || got.Scope != topic {
		t.Fatal("lost metadata at supported length limits")
	}
	for i := 1; i < maxMQTTSessions; i++ {
		p.remember(&event.Record{ClientID: strconv.Itoa(i)})
	}
	p.parse(mqttStamp+client+" 0 last/used", "3")
	p.remember(&event.Record{ClientID: "overflow"})
	if len(p.clients) != maxMQTTSessions || p.recent.Len() != maxMQTTSessions || p.clients[client] == nil || p.clients["1"] != nil {
		t.Fatal("session bound or eviction order violated")
	}
}

func TestMosquittoLogResumeAndRotate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mosquitto.log")
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	watch := MosquittoLog(path)
	stop := errors.New("stop")
	var cursor string
	var records []event.Record
	read := func(limit int) error {
		return watch(ctx, cursor, func(next string, rec *event.Record) error {
			cursor = next
			if rec != nil {
				if rec.ID != next {
					t.Fatal("unstable event ID")
				}
				records = append(records, *rec)
			}
			if len(records) >= limit {
				return stop
			}
			return nil
		})
	}
	history := mqttStamp + mqttLogin + "\n"
	write(path, history)
	if read(0) != stop || len(records) != 0 || !strings.HasPrefix(cursor, "mqtt:") || strings.Contains(cursor, "reader") {
		t.Fatal("expected only an opaque initial cursor")
	}
	write(path+".1", history+mqttStamp+mqttLogin+"\r\n")
	current := mqttStamp + "watch-1 0 alarm/#\r\n"
	write(path, current)
	if err := read(2); err != stop || len(records) != 2 || records[1].User != "reader" || records[0].ID == records[1].ID {
		t.Fatalf("missed session across rotation: %v", err)
	}
	write(path, current+mqttStamp+"Received"+mqttPacket+"\n")
	if err := read(3); err != stop || len(records) != 3 || !records[2].Observed || records[2].User != "" {
		t.Fatalf("restart replayed events or inferred previous connection data: %v", err)
	}
	write(path, "short\n")
	if err := read(4); !errors.Is(err, errBanGap) {
		t.Fatalf("expected a log gap, got %v", err)
	}
}
