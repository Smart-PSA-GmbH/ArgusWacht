// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/event"
)

const (
	webOK         = `192.0.2.3 - private-account [22/Dec/2026:10:20:30 +0100] "GET /private-name?key=private-value HTTP/1.1" 200 89`
	web403        = `::ffff:192.0.2.7 - - [22/Dec/2026:10:20:30 +0100] "GET / HTTP/2.0" 403 - "private-referrer" "private-agent" "198.51.100.99"`
	nginxShutdown = `2026/12/22 10:20:30 [notice] 333#333: signal 15 (SIGTERM) received from 1, exiting`
	apacheStartup = `[Tue Dec 22 10:20:31.123456 2026] [mpm_event:notice] [pid 123:tid 456] AH00489: Apache/2.4.61 (Debian) configured -- resuming normal operations`
)

func TestWebAccessMetadataOnly(t *testing.T) {
	for _, tc := range []struct{ line, action, ip string }{
		{webOK + " " + `"https://private-url/.git/" "private-cookie" "site=fake"`, "web_request", ""},
		{web403, "web_denied", "192.0.2.7"},
		{strings.Replace(web403, "403", "401", 1), "web_denied", "192.0.2.7"},
		{strings.Replace(web403, "403", "404", 1), "web_missing", "192.0.2.7"},
		{strings.Replace(web403, "403", "429", 1), "web_rate_limited", "192.0.2.7"},
		{strings.Replace(web403, "403", "502", 1), "web_server_error", ""},
		{strings.Replace(web403, "::ffff:192.0.2.7", "2001:0db8::1", 1), "web_denied", "2001:db8::1"},
		{strings.Replace(web403, "::ffff:192.0.2.7", "fe80::1%private", 1), "web_request", ""},
		{strings.Replace(web403, "::ffff:192.0.2.7", "-", 1), "web_request", ""},
		{strings.Replace(webOK, "private-name", "%2eenv", 1), "web_sensitive", "192.0.2.3"},
		{strings.Replace(webOK, "private-value", "%3Cscript%3E", 1), "web_injection", "192.0.2.3"},
		{strings.Replace(webOK, "private-name", "union%20select", 1), "web_injection", "192.0.2.3"},
		{strings.Replace(web403, "GET / HTTP/2.0", `GET /\" 200 0 HTTP/2.0`, 1), "web_denied", "192.0.2.7"},
	} {
		for _, kind := range []string{"nginx", "apache"} {
			e, ok := webAccess(kind, []byte("site=portal "+tc.line))
			if !ok || !e.ValidWeb() || e.Service != kind || e.Scope != "portal" || e.Action != tc.action || e.IP != tc.ip || e.Time.Format(time.RFC3339) != "2026-12-22T09:20:30Z" {
				t.Fatalf("unexpected %s record for %s: %+v", kind, tc.action, e)
			}
			raw, err := json.Marshal(e)
			if err != nil || strings.Contains(string(raw), "private") || strings.Contains(string(raw), "198.51.100.99") {
				t.Fatal("stored request data or non-authoritative IP")
			}
		}
	}
	for _, line := range []string{"site=bad.name " + webOK, "site=bad/name " + webOK, "private-host " + webOK, strings.Replace(webOK, "Dec", "xxx", 1), webOK[:40], "invalid"} {
		if _, ok := webAccess("nginx", []byte(line)); ok {
			t.Error("accepted invalid format")
		}
	}
}

func TestWebErrorsOnlyTrustedNotices(t *testing.T) {
	for _, tc := range []struct{ kind, line, action string }{
		{"nginx", nginxShutdown, "web_stopped"},
		{"nginx", `2026/12/22 10:20:30 [notice] 333#334: console closing, exiting`, "web_stopped"},
		{"nginx", `2026/12/22 10:20:30 [notice] 333#333: start worker processes`, "web_started"},
		{"nginx", `2026/12/22 10:20:30 [error] 333#333: *5 upstream timed out (110: timeout), client: 192.0.2.3, request: "GET /private HTTP/1.1"`, "web_server_error"},
		{"nginx", `2026/12/22 10:20:30 [crit] 333#333: private`, "web_server_error"},
		{"apache", apacheStartup, "web_started"},
		{"apache", `[Tue Dec 22 10:20:31.123456 2026] [mpm_winnt:notice] [pid 123:tid 456] AH00455: Apache/2.4.61 (Win64) configured -- resuming normal operations`, "web_started"},
		{"apache", `[Tue Dec 22 10:20:31.123456 2026] [mpm_winnt:notice] [pid 123:tid 456] AH00422: Parent: Received shutdown signal -- Shutting down the server.`, "web_stopped"},
		{"apache", `[Tue Dec 22 10:20:31 2026] [mpm_prefork:notice] [pid 123] AH00169: caught SIGTERM, shutting down`, "web_stopped"},
		{"apache", `[Tue Dec 22 10:20:31.123456 2026] [proxy_http:error] [pid 123:tid 456] [client 192.0.2.3:123] private`, "web_server_error"},
		{"apache", `[Tue Dec 22 10:20:31 2026] [core:crit] [pid 123] private`, "web_server_error"},
	} {
		e := webError(tc.kind, []byte(tc.line))
		if e == nil || !e.ValidWeb() || e.Action != tc.action || e.Service != tc.kind || e.Scope != "" || e.Time.Local().Hour() != 10 {
			t.Fatalf("unexpected %s record: %+v", tc.action, e)
		}
	}
	for _, line := range []string{
		"noise " + nginxShutdown, nginxShutdown + " extra",
		`2026/12/22 10:20:30 [notice] 333#334: exiting`,
		`2026/12/22 10:20:30 [error] 333#333: *1 invalid request: ` + nginxShutdown,
		`[Tue Dec 22 10:20:31 2026] [mpm_event:notice] [pid 123] [client 192.0.2.3:123] AH00491: caught SIGTERM, shutting down`,
		strings.Replace(apacheStartup, "mpm_event", "app", 1),
		apacheStartup + " extra", webOK,
	} {
		for _, kind := range []string{"nginx", "apache"} {
			if webError(kind, []byte(line)) != nil {
				t.Errorf("unexpected lifecycle event for %s", kind)
			}
		}
	}
}

func TestWebSSHFilesAndPrivacy(t *testing.T) {
	for _, tc := range []struct{ platform, kind, base, notice string }{
		{"linux", "nginx", "/var/log/nginx/", nginxShutdown},
		{"linux", "apache", "/var/log/apache2/", apacheStartup},
		{"windows", "nginx", `C:\ProgramData\SmartPSA\nginx\`, nginxShutdown},
		{"windows", "apache", `C:\ProgramData\SmartPSA\apache\`, apacheStartup},
	} {
		t.Run(tc.platform+"-"+tc.kind, func(t *testing.T) {
			accessPath, errorPath := tc.base+"access.log", tc.base+"error.log"
			if LocalServicePath(tc.platform, tc.kind) != accessPath || WebErrorPath(tc.platform, tc.kind) != errorPath {
				t.Fatal("unexpected file allowlist")
			}
			var r RemoteLog
			var cursor string
			var events []event.Record
			access := webOK + "\r\n"
			notices := tc.notice + "\r\n"
			missing := true
			run := func() error {
				more, err := r.Poll(t.Context(), tc.platform, tc.kind, cursor, func(_ context.Context, cmd string) ([]byte, error) {
					if strings.Contains(cmd, "private") || strings.Contains(cmd, "sudo") || strings.Contains(cmd, "%!") || (tc.platform == "windows") != strings.HasPrefix(cmd, "powershell.exe ") {
						t.Fatal("unsafe or malformed command")
					}
					switch {
					case strings.Contains(cmd, accessPath+"'"):
						return []byte(fmt.Sprintf("size %d\r\n%s", len(access), access)), nil
					case strings.Contains(cmd, errorPath+"'"):
						if missing {
							return []byte("missing\n"), nil
						}
						return []byte(fmt.Sprintf("size %d\r\n%s", len(notices), notices)), nil
					default:
						t.Fatal("unexpected path")
						return nil, nil
					}
				}, func(next string, rec *event.Record) error {
					if next == "" || strings.Contains(next, "private") || strings.Contains(next, "192.0.2.") {
						t.Fatal("raw checkpoint")
					}
					cursor = next
					if rec != nil {
						events = append(events, *rec)
					}
					return nil
				})
				if more {
					t.Fatal("unexpected backlog")
				}
				return err
			}
			if err := run(); !errors.Is(err, ErrRemoteLogMissing) || !errors.Is(err, ErrWebErrorLog) || cursor != "" {
				t.Fatalf("missing error log ignored: %v", err)
			}
			missing = false
			if err := run(); err != nil || cursor == "" || len(events) != 0 {
				t.Fatal("failed to book both EOF positions", err)
			}
			checkpoint := cursor
			access += web403
			notices += tc.notice
			if err := run(); err != nil || cursor != checkpoint || len(events) != 0 {
				t.Fatal("processed incomplete lines", err)
			}
			access += "\r\n"
			notices += "\r\n"
			if err := run(); err != nil || len(events) != 3 {
				t.Fatalf("expected 3 records, got %d: %v", len(events), err)
			}
			if events[0].Action != "web_request" || events[1].Action != "web_denied" || events[2].IP != "" {
				t.Fatal("incorrect fields")
			}
			for _, e := range events {
				if !e.ValidWeb() || !appID.MatchString(e.ID) || strings.Contains(e.ID, "192.0.2.") || strings.Contains(e.ID, "private") {
					t.Fatal("invalid record or unsafe ID")
				}
			}
		})
	}
}

func TestWebInvalidBookmarksAreLocalErrors(t *testing.T) {
	noRead := func(context.Context, string) ([]byte, error) { t.Fatal("unexpected remote read"); return nil, nil }
	noEmit := func(string, *event.Record) error { t.Fatal("unexpected event"); return nil }
	a, b := banCursor("nginx", 0, nil), banCursor("nginx-error", 0, nil)
	var r RemoteLog
	for _, s := range []string{"x", a + "|", a + "|" + a, b + "|" + a, a + "|" + b + "~1:2:bad", a + "|" + b + "~65537:0:" + strings.Repeat("0", 64), a + "|" + b + ";echo", a + "|" + b + "|" + a} {
		if _, err := r.Poll(t.Context(), "linux", "nginx", s, noRead, noEmit); !errors.Is(err, ErrRemoteLogCursor) {
			t.Fatal("unsafe cursor", err)
		}
	}
	if WebErrorPath("windows", "nginx-error") != "" || WebErrorPath("linux", "docker") != "" || WebErrorPath("os", "apache") != "" || RemoteLogPath("linux", "apache-error") != "" {
		t.Fatal("unexpected addressable subsource")
	}
}

func writeWebFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestWebLocalGroupingAndRetryWhileGrowing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "access.log")
	writeWebFile(t, path, "")
	writeWebFile(t, filepath.Join(dir, "error.log"), "")
	var cursor string
	var records []event.Record
	var failed event.Record
	interrupted := errors.New("retry")
	read := func(reject bool) (bool, error) {
		var reader RemoteLog
		return reader.pollLocal(t.Context(), "apache", path, cursor, func(next string, e *event.Record) error {
			if e != nil {
				if reject && e.Action == "web_denied" {
					failed = *e
					return interrupted
				}
				records = append(records, *e)
			}
			cursor = next
			return nil
		})
	}
	if more, err := read(false); more || err != nil {
		t.Fatal(err)
	}
	body := strings.Repeat("site=alpha "+webOK+"\nsite=beta "+webOK+"\nsite=alpha "+web403+"\n", 50)
	body += "site=alpha " + strings.Replace(webOK, "10:20:30", "10:20:42", 1) + "\n"
	body += "site=alpha " + strings.Replace(webOK, "10:20", "10:21", 1) + "\n"
	writeWebFile(t, path, body)
	if _, err := read(true); !errors.Is(err, interrupted) || failed.Count != 50 || len(records) != 2 {
		t.Fatal("missing signal or interrupted checkpoint", err)
	}
	writeWebFile(t, path, body+"site=alpha "+web403+"\n")
	if more, err := read(false); !more || err != nil || len(records) != 4 || records[2] != failed {
		t.Fatalf("unstable retry, %v, %v", more, err)
	}
	if records[0].Scope != "alpha" || records[0].Count != 101 || records[0].Time.Second() != 42 || records[1].Scope != "beta" || records[1].Count != 50 || records[3].Count != 1 {
		t.Fatal("mixed sites, minutes or counts")
	}
	if more, err := read(false); more || err != nil || len(records) != 6 || records[4].Count != 1 || records[5].ID == failed.ID {
		t.Fatal("lost appended records", err)
	}
	if _, err := read(false); err != nil || len(records) != 6 {
		t.Fatal("duplicate records", err)
	}
}

func TestWebLogRotationAndMalformedInput(t *testing.T) {
	dir := t.TempDir()
	access, errPath := filepath.Join(dir, "access.log"), filepath.Join(dir, "error.log")
	writeWebFile(t, access, "old\n")
	writeWebFile(t, errPath, "old\n")
	var cursor string
	var events []event.Record
	read := func() (bool, error) {
		var reader RemoteLog
		return reader.pollLocal(t.Context(), "nginx", access, cursor, func(next string, e *event.Record) error {
			if e != nil {
				events = append(events, *e)
			}
			cursor = next
			return nil
		})
	}
	if more, err := read(); more || err != nil {
		t.Fatal(err)
	}
	writeWebFile(t, access+".1", "old\nmalformed\n"+webOK+"\n")
	writeWebFile(t, access, web403+"\n")
	writeWebFile(t, errPath, "old\n"+nginxShutdown+"\n")
	if more, err := read(); !more || err != nil || len(events) != 2 || events[1].Action != "web_stopped" {
		t.Fatal("rotation or independent error position failed", err)
	}
	if more, err := read(); more || err != nil || len(events) != 4 || events[3].Action != "web_denied" {
		t.Fatal("missing current log", err)
	}
	writeWebFile(t, access, "")
	if _, err := read(); !errors.Is(err, ErrRemoteLogGap) {
		t.Fatal("missing gap", err)
	}
}

func TestWebInterruptedFirstPageRotation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "access.log")
	writeWebFile(t, path, "")
	writeWebFile(t, filepath.Join(dir, "error.log"), "")
	var cursor string
	var records []event.Record
	failure := errors.New("unavailable")
	read := func(reject bool) (bool, error) {
		var reader RemoteLog
		return reader.pollLocal(t.Context(), "apache", path, cursor, func(next string, e *event.Record) error {
			if e != nil {
				records = append(records, *e)
				if reject {
					return failure
				}
			}
			cursor = next
			return nil
		})
	}
	if _, err := read(false); err != nil {
		t.Fatal(err)
	}
	writeWebFile(t, path, web403+"\n")
	if _, err := read(true); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if err := os.Rename(path, path+".1"); err != nil {
		t.Fatal(err)
	}
	writeWebFile(t, path, webOK+"\n")
	if more, err := read(false); !more || err != nil || len(records) != 3 || records[1] != records[0] || records[2].Action != "web_denied" {
		t.Fatal("failed to retry pending archived page", err)
	}
	if more, err := read(false); more || err != nil || len(records) != 4 || records[3].Action != "web_request" || records[3].ID == records[0].ID {
		t.Fatal("new file missing after pending page recovered", err)
	}
}

func TestWebRawPageClearedBeforeDelivery(t *testing.T) {
	raw := []byte(web403 + "\n")
	first := banCursor("nginx", 0, nil) + "|" + banCursor("nginx-error", 0, nil)
	delivered := 0
	_, err := pollWeb(t.Context(), "nginx", first, func(_ string, errorLog, _ bool) (banPage, bool, error) {
		if errorLog {
			return banPage{}, false, nil
		}
		return banPage{data: raw}, false, nil
	}, func(_ string, e *event.Record) error {
		if strings.Contains(string(raw), "private") {
			t.Fatal("retained raw data during delivery")
		}
		if e != nil {
			delivered++
		}
		return nil
	})
	if err != nil || delivered != 2 {
		t.Fatal("missing records", err)
	}
}

func TestWebFormatErrorRecovery(t *testing.T) {
	for _, malformed := range []string{"private request data\n", strings.Repeat("x", banPageSize+1) + "\n"} {
		dir := t.TempDir()
		path, errPath := filepath.Join(dir, "access.log"), filepath.Join(dir, "error.log")
		writeWebFile(t, path, "")
		writeWebFile(t, errPath, "")
		var cursor string
		var actions []string
		read := func() error {
			var reader RemoteLog
			_, err := reader.pollLocal(t.Context(), "nginx", path, cursor, func(next string, e *event.Record) error {
				if e != nil {
					actions = append(actions, e.Action)
				}
				cursor = next
				return nil
			})
			return err
		}
		if err := read(); err != nil {
			t.Fatal(err)
		}
		writeWebFile(t, path, malformed)
		writeWebFile(t, errPath, nginxShutdown+"\n")
		if err := read(); !errors.Is(err, ErrRemoteLogFormat) || strings.Contains(err.Error(), "private") || strings.Contains(cursor, "private") || len(actions) != 1 || actions[0] != "web_stopped" {
			t.Fatal("wrong format handling or blocked other file", err)
		}
		writeWebFile(t, path, malformed+web403+"\n")
		if err := read(); err != nil || len(actions) != 3 || actions[2] != "web_denied" {
			t.Fatal("failed to resume valid records", err)
		}
	}
}

func TestWebPageBounds(t *testing.T) {
	var lines strings.Builder
	for i := 1; i <= 200; i++ {
		line := strings.Replace(web403, "::ffff:192.0.2.7", fmt.Sprintf("192.0.2.%d", i), 1)
		fmt.Fprintln(&lines, line)
	}
	p := banPage{data: []byte(lines.String())}
	recs, n, err := webGroups(t.Context(), "nginx", p, len(p.data), false)
	if err != nil || n >= len(p.data) || len(recs) > webGroupLimit || len(recs) < 2 || recs[0].Count != len(recs)-1 {
		t.Fatal("unbounded groups", err)
	}
}

func BenchmarkWebAccessPage(b *testing.B) {
	data := []byte(strings.Repeat(webOK+"\n", 500))
	p := banPage{data: data}
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		recs, _, err := webGroups(b.Context(), "nginx", p, len(data), false)
		if err != nil || len(recs) != 1 || recs[0].Count != 500 {
			b.Fatal("unexpected aggregation")
		}
	}
}
