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
}

type collectorGroup struct {
	dir, server, list, state string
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
	if err := os.MkdirAll(g.state, 0700); err != nil {
		return errors.New("Das Zustandsverzeichnis für den gemeinsamen Sammler ist nicht verfügbar")
	}
	ready()
	readers := make(map[string]localReader)
	defer func() {
		for _, r := range readers {
			r.stop()
		}
	}()
	for ctx.Err() == nil {
		enabled, err := control.Sources(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			log.Warn("Quellenliste nicht erreichbar. Bisherige lokale Auswahl bleibt bestehen.", "error", err)
		} else {
			for _, kind := range allowed {
				r, running := readers[kind]
				if !slices.Contains(enabled, kind) {
					if running {
						r.stop()
						delete(readers, kind)
						log.Info("Lokale Quelle pausiert", "source", kind)
					}
					continue
				}
				if running {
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
				readers[kind] = localReader{cancel, done}
				log.Info("Lokale Quelle gestartet", "source", kind)
				go func() {
					defer close(done)
					clients[kind].Supervise(child, filepath.Join(g.state, kind+".cursor"), watch, log.With("source", kind))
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
