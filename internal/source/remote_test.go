// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"feuerwache.local/monitor/internal/event"
)

func TestPollRemoteLinux(t *testing.T) {
	const prefix = "/usr/bin/journalctl --system --quiet --no-pager --output=json "
	const bookmark = prefix + "--output-fields=_UID --lines=1"
	const quoted = "--cursor='" + sshCursor + "'"
	const page = prefix + quoted + " --lines=128 --output-fields=_UID,_COMM,_EXE,_BOOT_ID,_AUDIT_SESSION,_SYSTEMD_SESSION,_PID,MESSAGE _UID=0 _COMM=sshd _COMM=sshd-session _COMM=sshd-auth + _COMM=sudo _EXE=/usr/bin/sudo _EXE=/bin/sudo"
	var rows strings.Builder
	rows.WriteString(sshFixture)
	for i := 1; i < journalPageSize; i++ {
		rows.WriteByte('\n')
		rows.WriteString(strings.Replace(sshFixture, sshCursor, fmt.Sprintf("s=abc;i=%x", i), 1))
	}
	var commands []string
	query := func(_ context.Context, cmd string) ([]byte, error) {
		commands = append(commands, cmd)
		switch cmd {
		case bookmark, bookmark + " " + quoted:
			return []byte(sshFixture), nil
		case page:
			return []byte(rows.String()), nil
		}
		t.Fatalf("unexpected command %q", cmd)
		return nil, nil
	}
	var cursor string
	var calls int
	emit := func(next string, rec *event.Record) error {
		if calls == 0 {
			if next != sshCursor || rec != nil {
				t.Fatal("initial bookmark replayed earlier events")
			}
		} else if rec == nil || rec.Service != "ssh" || !rec.Success || next == cursor {
			t.Fatalf("unexpected event %q %+v", next, rec)
		}
		calls++
		cursor = next
		return nil
	}
	ctx := context.Background()
	if more, err := PollRemote(ctx, "linux", "", emit, query); err != nil || more || calls != 1 || len(commands) != 1 || commands[0] != bookmark {
		t.Fatalf("initial poll %v, %v, calls %d", more, err, calls)
	}
	if more, err := PollRemote(ctx, "linux", cursor, emit, query); err != nil || !more || calls != journalPageSize || len(commands) != 3 || commands[1] != bookmark+" "+quoted || commands[2] != page {
		t.Fatalf("resumed poll %v, %v, calls %d", more, err, calls)
	}
}

func TestPollRemoteWindows(t *testing.T) {
	const prefix = `%SystemRoot%\System32\wevtutil.exe qe Security /f:xml /e:Events /uni:true `
	const latest = prefix + `/rd:true /c:1`
	const page = prefix + `/rd:false /c:128 "/q:*[System[EventRecordID=211 or EventRecordID=212 or (EventRecordID>211 and EventRecordID<212 and (EventID=4624 or EventID=4625))]]"`
	const first = securityFixture
	second := strings.Replace(first, ">211<", ">212<", 1)
	var calls int
	query := func(_ context.Context, cmd string) ([]byte, error) {
		calls++
		switch {
		case cmd == latest && calls == 1:
			return winBytes(first), nil
		case cmd == latest && calls == 2:
			return winBytes(second), nil
		case cmd == page && calls == 3:
			return winBytes(strings.TrimSuffix(first, "</Events>") + strings.TrimPrefix(second, "<Events>")), nil
		}
		t.Fatalf("unexpected command %q", cmd)
		return nil, nil
	}
	var cursor string
	var logins int
	emit := func(next string, rec *event.Record) error {
		if cursor == "" {
			if rec != nil || !strings.HasPrefix(next, "win-211-") {
				t.Fatal("missing initial bookmark")
			}
		} else {
			if rec == nil || rec.User != `WEHR\Müller` || rec.ID != next || !strings.HasPrefix(next, "win-212-") {
				t.Fatalf("unexpected record %+v", rec)
			}
			logins++
		}
		cursor = next
		return nil
	}
	for i := 0; i < 2; i++ {
		if more, err := PollRemote(context.Background(), "windows", cursor, emit, query); err != nil || more || cursor == "" || logins != i {
			t.Fatalf("poll %d: %v, %v, logins %d", i, more, err, logins)
		}
	}
}

func TestPollRemoteRejectsUnsafeInput(t *testing.T) {
	emit := func(string, *event.Record) error { t.Fatal("untrusted cursor emitted"); return nil }
	unexpected := func(context.Context, string) ([]byte, error) { t.Fatal("unsafe command executed"); return nil, nil }
	ctx := context.Background()
	for _, tc := range []struct{ platform, cursor string }{
		{"linux", sshCursor + ";secret"}, {"linux", sshCursor + "'secret"}, {"linux", sshCursor + "\nsecret"},
		{"linux", "s=$(secret)"}, {"linux", "s=" + strings.Repeat("a", 33)}, {"windows", "win-211-1 & secret"},
		{"windows", "win-1-2\"secret"}, {"other", ""},
	} {
		if _, err := PollRemote(ctx, tc.platform, tc.cursor, emit, unexpected); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("unsafe %s input: %v", tc.platform, err)
		}
	}
	for _, fail := range []bool{false, true} {
		query := func(context.Context, string) ([]byte, error) {
			if fail {
				return nil, errors.New("secret transport output")
			}
			return []byte(`{"__CURSOR":"s=1;secret"}`), nil
		}
		if _, err := PollRemote(ctx, "linux", "", emit, query); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("unexpected response to bad remote input: %v", err)
		}
	}
}
