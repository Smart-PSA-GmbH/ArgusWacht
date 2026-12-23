// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"

	"feuerwache.local/monitor/internal/event"
)

var ErrWebErrorLog = errors.New("Fehlerprotokoll error.log")

func WebErrorPath(platform, kind string) string {
	if path := RemoteLogPath(platform, kind); event.IsWeb(kind) && path != "" {
		return strings.TrimSuffix(path, "access.log") + "error.log"
	}
	return ""
}

// Bound both the grouping work and the number of unacknowledged groups.
// No group survives a page boundary. In particular, a rare IP cannot leave
// behind a long-lived in-memory bucket on the collector.
const webGroupLimit = 128

type webGroup struct {
	minute           int64
	action, site, ip string
}

type webBatch struct {
	groups map[webGroup]int
	events []event.Record
}

func (b *webBatch) add(rec event.Record) {
	if rec.Action != "web_started" && rec.Action != "web_stopped" {
		key := webGroup{rec.Time.Unix() / 60, rec.Action, rec.Scope, rec.IP}
		if i, ok := b.groups[key]; ok {
			b.events[i].Count++
			if rec.Time.After(b.events[i].Time) {
				b.events[i].Time = rec.Time
			}
			return
		}
		b.groups[key] = len(b.events)
	}
	b.events = append(b.events, rec)
}

func webGroups(ctx context.Context, kind string, p banPage, end int, errorLog bool) ([]event.Record, int, error) {
	b := webBatch{groups: make(map[webGroup]int)}
	i := p.start
	for lines := 0; i < end && lines < 2048 && len(b.events) <= webGroupLimit-2; lines++ {
		if ctx.Err() != nil {
			return nil, i, ctx.Err()
		}
		next := i + bytes.IndexByte(p.data[i:end], '\n') + 1
		line := bytes.TrimSuffix(p.data[i:next-1], []byte{'\r'})
		// The initial EOF may have been in the middle of a record.
		if i == 0 || p.data[i-1] == '\n' {
			if errorLog {
				if e := webError(kind, line); e != nil {
					b.add(*e)
				}
			} else if e, ok := webAccess(kind, line); ok {
				b.add(event.Record{Service: kind, Time: e.Time, Scope: e.Scope, Action: "web_request", Count: 1})
				if e.Action != "web_request" {
					b.add(e)
				}
			}
		}
		i = next
	}
	return b.events, i, nil
}

// An in-flight page is pinned before the first send. If the file grows
// between an interrupted delivery and its retry, group counts, order and IDs
// must remain stable. Persist offsets, fingerprints, a random batch ID and
// the count of accepted records. Never derive IDs from visitor data.
type webPosition struct {
	cursor        string
	size, sent    int
	batch, digest string
}

func (pos webPosition) String() string {
	if pos.size == 0 {
		return pos.cursor
	}
	return fmt.Sprintf("%s~%s:%d:%d:%s", pos.cursor, pos.batch, pos.size, pos.sent, pos.digest)
}

func parseWebPosition(file, s string) (webPosition, error) {
	var pos webPosition
	if s == "" || len(s) > 256 {
		return pos, ErrRemoteLogCursor
	}
	cursor, pending, ok := strings.Cut(s, "~")
	if _, err := remoteLogOffset(file, cursor); err != nil || cursor == "" {
		return pos, ErrRemoteLogCursor
	}
	pos.cursor = cursor
	if ok {
		pos.batch, pending, _ = strings.Cut(pending, ":")
		_, err := fmt.Sscanf(pending, "%d:%d:%s", &pos.size, &pos.sent, &pos.digest)
		if err != nil || pos.size < 1 || pos.size > banPageSize || pos.sent < 0 || pos.sent >= webGroupLimit ||
			!remoteLogDigest.MatchString(pos.batch) || !remoteLogDigest.MatchString(pos.digest) || pos.String() != s {
			return pos, ErrRemoteLogCursor
		}
	}
	return pos, nil
}

type webPageReader func(cursor string, errorLog, archive bool) (banPage, bool, error)

func (pos webPosition) matches(p banPage) bool {
	if pos.size == 0 {
		return true
	}
	end := p.start + pos.size
	return end <= len(p.data) && p.data[end-1] == '\n' && fmt.Sprintf("%x", sha256.Sum256(p.data[p.start:end])) == pos.digest
}

func pollWeb(ctx context.Context, kind, cursor string, read webPageReader, emit func(string, *event.Record) error) (bool, error) {
	files := [2]string{kind, kind + "-error"}
	var pos [2]webPosition
	if cursor != "" {
		a, b, ok := strings.Cut(cursor, "|")
		if !ok {
			return false, ErrRemoteLogCursor
		}
		for i, s := range [2]string{a, b} {
			p, err := parseWebPosition(files[i], s)
			if err != nil {
				return false, err
			}
			pos[i] = p
		}
	}
	save := func(rec *event.Record) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return emit(pos[0].String()+"|"+pos[1].String(), rec)
	}
	backlog := false
	var readErr error
	for i, file := range files {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		p, more, err := read(pos[i].cursor, i == 1, false)
		// When a pending page started at offset zero, there are no preceding
		// bytes to identify the original file. Also verify the pinned page.
		archive := err == ErrRemoteLogGap || err == nil && !pos[i].matches(p)
		if archive {
			clear(p.data)
			p, more, err = read(pos[i].cursor, i == 1, true)
			if ctx.Err() == nil && (err != nil || !pos[i].matches(p)) {
				err = ErrRemoteLogGap
			}
		}
		if err == nil {
			if cursor == "" {
				pos[i].cursor = banCursor(file, p.base, p.data)
				clear(p.data)
				continue
			}
			more, err = consumeWebPage(ctx, kind, file, p, more, archive, i == 1, &pos[i], save)
			if err != nil && err != ErrRemoteLogFormat && err != ErrRemoteLogGap {
				// Stop immediately on a delivery or checkpoint failure.
				return false, err
			}
			backlog = backlog || more
		}
		if err != nil {
			clear(p.data)
			if i == 1 {
				err = fmt.Errorf("%w · %w", ErrWebErrorLog, err)
			}
			if readErr == nil {
				readErr = err
			}
		}
	}
	if readErr != nil {
		return false, readErr
	}
	// Commit both initial EOF positions together after both reads succeed.
	if cursor == "" {
		return false, save(nil)
	}
	return backlog, nil
}

func consumeWebPage(ctx context.Context, kind, file string, p banPage, more, archive, errorLog bool, pos *webPosition, save func(*event.Record) error) (bool, error) {
	end := p.start + bytes.LastIndexByte(p.data[p.start:], '\n') + 1
	limit := end
	if pos.size != 0 {
		limit = p.start + pos.size
	} else if more && end == p.start {
		// Skip a bounded chunk of an oversized line and report it. The next
		// page's overlap tells us to discard the remainder up to its newline.
		*pos = webPosition{cursor: banCursor(file, p.base, p.data)}
		clear(p.data)
		if err := save(nil); err != nil {
			return false, err
		}
		return false, ErrRemoteLogFormat
	}
	if limit > p.start {
		records, next, err := webGroups(ctx, kind, p, limit, errorLog)
		if err != nil {
			return false, err
		}
		if pos.size != 0 && (next != limit || pos.sent >= len(records)) {
			return false, ErrRemoteLogCursor
		}
		finished := webPosition{cursor: banCursor(file, p.base, p.data[:next])}
		var malformed bool
		checkpoint := pos.size == 0
		if len(records) == 0 {
			*pos = finished
			// Exclude an initial fragment discarded at an EOF bookmark.
			malformed = !errorLog && (p.start == 0 || p.data[p.start-1] == '\n' || bytes.IndexByte(p.data[p.start:next-1], '\n') >= 0)
		} else if checkpoint {
			var batch [32]byte
			rand.Read(batch[:])
			pos.batch = fmt.Sprintf("%x", batch)
			pos.size = next - p.start
			pos.digest = fmt.Sprintf("%x", sha256.Sum256(p.data[p.start:next]))
		}
		// A collector can wait on a network retry. Release raw request
		// details before the first potentially blocking delivery.
		clear(p.data)
		if checkpoint {
			if err := save(nil); err != nil {
				return false, err
			}
		}
		if malformed {
			return false, ErrRemoteLogFormat
		}
		for i := pos.sent; i < len(records); i++ {
			records[i].ID = fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s:%d", pos.batch, i))))
			pos.sent = i + 1
			if pos.sent == len(records) {
				*pos = finished
			}
			if err := save(&records[i]); err != nil {
				return false, err
			}
		}
		if next < end {
			return true, nil
		}
	}
	if more {
		return true, nil
	}
	if archive {
		if end != len(p.data) {
			return false, ErrRemoteLogGap
		}
		*pos = webPosition{cursor: banCursor(file, 0, nil)}
		return true, save(nil)
	}
	return false, nil
}
