// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"feuerwache.local/monitor/internal/identity"
	"feuerwache.local/monitor/internal/source"
)

func TestInstallationEndpoint(t *testing.T) {
	for in, want := range map[string]string{
		"leitstelle":             "leitstelle:9443",
		"zentrale.example:10443": "zentrale.example:10443",
		"10.40.0.10":             "10.40.0.10:9443",
		"fd00::10":               "[fd00::10]:9443",
		"[fd00::1]:9030":         "[fd00::1]:9030",
	} {
		if got, err := serverEndpoint(in); err != nil || got != want {
			t.Errorf("%s became %s, error %v", in, got, err)
		}
	}
	for _, in := range []string{"", ":9443", "https://wache.de", "fw:443/path", "a@b", "fw#x", "fw:0", "fw:65536",
		"fw:port", "fw:", "fw:12:34", "fw;start", "  fw", "10.1.1.300", "localhost", "127.0.0.1",
		"0.0.0.0", "::", "::1", "[fd00::1%en0]:1234", "[host]:123", "224.1.1.1"} {
		if _, err := serverEndpoint(in); err == nil {
			t.Errorf("accepted %q", in)
		}
	}
}

func TestInstallationWizard(t *testing.T) {
	base := t.TempDir()
	server := filepath.Join(base, "Neue Zentrale")
	var output bytes.Buffer
	serverInput := strings.NewReader("1\nzentrale.example:10443\n0\n" + server + "\n")
	if err := install([]string{"-web", "8877"}, serverInput, &output, "darwin"); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadInstallation(server, "darwin")
	if err != nil || cfg != (installation{Role: "server", Server: "zentrale.example:10443", Web: 8877}) {
		t.Fatal(cfg, err)
	}
	passwordFile := filepath.Join(server, "private", "admin-password.txt")
	password, err := privateFile(passwordFile, 1024)
	if err != nil || len(bytes.TrimSpace(password)) < 16 || bytes.Contains(output.Bytes(), bytes.TrimSpace(password)) {
		t.Fatal("admin password missing or printed", err)
	}
	if !strings.Contains(output.String(), "127.0.0.1:8877") || !strings.Contains(output.String(), "Client") {
		t.Fatal("missing instructions")
	}
	certDir := filepath.Join(server, "private", "server")
	cert, err := identity.Server(certDir)
	if err != nil || clientAddress(cfg.Server, cert) != cfg.Server || clientAddress("other.example:9443", cert) != "" || clientAddress("127.0.0.1:9443", cert) != "" {
		t.Fatal("unexpected client address", err)
	}
	if err := install([]string{"-role", "server", "-server", "new.example", "-out", server}, strings.NewReader(""), io.Discard, "linux"); err == nil {
		t.Fatal("existing server overwritten")
	}
	if again, err := os.ReadFile(passwordFile); err != nil || !bytes.Equal(again, password) {
		t.Fatal("existing password changed")
	}
	ca, err := os.ReadFile(filepath.Join(certDir, "ca.pem"))
	if err != nil {
		t.Fatal(err)
	}
	for _, platform := range []string{"linux", "windows"} {
		t.Run(platform, func(t *testing.T) {
			root := filepath.Join(base, platform+" client")
			zip := filepath.Join(base, "identity "+platform+".zip")
			archive, der, err := identity.Enroll(ca, platform)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(zip, archive, 0600); err != nil {
				t.Fatal(err)
			}
			input := strings.NewReader("Client\n" + cfg.Server + "\n\"" + zip + "\"\nnative, mqtt\n0\n" + root + "\n")
			var out bytes.Buffer
			if err := install(nil, input, &out, platform); err != nil {
				t.Fatal(err)
			}
			client, err := loadInstallation(root, platform)
			if err != nil || client != (installation{Role: "client", Server: cfg.Server, Sources: "native,mqtt"}) {
				t.Fatal(client, err)
			}
			if !strings.Contains(out.String(), "Serveradresse") || strings.Contains(out.String(), "Passwortdatei") {
				t.Fatal("missing server prompt or server credentials in client output")
			}
			pair, err := identity.Client(filepath.Join(root, "private", "identity"))
			if err != nil || !bytes.Equal(pair.Certificates[0].Certificate[0], der) {
				t.Fatal("wrong client certificate", err)
			}
			for _, name := range []string{"private/admin-password.txt", "private/server", "state/settings.json", "private/model.json"} {
				if _, err := os.Stat(filepath.Join(root, name)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("unexpected client file %s", name)
				}
			}
			binary, service := "monitor", "smart-psa.service"
			if platform == "windows" {
				binary, service = "monitor.exe", "register-service.ps1"
			}
			for _, name := range []string{binary, service} {
				if info, err := os.Stat(filepath.Join(root, name)); err != nil || info.Size() == 0 {
					t.Errorf("missing %s", name)
				}
			}
		})
	}
}

func TestInstallationValidation(t *testing.T) {
	for _, args := range [][]string{
		{"-role", "other", "-server", "fw"},
		{"-role", "client", "-zip", "test.zip"},
		{"-role", "client", "-server", "fw"},
		{"-role", "client", "-server", "fw", "-web", "9000", "-zip", "test.zip"},
		{"-role", "server", "-server", "fw", "-web", "9443"},
		{"-role", "server", "-server", "fw", "-web", "0"},
		{"-role", "server", "-server", "fw", "-account", "root"},
		{"-role", "server", "-server", "fw", "-sources", "native"},
		{"-role", "server", "-server", "fw", "-zip", "test.zip"},
		{"-role", "client", "-server", "fw", "-zip", "missing.zip"},
	} {
		target := filepath.Join(t.TempDir(), "target")
		if err := install(append(args, "-out", target), strings.NewReader(""), io.Discard, "linux"); err == nil {
			t.Errorf("accepted %v", args)
		}
		if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("partial installation left on disk")
		}
	}
}

func TestInstallationRejectsMixedSettings(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "installation.json")
	for _, raw := range []string{
		`{"role":"client","server":"fw","sources":"native","web":8787}`,
		`{"role":"server","server":"fw","sources":"native","web":8787}`,
		`{"role":"client","server":"fw","sources":"native","endpoint":"https://example.com"}`,
		`{"role":"client","server":"fw","sources":"native","role":"server"}`,
		`{"role":"client","server":"fw","sources":"ipban"}`,
		`{"role":"client","server":"fw","sources":"../file"}`,
		`{"role":"unknown","server":"fw"}`,
		`{"role":"client","server":"","sources":"native"}`,
	} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadInstallation(root, "linux"); err == nil {
			t.Error("accepted", raw)
		}
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := privateFile(path, 4096); err == nil {
			t.Fatal("accepted readable private file")
		}
	}
}

func TestInstallationServiceSources(t *testing.T) {
	for _, tc := range []struct{ platform, expected string }{
		{"linux", "native,docker,mqtt,kubernetes,keycloak,json,fail2ban"},
		{"windows", "native,docker,mqtt,kubernetes,keycloak,json,ipban"},
	} {
		sources := availableSources(tc.platform)
		if sources != tc.expected {
			t.Errorf("unexpected list for %s: %s", tc.platform, sources)
		}
		if _, err := localSources(tc.platform, sources); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		role, sources   string
		journal, docker bool
	}{
		{"server", "", false, false},
		{"client", "native", true, false},
		{"client", "mqtt", false, false},
		{"client", availableSources("linux"), true, true},
	} {
		dir := t.TempDir()
		c := installation{Role: tc.role, Sources: tc.sources}
		if err := c.serviceFiles(dir, "linux"); err != nil {
			t.Fatal(err)
		}
		unit, err := os.ReadFile(filepath.Join(dir, "smart-psa.service"))
		if err != nil || bytes.Contains(unit, []byte("/opt/smart-psa/")) || bytes.Contains(unit, []byte("SupplementaryGroups=systemd-journal")) != tc.journal {
			t.Fatalf("unexpected unit %s: %v", unit, err)
		}
		script, err := os.ReadFile(filepath.Join(dir, "register-service.sh"))
		if err != nil || !bytes.Contains(script, []byte("role='"+tc.role+"'")) || bytes.Contains(script, []byte("@LOGFILES@")) || bytes.Contains(script, []byte("logs='/var/log/smart-psa/docker.jsonl")) != tc.docker {
			t.Errorf("incorrect service script for %v", tc)
		}
		for _, file := range []string{"setup-docker-export.sh", "smart-psa-docker-events.service", "smart-psa-docker-logrotate"} {
			_, err := os.Stat(filepath.Join(dir, file))
			if (err == nil) != tc.docker {
				t.Errorf("%s unexpected for %v", file, tc)
			}
		}
	}
}

func TestWebReaderSelectionAndPermissions(t *testing.T) {
	for _, platform := range []string{"linux", "windows"} {
		if _, err := localSources(platform, "native,nginx,apache"); err != nil {
			t.Fatal(err)
		}
		for _, kind := range []string{"nginx", "apache"} {
			if strings.Contains(availableSources(platform), kind) {
				t.Fatal("auto must not authorize web logs")
			}
			err := run(t.Context(), []string{"collect", "-source", kind, "-log", "other.log"}, io.Discard)
			if err == nil || !strings.Contains(err.Error(), "-log") {
				t.Fatal("web sources must use fixed paths")
			}
			root := t.TempDir()
			c := installation{Role: "client", Sources: kind}
			if err := c.serviceFiles(root, platform); err != nil {
				t.Fatal(err)
			}
			script, err := os.ReadFile(filepath.Join(root, serviceScript(platform)))
			if err != nil {
				t.Fatal(err)
			}
			for _, path := range []string{source.LocalServicePath(platform, kind), source.WebErrorPath(platform, kind)} {
				if path == "" || !bytes.Contains(script, []byte(path)) {
					t.Errorf("missing %s %s log in permission helper", platform, kind)
				}
			}
			if platform == "linux" && bytes.Count(script, []byte("/access.log")) != 1 {
				t.Fatal("Linux service helper requests unselected web logs")
			}
		}
	}
}

func TestInstallationAutoClient(t *testing.T) {
	base := t.TempDir()
	if err := identity.Provision(filepath.Join(base, "central"), "fw.example", nil); err != nil {
		t.Fatal(err)
	}
	ca, err := os.ReadFile(filepath.Join(base, "central", "server", "ca.pem"))
	if err != nil {
		t.Fatal(err)
	}
	archive, _, err := identity.Enroll(ca, "pi")
	if err != nil {
		t.Fatal(err)
	}
	path, dir := filepath.Join(base, "client.zip"), filepath.Join(base, "client")
	if err := os.WriteFile(path, archive, 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"-role", "client", "-server", "fw.example", "-zip", path, "-out", dir}
	if err := install(args, strings.NewReader(""), io.Discard, "linux"); err != nil {
		t.Fatal(err)
	}
	c, err := loadInstallation(dir, "linux")
	if err != nil || c.Server != "fw.example:9443" || c.Sources != availableSources("linux") || c.Role != "client" {
		t.Fatal(c, err)
	}
}
