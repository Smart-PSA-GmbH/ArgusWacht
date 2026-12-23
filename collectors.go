// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/identity"
	"feuerwache.local/monitor/internal/link"
	"feuerwache.local/monitor/internal/source"
)

func localSources(platform, list string) ([]string, error) {
	if platform != "linux" && platform != "windows" {
		return nil, errors.New("Lokale Sammler benötigen Linux oder Windows")
	}
	var allowed []string
	for _, kind := range strings.Split(list, ",") {
		if (kind != "native" && source.LocalServicePath(platform, kind) == "") || slices.Contains(allowed, kind) {
			return nil, errors.New("Mit -sources unterstützte lokale Quellen einmalig und durch Kommas getrennt angeben")
		}
		allowed = append(allowed, kind)
	}
	return allowed, nil
}

type localReader struct {
	cancel context.CancelFunc
	done   chan struct{}
	start  int
}

type collectorGroup struct {
	dir, server, list, state string
	cursor                   string
	onPoll                   func()
}

func (r localReader) stop() {
	r.cancel()
	<-r.done
}

// Only the intersection of the operator's local allowlist and current
// authenticated server configuration can run. No inbound port is required.
func (g collectorGroup) run(ctx context.Context, log *slog.Logger, ready func()) error {
	allowed, err := localSources(runtime.GOOS, g.list)
	if err != nil {
		return err
	}
	cert, err := identity.Client(g.dir)
	if err != nil {
		return err
	}
	clients := make(map[string]*link.Client)
	for _, kind := range allowed {
		clients[kind], err = link.NewClient(g.server, runtime.GOOS, kind, cert)
		if err != nil {
			return err
		}
	}
	control := clients[allowed[0]]
	if g.cursor == "" {
		if err := os.MkdirAll(g.state, 0700); err != nil {
			return errors.New("Das Zustandsverzeichnis für den gemeinsamen Sammler ist nicht verfügbar")
		}
	}
	ready()
	readers := make(map[string]localReader)
	defer func() {
		for _, r := range readers {
			r.stop()
		}
	}()
	for ctx.Err() == nil {
		if g.onPoll != nil {
			g.onPoll()
		}
		enabled, err := control.Sources(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			for kind, r := range readers {
				if event.IsWeb(kind) {
					r.stop()
					delete(readers, kind)
					log.Warn("Webprotokolle bis zur erneuten Freigabe pausiert", "source", kind)
				}
			}
			log.Warn("Quellenliste nicht erreichbar", "error", err)
		} else {
			for _, kind := range allowed {
				r, running := readers[kind]
				start, on := enabled[kind]
				if running && (!on || r.start != start) {
					r.stop()
					delete(readers, kind)
					log.Info("Lokale Quelle pausiert", "source", kind)
					running = false
				}
				if !on || running {
					continue
				}
				watch := source.LocalService(kind)
				if kind == "native" {
					watch = source.WatchLinux
					if runtime.GOOS == "windows" {
						watch = source.WatchWindows
					}
				}
				child, cancel := context.WithCancel(ctx)
				done := make(chan struct{})
				readers[kind] = localReader{cancel, done, start}
				path := g.cursor
				if path == "" {
					path = filepath.Join(g.state, kind+".cursor")
				}
				log.Info("Lokale Quelle gestartet", "source", kind)
				go func() {
					defer close(done)
					clients[kind].Supervise(child, path, start, watch, log.With("source", kind))
				}()
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Second):
		}
	}
	return ctx.Err()
}
