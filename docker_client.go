// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/source"
)

// A read-only root filesystem alone is not consent to read its log files.
// Only accept an explicit read-only mount of a known file or its dedicated
// directory. A nested mount takes precedence over the parent mount.
func logMounts(info string) map[string]bool {
	mounts := make(map[string]bool)
	for line := range strings.SplitSeq(info, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 6 && strings.HasPrefix(fields[4], "/var/log/") {
			mounts[fields[4]] = strings.Contains(","+fields[5]+",", ",ro,")
		}
	}
	return mounts
}

func readableLog(name string) bool {
	before, err := os.Lstat(name)
	if err != nil || !before.Mode().IsRegular() {
		return false
	}
	f, err := os.Open(name)
	if err != nil {
		return false
	}
	defer f.Close()
	after, err := f.Stat()
	return err == nil && os.SameFile(before, after)
}

func mountedSource(kind string, mounts map[string]bool, readable func(string) bool) bool {
	allowed := func(file string) bool {
		ro, found := mounts[file]
		if !found {
			ro = mounts[path.Dir(file)]
		}
		return ro && (readable == nil || readable(file))
	}
	file := source.LocalServicePath("linux", kind)
	if file == "" || !allowed(file) {
		return false
	}
	return !event.IsWeb(kind) || allowed(path.Join(path.Dir(file), "error.log"))
}

func containerSources() []string {
	raw, _ := os.ReadFile("/proc/self/mountinfo")
	mounts := logMounts(string(raw))
	result := []string{}
	for kind := range strings.SplitSeq(availableSources("linux")+",nginx,apache", ",") {
		if mountedSource(kind, mounts, readableLog) {
			result = append(result, kind)
		}
	}
	return result
}

// During rotation a mounted file may temporarily be absent. Let the individual
// readers report and retry this so healthy sources can continue independently.
func validateContainerClient(c *installation, mounts map[string]bool) error {
	if c.Role != "client" {
		return errors.New("Docker-Client benötigt die Rolle Client")
	}
	if err := c.validate("linux"); err != nil {
		return err
	}
	for kind := range strings.SplitSeq(c.Sources, ",") {
		if !mountedSource(kind, mounts, nil) {
			return fmt.Errorf("Docker-Client benötigt eine schreibgeschützt eingebundene Protokollquelle für %s", kind)
		}
	}
	return nil
}

func runContainerClient(ctx context.Context, dir string, c installation, ready func()) error {
	raw, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return errors.New("Docker-Protokollfreigaben konnten nicht geprüft werden")
	}
	if err := validateContainerClient(&c, logMounts(string(raw))); err != nil {
		return err
	}
	listener, err := net.Listen("unix", clientProbePath(dir))
	if err != nil {
		return fmt.Errorf("Lokale Prüfung des Docker-Clients nicht verfügbar: %w", err)
	}
	defer listener.Close()
	var last atomic.Pointer[time.Time]
	pulse := func() {
		now := time.Now()
		last.Store(&now)
	}
	go serveClientProbe(listener, &last)
	group := collectorGroup{
		dir: path.Join(dir, "private", "identity"), server: c.Server, list: c.Sources,
		state: path.Join(dir, "state", "group"), onPoll: pulse,
	}
	return group.run(ctx, slog.New(slog.NewJSONHandler(os.Stdout, nil)), func() {
		pulse()
		if ready != nil {
			ready()
		}
	})
}

// Linux abstract sockets belong to the container's network namespace and
// disappear on process exit, even after SIGKILL. No stale volume marker or
// network listener is needed. A probe only measures local polling progress.
func clientProbePath(dir string) string {
	name := path.Join(dir, ".collector-health")
	if runtime.GOOS == "linux" {
		return "@" + name
	}
	return name
}

func serveClientProbe(listener net.Listener, last *atomic.Pointer[time.Time]) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		// 10 s between polls plus up to 12 s for a failed connection.
		if t := last.Load(); t != nil && time.Since(*t) < 45*time.Second {
			_ = conn.SetWriteDeadline(time.Now().Add(time.Second))
			_, _ = io.WriteString(conn, "live\n")
		}
		_ = conn.Close()
	}
}

func checkContainerClient(ctx context.Context, dir string) error {
	down := errors.New("Lokale Abfrageschleife des Docker-Clients nicht bereit")
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	conn, err := new(net.Dialer).DialContext(ctx, "unix", clientProbePath(dir))
	if err != nil {
		return down
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err := conn.SetReadDeadline(deadline); err != nil {
		return down
	}
	var reply [5]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil || string(reply[:]) != "live\n" {
		return down
	}
	return nil
}
