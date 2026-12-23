// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/identity"
)

func TestClientHostname(t *testing.T) {
	for host, want := range map[string]string{
		"WACHE-01.intern.example": "wache-01",
		"localhost.localdomain":   "localhost",
		"_Keller PC_":             "keller-pc",
		strings.Repeat("X", 70):   strings.Repeat("x", 63),
	} {
		if got := clientHostname(host); got != want {
			t.Errorf("clientHostname(%q) = %q, want %q", host, got, want)
		}
	}
	for _, host := range []string{"", "localhost.localdomain", "~~~"} {
		if !identity.ValidAlias(clientHostname(host)) {
			t.Errorf("missing valid fallback alias for %q", host)
		}
	}
}

func TestInstallationClientRequest(t *testing.T) {
	central := filepath.Join(t.TempDir(), "central")
	if err := identity.Provision(central, "zentrale.example", nil); err != nil {
		t.Fatal(err)
	}
	ca, err := os.ReadFile(filepath.Join(central, "server", "ca.pem"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		platform, input, server, sources string
		args                             []string
	}{
		{"linux", "2\n192.0.2.3\n\n\n0\nj\n", "192.0.2.3:9443", "native", nil},
		{"windows", "0\nJa\n", "zentrale.example:9444", "native,ipban",
			[]string{"-request", "-server", "zentrale.example:9444", "-name", "keller-2", "-sources", "native,json,ipban"}},
	} {
		t.Run(tc.platform, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "client")
			var data []byte
			var out bytes.Buffer
			request := func(ctx context.Context, server, name, hostname, platform string, sources []string, show func(string), acknowledge func() bool) ([]byte, error) {
				if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 5*time.Minute {
					t.Fatal("missing request timeout")
				}
				if server != tc.server || platform != tc.platform || !identity.ValidAlias(hostname) || strings.Join(sources, ",") != tc.sources {
					t.Fatal("invalid request parameters")
				}
				if (platform == "linux" && hostname != "localhost" && name != hostname) ||
					(platform == "linux" && hostname == "localhost" && !strings.HasPrefix(name, "client-")) ||
					(platform == "windows" && name != "keller-2") {
					t.Fatal("wrong alias")
				}
				show("00123456")
				if !strings.Contains(out.String(), "0012 3456") || !acknowledge() {
					t.Fatal("comparison or local acknowledgement missing")
				}
				bundle, _, err := identity.Enroll(ca, name)
				data = bundle
				return bundle, err
			}
			args := append(tc.args, "-out", root)
			if err := installWithPairing(args, strings.NewReader(tc.input), &out, tc.platform, nil, request); err != nil {
				t.Fatal(err, out.String())
			}
			if len(data) == 0 || !bytes.Equal(data, make([]byte, len(data))) {
				t.Fatal("temporary credential data not cleared")
			}
			if !strings.Contains(out.String(), "Neue Clientanfragen zulassen") ||
				!strings.Contains(out.String(), "[j/N]") || strings.Contains(out.String(), "ZIP nach") ||
				(tc.platform == "windows" && !strings.Contains(out.String(), "json benötigt")) {
				t.Fatal("incorrect request instructions", out.String())
			}
			got, err := loadInstallation(root, tc.platform)
			if err != nil || got != (installation{Role: "client", Server: tc.server, Sources: tc.sources}) {
				t.Fatal(got, err)
			}
		})
	}
}

func TestInstallationRequestValidation(t *testing.T) {
	for _, args := range [][]string{
		{"-role", "client"}, // A missing ZIP in a scripted installation never sends a request.
		{"-role", "client", "-name", "keller"},
		{"-role", "server", "-request"},
		{"-request", "-zip", "client.zip"},
		{"-request", "-pair", "address"},
		{"-request", "-name", "invalid alias"},
		{"-request", "-sources", "json"},
		{"-request", "-sources", "native,json,json"},
		{"-request", "-sources", "unknown"},
		{"-request", "-sources", "native", "-out", t.TempDir()},
	} {
		request := func(context.Context, string, string, string, string, []string, func(string), func() bool) ([]byte, error) {
			t.Fatal("sent invalid request", args)
			return nil, nil
		}
		root := filepath.Join(t.TempDir(), "client")
		flags := append([]string{"-out", root, "-server", "zentrale.example", "-account", "none"}, args...)
		err := installWithPairing(flags, strings.NewReader(""), io.Discard, "linux", nil, request)
		if err == nil {
			t.Fatalf("accepted %v", args)
		}
		if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("partial installation left on disk")
		}
	}
}

func TestInstallationRequestRequiresLocalApproval(t *testing.T) {
	for _, input := range []string{"", "\n", "n\n", "unknown\n"} {
		root := filepath.Join(t.TempDir(), "client")
		args := []string{"-request", "-role", "client", "-server", "zentrale.example", "-out", root}
		request := func(_ context.Context, _, _, _, _ string, sources []string, show func(string), acknowledge func() bool) ([]byte, error) {
			show("12345678")
			if len(sources) != 1 || sources[0] != "native" || acknowledge() {
				t.Fatal("new requests must default to native and require an explicit yes")
			}
			return nil, nil // Even an inconsistent transport must not bypass local approval.
		}
		err := installWithPairing(args, strings.NewReader(input), io.Discard, "linux", nil, request)
		if err == nil || !strings.Contains(err.Error(), "nicht bestätigt") {
			t.Fatal("incorrect local refusal", err)
		}
		if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("refusal left installer files", err)
		}
	}
}

func TestInstallationFailedRequest(t *testing.T) {
	for _, account := range []string{"none", "existing"} {
		t.Run(account, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "client")
			args := []string{"-request", "-server", "zentrale.example", "-sources", "native", "-account", account, "-out", root}
			unavailable := errors.New("Clientanfragen sind ausgeschaltet")
			request := func(context.Context, string, string, string, string, []string, func(string), func() bool) ([]byte, error) {
				return nil, unavailable // Never proceed to actual service registration.
			}
			err := installWithPairing(args, strings.NewReader(""), io.Discard, "linux", nil, request)
			if account == "existing" && (runtime.GOOS != "linux" || !isAdministrator()) {
				if err == nil || !strings.Contains(err.Error(), "Administrator") {
					t.Fatal("existing account ignored during privilege checks", err)
				}
			} else if account == "existing" && !strings.HasPrefix(root, "/opt/") {
				if err == nil || !strings.Contains(err.Error(), "/opt") {
					t.Fatal("existing account ignored during directory checks", err)
				}
			} else if !errors.Is(err, unavailable) {
				t.Fatal("server error not propagated", err)
			}
			if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("failed request left a partial installation", err)
			}
		})
	}
}

func TestClientConfirmationCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r, w := io.Pipe()
	defer r.Close()
	defer w.Close()
	result := make(chan bool, 1)
	go func() { result <- confirmClientRequest(ctx, bufio.NewScanner(r), io.Discard) }()
	// Force the scanner to wait for the rest of the line before cancellation.
	if _, err := w.Write([]byte("j")); err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case accepted := <-result:
		if accepted {
			t.Fatal("accepted after cancellation")
		}
	case <-time.After(time.Second):
		t.Fatal("blocked on terminal read after cancellation")
	}
}
