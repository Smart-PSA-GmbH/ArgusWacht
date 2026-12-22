// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"feuerwache.local/monitor/internal/event"
)

const banStamp = `^(\d{4}-\d\d-\d\d \d\d:\d\d:\d\d(?:[.,]\d{1,9})?)`

var (
	fail2banLine = regexp.MustCompile(banStamp + `\s+fail2ban\.actions\s+\[\d+\]:\s+NOTICE\s+\[([^\]]+)\]\s+(Ban|Unban)\s+(\S+)\s*$`)
	ipbanLine    = regexp.MustCompile(banStamp + `\|WARN\|(?:IPBan|DigitalRuby\.IPBanCore\.Logger)\|(Banning ip address:|Un-banning (?:whitelisted )?ip address) ([^,\s]+)(?:, |$)`)
	jailName     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	errBanGap    = errors.New("Protokolldatei gekürzt oder rotiert, Protokolllücke prüfen")
	errBanRead   = errors.New("Protokolldatei nicht lesbar, Pfad und Leserechte prüfen")
)

func parseBan(kind, line, id string) *event.Record {
	var stamp, action, address, scope string
	line = strings.TrimPrefix(strings.TrimSuffix(line, "\r"), "\uFEFF")
	switch kind {
	case "fail2ban":
		m := fail2banLine.FindStringSubmatch(line)
		if m == nil {
			return nil
		}
		stamp, action, address = m[1], strings.ToLower(m[3]), m[4]
		if jailName.MatchString(m[2]) {
			scope = m[2]
		}
	case "ipban":
		m := ipbanLine.FindStringSubmatch(line)
		if m == nil {
			return nil
		}
		stamp, action, address = m[1], "ban", m[3]
		if strings.HasPrefix(m[2], "Un-") {
			action = "unban"
		}
	default:
		return nil
	}
	at, err := time.ParseInLocation(time.DateTime, stamp, time.Local)
	ip, ipErr := netip.ParseAddr(address)
	if err != nil || ipErr != nil || ip.Zone() != "" || ip.Unmap().IsUnspecified() {
		return nil
	}
	return &event.Record{ID: id, Time: at.UTC(), Service: kind, Action: action, Scope: scope, IP: ip.Unmap().String(), Success: true}
}

const banPageSize = 64 << 10

// Retain a fingerprint of the preceding bytes to detect copy-truncate and
// replacement between polls, including restarts. The cursor contains no log text.
func banCursor(kind string, base int64, page []byte) string {
	sum := sha256.Sum256(page[max(0, len(page)-256):])
	return fmt.Sprintf("%s:%d:%x", kind, base+int64(len(page)), sum)
}

type banPage struct {
	data  []byte
	base  int64
	start int
}

func readBanPage(path, kind, cursor string, limit int64) (banPage, error) {
	var p banPage
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return p, ErrRemoteLogMissing
	}
	if err != nil || !info.Mode().IsRegular() {
		return p, errBanRead
	}
	f, err := os.Open(path)
	if err != nil {
		return p, errBanRead
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return p, errBanRead
	}
	offset, err := remoteLogOffset(kind, cursor)
	if err != nil {
		return p, err
	}
	if offset < 0 {
		offset = opened.Size()
	}
	if offset > opened.Size() {
		return p, errBanGap
	}
	p.base = max(0, offset-256)
	p.start = int(offset - p.base)
	p.data = make([]byte, p.start+int(min(limit, opened.Size()-offset)))
	n, err := f.ReadAt(p.data, p.base)
	if err != nil && err != io.EOF {
		return p, errBanRead
	}
	if n != len(p.data) || (cursor != "" && banCursor(kind, p.base, p.data[:p.start]) != cursor) {
		return p, errBanGap
	}
	return p, nil
}

// Fail2Ban and Mosquitto use logrotate. IPBan uses numbered NLog archives.
func banArchive(kind, path string) string {
	if kind != "ipban" {
		return path + ".1"
	}
	dir, file := filepath.Split(path)
	ext := filepath.Ext(file)
	base := strings.TrimSuffix(file, ext)
	d, err := os.Open(filepath.Dir(path))
	if err != nil {
		return ""
	}
	defer d.Close()
	latest, name := -1, ""
	for {
		names, err := d.Readdirnames(64)
		for _, candidate := range names {
			if strings.HasPrefix(candidate, base) && strings.HasSuffix(candidate, ext) {
				suffix := strings.TrimSuffix(strings.TrimPrefix(candidate, base), ext)
				if n, err := strconv.Atoi(strings.TrimPrefix(suffix, ".")); err == nil && n > latest {
					latest, name = n, dir+candidate
				}
			}
		}
		if err == io.EOF {
			return name
		}
		if err != nil {
			return ""
		}
	}
}

// BanLog tails a single local file. Only complete lines can advance a saved
// cursor. File handles are closed before delivery to allow Windows rotation.
func BanLog(kind, path string) func(context.Context, string, func(string, *event.Record) error) error {
	return func(ctx context.Context, cursor string, emit func(string, *event.Record) error) error {
		if kind != "fail2ban" && kind != "ipban" {
			return errors.New("unbekanntes Sperrprotokoll")
		}
		return tailLog(ctx, kind, path, cursor, emit, func(line, id string) *event.Record {
			return parseBan(kind, line, id)
		})
	}
}

func tailLog(ctx context.Context, kind, path, cursor string, emit func(string, *event.Record) error, parse func(string, string) *event.Record) error {
	for ctx.Err() == nil {
		p, err := readBanPage(path, kind, cursor, banPageSize)
		archive := err == errBanGap
		if archive {
			p, err = readBanPage(banArchive(kind, path), kind, cursor, banPageSize)
			if err != nil {
				return errBanGap
			}
		}
		if err != nil {
			return err
		}
		if cursor == "" {
			cursor = banCursor(kind, p.base, p.data[:p.start])
			if err := emit(cursor, nil); err != nil {
				return err
			}
		}
		full := len(p.data)-p.start == banPageSize
		end := p.start + bytes.LastIndexByte(p.data[p.start:], '\n') + 1
		if full && end == p.start {
			return errors.New("Zeile in Protokolldatei überschreitet 64 KiB")
		}
		for i := p.start; i < end; {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			next := i + bytes.IndexByte(p.data[i:end], '\n') + 1
			cursor = banCursor(kind, p.base, p.data[:next])
			var rec *event.Record
			if i == 0 || p.data[i-1] == '\n' {
				rec = parse(string(p.data[i:next-1]), cursor)
			}
			if rec != nil || next == end {
				if err := emit(cursor, rec); err != nil {
					return err
				}
			}
			i = next
		}
		if full {
			continue
		}
		if archive {
			if end != len(p.data) {
				return errBanGap
			}
			cursor = banCursor(kind, 0, nil)
			if err := emit(cursor, nil); err != nil {
				return err
			}
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	return ctx.Err()
}
