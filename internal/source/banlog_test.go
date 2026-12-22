// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/event"
)

const failPrefix = "2026-03-01 09:14:30,765 fail2ban.actions        [13801]: NOTICE  [sshd] "
const ipPrefix = "2026-03-01 09:14:30.7651|WARN|IPBan|"

func TestBanLines(t *testing.T) {
	for _, tc := range []struct{ kind, line, action, scope, ip string }{
		{"fail2ban", failPrefix + "Ban 192.0.2.7", "ban", "sshd", "192.0.2.7"},
		{"fail2ban", failPrefix + "Unban 2001:0db8::4", "unban", "sshd", "2001:db8::4"},
		{"fail2ban", strings.Replace(failPrefix, "sshd", "unsafe jail", 1) + "Ban 192.0.2.1", "ban", "", "192.0.2.1"},
		{"ipban", ipPrefix + "Banning ip address: ::ffff:192.0.2.5, user name: secret, count: 5\r", "ban", "", "192.0.2.5"},
		{"ipban", ipPrefix + "Un-banning ip address 192.0.2.7, ban expired", "unban", "", "192.0.2.7"},
		{"ipban", strings.Replace(ipPrefix, "IPBan", "DigitalRuby.IPBanCore.Logger", 1) + "Un-banning whitelisted ip address 192.0.2.2, reason: allowed", "unban", "", "192.0.2.2"},
	} {
		got := parseBan(tc.kind, tc.line, "id")
		nanos := 765000000
		if tc.kind == "ipban" {
			nanos = 765100000
		}
		want := event.Record{ID: "id", Time: time.Date(2026, 3, 1, 9, 14, 30, nanos, time.Local).UTC(),
			Service: tc.kind, Action: tc.action, Scope: tc.scope, IP: tc.ip, Success: true}
		if got == nil || *got != want {
			t.Errorf("got %+v, want %+v", got, want)
		}
	}
	for _, line := range []string{
		failPrefix + "Restore Ban 192.0.2.2", failPrefix + "192.0.2.1 already banned", failPrefix + "Ban 192.0.2.0/24",
		failPrefix + "Ban 999.0.2.9", ipPrefix + "Login failure: 192.0.2.4, RDP, 5", ipPrefix + "Not unbanning blacklisted ip 192.0.2.1",
		ipPrefix + "Login failure: " + ipPrefix + "Banning ip address: 192.0.2.1",
	} {
		if parseBan("ipban", line, "id") != nil || parseBan("fail2ban", line, "id") != nil {
			t.Error("unrelated line interpreted as ban")
		}
	}
}

func TestBanLogResumeAndRotate(t *testing.T) {
	for _, tc := range []struct{ kind, file, archive, line string }{
		{"fail2ban", "fail2ban.log", "fail2ban.log.1", failPrefix + "Ban 192.0.2.7\n"},
		{"ipban", "logfile.txt", "logfile12.txt", ipPrefix + "Banning ip address: 192.0.2.7, user name: secret\r\n"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			dir := t.TempDir()
			path := filepath.Join(dir, tc.file)
			write := func(name, data string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			watch := BanLog(tc.kind, path)
			stop := errors.New("stop")
			var cursor string
			var ids []string
			read := func(limit int) error {
				return watch(ctx, cursor, func(next string, e *event.Record) error {
					cursor = next
					if e != nil {
						ids = append(ids, e.ID)
					}
					if len(ids) >= limit {
						return stop
					}
					return nil
				})
			}
			write(tc.file, tc.line)
			if read(0) != stop || len(ids) != 0 || cursor == "" || strings.Contains(cursor, "secret") {
				t.Fatal("expected only an initial bookmark")
			}
			write(tc.archive, tc.line+tc.line)
			write(tc.file, "new file\n"+tc.line)
			if err := read(2); err != stop || len(ids) != 2 || ids[0] == ids[1] {
				t.Fatalf("rotation: got %v, %v", ids, err)
			}
			write(tc.file, "short\n")
			if err := read(3); !errors.Is(err, errBanGap) {
				t.Fatalf("missing truncation error: %v", err)
			}
		})
	}
}
