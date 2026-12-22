// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"text/template"

	"feuerwache.local/monitor/internal/event"
)

func TestDockerRemoteFormat(t *testing.T) {
	type action string
	type actor struct {
		ID         string
		Attributes map[string]string
	}
	type message struct {
		Type     string
		Action   action
		Actor    actor
		TimeNano int64
	}
	format := template.Must(template.New("docker").Funcs(template.FuncMap{
		"split": strings.Split,
		"json": func(v any) (string, error) {
			b, err := json.Marshal(v)
			return string(b), err
		},
	}).Parse(dockerEventFormat))
	msg := message{"container", "exec_start: secret cmd", actor{"abc", map[string]string{"name": "web01", "image": "secret image", "label": "secret value"}}, 1760000000000222333}
	for _, m := range []message{{}, msg} {
		var out strings.Builder
		if err := format.Execute(&out, m); err != nil || strings.Contains(out.String(), "secret") {
			t.Fatal("invalid or overly broad Docker event projection")
		}
		if m.Type == "" {
			continue
		}
		raw, _ := json.Marshal(m)
		want, _ := dockerEvent(raw)
		got, ok := dockerEvent([]byte(out.String()))
		if !ok || got == nil || want == nil || *got != *want || got.Scope != "web01" || got.Action != "exec_start" {
			t.Fatal("projected event identity differs from stream")
		}
	}
}

func TestPollDockerEventsAdjacentTimeWindows(t *testing.T) {
	const row = `{"Type":"container","Action":"%s","Actor":{"ID":"abc"},"timeNano":%s}` + "\n"
	const from, mid, to = "1760000000000000001", "1760000000000000002", "1760000000000000003"
	var saved string
	for _, step := range []struct {
		stamp, since, data, want, next string
	}{
		{"1760000000.000000001", `"$end"`, fmt.Sprintf(row, "create", from), "", from},
		{"1760000000.000000002", "1760000000.000000001", fmt.Sprintf(row, "create", from) + fmt.Sprintf(row, "start", from) + fmt.Sprintf(row, "stop", mid), "create start", mid},
		{"1760000000.000000003", "1760000000.000000002", fmt.Sprintf(row, "stop", mid), "stop", to},
		{"1760000001.000000000", "1760000000.000000003", "", "", "1760000001000000000"},
	} {
		execute := func(ctx context.Context, cmd string) ([]byte, error) {
			for _, fragment := range []string{
				"/usr/bin/env -i ", "/usr/bin/docker --host unix:///var/run/docker.sock events",
				"--filter type=container --since " + step.since + ` --until "$end" --format '` + dockerEventFormat + `'`,
			} {
				if !strings.Contains(cmd, fragment) || strings.Contains(cmd, "sudo") {
					t.Fatal("unexpected Docker endpoint or filtering")
				}
			}
			return []byte(step.stamp + "\n" + step.data), nil
		}
		var actions []string
		commits := 0
		err := PollDockerEvents(t.Context(), saved, execute, func(next string, e *event.Record) error {
			if e == nil {
				commits++
				saved = next
			} else {
				if next != saved || commits != 0 {
					t.Fatal("premature cursor advance")
				}
				actions = append(actions, e.Action)
			}
			return nil
		})
		if err != nil || commits != 1 || saved != step.next || strings.Join(actions, " ") != step.want {
			t.Fatalf("got events %v and cursor %q, err %v", actions, saved, err)
		}
	}
}

func TestPollDockerEventsRejectsInvalidInput(t *testing.T) {
	const cursor = "1760000000000000000"
	blocked := func(context.Context, string) ([]byte, error) { t.Fatal("untrusted cursor used"); return nil, nil }
	noEmit := func(string, *event.Record) error { t.Fatal("unexpected emit"); return nil }
	for _, bad := range []string{"1760000000000000000;id", "1760000000.00000000", "+760000000000000000", "9999999999999999999", "0", "x", "176000000000000000\n"} {
		if err := PollDockerEvents(t.Context(), bad, blocked, noEmit); err != errDockerCursor {
			t.Errorf("unexpected cursor error %v", err)
		}
	}
	for _, page := range []string{
		"", "secret\n", "1759999999.999999999\n", "1760000001.000000000\nsecret\n",
		"1760000001.000000000\n" + `{"Type":"container","Action":"start","Actor":{"ID":"abc"},"timeNano":1760000002000000000}` + "\n",
	} {
		err := PollDockerEvents(t.Context(), cursor, func(context.Context, string) ([]byte, error) {
			return []byte(page), nil
		}, noEmit)
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("bad response accepted or echoed")
		}
	}
	if err := PollDockerEvents(t.Context(), "", func(context.Context, string) ([]byte, error) {
		return nil, errors.New("secret")
	}, noEmit); err != errDockerAccess {
		t.Fatal("remote error was not redacted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := PollDockerEvents(ctx, cursor, blocked, noEmit); !errors.Is(err, context.Canceled) {
		t.Fatal("missed cancellation")
	}
}

func TestPollDockerEventsHistoryAndRetry(t *testing.T) {
	const cursor = "1760000000000000000"
	var data strings.Builder
	data.WriteString("1760000001.000000000\n")
	for i := 0; i < 256; i++ {
		fmt.Fprintf(&data, `{"Type":"container","Action":"start","Actor":{"ID":"abc"},"timeNano":%d}`+"\n", 1760000000000000000+int64(i))
	}
	execute := func(context.Context, string) ([]byte, error) { return []byte(data.String()), nil }
	failed := errors.New("failed")
	var id string
	if err := PollDockerEvents(t.Context(), cursor, execute, func(next string, e *event.Record) error {
		if next != cursor || e == nil {
			t.Fatal("advanced past failed delivery")
		}
		id = e.ID
		return failed
	}); err != failed {
		t.Fatalf("unexpected error %v", err)
	}
	var count int
	var saved string
	err := PollDockerEvents(t.Context(), cursor, execute, func(next string, e *event.Record) error {
		if e == nil {
			saved = next
			return nil
		}
		if count == 0 && (e.ID != id || id == "") {
			t.Fatal("unstable retry")
		}
		count++
		return nil
	})
	if err != ErrDockerHistoryFull || saved != "1760000001000000000" || count != 256 {
		t.Fatalf("possible history loss hidden, events %d, cursor %q, err %v", count, saved, err)
	}
}
