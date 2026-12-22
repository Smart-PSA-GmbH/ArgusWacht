// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"context"
	"strings"
	"testing"

	"feuerwache.local/monitor/internal/event"
)

const mqttBase = `{"id":"evt-1","time":"2026-01-02T03:04:05Z","service":"mqtt",`

func TestMQTTJSON(t *testing.T) {
	topic := strings.Repeat("x", 512)
	client := strings.Repeat("a", 256)
	user := strings.Repeat("ö", 256)
	got := readApp(t, "mqtt",
		mqttBase+`"action":"connect","success":false}`,
		`{"id":"evt-2","time":"2026-01-02T04:04:05+01:00","service":"mqtt","action":"subscribe","user":"wache","ip":"::ffff:192.0.2.7","scope":"Wache/+/Status/#","client_id":"sensor-3","success":true}`,
		`{"id":"evt-3","time":"2026-01-02T03:04:05Z","service":"mqtt","action":"publish","scope":"`+topic+`","user":"`+user+`","client_id":"`+client+`","success":true}`,
	)
	if len(got) != 3 || got[0].ID != "evt-1" || got[0].Success || got[0].Action != "connect" || got[0].User != "" || got[0].ClientID != "" {
		t.Fatalf("anonymous MQTT connection not preserved: %+v", got)
	}
	if got[1].Service != "mqtt" || !got[1].Success || got[1].Observed || got[1].Action != "subscribe" || got[1].User != "wache" ||
		got[1].IP != "192.0.2.7" || got[1].Scope != "Wache/+/Status/#" || got[1].ClientID != "sensor-3" || !got[1].Time.Equal(got[0].Time) {
		t.Fatalf("unexpected subscription: %+v", got[1])
	}
	if got[2].Action != "publish" || got[2].Scope != topic || got[2].ClientID != client || got[2].User != user || got[2].Observed {
		t.Fatal("publish fields altered")
	}
}

func TestMQTTJSONRejectsInvalidInput(t *testing.T) {
	reject := func(kind, line string) {
		t.Helper()
		watch := ApplicationStream(kind, strings.NewReader(line))
		err := watch(context.Background(), "", func(string, *event.Record) error {
			t.Fatalf("invalid %s record emitted: %s", kind, line)
			return nil
		})
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("missing or unsafe error: %v", err)
		}
	}
	const connect = mqttBase + `"action":"connect","success":true`
	for _, extra := range []string{
		`"observed":false`, `"observed":true`, `"password":"secret"`, `"payload":"secret"`, `"user":null`,
		`"user":"secret\n"`, `"client_id":null`, `"client_id":"one","client\u005fid":"two"`,
		`"scope":"bad/topic"`, `"ip":"invalid"`, `"success":false`, `"user":"` + strings.Repeat("x", 513) + `"`,
		`"client_id":"` + strings.Repeat("x", 257) + `"`,
	} {
		reject("mqtt", connect+","+extra+"}")
	}
	for _, suffix := range []string{
		`"success":true`, `"action":"connect"`, `"action":"connect","success":null`, `"action":"connect","success":"true"`,
		`"action":"other","success":true`, `"action":"subscribe","success":true`,
		`"action":"publish","scope":"wache/+","success":true`, `"action":"publish","scope":"wache/#","success":true`,
		`"action":"publish","scope":"` + strings.Repeat("x", 513) + `","success":true`,
	} {
		reject("mqtt", mqttBase+suffix+"}")
	}
	valid := connect + `,"user":"reader"}`
	for _, field := range []string{`"service":"mqtt",`, `"time":"2026-01-02T03:04:05Z",`, `"id":"evt-1",`} {
		reject("mqtt", strings.Replace(valid, field, "", 1))
	}
	reject("mqtt", strings.Replace(valid, "mqtt", "php", 1))
	reject("json", valid)
}
