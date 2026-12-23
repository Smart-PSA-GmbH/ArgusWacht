// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"context"
	"runtime"
	"strings"
	"time"

	"feuerwache.local/monitor/internal/event"
)

func LocalServicePath(platform, kind string) string {
	if kind == "json" {
		switch platform {
		case "linux":
			return "/var/log/smart-psa/applications.jsonl"
		case "windows":
			return `C:\ProgramData\SmartPSA\applications.jsonl`
		}
	}
	return RemoteLogPath(platform, kind)
}

// LocalService follows one known log source. Docker uses the same JSONL
// reader as other exports and needs no access to the Docker socket.
func LocalService(kind string) func(context.Context, string, func(string, *event.Record) error) error {
	path := LocalServicePath(runtime.GOOS, kind)
	return func(ctx context.Context, cursor string, emit func(string, *event.Record) error) error {
		if path == "" {
			return ErrRemoteLogSource
		}
		var reader RemoteLog
		for ctx.Err() == nil {
			more, err := reader.pollLocal(ctx, kind, path, cursor, func(next string, rec *event.Record) error {
				if err := emit(next, rec); err != nil {
					return err
				}
				cursor = next
				return nil
			})
			if err != nil {
				return err
			}
			if !more {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(2 * time.Second):
				}
			}
		}
		return ctx.Err()
	}
}

func (r *RemoteLog) pollLocal(ctx context.Context, kind, path, cursor string, emit func(string, *event.Record) error) (bool, error) {
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if event.IsWeb(kind) {
		return pollWeb(ctx, kind, cursor, func(pos string, errorLog, archive bool) (banPage, bool, error) {
			file, name := path, kind
			if errorLog {
				file = strings.TrimSuffix(path, "access.log") + "error.log"
				name += "-error"
			}
			if archive {
				file += ".1"
			}
			return readLocalPage(name, file, pos)
		}, emit)
	}
	p, more, err := readLocalPage(kind, path, cursor)
	archive := err == ErrRemoteLogGap
	if archive {
		p, more, err = readLocalPage(kind, banArchive(kind, path), cursor)
		if err != nil {
			return false, ErrRemoteLogGap
		}
	}
	if err != nil {
		return false, err
	}
	return r.consumePage(ctx, kind, cursor, p, more, archive, emit)
}

func readLocalPage(kind, path, cursor string) (banPage, bool, error) {
	limit := servicePageLimit(kind, cursor)
	p, err := readBanPage(path, kind, cursor, limit)
	switch err {
	case errBanGap:
		return p, false, ErrRemoteLogGap
	case errBanRead:
		return p, false, ErrRemoteLogRead
	}
	more := limit > 0 && len(p.data)-p.start == int(limit)
	return p, more, err
}
