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

func TestRemoteLogTailAndRead(t *testing.T) {
	for _, tc := range []struct {
		platform, kind, path, line, action string
	}{
		{"linux", "fail2ban", "/var/log/fail2ban.log", failPrefix + "Ban 192.0.2.7", "ban"},
		{"windows", "ipban", `C:\IPBan\logfile.txt`, ipPrefix + "Banning ip address: 192.0.2.7, reason: failed", "ban"},
		{"linux", "mqtt", "/var/log/mosquitto/mosquitto.log", mqttStamp + mqttLogin, "connect"},
		{"windows", "mqtt", `C:\ProgramData\SmartPSA\mosquitto.log`, mqttStamp + mqttLogin, "connect"},
		{"linux", "docker", "/var/log/smart-psa/docker.jsonl", `{"Type":"container","Action":"exec_start: secret","Actor":{"ID":"container-id","Attributes":{"name":"api"}},"time":1767225600}`, "exec_start"},
		{"windows", "keycloak", `C:\ProgramData\SmartPSA\keycloak.jsonl`, `{"time":1767225600000,"type":"LOGIN","userId":"reader","realmId":"test"}`, "login"},
		{"linux", "kubernetes", "/var/log/smart-psa/kubernetes.jsonl", kubeExec, "get"},
	} {
		t.Run(tc.platform+"-"+tc.kind, func(t *testing.T) {
			var reader RemoteLog
			var cursor string
			var events []event.Record
			history := strings.Repeat("secret\n", 100)
			file := history
			read := func() {
				t.Helper()
				more, err := reader.Poll(t.Context(), tc.platform, tc.kind, cursor, func(_ context.Context, cmd string) ([]byte, error) {
					if !strings.Contains(cmd, tc.path) || strings.Contains(cmd, "sudo") || strings.Contains(cmd, "secret") || strings.Contains(cmd, "%!") || cursor != "" && strings.Contains(cmd, cursor) {
						t.Fatal("unexpected remote command")
					}
					if (tc.platform == "windows") != strings.HasPrefix(cmd, "powershell.exe ") {
						t.Fatal("wrong platform")
					}
					pos := len(history)
					if cursor != "" {
						n, err := remoteLogOffset(tc.kind, cursor)
						if err != nil {
							t.Fatal(err)
						}
						pos = int(n)
					}
					return []byte(fmt.Sprintf("size %d\r\n%s", len(file), file[pos-256:])), nil
				}, func(next string, rec *event.Record) error {
					if next == cursor || next == "" || strings.Contains(next, "secret") {
						t.Fatal("invalid checkpoint")
					}
					cursor = next
					if rec != nil {
						events = append(events, *rec)
					}
					return nil
				})
				if more || err != nil {
					t.Fatalf("poll more=%t, err=%v", more, err)
				}
			}
			read()
			initial := cursor
			file += tc.line
			read()
			if len(events) != 0 || initial == "" || cursor != initial {
				t.Fatal("historical or incomplete line advanced the cursor")
			}
			file += "\r\n"
			read()
			read()
			if len(events) != 1 || events[0].Service != tc.kind || events[0].Action != tc.action || !appID.MatchString(events[0].ID) || strings.Contains(fmt.Sprint(events), "secret") {
				t.Fatal("wrong event or unexpected raw fields")
			}
			switch tc.kind {
			case "mqtt":
				file += mqttStamp + "Received" + mqttPacket + "\n"
				read()
				if len(events) != 2 || events[1].User != "reader" || events[1].IP != "192.0.2.7" {
					t.Fatal("MQTT session lost across polls")
				}
			case "kubernetes":
				file += strings.Replace(kubeExec, "ResponseStarted", "ResponseComplete", 1) + "\n"
				read()
				if len(events) != 1 {
					t.Fatal("duplicate response stage")
				}
			}
		})
	}
}

func TestRemoteLogValidation(t *testing.T) {
	var r RemoteLog
	noRead := func(context.Context, string) ([]byte, error) { t.Fatal("unexpected remote call"); return nil, nil }
	noEmit := func(string, *event.Record) error { t.Fatal("unexpected emit"); return nil }
	for _, kind := range []string{"ipban", "../secrets", "mqtt;whoami", "docker\n", ""} {
		if _, err := r.Poll(t.Context(), "linux", kind, "", noRead, noEmit); !errors.Is(err, ErrRemoteLogSource) {
			t.Error("unsafe source")
		}
	}
	for _, s := range []string{"mqtt:1:secret", "docker:-1", "1;echo bad", "1\n", "01", "-1", "+1", "9223372036854775808"} {
		cursor := "mqtt:" + s + ":" + strings.Repeat("0", 64)
		if _, err := r.Poll(t.Context(), "linux", "mqtt", cursor, noRead, noEmit); !errors.Is(err, ErrRemoteLogCursor) {
			t.Errorf("unsafe bookmark %q", s)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := r.Poll(ctx, "linux", "docker", "", noRead, noEmit); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		output        string
		failure, want error
	}{
		{"missing\n", nil, ErrRemoteLogMissing},
		{"", errors.New("secret"), ErrRemoteLogRead},
		{"secret\n", nil, ErrRemoteLogFormat},
		{"size 4\na", nil, ErrRemoteLogRead},
		{"size 7\nsecret\n", nil, ErrRemoteLogFormat},
		{"size 0\nsecret", nil, ErrRemoteLogRead},
	} {
		_, err := r.Poll(t.Context(), "linux", "docker", banCursor("docker", 0, nil), func(context.Context, string) ([]byte, error) {
			return []byte(tc.output), tc.failure
		}, noEmit)
		if !errors.Is(err, tc.want) || strings.Contains(err.Error(), "secret") {
			t.Fatalf("unexpected error %v", err)
		}
	}
}

func TestRemoteLogRotationAndRetry(t *testing.T) {
	var r RemoteLog
	old := "earlier\n"
	newFile := failPrefix + "Ban 192.0.2.8\n"
	archive := old + failPrefix + "Ban 192.0.2.7\n"
	cursor := banCursor("fail2ban", 0, []byte(old))
	var records []event.Record
	failure := errors.New("delivery failed")
	poll := func() (bool, error) {
		return r.Poll(t.Context(), "linux", "fail2ban", cursor, func(_ context.Context, cmd string) ([]byte, error) {
			file := newFile
			if strings.Contains(cmd, "/var/log/fail2ban.log.1") {
				if archive == "" {
					return []byte("missing\n"), nil
				}
				file = archive
			}
			return []byte(fmt.Sprintf("size %d\n%s", len(file), file)), nil
		}, func(next string, e *event.Record) error {
			if e != nil {
				records = append(records, *e)
				if len(records) == 1 {
					return failure
				}
			}
			cursor = next
			return nil
		})
	}
	if _, err := poll(); !errors.Is(err, failure) {
		t.Fatal("delivery error lost")
	}
	if more, err := poll(); !more || err != nil || len(records) != 2 || records[0].ID != records[1].ID || records[1].IP != "192.0.2.7" {
		t.Fatalf("archive retry failed %v", err)
	}
	if more, err := poll(); more || err != nil || len(records) != 3 || records[2].IP != "192.0.2.8" {
		t.Fatalf("rotation failed %v", err)
	}
	newFile, archive = "", ""
	if _, err := poll(); !errors.Is(err, ErrRemoteLogGap) {
		t.Fatal("missed rotation with no archive")
	}
}
