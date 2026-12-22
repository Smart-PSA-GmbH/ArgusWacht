// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/flow"
	"feuerwache.local/monitor/internal/policy"
	"feuerwache.local/monitor/internal/source"
)

func workloadHosts(t *testing.T, grants string) policy.Hosts {
	t.Helper()
	hosts, err := policy.Read(strings.NewReader(`{"hosts":[{
		"name":"node","platform":"linux",
		"collectors":["native","keycloak","json","fail2ban","docker","kubernetes","mqtt"],
		"applications":["portal"],"allow":[` + grants + `]
	}]}`))
	if err != nil {
		t.Fatal(err)
	}
	return hosts
}

func workloadRecord(t *testing.T, read func(context.Context, string, func(string, *event.Record) error) error) event.Record {
	t.Helper()
	var records []event.Record
	err := read(context.Background(), "", func(_ string, e *event.Record) error {
		records = append(records, *e)
		return nil
	})
	if err != nil || len(records) != 1 {
		t.Fatalf("expected one normalized event, got %d (%v)", len(records), err)
	}
	return records[0]
}

func checkWorkload(t *testing.T, hosts policy.Hosts, e event.Record, want policy.Result, destination string) {
	t.Helper()
	if e.ID == "" {
		e.ID = "private-event"
		e.Time = time.Unix(1767225600, 0)
	}
	if result, err := hosts["node"].Evaluate(e); err != nil || result != want {
		t.Fatalf("result = %s, want %s (%v)", result, want, err)
	}
	var alarms, warnings []flow.Alert
	cfg := &fakeSettings{send: captureAlerts(&alarms), messenger: captureAlerts(&warnings)}
	m, err := New(hosts, logger, t.TempDir(), cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Process(context.Background(), "node", e); err != nil {
		t.Fatal(err)
	}
	if len(alarms)+len(warnings) > 1 || (len(alarms) > 0) != (destination == "alarm") || (len(warnings) > 0) != (destination == "messenger") {
		t.Fatalf("want %q only, got %d alarms, %d warnings", destination, len(alarms), len(warnings))
	}
	if destination == "" {
		return
	}
	var a flow.Alert
	if destination == "alarm" {
		a = alarms[0]
		if a.Type != "IT-Sicherheitsalarm" || a.Serial != a.IncidentID || a.UserID != a.Message {
			t.Fatal("expected the alarm button contract")
		}
	} else {
		a = warnings[0]
		checkWarning(t, a, string(want))
	}
	if a.Host != "node" || a.Service != e.Service || a.Action != e.Action || a.Reason != string(want) || a.IncidentID == "" {
		t.Fatal("outbound classification does not match local policy")
	}
	payload, err := json.Marshal(a.Payload())
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"private-", "sensitive-", e.IP} {
		if private != "" && strings.Contains(strings.ToLower(string(payload)), private) {
			t.Fatal("private workload metadata in outbound payload")
		}
	}
}

func TestContainerAndAuditDestinations(t *testing.T) {
	docker := workloadRecord(t, source.DockerStream(strings.NewReader(
		`{"Type":"container","Action":"exec_start: sensitive-command","Actor":{"ID":"private-actor","Attributes":{"name":"private-container"}},"time":1767225600}`)))
	checkWorkload(t, workloadHosts(t, ""), docker, policy.ContainerReview, "messenger")
	hosts := workloadHosts(t, `
		{"service":"docker","action":"exec_start","scope":"private-container"},
		{"service":"kubernetes","action":"get","user":"private-user","scope":"private-ns/secrets/private-secret/-"}`)
	checkWorkload(t, hosts, docker, policy.Allowed, "")
	docker.Action = "destroy"
	checkWorkload(t, hosts, docker, policy.ContainerReview, "messenger")

	const exec = `{"apiVersion":"audit.k8s.io/v1","kind":"Event","auditID":"private-audit","stage":"ResponseStarted","stageTimestamp":"2026-01-01T00:00:00Z","verb":"create","objectRef":{"resource":"pods","name":"private-pod","namespace":"private-ns","subresource":"exec"},"responseStatus":{"code":101},"user":{"username":"private-user"},"sourceIPs":["10.40.0.7"],"requestURI":"/exec?command=sensitive-command"}`
	started := workloadRecord(t, source.KubernetesStream(strings.NewReader(exec)))
	if !started.Success || started.Scope != "private-ns/pods/private-pod/exec" {
		t.Fatal("missing confirmed protocol upgrade")
	}
	checkWorkload(t, hosts, started, policy.ActionDenied, "alarm")
	approved := workloadHosts(t, `{"service":"kubernetes","user":"private-user","action":"create","scope":"private-ns/pods/private-pod/exec"}`)
	checkWorkload(t, approved, started, policy.Allowed, "")

	const get = `{"apiVersion":"audit.k8s.io/v1","kind":"Event","auditID":"private-get","stage":"ResponseComplete","stageTimestamp":"2026-01-01T00:00:00Z","verb":"get","objectRef":{"resource":"secrets","name":"private-secret","namespace":"private-ns"},"responseStatus":{"code":200},"user":{"username":"private-user"},"responseObject":{"data":{"key":"sensitive-value"}}}`
	secret := workloadRecord(t, source.KubernetesStream(strings.NewReader(get)))
	checkWorkload(t, hosts, secret, policy.Allowed, "")
	secret.User = "private-stranger"
	checkWorkload(t, hosts, secret, policy.UnknownAccount, "alarm")
	refused := workloadRecord(t, source.KubernetesStream(strings.NewReader(strings.Replace(get, `"code":200`, `"code":403`, 1))))
	checkWorkload(t, hosts, refused, policy.Failed, "")
}

func TestMQTTDestinations(t *testing.T) {
	hosts := workloadHosts(t, `
		{"service":"mqtt","user":"private-user","client_id":"private-client","action":"connect","sources":["10.40.0.0/16"]},
		{"service":"mqtt","user":"private-user","client_id":"private-client","action":"subscribe","scope":"private-topic/+/Alarm/#"},
		{"service":"mqtt","user":"private-user","client_id":"private-client","action":"publish","scope":"private-topic/Alarm"}`)
	e := event.Record{Service: "mqtt", Action: "connect", User: "private-user", ClientID: "private-client", Success: true, IP: "10.40.0.7"}
	checkWorkload(t, hosts, e, policy.Allowed, "")
	e.IP = "192.0.2.7"
	checkWorkload(t, hosts, e, policy.OutsideNetwork, "alarm")
	e.Success = false
	checkWorkload(t, hosts, e, policy.Failed, "")
	e.Success, e.Action, e.Scope = true, "subscribe", "private-topic/+/Alarm/#"
	checkWorkload(t, hosts, e, policy.Allowed, "")
	for _, different := range []string{"private-topic/+/alarm/#", "private-topic/room/Alarm/one", "private-topic/#"} {
		modified := e
		modified.Scope = different
		checkWorkload(t, hosts, modified, policy.ActionDenied, "alarm")
	}
	e.ClientID = "PRIVATE-CLIENT"
	checkWorkload(t, hosts, e, policy.ActionDenied, "alarm")
	e.ClientID = ""
	checkWorkload(t, hosts, e, policy.MissingClient, "messenger")
	e.User = ""
	checkWorkload(t, hosts, e, policy.MissingAccount, "messenger")

	e = event.Record{Service: "mqtt", Action: "publish", User: "private-user", ClientID: "private-client", Scope: "private-topic/Alarm", Observed: true}
	checkWorkload(t, workloadHosts(t, ""), e, policy.ObservedDenied, "messenger")
	checkWorkload(t, hosts, e, policy.ObservedAllowed, "")
	e.Scope = "private-topic/Other"
	checkWorkload(t, hosts, e, policy.ObservedDenied, "messenger")
	e.Observed = false
	checkWorkload(t, hosts, e, policy.Failed, "")
	e.Success = true
	checkWorkload(t, hosts, e, policy.ActionDenied, "alarm")
}

func TestMQTTMissingClientIndependentOfGrantOrder(t *testing.T) {
	const byAddress = `{"service":"mqtt","user":"private-user","action":"connect","sources":["192.0.2.0/24"]}`
	const byClient = `{"service":"mqtt","user":"private-user","action":"connect","sources":["10.40.0.0/16"],"client_id":"private-client"}`
	for _, grants := range []string{byAddress + "," + byClient, byClient + "," + byAddress} {
		hosts := workloadHosts(t, grants)
		e := event.Record{Service: "mqtt", Action: "connect", Success: true, User: "private-user", IP: "10.40.0.7"}
		checkWorkload(t, hosts, e, policy.MissingClient, "messenger")
		e.IP = "192.0.2.7"
		checkWorkload(t, hosts, e, policy.Allowed, "")
		e.IP = "198.51.100.7"
		checkWorkload(t, hosts, e, policy.OutsideNetwork, "alarm")
	}
}

func TestObservedRestrictedToUnconfirmedMQTTPublish(t *testing.T) {
	hosts := workloadHosts(t, "")
	for kind, input := range map[string]string{
		"json": `{"id":"private-id","time":"2026-01-01T00:00:00Z","service":"portal","action":"read","user":"private-user","success":false,"observed":true}`,
		"mqtt": `{"id":"private-id","time":"2026-01-01T00:00:00Z","service":"mqtt","action":"publish","scope":"private-topic","user":"private-user","success":false,"observed":true}`,
	} {
		read := source.ApplicationStream(kind, strings.NewReader(input))
		if err := read(context.Background(), "", func(string, *event.Record) error {
			t.Fatal("untrusted JSON supplied its own observation status")
			return nil
		}); err == nil {
			t.Fatal("expected unknown observation field to be rejected")
		}
	}
	for _, e := range []event.Record{
		{Service: "ssh", Action: "login"},
		{Service: "portal", Action: "read"},
		{Service: "keycloak", Action: "login"},
		{Service: "fail2ban", Action: "ban", IP: "192.0.2.7", Success: true},
		{Service: "docker", Action: "start", Scope: "private-container", Success: true},
		{Service: "kubernetes", Action: "get", Scope: "private-ns/secrets/private-secret/-"},
		{Service: "mqtt", Action: "connect"},
		{Service: "mqtt", Action: "subscribe", Scope: "#"},
		{Service: "mqtt", Action: "publish", Scope: "private-topic", Success: true},
	} {
		e.ID, e.Time = "private-event", time.Unix(1767225600, 0)
		if _, err := hosts["node"].Evaluate(e); err != nil {
			t.Fatalf("invalid baseline for %s: %v", e.Service, err)
		}
		e.Observed = true
		if _, err := hosts["node"].Evaluate(e); err == nil {
			t.Errorf("%s %s accepted invalid observed flag", e.Service, e.Action)
		}
		if e.Service != "mqtt" {
			e.Observed, e.ClientID = false, "private-client"
			if _, err := hosts["node"].Evaluate(e); err == nil {
				t.Errorf("%s accepted a client ID", e.Service)
			}
		}
	}
}
