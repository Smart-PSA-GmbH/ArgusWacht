// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"feuerwache.local/monitor/internal/source"
)

//go:embed examples/register-service.ps1
var registerWindows []byte

//go:embed examples/register-server-macos.sh
var registerMac []byte

//go:embed examples/register-service.sh
var registerLinux string

//go:embed examples/arguswacht.service
var systemdTemplate string

//go:embed examples/setup-meshstick.sh
var setupMeshstick []byte

//go:embed examples/70-arguswacht-meshstick.rules
var meshstickRule []byte

//go:embed examples/setup-docker-export.sh
var setupDocker []byte

//go:embed internal/console/arguswacht-docker-events.service
var dockerExport []byte

//go:embed examples/arguswacht-docker-logrotate
var dockerRotate []byte

// Web logs require an explicit local selection, even on a managed client.
func availableSources(platform string) string {
	sources := []string{"native"}
	for _, kind := range []string{"docker", "mqtt", "kubernetes", "keycloak", "json", "fail2ban", "ipban"} {
		if source.LocalServicePath(platform, kind) != "" {
			sources = append(sources, kind)
		}
	}
	return strings.Join(sources, ",")
}

func serviceDir(platform, role string) string {
	switch platform {
	case "linux":
		return "/opt/arguswacht-" + role
	case "windows":
		return filepath.Join(os.Getenv("ProgramFiles"), "ArgusWacht-"+role)
	case "darwin":
		return "/Library/ArgusWacht"
	}
	return ""
}

func (c installation) serviceFiles(root, platform string) error {
	write := func(name string, data []byte) error {
		return os.WriteFile(filepath.Join(root, name), data, 0600)
	}
	switch platform {
	case "windows":
		return write("register-service.ps1", registerWindows)
	case "darwin":
		return write("register-server-macos.sh", registerMac)
	case "linux":
		path := filepath.ToSlash(root)
		if strings.ContainsAny(path, "\\\"%$") || strings.IndexFunc(path, unicode.IsControl) >= 0 {
			return errors.New("Installationspfad enthält für die systemd-Vorlage ungeeignete Zeichen")
		}
		unit := strings.ReplaceAll(systemdTemplate, "/opt/arguswacht/", path+"/")
		kinds := strings.Split(c.Sources, ",")
		journal := "no"
		if c.Role == "client" && slices.Contains(kinds, "native") {
			journal = "yes"
			unit = strings.Replace(unit, "User=svc_monitor", "User=svc_monitor\nSupplementaryGroups=systemd-journal", 1)
		}
		if c.Role == "server" || c.Meshstick {
			// The group applies only to this unit. udev limits write access
			// to matching devices, including receivers connected after boot.
			unit = strings.Replace(unit, "PrivateDevices=yes", "PrivateDevices=yes\nBindPaths=-/dev/bus/usb\nDeviceAllow=char-usb_device rw\nSupplementaryGroups=meshstick-usb", 1)
			if err := write("setup-meshstick.sh", setupMeshstick); err != nil {
				return err
			}
			if err := write("70-arguswacht-meshstick.rules", meshstickRule); err != nil {
				return err
			}
		}
		if err := write("arguswacht.service", []byte(unit)); err != nil {
			return err
		}
		docker := "no"
		if c.Role == "client" {
			if slices.Contains(kinds, "docker") {
				docker = "yes"
			}
			for name, data := range map[string][]byte{
				"setup-docker-export.sh":           setupDocker,
				"arguswacht-docker-events.service": dockerExport,
				"arguswacht-docker-logrotate":      dockerRotate,
			} {
				if err := write(name, data); err != nil {
					return err
				}
			}
		}
		// Only compile fixed local paths into the script, never user input.
		var paths []string
		for _, kind := range kinds {
			if path := source.LocalServicePath(platform, kind); path != "" {
				paths = append(paths, path)
			}
			if path := source.WebErrorPath(platform, kind); path != "" {
				paths = append(paths, path)
			}
		}
		script := strings.NewReplacer("@ROLE@", c.Role, "@JOURNAL@", journal, "@DOCKER@", docker, "@LOGFILES@", strings.Join(paths, " ")).Replace(registerLinux)
		return write("register-service.sh", []byte(script))
	}
	return nil
}

func serviceScript(platform string) string {
	switch platform {
	case "windows":
		return "register-service.ps1"
	case "linux":
		return "register-service.sh"
	case "darwin":
		return "register-server-macos.sh"
	}
	return ""
}

func registerService(root, account string, in io.Reader, out io.Writer) error {
	param := "-NewAccount"
	if account == "existing" {
		param = "-ExistingAccount"
	}
	script := filepath.Join(root, serviceScript(runtime.GOOS))
	command := exec.Command("/bin/sh", script, param)
	if runtime.GOOS == "windows" {
		tool := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
		if !filepath.IsAbs(tool) {
			return errors.New("Windows-Systemverzeichnis prüfen")
		}
		command = exec.Command(tool, "-NoProfile", "-File", script, param)
	}
	command.Dir, command.Stdin, command.Stdout, command.Stderr = root, in, out, out
	if err := command.Run(); err != nil {
		if exit, ok := err.(*exec.ExitError); ok && runtime.GOOS == "linux" && exit.ExitCode() == 3 {
			return errors.New("Linux-Client gestartet. Docker-Export nach Behebung des Fehlers mit ./install.sh --repair nachholen")
		}
		return fmt.Errorf("Dienstregistrierung unvollständig. Dateien bleiben unter %s. Konto, Rechte und Dienst vor einem neuen Versuch prüfen (%w)", root, err)
	}
	return nil
}
