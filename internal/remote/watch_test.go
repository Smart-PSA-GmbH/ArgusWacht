// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package remote

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/event"
)

// Simulate an inclusive journalctl or wevtutil page, including the saved record.
func watchPage(platform string, first, last int) []byte {
	var rows strings.Builder
	for i := first; i <= last; i++ {
		if platform == "linux" {
			fmt.Fprintf(&rows, `{"__CURSOR":"s=%d","__REALTIME_TIMESTAMP":"1767225600000000","_UID":"0","_COMM":"sshd","MESSAGE":"Accepted publickey for acct%d from 192.0.2.3 port 1234 ssh2"}`+"\n", i, i)
		} else {
			fmt.Fprintf(&rows, `<Event><System><Provider Name="Microsoft-Windows-Security-Auditing"/><EventID>4624</EventID><EventRecordID>%d</EventRecordID><TimeCreated SystemTime="2026-01-01T00:00:00Z"/><Channel>Security</Channel></System><EventData><Data Name="LogonType">10</Data><Data Name="TargetUserName">acct%d</Data><Data Name="IpAddress">192.0.2.3</Data></EventData></Event>`, i, i)
		}
	}
	if platform == "linux" {
		return []byte(rows.String())
	}
	var raw []byte
	for _, u := range utf16.Encode([]rune("\uFEFF<Events>" + rows.String() + "</Events>")) {
		raw = binary.LittleEndian.AppendUint16(raw, u)
	}
	return raw
}

func TestFollowCheckpoint(t *testing.T) {
	for _, platform := range []string{"linux", "windows"} {
		t.Run(platform, func(t *testing.T) {
			target := control.Target{Name: "server", Platform: platform}
			path := filepath.Join(t.TempDir(), "state", "bookmark")
			failure := errors.New("receiver unavailable")
			var seen []string
			var failedID string
			for _, step := range []struct {
				from, last, saved int
				fail              bool
				want              []string
			}{
				{0, 1, 1, false, nil},
				{1, 3, 2, true, []string{"acct2", "acct3"}},
				{2, 3, 3, false, []string{"acct2", "acct3", "acct3"}},
				{3, 3, 3, false, []string{"acct2", "acct3", "acct3"}},
			} {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				execute := func(_ context.Context, cmd string) ([]byte, error) {
					if platform == "linux" {
						if step.from != 0 && !strings.Contains(cmd, fmt.Sprintf("--cursor='s=%d'", step.from)) {
							t.Fatalf("wrong journal offset: %q", cmd)
						}
						if strings.Contains(cmd, "--output-fields=_UID ") {
							id := max(1, step.from)
							return watchPage(platform, id, id), nil
						}
					} else if strings.Contains(cmd, "/rd:true") {
						return watchPage(platform, step.last, step.last), nil
					} else if !strings.Contains(cmd, fmt.Sprintf("EventRecordID=%d ", step.from)) {
						t.Fatalf("wrong Security query: %q", cmd)
					}
					return watchPage(platform, step.from, step.last), nil
				}
				process := func(_ context.Context, host string, e event.Record) error {
					if host != target.Name || !e.Success || e.IP != "192.0.2.3" || e.ID == "" {
						t.Fatalf("bad event %s %+v", host, e)
					}
					seen = append(seen, e.User)
					if step.fail && e.User == "acct3" {
						failedID = e.ID
						return failure
					}
					if e.User == "acct3" && failedID != e.ID {
						t.Fatal("retry changed event ID")
					}
					return nil
				}
				var contacts []string
				err := follow(ctx, target, path, process, func(name string) { contacts = append(contacts, name); cancel() }, execute)
				cancel()
				if step.fail {
					if !errors.Is(err, failure) || len(contacts) != 0 {
						t.Fatalf("failed delivery: %v, %v", err, contacts)
					}
				} else if !errors.Is(err, context.Canceled) || !slices.Equal(contacts, []string{target.Name}) {
					t.Fatalf("contact or cancellation: %v, %v", err, contacts)
				}
				want := fmt.Sprintf("s=%d", step.saved)
				if platform == "windows" {
					want = fmt.Sprintf("win-%d-1767225600000000000", step.saved)
				}
				got, err := os.ReadFile(path)
				if err != nil || string(got) != want || !slices.Equal(seen, step.want) {
					t.Fatalf("from %d: stored %q (%v), records %v", step.from, got, err, seen)
				}
			}
		})
	}
}

func TestFollowInvalidStateAndInterruptedRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cursor")
	target := control.Target{Name: "server", Platform: "linux"}
	for _, state := range []string{"", strings.Repeat("x", 4097), "bad secret", "s=1"} {
		if err := os.WriteFile(path, []byte(state), 0600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		err := follow(ctx, target, path, func(context.Context, string, event.Record) error {
			t.Fatal("event accepted after cancellation")
			return nil
		}, func(string) { t.Fatal("unexpected contact") }, func(context.Context, string) ([]byte, error) {
			if state != "s=1" {
				t.Fatal("executed query despite invalid state")
			}
			cancel()
			return watchPage("linux", 1, 1), nil
		})
		cancel()
		if err == nil || strings.Contains(err.Error(), "secret") || (state == "s=1") != errors.Is(err, context.Canceled) {
			t.Fatalf("unexpected error: %v", err)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != state {
			t.Fatal("checkpoint changed")
		}
	}
}

// Replay one native page through the same reader as the SSH worker.
func follow(ctx context.Context, t control.Target, path string, process func(context.Context, string, event.Record) error, contact func(string), execute executeCommand) error {
	r := inputReader{path: path, in: control.SSHInput{Kind: "native"}}
	if _, err := r.poll(ctx, t, execute, process, func() bool { return true }); err != nil {
		return err
	}
	contact(t.Name)
	return ctx.Err()
}
