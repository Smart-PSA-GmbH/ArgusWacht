// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"feuerwache.local/monitor/internal/event"
)

type journalEntry struct {
	Cursor         string          `json:"__CURSOR"`
	Micros         string          `json:"__REALTIME_TIMESTAMP"`
	UID            string          `json:"_UID"`
	Command        string          `json:"_COMM"`
	Executable     string          `json:"_EXE"`
	BootID         string          `json:"_BOOT_ID"`
	AuditSession   string          `json:"_AUDIT_SESSION"`
	SystemdSession string          `json:"_SYSTEMD_SESSION"`
	PID            string          `json:"_PID"`
	Message        json.RawMessage `json:"MESSAGE"`
}

var sshAuth = regexp.MustCompile(`^(Accepted|Failed) [^[:space:]]+ for ([^[:cntrl:]]{1,113}?) from ([^[:space:]]+) port [0-9]+ ssh2($|:| )`)

var sshFingerprint = regexp.MustCompile(`^[[:blank:]]+[^[:space:]]+[[:blank:]]+(SHA256:[A-Za-z0-9+/]{43})(?:[[:blank:]]|$)`)

func (e journalEntry) login() *event.Record {
	// Binary and repeated fields are arrays in journalctl's JSON output.
	var message string
	if json.Unmarshal(e.Message, &message) != nil {
		return nil
	}
	micros, err := strconv.ParseInt(e.Micros, 10, 64)
	if err != nil || micros <= 0 {
		return nil
	}
	rec := &event.Record{
		ID:      fmt.Sprintf("%x", sha256.Sum256([]byte(e.Cursor))),
		Time:    time.UnixMicro(micros).UTC(),
		Service: "ssh",
	}
	if e.Command == "sudo" {
		return e.sudoFailure(message, rec)
	}
	if e.UID != "0" || (e.Command != "sshd" && e.Command != "sshd-session" && e.Command != "sshd-auth") {
		return nil
	}
	match := sshAuth.FindStringSubmatch(message)
	if match == nil {
		return e.sessionChange(message, rec)
	}
	user, success := match[2], match[1] == "Accepted"
	if !success {
		user = strings.TrimPrefix(user, "invalid user ")
	}
	ip, err := netip.ParseAddr(match[3])
	if err != nil {
		return nil
	}
	if strings.IndexFunc(user, unicode.IsControl) >= 0 {
		user = ""
	}
	rec.User = user
	rec.IP = ip.WithZone("").Unmap().String()
	rec.Success = success
	if success {
		rec.Session = e.sessionID()
		rec.SSHProcess = e.sshProcess()
		if strings.HasPrefix(message, "Accepted publickey for ") && strings.HasSuffix(match[0], "ssh2:") {
			if key := sshFingerprint.FindStringSubmatch(message[len(match[0]):]); key != nil {
				raw, err := base64.RawStdEncoding.Strict().DecodeString(strings.TrimPrefix(key[1], "SHA256:"))
				if err == nil && len(raw) == sha256.Size {
					rec.SSHKey = key[1]
				}
			}
		}
	}
	return rec
}

const journalPageSize = 128

func journalArgs(cursor string, page bool) []string {
	args := []string{"--system", "--quiet", "--no-pager", "--output=json"}
	if page {
		return append(args, "--cursor="+cursor, "--lines="+strconv.Itoa(journalPageSize),
			"--output-fields=_UID,_COMM,_EXE,_BOOT_ID,_AUDIT_SESSION,_SYSTEMD_SESSION,_PID,MESSAGE",
			"_UID=0", "_COMM=sshd", "_COMM=sshd-session", "_COMM=sshd-auth",
			"+", "_COMM=sudo", "_EXE=/usr/bin/sudo", "_EXE=/bin/sudo")
	}
	args = append(args, "--output-fields=_UID", "--lines=1")
	if cursor != "" {
		args = append(args, "--cursor="+cursor)
	}
	return args
}

func journalctl(ctx context.Context, cursor string, page bool) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "journalctl", journalArgs(cursor, page)...)
	cmd.Env = []string{"LC_ALL=C"}
	data, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, errors.New("Systemjournal nicht lesbar. journalctl, Leserechte und Cursor prüfen")
	}
	return data, nil
}

// WatchLinux follows local OpenSSH events and sudo failure summaries in the system journal.
func WatchLinux(ctx context.Context, cursor string, emit func(string, *event.Record) error) error {
	for first := true; ; first = false {
		next, more, err := pollLinux(ctx, cursor, emit, journalctl, first)
		if err != nil {
			return err
		}
		cursor = next
		if !more && !first {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(3 * time.Second):
			}
		}
	}
}

func pollLinux(ctx context.Context, cursor string, emit func(string, *event.Record) error, query func(context.Context, string, bool) ([]byte, error), verify bool) (string, bool, error) {
	// Get a bookmark even on a host with no previous SSH activity. On restart
	// check that journal rotation hasn't removed the saved position.
	if verify || cursor == "" {
		data, err := query(ctx, cursor, false)
		if err != nil {
			return "", false, err
		}
		var bookmark journalEntry
		if json.Unmarshal(data, &bookmark) != nil || bookmark.Cursor == "" {
			return "", false, errors.New("Systemjournal leer oder Position nicht lesbar, Leserechte und Cursor prüfen")
		}
		if cursor == "" {
			return bookmark.Cursor, false, emit(bookmark.Cursor, nil)
		}
		if bookmark.Cursor != cursor {
			return "", false, errors.New("gespeicherte Position fehlt im Systemjournal, mögliche Protokolllücke")
		}
	}
	// Poll across boots. On some systemd versions --follow limits the search
	// to the current boot, and --after-cursor skips a match after a non-SSH bookmark.
	data, err := query(ctx, cursor, true)
	if err != nil {
		return "", false, err
	}
	rows := bytes.Split(bytes.TrimSpace(data), []byte{'\n'})
	if len(rows) > journalPageSize {
		return "", false, errors.New("zu viele Einträge im Systemjournal")
	}
	for _, line := range rows {
		if len(line) == 0 {
			continue
		}
		if ctx.Err() != nil {
			return "", false, ctx.Err()
		}
		var entry journalEntry
		if json.Unmarshal(line, &entry) != nil || entry.Cursor == "" {
			return "", false, errors.New("ungültiger Eintrag im Systemjournal")
		}
		if entry.Cursor == cursor {
			continue
		}
		if err := emit(entry.Cursor, entry.login()); err != nil {
			return "", false, err
		}
		cursor = entry.Cursor
	}
	return cursor, len(rows) == journalPageSize, nil
}
