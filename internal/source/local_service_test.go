// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"feuerwache.local/monitor/internal/event"
)

func TestLocalServiceFixedSources(t *testing.T) {
	unsupported := []string{"", "native", "/var/log/fail2ban.log", "../docker", "Docker", "shell", "docker\n"}
	if runtime.GOOS != "linux" {
		unsupported = append(unsupported, "fail2ban")
	}
	if runtime.GOOS != "windows" {
		unsupported = append(unsupported, "ipban")
	}
	for _, kind := range unsupported {
		if err := LocalService(kind)(t.Context(), "", nil); !errors.Is(err, ErrRemoteLogSource) {
			t.Errorf("unexpected source %q", kind)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, kind := range []string{"docker", "mqtt", "keycloak", "kubernetes", "json"} {
		want := ErrRemoteLogSource
		if runtime.GOOS == "linux" || runtime.GOOS == "windows" {
			want = context.Canceled
		}
		if err := LocalService(kind)(ctx, "", nil); !errors.Is(err, want) {
			t.Errorf("unexpected source %q handling: %v", kind, err)
		}
	}
}

func TestLocalServiceCheckpoint(t *testing.T) {
	for _, tc := range []struct{ kind, line, action string }{
		{"docker", `{"Type":"container","Action":"exec_start: secret","Actor":{"ID":"test"},"time":1767225600}`, "exec_start"},
		{"mqtt", mqttStamp + mqttLogin, "connect"},
		{"fail2ban", failPrefix + "Ban 192.0.2.7", "ban"},
		{"ipban", ipPrefix + "Banning ip address: 192.0.2.7, reason: failed", "ban"},
		{"kubernetes", kubeExec, "get"},
		{"keycloak", `{"time":1767225600000,"type":"LOGIN","userId":"reader","realmId":"test"}`, "login"},
		{"json", `{"id":"a1","time":"2026-01-02T03:04:05Z","service":"php","action":"login","user":"reader","success":true}`, "login"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "export.log")
			var r RemoteLog
			var cursor string
			var records []event.Record
			write := func(data string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			read := func() {
				t.Helper()
				more, err := r.pollLocal(t.Context(), tc.kind, path, cursor, func(next string, e *event.Record) error {
					cursor = next
					if e != nil {
						records = append(records, *e)
					}
					return nil
				})
				if more || err != nil {
					t.Fatalf("read failed %v, more %t", err, more)
				}
			}
			old := strings.Repeat("secret\n", 80)
			write(old)
			read()
			if cursor != banCursor(tc.kind, 0, []byte(old)) || len(records) > 0 {
				t.Fatal("expected only an initial EOF checkpoint")
			}
			data := old + tc.line + "\r"
			write(data)
			read()
			if len(records) != 0 {
				t.Fatal("processed partial record")
			}
			write(data + "\n")
			read()
			service := tc.kind
			if tc.kind == "json" {
				service = "php"
			}
			if len(records) != 1 || records[0].Service != service || records[0].Action != tc.action {
				t.Fatal("wrong record")
			}
			r = RemoteLog{}
			read()
			if len(records) != 1 {
				t.Fatal("replayed a committed record")
			}
		})
	}
}

func TestLocalServiceRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docker.jsonl")
	var r RemoteLog
	var cursor string
	var ids []string
	const line = `{"Type":"container","Action":"start","Actor":{"ID":"test"},"time":1767225600}` + "\n"
	write := func(file, data string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	read := func() (bool, error) {
		return r.pollLocal(t.Context(), "docker", path, cursor, func(next string, e *event.Record) error {
			cursor = next
			if e != nil {
				ids = append(ids, e.ID)
			}
			return nil
		})
	}
	if _, err := read(); !errors.Is(err, ErrRemoteLogMissing) {
		t.Fatal("missing log reported as readable")
	}
	write(path, "previous\n")
	if more, err := read(); more || err != nil {
		t.Fatal(err)
	}
	write(path+".1", "previous\n"+line)
	write(path, strings.Replace(line, "start", "stop", 1))
	if more, err := read(); !more || err != nil || len(ids) != 1 {
		t.Fatalf("missing archive: %v", err)
	}
	if more, err := read(); more || err != nil || len(ids) != 2 || ids[0] == ids[1] {
		t.Fatalf("missing current log: %v", err)
	}
	write(path, "")
	if _, err := read(); !errors.Is(err, ErrRemoteLogGap) {
		t.Fatal("missed truncation")
	}
}

func TestLocalServiceBoundedAndRetryable(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "docker.jsonl")
	var r RemoteLog
	bookmark := banCursor("docker", 0, nil)
	const line = `{"Type":"container","Action":"start","Actor":{"ID":"test"},"time":1767225600}` + "\n"
	write := func(data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.pollLocal(t.Context(), "docker", dir, "", nil); !errors.Is(err, ErrRemoteLogRead) {
		t.Fatal("read non-regular file")
	}
	write(strings.Repeat("x", 1<<20) + "\n")
	if _, err := r.pollLocal(t.Context(), "docker", path, bookmark, nil); !errors.Is(err, ErrRemoteLogFormat) {
		t.Fatal("accepted oversized line")
	}
	write(strings.Repeat(line, 129))
	fail := errors.New("unavailable")
	var first string
	if _, err := r.pollLocal(t.Context(), "docker", path, bookmark, func(next string, e *event.Record) error {
		first = next
		return fail
	}); !errors.Is(err, fail) {
		t.Fatal("lost receiver failure")
	}
	var total int
	more, err := r.pollLocal(t.Context(), "docker", path, bookmark, func(next string, e *event.Record) error {
		if total == 0 && next != first {
			t.Fatal("checkpoint changed on retry")
		}
		total++
		return nil
	})
	if err != nil || !more || total != 128 {
		t.Fatalf("expected 128 records, got %d: %v", total, err)
	}
}
