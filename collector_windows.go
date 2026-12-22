// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
)

func runWindowsCollector(g collectorGroup) error {
	return runInstalledWindows("client", func(ctx context.Context, out io.Writer, ready func()) error {
		root := os.Getenv("ProgramData")
		if !filepath.IsAbs(root) || !filepath.IsAbs(g.dir) {
			return errors.New("ProgramData und -identity müssen absolute Verzeichnisse sein")
		}
		g.state = filepath.Join(root, "SmartPSA", "state", "group")
		return g.run(ctx, slog.New(slog.NewJSONHandler(out, nil)), ready)
	})
}

type windowsService struct {
	name  string
	start func(context.Context, io.Writer, func()) error
}

func runInstalledWindows(role string, start func(context.Context, io.Writer, func()) error) error {
	service := windowsService{start: start}
	switch role {
	case "client":
		service.name = "SmartPSACollector"
	case "server":
		service.name = "SmartPSAServer"
	default:
		return errors.New("ungültige Rolle für den Windows-Dienst")
	}
	return svc.Run(service.name, service)
}

type serviceLog struct{ sink *eventlog.Log }

func (w serviceLog) Write(p []byte) (int, error) {
	if err := w.sink.Info(1, string(p)); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (s windowsService) Execute(_ []string, commands <-chan svc.ChangeRequest, updates chan<- svc.Status) (bool, uint32) {
	status := svc.Status{State: svc.StartPending, WaitHint: 15000}
	updates <- status
	sink, err := eventlog.Open(s.name)
	if err != nil {
		return true, 1
	}
	defer sink.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready, done := make(chan struct{}), make(chan error, 1)
	go func() {
		done <- s.start(ctx, serviceLog{sink}, func() { close(ready) })
	}()
	for {
		select {
		case <-ready:
			ready = nil
			if ctx.Err() == nil {
				status = svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
				updates <- status
			}
		case err := <-done:
			if err != nil && !errors.Is(err, context.Canceled) {
				_ = sink.Error(3, err.Error())
				return true, 3
			}
			return false, 0
		case cmd, ok := <-commands:
			if !ok || cmd.Cmd == svc.Stop || cmd.Cmd == svc.Shutdown {
				status = svc.Status{State: svc.StopPending, WaitHint: 15000}
				updates <- status
				cancel()
				commands = nil
			} else if cmd.Cmd == svc.Interrogate {
				updates <- status
			}
		}
	}
}
