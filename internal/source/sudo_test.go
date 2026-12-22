// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"encoding/json"
	"strings"
	"testing"
)

const sampleBootID = "0123456789abcdef0123456789abcdef"

func journalSample(command, message string) journalEntry {
	raw, _ := json.Marshal(message)
	return journalEntry{Cursor: "s=5", Micros: "1735689600123456", UID: "0", Command: command,
		Executable: "/usr/bin/sudo", BootID: sampleBootID, AuditSession: "42", SystemdSession: "c7", PID: "120", Message: raw}
}

func TestSSHLoginMetadata(t *testing.T) {
	const prefix = "Accepted publickey for ops from 192.0.2.1 port 41000 ssh2: ED25519 "
	fp := "SHA256:" + strings.Repeat("A", 43)
	entry := journalSample("sshd-session", prefix+fp+" private-comment")
	got := entry.login()
	if got == nil || !got.Success || got.User != "ops" || got.Action != "" || got.SSHKey != fp || got.Session != sampleBootID+":a:42" || got.SSHProcess != sampleBootID+":120" {
		t.Fatal(got)
	}
	for _, suffix := range []string{"SHA256:short", fp + "=", fp + "x", fp[:len(fp)-1] + "B", "MD5:abc"} {
		if login := journalSample("sshd", prefix+suffix).login(); login == nil || login.SSHKey != "" {
			t.Fatal("invalid fingerprint accepted")
		}
	}
	entry = journalSample("sshd", strings.Replace(prefix, "publickey", "password", 1)+fp)
	entry.AuditSession = "4294967295"
	if login := entry.login(); login == nil || login.SSHKey != "" || login.Session != sampleBootID+":s:c7" {
		t.Fatal(login)
	}
	entry.BootID = "broken"
	if login := entry.login(); login == nil || login.Session != "" || login.SSHProcess != "" {
		t.Fatal(login)
	}
	entry = journalSample("sshd-auth", strings.Replace(prefix, "Accepted", "Failed", 1)+fp)
	if login := entry.login(); login == nil || login.Success || login.SSHKey != "" || login.Session != "" || login.SSHProcess != "" {
		t.Fatal(login)
	}
}

func TestSSHSessionMetadata(t *testing.T) {
	for _, tc := range []struct{ message, action string }{
		{"opened for user ops(uid=1001) by (uid=0)", "ssh_session"},
		{"opened for user ops by (uid=0)", "ssh_session"},
		{"closed for user ops", "ssh_closed"},
	} {
		entry := journalSample("sshd", "pam_unix(sshd:session): session "+tc.message)
		r := entry.login()
		if r == nil || !r.Success || r.Service != "ssh" || r.Action != tc.action || r.User != "ops" || r.IP != "" || r.Session != sampleBootID+":a:42" || r.SSHProcess != sampleBootID+":120" {
			t.Fatal(r)
		}
		entry.UID = "1000"
		if entry.login() != nil {
			t.Fatal("unprivileged sshd session accepted")
		}
		entry.UID = "0"
		entry.AuditSession, entry.SystemdSession = "-1", "unsafe/session"
		if entry.login() != nil {
			t.Fatal("missing session accepted")
		}
	}
}

func TestSudoSummaries(t *testing.T) {
	for _, tc := range []struct {
		msg   string
		count int
	}{
		{"1 incorrect password attempt", 1},
		{"3 incorrect password attempts", 3},
		{"100 incorrect password attempts", 100},
	} {
		entry := journalSample("sudo", "    ops : "+tc.msg+" ; TTY=pts/2 ; PWD=/private-dir ; USER=root ; COMMAND=/private-command --private-secret")
		entry.UID = "1001"
		r := entry.login()
		if r == nil || r.Success || r.Action != "sudo_failure" || r.Service != "ssh" || r.SudoFailures != tc.count || r.User != "ops" || r.Session != sampleBootID+":a:42" || r.IP != "" || r.SSHProcess != "" || r.SSHKey != "" {
			t.Fatal(r)
		}
		data, _ := json.Marshal(r)
		if strings.Contains(string(data), "private") {
			t.Fatal("sudo arguments leaked")
		}
		entry.Executable = "/bin/sudo"
		entry.BootID = ""
		if r := entry.login(); r == nil || r.Session != "" {
			t.Fatal(r)
		}
		entry.Executable = "/tmp/sudo"
		if entry.login() != nil {
			t.Fatal("untrusted executable accepted")
		}
		entry.Executable, entry.Command = "/usr/bin/sudo", "logger"
		if entry.login() != nil {
			t.Fatal("untrusted command accepted")
		}
	}
	for _, msg := range []string{
		"pam_unix(sudo:auth): authentication failure; logname=ops uid=1001",
		"ops : 0 incorrect password attempts ; TTY=pts/3 ; USER=root",
		"ops : 101 incorrect password attempts ; TTY=pts/3 ; USER=root",
		"ops : 3 incorrect password attempt ; TTY=pts/3 ; USER=root",
		"ops : 1 incorrect password attempts ; TTY=pts/3 ; USER=root",
		"ops : TTY=pts/3 ; USER=root ; COMMAND=ops : 3 incorrect password attempts ; TTY=pts/4",
	} {
		if journalSample("sudo", msg).login() != nil {
			t.Fatal("non-summary accepted")
		}
	}
}
