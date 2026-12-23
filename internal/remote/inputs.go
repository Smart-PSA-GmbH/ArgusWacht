// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package remote

import (
	"context"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/link"
	"feuerwache.local/monitor/internal/source"
)

type executeCommand func(context.Context, string) ([]byte, error)

type inputReader struct {
	in                    control.SSHInput
	path, cursor, failure string
	loaded, dockerCLI     bool
	file                  source.RemoteLog
	retryAt               time.Time
	lastEvent             time.Time
}

var (
	errCheckpoint      = errors.New("Gespeicherte Leseposition prüfen.")
	errWriteCheckpoint = errors.New("Leseposition konnte nicht gesichert werden.")
	errProcessing      = errors.New("Ereignis konnte nicht verarbeitet werden.")
)

func (r *inputReader) load() error {
	f, err := os.Open(r.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errCheckpoint
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil || len(data) == 0 || len(data) > 4096 {
		return errCheckpoint
	}
	cursor := string(data)
	if r.in.Kind != "native" {
		prefix, saved, ok := strings.Cut(cursor, "/")
		start, err := strconv.Atoi(prefix)
		if !ok || err != nil || start < 1 || saved == "" {
			return errCheckpoint
		}
		if r.in.Start != start {
			return nil
		}
		cursor = saved
		if r.in.Kind == "docker" {
			cursor, r.dockerCLI = strings.CutPrefix(cursor, "cli/")
		}
	}
	r.cursor = cursor
	return nil
}

func (r *inputReader) save(next string) error {
	if next == r.cursor {
		return nil
	}
	saved := next
	if r.dockerCLI {
		saved = "cli/" + saved
	}
	if r.in.Kind != "native" {
		saved = strconv.Itoa(r.in.Start) + "/" + saved
	}
	if err := link.WriteAtomic(r.path, []byte(saved)); err != nil {
		return errWriteCheckpoint
	}
	r.cursor = next
	return nil
}

func (r *inputReader) poll(ctx context.Context, t control.Target, execute executeCommand, process link.Process, active func() bool) (bool, error) {
	probe := !r.in.Probe.IsZero()
	if !probe && !r.loaded {
		if err := r.load(); err != nil {
			return false, err
		}
		r.loaded = true
	}
	emit := func(next string, e *event.Record) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if probe {
			if e != nil {
				return errProcessing
			}
			return nil
		}
		if !active() {
			return context.Canceled
		}
		if e != nil {
			if r.in.Kind != "native" && e.Service != r.in.Kind {
				return errProcessing
			}
			if err := process(ctx, t.Name, *e); err != nil {
				return errors.Join(errProcessing, err)
			}
			r.lastEvent = e.Time
		}
		return r.save(next)
	}
	if r.in.Kind == "native" {
		return source.PollRemote(ctx, t.Platform, r.cursor, emit, execute)
	}
	// Prefer a restricted, readable export. Never change the origin of a
	// saved checkpoint, and never retry with elevated credentials.
	if !r.dockerCLI {
		more, err := r.file.Poll(ctx, t.Platform, r.in.Kind, r.cursor, execute, emit)
		if r.in.Kind != "docker" || t.Platform != "linux" || r.cursor != "" || !errors.Is(err, source.ErrRemoteLogMissing) {
			return more, err
		}
		r.dockerCLI = true
	}
	err := source.PollDockerEvents(ctx, r.cursor, execute, emit)
	if err != nil && r.cursor == "" {
		r.dockerCLI = false
	}
	return false, err
}

func (r *inputReader) description(platform string) string {
	switch {
	case r.in.Kind == "native":
		return "Systemprotokoll lesbar"
	case r.dockerCLI:
		return "Docker Events lesbar · lokaler Docker-Daemon"
	default:
		msg := "Datei lesbar · " + source.RemoteLogPath(platform, r.in.Kind)
		if path := source.WebErrorPath(platform, r.in.Kind); path != "" {
			msg = "Dateien lesbar · " + source.RemoteLogPath(platform, r.in.Kind) + " · " + path
		}
		if !r.in.Probe.IsZero() {
			return msg
		}
		if r.lastEvent.IsZero() {
			return msg + " · Noch kein Ereignis seit Verbindungsbeginn"
		}
		return msg + " · Letztes Ereignis " + r.lastEvent.Local().Format("02.01.2006 15:04:05")
	}
}

func (r *inputReader) errorText(platform string, err error) string {
	for _, known := range []error{errProcessing, errCheckpoint, errWriteCheckpoint} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	if r.in.Kind == "native" {
		return "Systemprotokoll nicht lesbar. Leserechte und gespeicherte Position prüfen."
	}
	for _, known := range []error{source.ErrRemoteLogMissing, source.ErrRemoteLogRead, source.ErrRemoteLogFormat, source.ErrRemoteLogGap, source.ErrRemoteLogCursor} {
		if errors.Is(err, known) {
			if errors.Is(err, source.ErrWebErrorLog) {
				return known.Error() + " " + source.WebErrorPath(platform, r.in.Kind)
			}
			return known.Error() + " " + source.RemoteLogPath(platform, r.in.Kind)
		}
	}
	if r.in.Kind == "docker" && platform == "linux" {
		return source.DockerAccessMessage(err)
	}
	return "Protokollquelle konnte nicht gelesen werden."
}
