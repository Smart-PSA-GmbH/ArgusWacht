// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/event"
)

func readDocker(t *testing.T, data string) []event.Record {
	t.Helper()
	var records []event.Record
	err := DockerStream(strings.NewReader(data))(context.Background(), "", func(next string, record *event.Record) error {
		if next != "" || record == nil {
			t.Fatal("unexpected cursor or nil record")
		}
		records = append(records, *record)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return records
}

func TestDockerContainerActions(t *testing.T) {
	actions := []string{"start", "stop", "restart", "create", "destroy", "kill", "pause", "unpause", "die", "oom", "exec_create", "exec_start", "exec_die", "update", "rename"}
	var input strings.Builder
	input.WriteString(`{"Type":"network","Action":"create"}
{"Type":"image","Action":"destroy"}
{"Type":"container","Action":"health_status: healthy"}
{"Type":"container","Action":"exec_detach"}
{"Type":"container","Action":"start: unsupported"}
`)
	for _, action := range actions {
		fmt.Fprintf(&input, `{"Type":"container","Action":%q,"time":1760000000,"Actor":{"ID":"123abc","Attributes":{"name":"Portal.db_1-A","exitCode":"1"}}}`+"\n", action)
	}
	got := readDocker(t, input.String())
	if len(got) != len(actions) {
		t.Fatalf("got %d actions", len(got))
	}
	seen := map[string]bool{}
	for i, r := range got {
		if !appID.MatchString(r.ID) || seen[r.ID] {
			t.Fatalf("invalid or duplicate ID for %s", actions[i])
		}
		seen[r.ID] = true
		want := event.Record{ID: r.ID, Time: time.Unix(1760000000, 0).UTC(), Service: "docker", Action: actions[i], Scope: "Portal.db_1-A", Success: true}
		if r != want {
			t.Errorf("unexpected mapping for %s", actions[i])
		}
	}
}

func TestDockerExecPrivacyAndStableID(t *testing.T) {
	for _, op := range []string{"exec_create", "exec_start", "exec_die"} {
		data := fmt.Sprintf(`{"Type":"container","Action":"%[1]s: command secret","time":1760000000,"timeNano":1760000000123456789,"status":"secret","from":"image-secret","Actor":{"ID":"actor-secret","Attributes":{"name":"Web_1","Name":"label-secret","image":"image-secret","user":"account-secret","key":"label-secret"}}}
{"Actor":{"Attributes":{"name":"Web_1"},"ID":"actor-secret"},"timeNano":1760000000123456789,"Type":"container","Action":"%[1]s: another command"}
{"Actor":{"ID":"actor-secret","Attributes":{"name":"Web_1"}},"timeNano":1760000000123456790,"Type":"container","Action":"%[1]s"}
{"Actor":{"ID":"other","Attributes":{"name":"Web_1"}},"timeNano":1760000000123456789,"Type":"container","Action":"%[1]s"}`, op)
		got := readDocker(t, data)
		if len(got) != 4 || got[0] != got[1] || got[0].ID == got[2].ID || got[0].ID == got[3].ID {
			t.Fatalf("unstable replay key for %s", op)
		}
		if got[0].Time != time.Unix(0, 1760000000123456789).UTC() || got[0].Scope != "Web_1" || got[0].Action != op {
			t.Fatalf("wrong event metadata for %s", op)
		}
		b, err := json.Marshal(got)
		if err != nil || strings.Contains(string(b), "secret") || strings.Contains(string(b), "command") {
			t.Fatal("sensitive details in output")
		}
	}
}

func TestDockerContainerIDFallback(t *testing.T) {
	data := `{"Type":"container","Action":"start","Actor":{"ID":"abc123","Attributes":{"Name":"other"}},"time":1760000000}
{"Type":"container","Action":"start","Actor":{"ID":"abc123"},"timeNano":1760000000000000000}`
	got := readDocker(t, data)
	if len(got) != 2 || got[0].Scope != "abc123" || got[1] != got[0] {
		t.Fatal("wrong ID fallback or time resolution")
	}
}

func TestDockerRejectsInvalidInput(t *testing.T) {
	const prefix = `{"Type":"container","Action":"start","Actor":{"ID":"abc","Attributes":{"name":`
	for i, data := range []string{
		`{"secret":`, `{}`, `{"Type":"container"}`, `{"Type":"container","Action":"start","time":1}`,
		prefix + `"secret name"}},"time":1}`, prefix + `"/secret"}},"time":1}`, prefix + `1}},"time":1}`,
		prefix + `"` + strings.Repeat("x", 257) + `"}},"time":1}`,
		prefix + `"x"}}}`, prefix + `"x"}},"time":-1}`, prefix + `"x"}},"timeNano":-1}`, prefix + `"x"}},"time":253402300800}`,
		prefix + `"x"}},"time":1}{}`, strings.Repeat("x", 1<<20),
	} {
		err := DockerStream(strings.NewReader(data))(context.Background(), "", func(string, *event.Record) error {
			t.Fatal("invalid record emitted")
			return nil
		})
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("invalid input %d accepted or echoed", i)
		}
	}
}

func TestDockerStreamErrorsAndCancellation(t *testing.T) {
	const input = `{"Type":"container","Action":"stop","Actor":{"ID":"abc"},"time":1}` + "\n"
	failure := errors.New("delivery failed")
	calls := 0
	emit := func(string, *event.Record) error { calls++; return failure }
	if err := DockerStream(strings.NewReader(input))(context.Background(), "cursor", emit); err == nil || calls != 0 {
		t.Fatal("accepted replay cursor")
	}
	if err := DockerStream(strings.NewReader(input+input))(context.Background(), "", emit); !errors.Is(err, failure) || calls != 1 {
		t.Fatal("read past a failed delivery")
	}
	r, w := io.Pipe()
	defer w.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- DockerStream(r)(ctx, "", nil) }()
	if _, err := w.Write([]byte("{")); err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("blocked on cancellation")
	}
}
