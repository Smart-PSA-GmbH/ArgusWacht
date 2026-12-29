// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package control

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const deliveryOrigin = "https://relay.example"

func deliveryControl(t *testing.T, path string, demo bool) *Control {
	t.Helper()
	c, err := Open(path, nil, deliveryOrigin, demo)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func checkDeliveryMode(t *testing.T, c *Control, expected string, alarmOn, messengerOn bool) {
	t.Helper()
	view := c.View()
	alarm, messenger, delay, mode, _ := c.NotificationDelivery()
	oldAlarm, oldDelay := c.Delivery()
	if mode != expected || view.DeliveryMode != expected || (alarm != nil) != alarmOn ||
		(messenger != nil) != messengerOn || delay != time.Duration(view.Cooldown)*time.Second ||
		view.Enabled != alarmOn || view.MessengerEnabled != messengerOn || (oldAlarm != nil) != alarmOn ||
		(c.Messenger() != nil) != messengerOn || oldDelay != delay {
		t.Fatalf("unexpected delivery configuration for %q", expected)
	}
}

func TestDeliveryModeLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	c := deliveryControl(t, path, false)
	checkDeliveryMode(t, c, "app", false, false)
	app, fallback, both, external := "app", "fallback", "both", "groupalarm"
	alarm, messenger := deliveryOrigin+"/alarm", deliveryOrigin+"/messenger"
	on, off, cooldown := true, false, 47
	update := func(p Patch, want string, alarmOn, messengerOn bool) {
		t.Helper()
		p.Revision = c.View().Revision
		if err := c.Update(p); err != nil {
			t.Fatal(err)
		}
		checkDeliveryMode(t, c, want, alarmOn, messengerOn)
		raw, err := os.ReadFile(path)
		var saved map[string]json.RawMessage
		if err != nil || json.Unmarshal(raw, &saved) != nil {
			t.Fatal("cannot read settings")
		}
		mode, present := saved["delivery_mode"]
		if present != (want == both || want == external) || present && string(mode) != `"`+want+`"` {
			t.Fatalf("unexpected stored mode for %q", want)
		}
		c = deliveryControl(t, path, false)
		checkDeliveryMode(t, c, want, alarmOn, messengerOn)
		if urls := c.FlowSettings(); urls.Endpoint != alarm || urls.MessengerEndpoint != messenger {
			t.Fatal("lost endpoints during mode change")
		}
	}
	update(Patch{Endpoint: &alarm, MessengerEndpoint: &messenger}, app, false, false)
	update(Patch{MessengerEnabled: &on}, fallback, false, true)
	update(Patch{DeliveryMode: &both}, both, false, true)
	update(Patch{Enabled: &on, Cooldown: &cooldown}, both, true, true)
	update(Patch{DeliveryMode: &external}, external, true, true)
	demo := deliveryControl(t, path, true)
	checkDeliveryMode(t, demo, app, false, false)
	if demo.Update(Patch{Revision: demo.View().Revision, Enabled: &on, DeliveryMode: &both}) == nil {
		t.Fatal("demo enabled external delivery")
	}
	update(Patch{MessengerEnabled: &off}, external, true, false)
	update(Patch{Enabled: &off}, app, false, false)
	update(Patch{Enabled: &on}, fallback, true, false)
	update(Patch{DeliveryMode: &both, MessengerEnabled: &on}, both, true, true)
	update(Patch{DeliveryMode: &fallback}, fallback, true, true)
	update(Patch{DeliveryMode: &app, Enabled: &off, MessengerEnabled: &off}, app, false, false)
	update(Patch{Enabled: &on, DeliveryMode: &external}, external, true, false)
	alarm = deliveryOrigin + "/replacement"
	update(Patch{Endpoint: &alarm}, app, false, false)
	update(Patch{Enabled: &on}, fallback, true, false)
}

func TestDeliveryModeValidation(t *testing.T) {
	c := deliveryControl(t, "", false)
	reject := func(mode string) {
		t.Helper()
		before := c.View()
		err := c.Update(Patch{Revision: before.Revision, DeliveryMode: &mode})
		if err == nil || !reflect.DeepEqual(before, c.View()) {
			t.Fatalf("accepted or partially applied mode %q", mode)
		}
	}
	for _, mode := range []string{"", "APP", "unknown", "both", "groupalarm", "fallback"} {
		reject(mode)
	}
	endpoint, on := deliveryOrigin+"/alarm", true
	if err := c.Update(Patch{Revision: 1, Endpoint: &endpoint, Enabled: &on, ConfirmAlarm: true}); err != nil {
		t.Fatal(err)
	}
	reject("app")
	reject("other")
	checkDeliveryMode(t, c, "fallback", true, false)
}

func TestNotificationDeliverySnapshot(t *testing.T) {
	c := deliveryControl(t, "", false)
	alarmURL, messengerURL := deliveryOrigin+"/alarm", deliveryOrigin+"/messenger"
	if err := c.Update(Patch{Revision: 1, Endpoint: &alarmURL, MessengerEndpoint: &messengerURL}); err != nil {
		t.Fatal(err)
	}
	on, off, short, long := true, false, 10, 90
	both, external := "both", "groupalarm"
	var patches = []Patch{
		{Enabled: &on, MessengerEnabled: &off, Cooldown: &short, DeliveryMode: &both},
		{Enabled: &off, MessengerEnabled: &on, Cooldown: &long, DeliveryMode: &external},
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 50 {
			p := patches[i%2]
			p.Revision = i + 2
			if err := c.Update(p); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	defer func() { <-done }()
	for {
		alarm, messenger, delay, mode, _ := c.NotificationDelivery()
		switch {
		case mode == "app" && alarm == nil && messenger == nil && delay == 300*time.Second:
		case mode == both && alarm != nil && messenger == nil && delay == 10*time.Second:
		case mode == external && alarm == nil && messenger != nil && delay == 90*time.Second:
		default:
			t.Fatal("snapshot mixed delivery revisions")
		}
		select {
		case <-done:
			return
		default:
		}
	}
}

func TestStoredDeliveryModeValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	legacy := `{"revision":7,"cooldown":59,"enabled":true,"endpoint":"https://relay.example/alarm"}`
	write := func(raw string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(legacy)
	checkDeliveryMode(t, deliveryControl(t, path, false), "fallback", true, false)
	for _, field := range []string{`null`, `""`, `"fallback"`, `"app"`, `"unknown"`, `false`, `"both","delivery_mode":"both"`} {
		write(strings.TrimSuffix(legacy, "}") + `,"delivery_mode":` + field + "}")
		if _, err := Open(path, nil, deliveryOrigin, false); err == nil {
			t.Fatalf("accepted invalid stored delivery mode %s", field)
		}
	}
	write(`{"revision":1,"cooldown":300,"delivery_mode":"both"}`)
	if _, err := Open(path, nil, deliveryOrigin, false); err == nil {
		t.Fatal("accepted stored parallel delivery without an active flow")
	}
}
