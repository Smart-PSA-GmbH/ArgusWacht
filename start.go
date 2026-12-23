// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"feuerwache.local/monitor/internal/identity"
	"feuerwache.local/monitor/internal/policy"
	"feuerwache.local/monitor/internal/updates"
)

func startInstallation(ctx context.Context, args []string, out io.Writer) error {
	f := flag.NewFlagSet("start", flag.ContinueOnError)
	f.SetOutput(out)
	windowsService := f.Bool("windows-service", false, "Start durch die Windows-Dienstverwaltung")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return errors.New("Unerwartete Argumente. Hilfe mit monitor start -h")
	}
	root, err := executableDir()
	if err != nil {
		return err
	}
	if !*windowsService && !exists(filepath.Join(root, "installation.json")) {
		root = filepath.Join(root, dataFolder)
	}
	return runInstallation(ctx, root, *windowsService, out)
}

func executableDir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	exe, err = filepath.EvalSymlinks(exe)
	return filepath.Dir(exe), err
}

func runInstallation(ctx context.Context, root string, windowsService bool, out io.Writer) error {
	c, err := loadInstallation(root, runtime.GOOS)
	if err != nil {
		return err
	}
	start := func(ctx context.Context, out io.Writer, ready func()) error {
		state := filepath.Join(root, "state")
		private := filepath.Join(root, "private")
		if c.Role == "client" {
			group := installedGroup(root, c)
			log := slog.New(slog.NewJSONHandler(out, nil))
			if isAdministrator() || !updates.ValidTarget(runtime.GOOS, runtime.GOARCH) {
				log.Warn("Client-Updates erfordern ein unterstütztes System und ein Dienstkonto ohne Administratorrechte")
				return group.run(ctx, log, ready)
			}
			tlsConfig, err := identity.Client(group.dir)
			if err != nil {
				return err
			}
			build, _ := strconv.ParseInt(clientBuild, 10, 64)
			return updates.Run(ctx, root, c.Server, tlsConfig, strings.TrimSpace(versionFile), build, log, ready,
				func(ctx context.Context, signal func()) error { return group.run(ctx, log, signal) })
		}
		password, err := privateFile(filepath.Join(private, "admin-password.txt"), 1024)
		if err != nil || len(strings.TrimSpace(string(password))) < 16 {
			return errors.New("Admin-Passwortdatei unter private/admin-password.txt und Zugriffsrechte prüfen (mindestens 16 Zeichen)")
		}
		command := []string{"serve", "-config", "", "-listen", c.Server, "-web", strconv.Itoa(c.Web),
			"-identity", filepath.Join(private, "server"), "-state", state}
		command = optionalInputs(command, private)
		return runCommand(ctx, command, out, &installedServer{password: strings.TrimSpace(string(password)), ready: ready})
	}
	if windowsService {
		return runInstalledWindows(c.Role, start)
	}
	return start(ctx, out, func() {})
}

// Set for native builds prepared by the release publisher.
var clientBuild = "0"

func installedGroup(root string, c installation) collectorGroup {
	return collectorGroup{
		dir: filepath.Join(root, "private", "identity"), server: c.Server, list: c.Sources,
		state: filepath.Join(root, "state", "group"),
	}
}

// The service owns the lifecycle. The signed worker can only run the local
// collector with its existing enrollment and cannot start another updater.
func updatedClient(ctx context.Context, args []string, out io.Writer) error {
	if len(args) != 1 || !filepath.IsAbs(args[0]) || isAdministrator() {
		return errors.New("Nur für einen verwalteten Client ohne Administratorrechte")
	}
	c, err := loadInstallation(args[0], runtime.GOOS)
	if err != nil || c.Role != "client" {
		return errors.New("Clientkonfiguration konnte nicht geladen werden")
	}
	group := installedGroup(args[0], c)
	return group.run(ctx, slog.New(slog.NewJSONHandler(out, nil)), func() {
		fmt.Fprintln(out, "ARGUSWACHT_READY")
	})
}

func loadInstallation(root, platform string) (installation, error) {
	var c installation
	raw, err := privateFile(filepath.Join(root, "installation.json"), 4096)
	if err != nil {
		return c, fmt.Errorf("Installation im Programmordner %s prüfen: %w", root, err)
	}
	if err := policy.DecodeJSON(raw, &c); err != nil {
		return c, errors.New("Ungültige installation.json. Rolle und Einstellungen prüfen")
	}
	err = c.validate(platform)
	return c, err
}

func privateFile(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) || info.Size() > limit {
		return nil, errors.New("Datei und private Zugriffsrechte prüfen")
	}
	return os.ReadFile(path)
}

func optionalInputs(command []string, private string) []string {
	for _, option := range []struct{ flag, name string }{
		{"-model", "model.json"}, {"-training", "training.txt"}, {"-directory", "directory.json"},
	} {
		path := filepath.Join(private, option.name)
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			command = append(command, option.flag, path)
		}
	}
	return command
}
