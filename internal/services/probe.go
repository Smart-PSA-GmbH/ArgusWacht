// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Package services reads running system service names from an enrolled host.
package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	maxNames     = 2048
	maxBytes     = 2 << 20
	probeTimeout = 12 * time.Second
	systemctl    = "/usr/bin/systemctl"
	linuxArgs    = "list-units --type=service --state=running --no-legend --no-pager --plain --full"
	windowsArgs  = "-NoLogo -NoProfile -NonInteractive -Command"
	// The same quoted script works through both cmd and PowerShell login shells.
	windowsQuery = "[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new(); ConvertTo-Json -Compress -InputObject @(Get-Service -ErrorAction Stop | Where-Object Status -eq Running | Select-Object -ExpandProperty Name)"
)

var (
	errProbe = errors.New("Laufende Dienste konnten nicht abgefragt werden")
	errNames = errors.New("Ungültige oder zu große Diensteliste")
)

// Normalize validates the entire sample before publishing any part of it.
func Normalize(names []string) ([]string, error) {
	if len(names) > maxNames {
		return nil, errNames
	}
	out := make([]string, len(names))
	for i, name := range names {
		if name == "" || len(name) > 256 || !utf8.ValidString(name) || strings.TrimSpace(name) != name ||
			strings.IndexFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) }) >= 0 {
			return nil, errNames
		}
		out[i] = name
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

func Remote(ctx context.Context, platform string, execute func(context.Context, string) ([]byte, error)) ([]string, error) {
	var command string
	switch platform {
	case "linux":
		command = "LC_ALL=C " + systemctl + " " + linuxArgs
	case "windows":
		command = "powershell.exe " + windowsArgs + ` "` + windowsQuery + `"`
	default:
		return nil, errProbe
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	data, err := execute(ctx, command)
	return parse(ctx, platform, data, err)
}

type output struct{ buf bytes.Buffer }

func (o *output) Write(p []byte) (int, error) {
	if len(p) > maxBytes-o.buf.Len() {
		return 0, errNames
	}
	return o.buf.Write(p)
}

func Local(ctx context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		cmd = exec.CommandContext(ctx, systemctl, strings.Fields(linuxArgs)...)
		cmd.Env = []string{"LC_ALL=C"}
	case "windows":
		root := os.Getenv("SystemRoot")
		if !filepath.IsAbs(root) {
			return nil, errProbe
		}
		exe := filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
		cmd = exec.CommandContext(ctx, exe, append(strings.Fields(windowsArgs), windowsQuery)...)
	default:
		return nil, errProbe
	}
	var out output
	cmd.Stdout = &out
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	return parse(ctx, runtime.GOOS, out.buf.Bytes(), err)
}

func parse(ctx context.Context, platform string, data []byte, err error) ([]string, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, errProbe
	}
	if len(data) > maxBytes || !utf8.Valid(data) {
		return nil, errNames
	}
	var names []string
	switch platform {
	case "linux":
		for line := range strings.Lines(string(data)) {
			var fields [4]string
			i := 0
			for field := range strings.FieldsSeq(line) {
				fields[i] = field
				i++
				if i == len(fields) {
					break
				}
			}
			if i == 0 {
				continue
			}
			if len(names) >= maxNames || !strings.HasSuffix(fields[0], ".service") || fields[2] != "active" || fields[3] != "running" {
				return nil, errNames
			}
			names = append(names, strings.Clone(fields[0]))
		}
	case "windows":
		data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
		decoder := json.NewDecoder(bytes.NewReader(data))
		if delim, err := decoder.Token(); err != nil || delim != json.Delim('[') || !json.Valid(data) {
			return nil, errNames
		}
		for decoder.More() {
			var name string
			if len(names) >= maxNames || decoder.Decode(&name) != nil {
				return nil, errNames
			}
			names = append(names, name)
		}
	default:
		return nil, errProbe
	}
	return Normalize(names)
}
