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
	"feuerwache.local/monitor/internal/users"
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

func checkInstalledOwner(t *testing.T, root, name, password string) {
	t.Helper()
	cfg, err := loadInstallation(root, "linux")
	if err != nil || cfg.Owner != name {
		t.Fatal("unexpected owner in installation", err)
	}
	data, err := os.ReadFile(filepath.Join(root, "installation.json"))
	if err != nil || bytes.Contains(data, []byte(password)) {
		t.Fatal("missing configuration or password exposed", err)
	}
	store, err := users.Open(filepath.Join(root, "state", "users"), "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	u, err := store.Authenticate(name, password)
	if err != nil || u.Username != name || u.Role != users.Owner {
		t.Fatal("initial owner could not sign in", err)
	}
	if !strings.EqualFold(name, "admin") {
		if _, err := store.Authenticate("admin", password); err == nil {
			t.Fatal("temporary setup account still active")
		}
	}
}

func checkPendingOwner(t *testing.T, root, name, code string) {
	t.Helper()
	store, err := openAccounts(filepath.Join(root, "state"), &installedServer{owner: name})
	if err != nil {
		t.Fatal(err)
	}
	if user, err := store.PendingOwner(); err != nil || user != name {
		t.Fatal("missing initial password setup", err)
	}
	if _, err := store.Authenticate(name, code); err != users.ErrCredentials {
		t.Fatal("code accepted for regular login")
	}
	const chosen = "my-new-password-at-install"
	if _, err := store.ClaimOwner(code, chosen); err != nil {
		t.Fatal(err)
	}
	store.Close()
	checkInstalledOwner(t, root, name, chosen)
}

func TestInstallationOwner(t *testing.T) {
	root := filepath.Join(t.TempDir(), "server")
	const name = "Leitung.Wache-1_A"
	var out bytes.Buffer
	if err := install([]string{"-role", "server", "-server", "fw", "-owner", name, "-out", root}, strings.NewReader(""), &out, "linux"); err != nil {
		t.Fatal(err)
	}
	data, err := privateFile(filepath.Join(root, "private", "admin-password.txt"), 1024)
	password := strings.TrimSpace(string(data))
	if err != nil || len(password) < 16 || strings.Contains(out.String(), password) || !strings.Contains(out.String(), name) {
		t.Fatal("missing owner instructions or password exposed", err)
	}
	if strings.Contains(out.String(), "läuft als Dienst") || strings.Contains(out.String(), "ssh -N") || !strings.Contains(out.String(), "./monitor start") {
		t.Fatal("manual installation requires a foreground start")
	}
	if exists(filepath.Join(root, "private", "web-ip.txt")) {
		t.Fatal("additional listener configured by default")
	}
	checkPendingOwner(t, root, name, password)
}

func TestInstallationOptionalLinuxWebIP(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "server")
	exe := filepath.Join(dir, "monitor")
	if err := os.WriteFile(exe, []byte("test program"), 0700); err != nil {
		t.Fatal(err)
	}
	c := installation{Role: "server", Server: "zentrale:9443", Web: 8787, Owner: "Leitung"}
	const ip = "192.168.10.8"
	if _, err := c.write(root, exe, "linux", ip, nil); err != nil {
		t.Fatal(err)
	}
	data, err := privateFile(filepath.Join(root, "private", "web-ip.txt"), 128)
	if err != nil || string(data) != ip+"\n" {
		t.Fatal("incorrect private HTTPS setting", err)
	}
	if config, err := loadInstallation(root, "linux"); err != nil || config != c {
		t.Fatal("unexpected change to installation.json", err)
	}
	cfg, err := identity.Server(filepath.Join(root, "private", "server"))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	c.printLinuxServerAccess(root, webFingerprint(cfg), &out)
	if !strings.Contains(out.String(), "https://zentrale:8787/") || !strings.Contains(out.String(), "http://127.0.0.1:8787/") || !strings.Contains(out.String(), webFingerprint(cfg)) {
		t.Fatal("missing certificate fingerprint or incorrect local or LAN URL")
	}
}

func TestLinuxServerAccessInstructions(t *testing.T) {
	c := installation{Role: "server", Server: "zentrale:9443", Web: 8877, Owner: "Leitung"}
	var out bytes.Buffer
	c.printLinuxServerAccess("/opt/Wache 1's Zentrale", "", &out)
	for _, want := range []string{
		"Die Zentrale läuft als Dienst",
		"Ein manueller Start ist nicht nötig",
		"/opt/Wache 1's Zentrale/monitor",
		"http://127.0.0.1:8877/",
		"Leitung (Owner)",
		`sudo cat '/opt/Wache 1'\''s Zentrale/private/admin-password.txt'`,
		"ssh -N -o ExitOnForwardFailure=yes -L 127.0.0.1:18787:127.0.0.1:8877 benutzer@server",
		"http://127.0.0.1:18787/",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in %s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "./monitor") || strings.Contains(out.String(), "9443") || strings.Contains(out.String(), "Verwaltung im LAN") {
		t.Fatal("unexpected manual start or client port in web instructions")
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
	if err != nil || cfg != (installation{Role: "server", Server: "zentrale.example:10443", Web: 8877, Owner: "admin"}) {
		t.Fatal(cfg, err)
	}
	passwordFile := filepath.Join(server, "private", "admin-password.txt")
	password, err := privateFile(passwordFile, 1024)
	if err != nil || len(bytes.TrimSpace(password)) < 16 || bytes.Contains(output.Bytes(), bytes.TrimSpace(password)) {
		t.Fatal("admin password missing or printed", err)
	}
	checkPendingOwner(t, server, "admin", strings.TrimSpace(string(password)))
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
			for _, name := range []string{"", "admin"} {
				args := []string{"-role", "client", "-owner", name, "-server", cfg.Server, "-sources", "native", "-zip", zip, "-out", root}
				if err := install(args, strings.NewReader(""), io.Discard, platform); err == nil || exists(root) {
					t.Fatal("client accepted -owner")
				}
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
			if !strings.Contains(out.String(), "Serveradresse") || strings.Contains(out.String(), "Einrichtungscode") {
				t.Fatal("missing server prompt or server credentials in client output")
			}
			pair, err := identity.Client(filepath.Join(root, "private", "identity"))
			if err != nil || !bytes.Equal(pair.Certificates[0].Certificate[0], der) {
				t.Fatal("wrong client certificate", err)
			}
			for _, name := range []string{"private/admin-password.txt", "private/server", "state/users", "state/settings.json", "private/model.json"} {
				if _, err := os.Stat(filepath.Join(root, name)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("unexpected client file %s", name)
				}
			}
			binary, service := "monitor", "arguswacht.service"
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
		{"-role", "server", "-server", "fw", "-owner", ".leitung"},
		{"-role", "server", "-server", "fw", "-owner", strings.Repeat("x", 65)},
		{"-role", "server", "-server", "fw", "-web", "9443"},
		{"-role", "server", "-server", "fw", "-web", "0"},
		{"-role", "server", "-server", "fw", "-account", "root"},
		{"-role", "server", "-server", "fw", "-account", "none", "-web-ip", "10.0.0.8"},
		{"-role", "client", "-server", "fw", "-request", "-web-ip", "10.0.0.8"},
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
	if err := os.WriteFile(path, []byte(`{"role":"server","server":"fw","web":8787}`), 0600); err != nil {
		t.Fatal(err)
	}
	if cfg, err := loadInstallation(root, "linux"); err != nil || cfg.Owner != "" {
		t.Fatal("legacy installation no longer recognizable", err)
	}
	for _, raw := range []string{
		`{"role":"client","server":"fw","sources":"native","owner":"admin"}`,
		`{"role":"server","server":"fw","web":8787,"owner":"invalid name"}`,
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
		unit, err := os.ReadFile(filepath.Join(dir, "arguswacht.service"))
		if err != nil || !bytes.Contains(unit, []byte(filepath.ToSlash(dir)+"/monitor")) || bytes.Contains(unit, []byte("SupplementaryGroups=systemd-journal")) != tc.journal {
			t.Fatalf("unexpected unit %s: %v", unit, err)
		}
		script, err := os.ReadFile(filepath.Join(dir, "register-service.sh"))
		if err != nil || !bytes.Contains(script, []byte("role='"+tc.role+"'")) || bytes.Contains(script, []byte("@LOGFILES@")) || bytes.Contains(script, []byte("logs='/var/log/arguswacht/docker.jsonl")) != tc.docker {
			t.Errorf("incorrect service script for %v", tc)
		}
		for _, file := range []string{"setup-docker-export.sh", "arguswacht-docker-events.service", "arguswacht-docker-logrotate"} {
			_, err := os.Stat(filepath.Join(dir, file))
			if (err == nil) != (tc.role == "client") {
				t.Errorf("%s unexpected for %v", file, tc)
			}
		}
		if bytes.Contains(script, []byte("@DOCKER@")) || bytes.Contains(script, []byte("docker='yes'")) != tc.docker {
			t.Errorf("incorrect Docker source selection for %v", tc)
		}
	}
}

func TestMeshstickServiceAccess(t *testing.T) {
	for _, role := range []string{"client", "server"} {
		for _, on := range []bool{false, true} {
			dir := t.TempDir()
			c := installation{Role: role, Meshstick: on}
			if err := c.serviceFiles(dir, "linux"); err != nil {
				t.Fatal(err)
			}
			want := role == "server" || on
			unit, err := os.ReadFile(filepath.Join(dir, "arguswacht.service"))
			if err != nil || !bytes.Contains(unit, []byte("PrivateDevices=yes\n")) ||
				bytes.Contains(unit, []byte("BindPaths=-/dev/bus/usb\n")) != want ||
				bytes.Contains(unit, []byte("DeviceAllow=char-usb_device rw\n")) != want ||
				bytes.Contains(unit, []byte("SupplementaryGroups=meshstick-usb\n")) != want {
				t.Fatalf("unexpected USB access for %s (requested %t): %s %v", role, on, unit, err)
			}
			for _, name := range []string{"setup-meshstick.sh", "70-arguswacht-meshstick.rules"} {
				if _, err := os.Stat(filepath.Join(dir, name)); (err == nil) != want {
					t.Fatalf("unexpected USB helper %s for %s (requested %t)", name, role, on)
				}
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
