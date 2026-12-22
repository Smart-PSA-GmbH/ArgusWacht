// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"feuerwache.local/monitor/internal/event"
)

// Only allow bounded systemd key=hex pairs inside the quoted cursor argument.
var remoteCursor = regexp.MustCompile(`^[a-z]=[a-fA-F0-9]{1,32}(;[a-z]=[a-fA-F0-9]{1,32}){0,15}$`)
var errRemoteCursor = errors.New("ungültige Leseposition für das entfernte Systemjournal")

// PollRemote reads one page. Execute must return raw stdout without a PTY or
// stderr. The caller persists the cursor only after accepting each record.
func PollRemote(ctx context.Context, platform string, cursor string, emit func(string, *event.Record) error, execute func(context.Context, string) ([]byte, error)) (bool, error) {
	run := func(ctx context.Context, command string) ([]byte, error) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		data, err := execute(ctx, command)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			return nil, errors.New("entferntes Protokoll nicht lesbar, SSH und Leserechte prüfen")
		}
		return data, nil
	}
	switch platform {
	case "linux":
		query := func(ctx context.Context, pos string, page bool) ([]byte, error) {
			if pos != "" {
				if !remoteCursor.MatchString(pos) {
					return nil, errRemoteCursor
				}
				pos = "'" + pos + "'"
			}
			return run(ctx, "/usr/bin/journalctl "+strings.Join(journalArgs(pos, page), " "))
		}
		accept := func(pos string, e *event.Record) error {
			if !remoteCursor.MatchString(pos) {
				return errRemoteCursor
			}
			return emit(pos, e)
		}
		_, more, err := pollLinux(ctx, cursor, accept, query, true)
		return more, err
	case "windows":
		query := func(ctx context.Context, start, end uint64) ([]winRecord, error) {
			args := windowsArgs(start, end)
			// cmd.exe must see the XPath's comparisons inside double quotes.
			// Only decimal record IDs are inserted into the fixed query.
			if end != 0 {
				i := len(args) - 1
				args[i] = `"` + args[i] + `"`
			}
			data, err := run(ctx, `%SystemRoot%\System32\wevtutil.exe `+strings.Join(args, " "))
			if err != nil {
				return nil, err
			}
			return decodeWindows(data)
		}
		_, more, err := pollWindows(ctx, cursor, emit, query)
		return more, err
	default:
		return false, errors.New("unbekannte Plattform für die Fernabfrage")
	}
}
