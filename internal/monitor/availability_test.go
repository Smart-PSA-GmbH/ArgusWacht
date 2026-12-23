// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/incidents"
	"feuerwache.local/monitor/internal/policy"
)

type availabilityTestConfig struct {
	*webConfig
	hosts map[string]policy.Availability
}

func (c *availabilityTestConfig) Availability() map[string]policy.Availability { return c.hosts }
func (c *availabilityTestConfig) AvailabilityStart(host string) int            { return c.hosts[host].Start }
func (c *availabilityTestConfig) sample(o *Outages, service string, running bool, at time.Time) {
	h := c.hosts["edge"]
	s := h.Services[service]
	s.At = at.UTC()
	s.Running = running
	h.Services[service] = s
	o.Contact("edge", h.Instance, at)
}

func availabilityFixture(t *testing.T, f *webFixture, services ...string) (*Outages, *availabilityTestConfig) {
	t.Helper()
	h := policy.Availability{Start: 1, Services: make(map[string]policy.ServiceObservation)}
	for _, k := range services {
		h.Services[k] = policy.ServiceObservation{Start: 1}
	}
	cfg := &availabilityTestConfig{f.cfg, map[string]policy.Availability{"edge": h}}
	o, err := f.m.NewOutages(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return o, cfg
}

func TestServerOutageStagesAndRecovery(t *testing.T) {
	f := newWebFixture(t, nil)
	db := f.attach(t)
	o, cfg := availabilityFixture(t, f, "ssh", "nginx")
	at := time.Now().UTC()
	check := func(seconds int, warned, escalated int) {
		t.Helper()
		o.check(t.Context(), at.Add(time.Duration(seconds)*time.Second))
		if len(f.messages) != warned || len(f.alarms) != escalated {
			t.Fatalf("after %d seconds: got %d messages and %d alarms", seconds, len(f.messages), len(f.alarms))
		}
	}
	cfg.sample(o, "ssh", true, at)
	cfg.sample(o, "nginx", true, at)
	check(0, 0, 0)
	check(89, 0, 0)
	check(90, 1, 0)
	check(389, 1, 0)
	check(390, 1, 1)
	check(700, 1, 1)
	if f.messages[0].Reason != "server_unavailable" || f.alarms[0].Reason != "server_escalation" || f.messages[0].IncidentID == f.alarms[0].IncidentID {
		t.Fatal("server loss produced incorrect stages")
	}
	if entries := o.View(); len(entries) != 1 || !entries[0].Escalated || entries[0].Next != nil {
		t.Fatal(entries)
	}
	o.Contact("edge", 0, at.Add(701*time.Second))
	check(701, 1, 1)
	if len(o.View()) > 0 {
		t.Fatal("recovered outage visible")
	}
	check(791, 2, 1)
	o.Contact("edge", 0, at.Add(1090*time.Second))
	check(1090, 2, 1)
	check(1091, 2, 1)
	page, err := db.List(t.Context(), incidents.Filter{Level: "all"})
	if err != nil || len(page.Items) != 5 || page.Items[0].Rule != "server_recovered" || page.Items[3].Alarm != "accepted" || page.Items[4].Messenger != "accepted" {
		t.Fatalf("wrong archive %+v %v", page, err)
	}
}

func TestServiceOutageRequiresConfirmation(t *testing.T) {
	f := newWebFixture(t, policy.Rules{"service_unavailable": {Route: "messenger", Threshold: 30}, "service_escalation": {Route: "alarm", Threshold: 2}, "service_recovered": {Route: "messenger"}})
	o, c := availabilityFixture(t, f, "unit.portal")
	at := time.Now().UTC()
	tick := func(seconds int, running bool) {
		now := at.Add(time.Duration(seconds) * time.Second)
		c.sample(o, "unit.portal", running, now)
		o.check(t.Context(), now)
	}
	tick(0, false)
	tick(60, false)
	tick(120, true)
	tick(180, false)
	tick(209, true)
	if len(f.messages) != 0 || len(o.View()) != 0 {
		t.Fatal("unobserved service or brief maintenance triggered a message")
	}
	tick(240, false)
	tick(270, false)
	tick(330, false)
	tick(389, false)
	now := at.Add(390 * time.Second)
	o.check(t.Context(), now)
	if len(f.alarms) != 0 {
		t.Fatal("old service observation escalated")
	}
	c.hosts["edge"].Services["unit.portal"] = policy.ServiceObservation{Start: 1}
	o.Contact("edge", 0, now.Add(time.Minute))
	o.check(t.Context(), now.Add(time.Minute))
	if len(f.alarms) != 0 || len(f.messages) != 1 {
		t.Fatal("failed inventory caused escalation or recovery")
	}
	tick(480, false)
	tick(540, false)
	tick(600, true)
	if len(f.alarms) != 1 || len(f.messages) != 2 || f.alarms[0].Reason != "service_escalation" || f.messages[0].Reason != "service_unavailable" || f.messages[1].Reason != "service_recovered" {
		t.Fatal("incorrect notification sequence")
	}
	raw, _ := json.Marshal(f.alarms[0].Payload())
	if !strings.Contains(string(raw), "portal") || strings.Contains(string(raw), "@") {
		t.Fatal("missing or unsafe service alias")
	}
}

func TestServiceOutageRestartAndSwitchOff(t *testing.T) {
	f := newWebFixture(t, nil)
	db := f.attach(t)
	o, c := availabilityFixture(t, f, "ssh")
	at := time.Now().UTC()
	c.sample(o, "ssh", true, at)
	o.check(t.Context(), at)
	at = at.Add(time.Minute)
	c.sample(o, "ssh", false, at)
	o.check(t.Context(), at)
	for i := 1; i <= 2; i++ {
		var err error
		o, err = f.m.NewOutages(c)
		if err != nil {
			t.Fatal(err)
		}
		now := at.Add(time.Duration(i) * 5 * time.Minute)
		c.sample(o, "ssh", false, now)
		o.check(t.Context(), now)
		if len(f.messages) != 1 || len(f.alarms) != 1 {
			t.Fatal("restart changed persisted stages")
		}
	}
	c.hosts["edge"].Services["ssh"] = policy.ServiceObservation{Start: 2}
	at = at.Add(11 * time.Minute)
	c.sample(o, "ssh", false, at)
	o.check(t.Context(), at)
	states, err := db.Availability()
	if err != nil || len(states) != 0 || len(o.View()) != 0 {
		t.Fatal("obsolete activation retained")
	}
	delete(c.hosts, "edge")
	o.check(t.Context(), at.Add(time.Hour))
	if len(f.messages) != 1 || len(f.alarms) != 1 {
		t.Fatal("disabled host alerted")
	}
}

func TestServerStartupGraceAndUpdatedRules(t *testing.T) {
	rules := policy.Rules{"server_unavailable": {Route: "messenger", Threshold: 60}, "server_escalation": {Route: "alarm", Threshold: 2}}
	f := newWebFixture(t, rules)
	f.attach(t)
	o, c := availabilityFixture(t, f)
	now := time.Now().UTC()
	o.check(t.Context(), now)
	o.check(t.Context(), now.Add(time.Minute))
	if len(f.messages) != 1 || len(f.alarms) > 0 {
		t.Fatal("missing first stage")
	}
	o, err := f.m.NewOutages(c)
	if err != nil {
		t.Fatal(err)
	}
	o.check(t.Context(), now.Add(65*time.Second))
	if len(o.View()) != 1 || len(f.messages) != 1 {
		t.Fatal("restart invented a recovery")
	}
	rules["server_escalation"] = policy.RuleSetting{Route: "both", Threshold: 1}
	o.check(t.Context(), now.Add(125*time.Second))
	if len(f.messages) != 2 || len(f.alarms) != 1 || f.messages[1].IncidentID != f.alarms[0].IncidentID {
		t.Fatal("rule change ignored")
	}
}

func TestLongerGraceDoesNotRestoreServer(t *testing.T) {
	rules := policy.Rules{"server_recovered": {Route: "both"}}
	f := newWebFixture(t, rules)
	o, _ := availabilityFixture(t, f)
	at := time.Now().UTC()
	o.Contact("edge", 0, at)
	o.check(t.Context(), at.Add(90*time.Second))
	rules["server_unavailable"] = policy.RuleSetting{Route: "messenger", Threshold: 900}
	o.check(t.Context(), at.Add(91*time.Second))
	o.check(t.Context(), at.Add(390*time.Second))
	if len(o.View()) != 1 || len(f.messages) != 1 || len(f.alarms) != 1 || f.alarms[0].Reason != "server_escalation" {
		t.Fatal("changing the grace period cleared an active outage")
	}
	at = at.Add(400 * time.Second)
	o.Contact("edge", 0, at)
	o.check(t.Context(), at)
	if len(o.View()) != 0 || len(f.messages) != 2 || len(f.alarms) != 2 || f.alarms[1].Reason != "server_recovered" {
		t.Fatal("real contact did not clear the outage")
	}
}

func TestServiceRestoredBeforeEscalation(t *testing.T) {
	f := newWebFixture(t, nil)
	o, c := availabilityFixture(t, f, "ssh")
	base := time.Now().UTC()
	for _, s := range []struct {
		sec     int
		running bool
	}{{0, true}, {60, false}, {359, true}, {360, true}, {520, true}} {
		at := base.Add(time.Duration(s.sec) * time.Second)
		c.sample(o, "ssh", s.running, at)
		o.check(t.Context(), at)
	}
	if len(o.View()) != 0 || len(f.messages) != 1 || len(f.alarms) != 0 {
		t.Fatal("service restored before deadline must cancel the alarm")
	}
}

func TestServiceLostContactAndRemovedWatch(t *testing.T) {
	f := newWebFixture(t, nil)
	o, c := availabilityFixture(t, f, "unit.pump")
	base := time.Now().UTC()
	c.sample(o, "unit.pump", true, base)
	o.check(t.Context(), base)
	c.sample(o, "unit.pump", false, base.Add(time.Minute))
	o.check(t.Context(), base.Add(time.Minute))
	o.check(t.Context(), base.Add(150*time.Second))
	o.check(t.Context(), base.Add(6*time.Minute))
	if len(o.View()) != 2 || len(f.messages) != 2 || len(f.alarms) != 0 {
		t.Fatal("lost contact must suspend a service escalation")
	}
	at := base.Add(370 * time.Second)
	c.sample(o, "unit.pump", false, at)
	stale := o.states[availabilityKey{Host: "edge", Service: "unit.pump"}]
	stale.Escalated = true
	delete(c.hosts["edge"].Services, "unit.pump")
	o.save(t.Context(), availabilityKey{Host: "edge", Service: "unit.pump"}, stale, "escalated", at, nil)
	o.check(t.Context(), at)
	if len(o.View()) != 0 || len(f.alarms) != 0 {
		t.Fatal("removed watch must not escalate")
	}
}
