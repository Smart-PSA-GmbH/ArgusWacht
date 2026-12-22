// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"feuerwache.local/monitor/internal/event"
)

var (
	journalBootID    = regexp.MustCompile(`^[a-f0-9]{32}$`)
	journalSystemdID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,32}$`)
	pamSSHSession    = regexp.MustCompile(`^pam_unix\(sshd:session\): session (opened|closed) for user ([^[:space:][:cntrl:];:()]{1,113})(?:\(uid=[0-9]+\))?(?: by [^[:cntrl:]]+)?$`)
	sudoSummary      = regexp.MustCompile(`^[[:blank:]]*([^[:space:][:cntrl:];:]{1,113})[[:blank:]]*:[[:blank:]]*([1-9][0-9]?|100) incorrect password attempt(s?)[[:blank:]]*;[[:blank:]]*TTY=[^;[:space:]]+[[:blank:]]*(?:;|$)`)
)

func (e journalEntry) sessionID() string {
	if !journalBootID.MatchString(e.BootID) {
		return ""
	}
	if id, err := strconv.ParseUint(e.AuditSession, 10, 32); err == nil && id != 4294967295 {
		return e.BootID + ":a:" + strconv.FormatUint(id, 10)
	}
	if journalSystemdID.MatchString(e.SystemdSession) {
		return e.BootID + ":s:" + e.SystemdSession
	}
	return ""
}

func (e journalEntry) sshProcess() string {
	pid, err := strconv.ParseUint(e.PID, 10, 32)
	if err != nil || pid == 0 || pid > 4194304 || !journalBootID.MatchString(e.BootID) {
		return ""
	}
	return e.BootID + ":" + strconv.FormatUint(pid, 10)
}

func (e journalEntry) sessionChange(message string, rec *event.Record) *event.Record {
	fields := pamSSHSession.FindStringSubmatch(message)
	if fields == nil || strings.IndexFunc(fields[2], unicode.IsControl) >= 0 {
		return nil
	}
	rec.Session = e.sessionID()
	if rec.Session == "" {
		return nil
	}
	rec.User = fields[2]
	rec.SSHProcess = e.sshProcess()
	rec.Success = true
	rec.Action = "ssh_session"
	if fields[1] == "closed" {
		rec.Action = "ssh_closed"
	}
	return rec
}

// Only count sudo's own summary. Individual PAM errors can describe the
// same attempts, and arguments following the TTY field are never retained.
func (e journalEntry) sudoFailure(message string, rec *event.Record) *event.Record {
	if e.Executable != "/usr/bin/sudo" && e.Executable != "/bin/sudo" {
		return nil
	}
	fields := sudoSummary.FindStringSubmatch(message)
	if fields == nil || strings.IndexFunc(fields[1], unicode.IsControl) >= 0 {
		return nil
	}
	n, _ := strconv.Atoi(fields[2])
	if (n == 1) != (fields[3] == "") {
		return nil
	}
	rec.User = fields[1]
	rec.Session = e.sessionID()
	rec.Action = "sudo_failure"
	rec.SudoFailures = n
	return rec
}
