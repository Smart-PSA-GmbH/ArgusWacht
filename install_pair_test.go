// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/identity"
	"feuerwache.local/monitor/internal/pairing"
)

func TestInstallationPairing(t *testing.T) {
	const server = "zentrale.example:9443"
	address := "keller@" + server + "#" + strings.Repeat("A", 64)
	central := filepath.Join(t.TempDir(), "central")
	if err := identity.Provision(central, "zentrale.example", nil); err != nil {
		t.Fatal(err)
	}
	ca, err := os.ReadFile(filepath.Join(central, "server", "ca.pem"))
	if err != nil {
		t.Fatal(err)
	}
	for _, platform := range []string{"linux", "windows"} {
		t.Run(platform, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "client")
			args := []string{"-pair", address, "-sources", "native"}
			input := "0\n" + root + "\n"
			if platform == "windows" {
				args = nil
				input = "2\n" + address + "\nnative\n" + input
			}
			data, der, err := identity.Enroll(ca, "keller")
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			join := func(ctx context.Context, peer pairing.Target, show func(string)) ([]byte, error) {
				if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 5*time.Minute {
					t.Fatal("missing or excessive pairing timeout")
				}
				if peer.Name != "keller" || peer.Server != server {
					t.Fatal("wrong client or server")
				}
				show("01234567")
				return data, nil
			}
			if err := installWithPairing(args, strings.NewReader(input), &out, platform, join, nil); err != nil {
				t.Fatal(err, out.String())
			}
			text := out.String()
			if !strings.Contains(text, "0123 4567") || !strings.Contains(text, "in der Zentrale bestätigen") ||
				strings.Contains(text, "Pfad zur ZIP") || strings.Contains(text, address) || strings.Contains(text, "PRIVATE KEY") {
				t.Fatal("incorrect pairing instructions", text)
			}
			if !bytes.Equal(data, make([]byte, len(data))) {
				t.Fatal("client data not cleared")
			}
			cfg, err := loadInstallation(root, platform)
			if err != nil || cfg != (installation{Role: "client", Server: server, Sources: "native"}) {
				t.Fatal(cfg, err)
			}
			id, err := identity.Client(filepath.Join(root, "private", "identity"))
			if err != nil || !bytes.Equal(id.Certificates[0].Certificate[0], der) {
				t.Fatal("client identity was not installed", err)
			}
		})
	}
}

func TestInstallationPairingRejectsBeforeContact(t *testing.T) {
	address := "keller@zentrale.example:9443#" + strings.Repeat("A", 64)
	for _, args := range [][]string{
		{"-role", "server", "-pair", address},
		{"-role", "client", "-pair", ""},
		{"-role", "client", "-pair", "invalid"},
		{"-role", "client", "-pair", address, "-zip", "test.zip"},
		{"-role", "client", "-pair", address, "-server", "zentrale.example"},
		{"-role", "client", "-pair", address, "-sources", "unknown"},
		{"-pair", address}, // incomplete dialog
		{"-role", "client", "-pair", address, "-out", t.TempDir()},
	} {
		join := func(context.Context, pairing.Target, func(string)) ([]byte, error) {
			t.Fatal("contacted server with invalid options or occupied directory", args)
			return nil, nil
		}
		root := filepath.Join(t.TempDir(), "client")
		if err := installWithPairing(append([]string{"-out", root}, args...), strings.NewReader(""), io.Discard, "linux", join, nil); err == nil {
			t.Fatal("accepted", args)
		}
		if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("unexpected install directory", err)
		}
	}
}

func TestInstallationPairingCanceled(t *testing.T) {
	root := filepath.Join(t.TempDir(), "client")
	address := "keller@zentrale.example:9443#" + strings.Repeat("A", 64)
	args := []string{"-role", "client", "-pair", address, "-sources", "native", "-out", root}
	rejected := errors.New("Kopplung von der Zentrale abgelehnt")
	join := func(_ context.Context, _ pairing.Target, show func(string)) ([]byte, error) {
		show("01234567")
		return nil, rejected
	}
	err := installWithPairing(args, strings.NewReader(""), io.Discard, "linux", join, nil)
	if !errors.Is(err, rejected) {
		t.Fatal("rejection not propagated", err)
	}
	if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed pairing left a partial installation", err)
	}
}
