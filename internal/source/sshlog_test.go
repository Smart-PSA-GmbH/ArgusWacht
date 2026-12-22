// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/event"
)

const sshCursor = "s=6c9c326dc4ae4f0e951851a914001993;i=19;b=117e54db6266452d9a8ffae0c840dd24;m=a4;t=62a99ba60c240;x=01"
const sshFixture = `{"__CURSOR":"` + sshCursor + `","__REALTIME_TIMESTAMP":"1735689600123456","_UID":"0","_COMM":"sshd-session","MESSAGE":"Accepted publickey for service from ::ffff:192.0.2.3 port 39518 ssh2: ED25519 SHA256:key-material"}`

func TestSSHLogin(t *testing.T) {
	var entry journalEntry
	if err := json.Unmarshal([]byte(sshFixture), &entry); err != nil {
		t.Fatal(err)
	}
	got := entry.login()
	if got == nil || got.User != "service" || got.Service != "ssh" || got.IP != "192.0.2.3" || !got.Success ||
		got.Time.Format(time.RFC3339Nano) != "2025-01-01T00:00:00.123456Z" {
		t.Fatalf("unexpected login %+v", got)
	}
	if len(got.ID) != 64 || got.ID != entry.login().ID {
		t.Fatal("expected a stable, opaque ID")
	}
	entry.Cursor += "1"
	if got.ID == entry.login().ID {
		t.Fatal("different journal entries must have distinct IDs")
	}
	entry.Command = "sshd-auth"
	entry.Message = json.RawMessage(`"Failed password for invalid user intern from 2001:0db8::4 port 52203 ssh2 [preauth]"`)
	got = entry.login()
	if got == nil || got.Success || got.IP != "2001:db8::4" || got.User != "intern" {
		t.Fatalf("unexpected failed login %+v", got)
	}
	entry.Command = "sshd"
	entry.Message = json.RawMessage(`"Accepted keyboard-interactive/pam for ops team from 192.0.2.21 port 54321 ssh2"`)
	if got := entry.login(); got == nil || !got.Success || got.User != "ops team" {
		t.Fatalf("unexpected PAM login %+v", got)
	}
}

func TestSSHIgnore(t *testing.T) {
	for _, raw := range []string{
		strings.Replace(sshFixture, `"0"`, `"1000"`, 1),
		strings.Replace(sshFixture, `"sshd-session"`, `"logger","SYSLOG_IDENTIFIER":"sshd"`, 1),
		strings.Replace(sshFixture, "Accepted", "Partial", 1),
		strings.Replace(sshFixture, "Accepted", "Invalid user Accepted", 1),
		strings.Replace(sshFixture, "::ffff:192.0.2.3", "bad-address", 1),
		strings.Replace(sshFixture, "1735689600123456", "bad-time", 1),
		`{"_UID":"0","_COMM":"sshd","MESSAGE":[251,254]}`,
	} {
		var entry journalEntry
		if err := json.Unmarshal([]byte(raw), &entry); err != nil {
			t.Fatal(err)
		}
		if login := entry.login(); login != nil {
			t.Errorf("unexpected login %+v", login)
		}
	}
}

func TestWatchLinuxBookmark(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("journalctl fixture requires /bin/sh")
	}
	// The initial bookmark points to an old login. The stream repeats it,
	// then pages through unrelated lines and a new login. No real journal is read.
	script := `#!/bin/sh
case "$*" in
  *--output-fields=_UID*--lines=1*) echo '{"__CURSOR":"a"}' ;;
  *--cursor=a*--lines=128*)
    echo '` + strings.Replace(sshFixture, sshCursor, "a", 1) + `'
    i=1
    while [ "$i" -le 127 ]; do
      echo '{"__CURSOR":"b'$i'","MESSAGE":"Connection closed"}'
      i=$((i + 1))
    done ;;
  *--cursor=b127*--lines=128*)
    echo '{"__CURSOR":"b127"}'
    echo '` + sshFixture + `'
    echo '{"__CURSOR":"unreachable"}' ;;
  *) exit 1 ;;
esac
`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "journalctl"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	for _, start := range []string{"", "a", "missing"} {
		var calls []string
		var skipped int
		stop := errors.New("stop")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := WatchLinux(ctx, start, func(cursor string, login *event.Record) error {
			if login != nil {
				calls = append(calls, login.User)
				return stop
			}
			if strings.HasPrefix(cursor, "b") {
				skipped++
			} else {
				calls = append(calls, cursor)
			}
			return nil
		})
		cancel()
		if start == "missing" {
			if err == nil || len(calls) != 0 || !strings.Contains(err.Error(), "Protokolllücke") {
				t.Fatalf("expected gap without callbacks, got %v %v", err, calls)
			}
			continue
		}
		want := "service"
		if start == "" {
			want = "a," + want
		}
		if !errors.Is(err, stop) || strings.Join(calls, ",") != want || skipped != 127 {
			t.Fatalf("start %q: got %v %v, skipped %d", start, calls, err, skipped)
		}
	}
}
