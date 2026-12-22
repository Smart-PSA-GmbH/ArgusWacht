// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package services

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSnapshots(t *testing.T) {
	for _, tc := range []struct {
		platform, stdout string
		want             []string
	}{
		{"linux", " sshd.service loaded active running OpenSSH\r\nmosquitto.service  loaded active   running Some description\nsshd.service loaded active running\n", []string{"mosquitto.service", "sshd.service"}},
		{"linux", "", []string{}},
		{"windows", "\xef\xbb\xbf[\"TermService\",\"DNS Client\",\"Drucker für Büro\"]\r\n", []string{"DNS Client", "Drucker für Büro", "TermService"}},
		{"windows", "[]", []string{}},
		{"windows", `["MSSQL$APP"]`, []string{"MSSQL$APP"}},
	} {
		t.Run(tc.platform, func(t *testing.T) {
			names, err := Remote(t.Context(), tc.platform, func(ctx context.Context, command string) ([]byte, error) {
				if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > probeTimeout {
					t.Fatal("unbounded query")
				}
				if tc.platform == "linux" && (!strings.Contains(command, "/usr/bin/systemctl list-units") || !strings.Contains(command, "--type=service --state=running")) {
					t.Fatal(command)
				}
				if tc.platform == "windows" && (!strings.Contains(command, "-NoProfile -NonInteractive") || !strings.Contains(command, "Get-Service") || !strings.Contains(command, "Status -eq Running") || strings.ContainsAny(command, "$%")) {
					t.Fatal(command)
				}
				return []byte(tc.stdout), nil
			})
			if err != nil || names == nil || !slices.Equal(names, tc.want) {
				t.Fatalf("got %v %v", names, err)
			}
		})
	}
}

func TestRejectInvalidSample(t *testing.T) {
	for _, v := range []string{"", " ", " x", "x ", "a\x1bb", "bad\nname", "bad\u202ename", "\xff", strings.Repeat("ö", 129)} {
		if _, err := Normalize([]string{v}); err == nil {
			t.Errorf("accepted %q", v)
		}
	}
	names := slices.Repeat([]string{"abc"}, 2048)
	if got, err := Normalize(names); err != nil || len(got) != 1 {
		t.Fatal("deduplication")
	}
	if _, err := Normalize(append(names, "extra")); err == nil {
		t.Fatal("name cap")
	}
	for _, s := range []string{"error", "sshd.service loaded active exited", "sshd.service loaded active running\ninvalid", "abc.socket loaded active running", strings.Repeat("a", maxBytes+1)} {
		if _, err := parse(t.Context(), "linux", []byte(s), nil); err == nil {
			t.Fatal("accepted invalid systemd response")
		}
	}
	for _, s := range []string{"", `null`, `["x"] []`, `["x"`, `[123]`, `["x\n"]`, `["x", null]`, `"name"`, `["x"` + strings.Repeat(`,"x"`, 2048) + "]"} {
		if _, err := parse(t.Context(), "windows", []byte(s), nil); err == nil {
			t.Fatal("accepted invalid Windows response")
		}
	}
	var out output
	if _, err := io.Copy(&out, bytes.NewReader(make([]byte, maxBytes+1))); err == nil || out.buf.Len() > maxBytes {
		t.Fatal("output cap")
	}
}

func TestRemoteFailure(t *testing.T) {
	called := false
	execute := func(context.Context, string) ([]byte, error) {
		called = true
		return []byte("secret"), errors.New("secret")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Remote(ctx, "linux", execute); err != context.Canceled || called {
		t.Fatal("cancelled call")
	}
	if _, err := Remote(t.Context(), "other", execute); err == nil || called {
		t.Fatal("unknown platform")
	}
	if _, err := Remote(t.Context(), "windows", execute); err != errProbe || !called {
		t.Fatal("exposed remote diagnostics")
	}
}
