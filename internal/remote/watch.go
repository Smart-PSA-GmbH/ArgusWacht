// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package remote

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"time"

	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/link"
	"feuerwache.local/monitor/internal/services"
)

type worker struct {
	id     string
	cancel context.CancelFunc
	done   chan struct{}
}

func (w worker) stop() {
	w.cancel()
	<-w.done
}

// Run keeps a single reusable connection per enabled SSH target.
func Run(ctx context.Context, cfg *control.Control, dir string, process link.Process, contact func(string, string), log *slog.Logger, hostReports ...link.HostReport) {
	workers := map[string]worker{}
	defer func() {
		for _, w := range workers {
			w.stop()
		}
	}()
	for {
		changed := cfg.Changes()
		targets := cfg.Targets()
		for name, w := range workers {
			t, ok := targets[name]
			if ok && workerID(t) == w.id {
				delete(targets, name)
				continue
			}
			w.stop()
			delete(workers, name)
		}
		for name, t := range targets {
			child, cancel := context.WithCancel(ctx)
			w := worker{workerID(t), cancel, make(chan struct{})}
			workers[name] = w
			go func() {
				defer close(w.done)
				workerLog := log.With("host", name)
				report := func(state, message string) { _, _ = cfg.ReportSSH(t, false, state, message) }

				err := watch(child, t, dir, process, contact, workerLog, report, cfg, hostReports...)
				if !rejectedLogin(err) {
					return
				}
				if errors.Is(err, errPassword) {
					err = cfg.PausePassword(t.Name, t.LoginRevision)
				} else {
					err = cfg.PauseKey(t)
				}
				if err != nil {
					workerLog.Error("SSH-Anmeldung pausiert, Ausschalten konnte nicht gespeichert werden")
				}
			}()
		}
		select {
		case <-ctx.Done():
			return
		case <-changed:
		}
	}
}

func rejectedLogin(err error) bool {
	return errors.Is(err, errPassword) || errors.Is(err, errKeyRejected) || errors.Is(err, errKeyPartial) || errors.Is(err, errKeyUnavailable)
}

func workerID(t control.Target) string {
	if t.Password != "" {
		return fmt.Sprintf("password/%s/%d", t.Name, t.LoginRevision)
	}
	return fmt.Sprintf("%d/%s/%s/%d/%s/%s/%x", t.Generation, t.Platform, t.Address, t.Port, t.Account, t.Fingerprint, t.Signer.PublicKey().Marshal())
}

// One worker handles all replies serially, including reconnects. A worker
// may still be winding down after a server was paused or replaced.
func hostPresence(ctx context.Context, cfg *control.Control, t control.Target, reports ...link.HostReport) func() {
	var last time.Time
	return func() {
		now := time.Now()
		if len(reports) == 0 || ctx.Err() != nil || now.Sub(last) < 5*time.Second || len(cfg.SSHInputs(t)) == 0 {
			return
		}
		last = now
		for _, notify := range reports {
			if notify != nil {
				notify(t.Name, t.Generation, now.UTC())
			}
		}
	}
}

func watch(ctx context.Context, t control.Target, dir string, process link.Process, contact func(string, string), log *slog.Logger, report func(string, string), cfg *control.Control, hostReports ...link.HostReport) error {
	// Keep the bookmark across reader key changes, never across different hosts.
	path := filepath.Join(dir, fmt.Sprintf("%s-%x.cursor", t.Name, sha256.Sum256([]byte(t.Platform+"/"+t.Fingerprint))))
	delay := 5 * time.Second
	var lastError string
	reply := hostPresence(ctx, cfg, t, hostReports...)

	report("connecting", "SSH-Verbindung wird aufgebaut")
	for ctx.Err() == nil {
		client, err := Dial(ctx, t)
		connected := err == nil
		if connected {
			reply()
			client.onReply = reply
			if lastError != "" {
				log.Info("Direktzugriff wiederhergestellt")
				lastError = ""
			}
			delay = 5 * time.Second
			closed := make(chan struct{})
			go func() { _ = client.conn.Wait(); close(closed) }()
			err = watchInputs(ctx, cfg, t, path, process, contact, log, report, client.Execute, closed)
			_ = client.Close()
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			reason := AccessError(err)
			if connected {
				reason = "SSH-Verbindung unterbrochen. Neuer Verbindungsversuch folgt."
			}
			if rejectedLogin(err) {
				reason += " Überwachung pausiert."
			}
			report("error", reason)
		}
		if err != nil && lastError != err.Error() {
			log.Error("Direktzugriff unterbrochen", "error", err)
			lastError = err.Error()
		}
		if rejectedLogin(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
		delay = min(2*delay, time.Minute)
	}
	return ctx.Err()
}

// Use one SSH session at a time even on servers with MaxSessions=1. Each
// reader retains its own bookmark, retry timer and health on this connection.
func watchInputs(ctx context.Context, cfg *control.Control, t control.Target, path string, process link.Process, contact func(string, string), log *slog.Logger, report func(string, string), execute executeCommand, closed <-chan struct{}) error {
	readers := make(map[control.SSHInput]*inputReader)
	var nextInventory time.Time
	for ctx.Err() == nil {
		inputs := cfg.SSHInputs(t)
		for in := range readers {
			if !slices.Contains(inputs, in) {
				delete(readers, in)
			}
		}
		message := "SSH verbunden"
		backlog := false
		for _, in := range inputs {
			r := readers[in]
			if r == nil {
				r = &inputReader{in: in, path: path}
				if in.Kind != "native" {
					r.path += "." + in.Kind
				}
				readers[in] = r
			}
			if !time.Now().Before(r.retryAt) {
				live := in.Probe.IsZero()
				if live && !cfg.Reading(t, in) {
					continue
				}
				more, err := r.poll(ctx, t, execute, process, func() bool { return cfg.Reading(t, in) })
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if err != nil {
					msg := r.errorText(t.Platform, err)
					if cfg.ReportInput(t, in, "error", msg) && r.failure != msg {
						log.Error("Protokollquelle nicht verfügbar", "source", in.Kind, "error", msg)
					}
					r.failure = msg
					r.retryAt = time.Now().Add(25 * time.Second)
				} else if !live {
					cfg.ReportInput(t, in, "ready", r.description(t.Platform))
				} else if cfg.ReportInput(t, in, "online", r.description(t.Platform)) {
					if r.failure != "" {
						log.Info("Protokollquelle wieder verfügbar", "source", in.Kind)
						r.failure = ""
					}
					contact(t.Name, in.Kind)
					backlog = backlog || more
					if !more {
						r.retryAt = time.Now().Add(5 * time.Second)
					}
				}
			}
			if in.Kind == "native" {
				if r.failure == "" {
					message += " · Systemprotokoll gelesen"
				} else {
					message += " · " + r.failure
				}
			}
		}
		report("online", message)
		if !time.Now().Before(nextInventory) {
			nextInventory = time.Now().Add(time.Minute)
			names, err := services.Remote(ctx, t.Platform, execute)
			if ctx.Err() == nil {
				cfg.ReportSSHServices(t, names, err != nil)
				probeDockerMQTT(ctx, cfg, t, readers, execute)
			}
		}
		if backlog {
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-closed:
			return errCommand
		case <-time.After(time.Second):
		}
	}
	return ctx.Err()
}

// Check even if the Docker log is not installed yet. Only use the Docker
// CLI when this active reader already has a working CLI event stream.
func probeDockerMQTT(ctx context.Context, cfg *control.Control, t control.Target, readers map[control.SSHInput]*inputReader, execute executeCommand) {
	if t.Platform != "linux" {
		return
	}
	for in, r := range readers {
		if in.Kind != "docker" || !in.Probe.IsZero() || !cfg.Reading(t, in) {
			continue
		}
		running, known := services.RemoteDockerMQTT(ctx, execute, r.dockerCLI && r.failure == "")
		if known && ctx.Err() == nil {
			cfg.ReportSSHDockerMQTT(t, in, running)
		}
		return
	}
}
