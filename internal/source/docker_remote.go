// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"

	"feuerwache.local/monitor/internal/event"
)

var (
	errDockerAccess = errors.New("Docker-Ereignisse nicht lesbar. Leseexport /var/log/smart-psa/docker.jsonl einrichten.")
	errDockerCursor = errors.New("Ungültige Docker-Leseposition.")
	errDockerClock  = errors.New("Zeitstempel für Docker-Ereignisse ungültig. Serverzeit und GNU date prüfen.")
	errDockerPage   = errors.New("Docker-Ereignisse unvollständig oder ungültig. Docker-CLI und Ausgabeformat prüfen.")

	// ErrDockerHistoryFull signals a possible gap after the available page was saved.
	ErrDockerHistoryFull = errors.New("Docker hat 256 Ereignisse geliefert. Protokolllücke möglich. Für kontinuierliche Erfassung einen lokalen Sammler verwenden.")
)

// Drop command arguments and unrelated labels on the host. Docker's template
// engine validates the template against an empty, typed event before use.
const dockerEventFormat = `{"Type":{{json .Type}},"Action":{{json (index (split (printf "%s" .Action) ":") 0)}},"Actor":{"ID":{{json .Actor.ID}},"Attributes":{"name":{{json (index .Actor.Attributes "name")}}}},"timeNano":{{.TimeNano}}}`

const dockerHistoryLimit = 256

func dockerTimestamp(s string) (int64, bool) {
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil && len(s) == 19 && n >= 1_000_000_000_000_000_000
}

// PollDockerEvents reads one Linux host-time window using the existing SSH
// identity. Both Docker endpoints are inclusive, so defer an event exactly at
// the upper boundary to the next query. An empty cursor only probes access.
func PollDockerEvents(ctx context.Context, cursor string, execute func(context.Context, string) ([]byte, error), emit func(string, *event.Record) error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	start, valid := dockerTimestamp(cursor)
	since := `"$end"`
	if cursor != "" {
		if !valid {
			return errDockerCursor
		}
		since = fmt.Sprintf("%d.%09d", start/1e9, start%1e9)
	}
	// The daemon and date use the same host clock. Ignore user Docker
	// contexts, remote daemon environment variables and CLI configuration.
	cmd := `end=$(/usr/bin/date +%s.%N) && /usr/bin/printf '%s\n' "$end" && ` +
		`/usr/bin/env -i HOME=/nonexistent PATH=/usr/bin:/bin /usr/bin/docker --host unix:///var/run/docker.sock events ` +
		`--filter type=container --since ` + since + ` --until "$end" --format '` + dockerEventFormat + `'`
	data, err := execute(ctx, cmd)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return errDockerAccess
	}
	stamp, page, ok := bytes.Cut(data, []byte("\n"))
	if !ok || len(stamp) != 20 || stamp[10] != '.' {
		return errDockerClock
	}
	next := string(stamp[:10]) + string(stamp[11:])
	end, valid := dockerTimestamp(next)
	if !valid || end < start {
		return errDockerClock
	}
	if cursor == "" {
		return emit(next, nil)
	}

	var records []*event.Record
	count := 0
	for line := range bytes.Lines(page) {
		count++
		if count > dockerHistoryLimit || len(line) > 4096 || line[len(line)-1] != '\n' {
			return errDockerPage
		}
		e, ok := dockerEvent(line)
		if !ok {
			return errDockerPage
		}
		if e == nil {
			continue
		}
		at := e.Time.UnixNano()
		if at < start || at > end {
			return errDockerPage
		}
		if at < end {
			records = append(records, e)
		}
	}
	// Several events can share a timestamp. Advance only after accepting the
	// complete page. An interrupted page can be retried with stable event IDs.
	for _, e := range records {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := emit(cursor, e); err != nil {
			return err
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := emit(next, nil); err != nil {
		return err
	}
	if count == dockerHistoryLimit {
		return ErrDockerHistoryFull
	}
	return nil
}

// DockerAccessMessage never exposes command output or transport errors.
func DockerAccessMessage(err error) string {
	for _, known := range []error{errDockerCursor, errDockerClock, errDockerPage, ErrDockerHistoryFull} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	return errDockerAccess.Error()
}
