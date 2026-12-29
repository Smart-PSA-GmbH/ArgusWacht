// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

//go:build linux || darwin

package main

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise the generated registration script and the source installer's
// repair and update paths. Never expose real package managers, systemctl, or user tools
// to the subprocess, even when the test runner itself is root.
func TestLinuxServiceActivation(t *testing.T) {
	for _, tc := range []struct {
		name, role, sources, mode, scenario string
		wantExit                            int
		wantExport                          bool
	}{
		{"new client", "client", "native", "-NewAccount", "tools", 0, false},
		{"native without engine", "client", "native", "-NewAccount", "no-socket", 0, false},
		{"client with USB", "client", "mqtt", "-NewAccount", "no-socket", 0, false},
		{"enable existing native", "client", "native", "--enable-docker", "apt", 0, false},
		{"enable existing legacy native", "client", "native", "--enable-docker", "legacy-tools", 0, false},
		{"enable legacy with Docker templates", "client", "native,docker", "--enable-docker", "legacy-tools", 0, true},
		{"enable legacy with running export", "client", "native,docker", "--enable-docker", "legacy-existing", 0, true},
		{"repeat Docker setup", "client", "native", "--enable-docker", "existing", 0, false},
		{"no engine at bootstrap", "client", "native", "--enable-docker", "no-socket", 1, false},
		{"foreign export at bootstrap", "client", "native", "--enable-docker", "foreign-export", 1, false},
		{"foreign watcher", "client", "native", "--enable-docker", "foreign-watcher", 1, false},
		{"socket access", "client", "native", "--enable-docker", "socket-access", 1, false},
		{"linked request", "client", "native", "--enable-docker", "request-link", 1, false},
		{"foreign marker", "client", "native", "--enable-docker", "foreign-marker", 1, false},
		{"client override at bootstrap", "client", "native", "--enable-docker", "drop-in", 1, false},
		{"export override at bootstrap", "client", "native", "--enable-docker", "export-override", 1, false},
		{"inactive path", "client", "native", "--enable-docker", "inactive-path", 1, false},
		{"server", "server", "", "-ExistingAccount", "", 0, false},
		{"server without udev", "server", "", "-ExistingAccount", "no-udev", 0, false},
		{"existing legacy server", "server", "", "-NewAccount", "old-service", 1, false},
		{"existing legacy client", "client", "native", "-NewAccount", "old-service", 1, false},
		{"legacy repair", "client", "native,docker", "--repair", "legacy-existing", 0, true},
		{"legacy update client", "client", "native", "--update-client", "legacy-update", 0, false},
		{"conflicting clients", "client", "native", "--repair", "conflict", 1, false},
		{"server initialized", "server", "", "-NewAccount", "marker", 1, false},
		{"server extra data", "server", "", "-NewAccount", "extra", 1, false},
		{"server no database", "server", "", "-NewAccount", "missing", 1, false},
		{"server empty database", "server", "", "-NewAccount", "empty", 1, false},
		{"server linked state", "server", "", "-NewAccount", "state-link", 1, false},
		{"server linked users", "server", "", "-NewAccount", "directory-link", 1, false},
		{"server linked database", "server", "", "-NewAccount", "file-link", 1, false},
		{"server shared database", "server", "", "-NewAccount", "hard-link", 1, false},
		{"server public database", "server", "", "-NewAccount", "public", 1, false},
		{"server public users", "server", "", "-NewAccount", "public-users", 1, false},
		{"server foreign database", "server", "", "-NewAccount", "foreign", 1, false},
		{"client unexpected users", "client", "native", "-NewAccount", "users", 1, false},
		{"Docker absent", "client", "native,docker", "-ExistingAccount", "no-socket", 0, false},
		{"Docker dependencies", "client", "native,docker", "-ExistingAccount", "apt", 0, true},
		{"utilities already installed", "client", "native,docker", "-ExistingAccount", "tools", 0, true},
		{"repair Docker", "client", "native,docker", "--repair", "dnf", 0, true},
		{"repair existing export", "client", "native,docker", "--repair", "existing", 0, true},
		{"foreign export unit", "client", "native,docker", "--repair", "foreign-export", 0, false},
		{"foreign client unit", "client", "native,docker", "--repair", "foreign-client", 1, false},
		{"client drop-in", "client", "native", "--repair", "drop-in", 1, false},
		{"update client", "client", "native", "--update-client", "update", 0, false},
		{"rollback client", "client", "native", "--update-client", "rollback", 1, false},
		{"inactive client", "client", "native", "-ExistingAccount", "inactive", 1, false},
		{"package failure", "client", "native,docker", "--repair", "package-failure", 3, false},
		{"helper skipped export", "client", "native,docker", "-ExistingAccount", "skip", 3, false},
		{"inactive export", "client", "native,docker", "-ExistingAccount", "export-inactive", 3, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// A short private path keeps the mock Unix socket within Darwin's limit.
			dir, err := os.MkdirTemp("/tmp", "aw-service-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(dir)
			root, err := filepath.EvalSymlinks(dir)
			if err != nil {
				t.Fatal(err)
			}
			bin, units := root+"/bin", root+"/units"
			prefix := "arguswacht"
			if strings.HasPrefix(tc.scenario, "legacy-") {
				prefix = "smart-psa"
				tc.scenario = strings.TrimPrefix(tc.scenario, "legacy-")
			}
			client := prefix + "-client.service"
			server := prefix + "-server.service"
			exporter := prefix + "-docker-events.service"
			watcher := prefix + "-docker-events.path"
			app := root + "/apps/" + prefix + "-" + tc.role
			primary, identity := client, "identity"
			if tc.role == "server" {
				primary, identity = server, "server"
			}
			for _, d := range []string{bin, units, root + "/examples", root + "/logs/" + prefix, app + "/state", app + "/private/" + identity} {
				if err := os.MkdirAll(d, 0700); err != nil {
					t.Fatal(err)
				}
			}
			write := func(path, data string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(data), 0700); err != nil {
					t.Fatal(err)
				}
			}
			read := func(path string) string {
				t.Helper()
				b, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}
			for _, command := range []string{"awk", "bash", "cmp", "dirname", "grep", "ln", "mkdir", "mktemp", "sed"} {
				path, err := exec.LookPath(command)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(path, bin+"/"+command); err != nil {
					t.Fatal(err)
				}
			}
			manager := "apt-get"
			if tc.scenario == "dnf" {
				manager = "dnf"
			}
			for _, command := range []string{"id", "uname", "sudo", "getent", "nologin", "useradd", "runuser", "stat", "realpath", "find", "chown", "chmod", "systemctl", "docker", "setpriv", "go", "install", "mv", "rm", manager} {
				write(bin+"/"+command, activationMock)
			}
			if tc.scenario == "tools" || tc.scenario == "inactive" || tc.mode == "--enable-docker" && tc.scenario != "apt" {
				for _, command := range []string{"getfacl", "setfacl", "logrotate"} {
					write(bin+"/"+command, activationMock)
				}
				write(root+"/packages", "")
			}
			if tc.scenario != "no-socket" {
				listener, err := net.Listen("unix", root+"/docker.sock")
				if err != nil {
					t.Fatal(err)
				}
				defer listener.Close()
			}
			write(root+"/calls", "")
			write(app+"/monitor", "installed binary\n")
			write(app+"/installation.json", "installed configuration")
			write(app+"/private/"+identity+"/key.pem", "paired identity")
			if tc.role == "server" || tc.scenario == "users" {
				serverStateFixture(t, app, tc.scenario)
			}
			if tc.role == "server" {
				write(app+"/private/web-ip.txt", "192.168.10.77\n")
			}
			c := installation{Role: tc.role, Sources: tc.sources, Meshstick: tc.name == "client with USB"}
			if err := c.serviceFiles(app, "linux"); err != nil {
				t.Fatal(err)
			}
			if tc.role == "server" || c.Meshstick {
				write(app+"/setup-meshstick.sh", "set -e\ntest \"$*\" = --prepare\necho usb-prepared >> \"$ROOT/calls\"\ntest \"$SCENARIO\" != no-udev\n")
			}
			if prefix == "smart-psa" {
				legacy := strings.Replace(read(app+"/arguswacht.service"), "ArgusWacht Systemüberwachung", "Smart PSA Systemüberwachung", 1)
				write(app+"/smart-psa.service", legacy)
				if strings.Contains(tc.sources, "docker") {
					write(app+"/"+exporter, strings.NewReplacer("ArgusWacht Docker", "Smart PSA Docker", "/var/log/arguswacht/", "/var/log/smart-psa/").Replace(string(dockerExport)))
					write(app+"/smart-psa-docker-logrotate", strings.ReplaceAll(string(dockerRotate), "arguswacht-docker", "smart-psa-docker"))
				}
			}
			if tc.scenario == "old-service" || tc.scenario == "conflict" {
				write(units+"/smart-psa-"+tc.role+".service", "old installation")
			}
			if tc.role == "client" {
				write(app+"/setup-docker-export.sh", activationExporter)
			}
			if prefix == "smart-psa" || tc.mode == "--enable-docker" {
				for _, file := range []string{"arguswacht-docker-events.service", "arguswacht-docker-logrotate"} {
					if err := os.Remove(app + "/" + file); err != nil {
						t.Fatal(err)
					}
				}
				if tc.sources == "native" {
					if err := os.Remove(app + "/setup-docker-export.sh"); err != nil {
						t.Fatal(err)
					}
				} else if tc.mode == "--enable-docker" {
					write(app+"/register-service.sh", "role='client'\nlogs='/var/log/smart-psa/docker.jsonl'\n")
					write(app+"/setup-docker-export.sh", "exit 1\n")
				}
			}
			rewrite := strings.NewReplacer(
				"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "PATH="+bin,
				"/opt/", root+"/apps/", "/etc/systemd/system/", units+"/",
				"/var/log/", root+"/logs/", "/var/run/docker.sock", root+"/docker.sock",
				"/usr/bin/", bin+"/", "cd / || exit 1", "cd \"$ROOT\" || exit 1",
			)
			script := read(app + "/register-service.sh")
			tool, args := "/bin/sh", []string{app + "/register-service.sh", tc.mode}
			existing := tc.mode == "--repair" || tc.mode == "--update-client" || tc.mode == "--enable-docker"
			if existing {
				script = registerLinux
				if tc.mode == "--update-client" {
					write(root+"/go.mod", "go 1.26\n")
					write(root+"/main.go", "package main\n")
					write(root+"/stub-monitor", "#!/bin/sh\n[ \"$*\" = version ]\n")
				}
				unit := strings.Replace(read(app+"/"+prefix+".service"), "User=svc_monitor", "User=svc_test", 1)
				if tc.scenario == "foreign-client" {
					unit += "ExecStartPost=/other\n"
				}
				write(units+"/"+primary, unit)
				write(app+"/state/preserved", "history")
				if tc.mode == "--enable-docker" {
					if err := os.MkdirAll(root+"/internal/console", 0700); err != nil {
						t.Fatal(err)
					}
					write(root+"/internal/console/arguswacht-docker-events.service", string(dockerExport))
					write(root+"/examples/arguswacht-docker-logrotate", string(dockerRotate))
					write(root+"/examples/setup-docker-export.sh", activationExporter)
					write(app+"/state/docker.request", "do not execute or edit")
					switch tc.scenario {
					case "request-link":
						if err := os.Remove(app + "/state/docker.request"); err != nil {
							t.Fatal(err)
						}
						if err := os.Symlink(app+"/monitor", app+"/state/docker.request"); err != nil {
							t.Fatal(err)
						}
					case "foreign-watcher":
						write(units+"/"+watcher, "foreign watcher")
					case "foreign-marker":
						write(app+"/docker-provision", "invalid\n")
					}
				}
				if tc.scenario == "existing" || tc.scenario == "foreign-export" {
					export := string(dockerExport)
					if tc.mode != "--enable-docker" || prefix == "smart-psa" {
						export = read(app + "/" + exporter)
					}
					if tc.scenario == "foreign-export" {
						export = "unrelated service"
					}
					write(units+"/"+exporter, export)
					write(root+"/logs/"+prefix+"/docker.jsonl", "existing log")
				}
				write(root+"/install.sh", rewrite.Replace(read("install.sh")))
				tool, args = bin+"/bash", []string{root + "/install.sh", tc.mode}
			}
			script = rewrite.Replace(script)
			if !strings.Contains(script, "\nPATH="+bin+"\n") || !strings.Contains(script, `unit="`+units+"/$name.service") ||
				strings.Contains(script, "/etc/") || strings.Contains(script, "/var/") || strings.Contains(script, "/opt/") {
				t.Fatal("registration script escaped the sandbox")
			}
			if existing {
				write(root+"/examples/register-service.sh", script)
			} else {
				write(app+"/register-service.sh", script)
			}

			cmd := exec.CommandContext(t.Context(), tool, args...)
			cmd.Dir = root
			cmd.Env = []string{"PATH=" + bin, "ROOT=" + root, "HOME=" + root, "SCENARIO=" + tc.scenario, "PREFIX=" + prefix}
			cmd.Stdin = strings.NewReader("svc_test\n")
			output, err := cmd.CombinedOutput()
			calls := read(root + "/calls")
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.wantExit {
				t.Fatalf("exit %v, want %d\n%s\n%s", err, tc.wantExit, output, calls)
			}
			if tc.scenario == "old-service" || tc.scenario == "conflict" {
				if strings.Contains(calls, "enable") || strings.Contains(calls, "chown") || strings.Contains(calls, "useradd") ||
					read(units+"/smart-psa-"+tc.role+".service") != "old installation" {
					t.Fatalf("changed existing installation: %s", calls)
				}
				return
			}
			if tc.role == "server" && tc.wantExit != 0 || tc.scenario == "users" {
				if calls != "show -p LoadState --value "+primary+"\nshow -p LoadState --value smart-psa-"+tc.role+".service\n" {
					t.Fatalf("non-pristine state changed the system: %q", calls)
				}
				return
			}
			if tc.role == "server" || c.Meshstick {
				withoutUSB := tc.scenario == "no-udev"
				installed := read(units + "/" + primary)
				if !strings.Contains(calls, "usb-prepared\n") || !strings.Contains(installed, "PrivateDevices=yes") ||
					strings.Contains(installed, "SupplementaryGroups=meshstick-usb") == withoutUSB ||
					strings.Contains(installed, "DeviceAllow=char-usb_device rw") == withoutUSB ||
					strings.Contains(string(output), "--enable-meshstick") != withoutUSB {
					t.Fatalf("unexpected USB setup\n%s\n%s", installed, output)
				}
			}
			if tc.role == "server" {
				if !strings.Contains(calls, "chmod 0400 private/web-ip.txt\nchown 501 private/web-ip.txt\n") ||
					!strings.Contains(calls, "chown 501 state/users/users.sqlite state/users\nchown 501 state\n") ||
					read(app+"/state/users/users.sqlite") != "account data" {
					t.Fatalf("database was not handed to the service intact: %s", calls)
				}
			} else if strings.Contains(calls, "state/users") {
				t.Fatal("client changed server account files")
			}
			if existing && (read(app+"/state/preserved") != "history" ||
				read(app+"/installation.json") != "installed configuration" || read(app+"/private/identity/key.pem") != "paired identity" ||
				strings.Contains(calls, "useradd") || strings.Contains(calls, "chown")) {
				t.Fatal("unexpected change to existing installation")
			}
			if tc.scenario != "update" && read(app+"/monitor") != "installed binary\n" {
				t.Fatal("previous program was not preserved")
			}
			if tc.mode == "--update-client" {
				backups, err := filepath.Glob(app + "/.previous.*/monitor")
				if err != nil {
					t.Fatal(err)
				}
				restarts := 1
				if tc.scenario == "rollback" {
					restarts = 2
				} else if read(app+"/monitor") != read(root+"/stub-monitor") ||
					len(backups) != 1 || read(backups[0]) != "installed binary\n" {
					t.Fatal("update did not replace and back up the client")
				}
				if strings.Count(calls, "restart "+client+"\nis-active --quiet "+client+"\n") != restarts ||
					strings.Contains(string(output), "Client aktualisiert.") != (tc.wantExit == 0) {
					t.Fatalf("unexpected service restart\n%s\n%s", calls, output)
				}
				return
			}
			if tc.scenario == "foreign-client" || tc.scenario == "drop-in" {
				if strings.Contains(calls, "enable") || strings.Contains(calls, "setup") || strings.Contains(calls, "install -y") {
					t.Fatalf("unexpected activation\n%s", calls)
				}
				return
			}
			if tc.mode == "--enable-docker" {
				if strings.Contains(calls, "restart ") || strings.Contains(calls, "enable --now "+client) ||
					strings.Contains(calls, "enable --now "+exporter) != tc.wantExport || strings.Contains(calls, "go ") {
					t.Fatalf("unexpected client action\n%s", calls)
				}
				if tc.wantExport && (read(app+"/setup-docker-export.sh") != "exit 1\n" ||
					read(app+"/"+exporter) != read(units+"/"+exporter)) {
					t.Fatal("legacy Docker templates replaced or mismatched")
				}
				if tc.scenario != "request-link" && read(app+"/state/docker.request") != "do not execute or edit" {
					t.Fatal("request file changed")
				}
				if tc.scenario == "foreign-watcher" && read(units+"/"+watcher) != "foreign watcher" {
					t.Fatal("foreign watcher overwritten")
				}
				if tc.scenario == "foreign-marker" {
					if read(app+"/docker-provision") != "invalid\n" || strings.Contains(calls, "enable --now "+watcher) {
						t.Fatal("foreign marker replaced or accepted")
					}
					return
				}
				if tc.wantExit != 0 {
					if _, err := os.Lstat(app + "/docker-provision"); !os.IsNotExist(err) {
						t.Fatal("failed activation published the marker")
					}
					return
				}
				if tc.scenario == "existing" {
					retry := exec.CommandContext(t.Context(), tool, args...)
					retry.Dir, retry.Env = root, cmd.Env
					if out, err := retry.CombinedOutput(); err != nil || strings.Contains(read(root+"/calls"), "setup ") ||
						strings.Count(read(root+"/calls"), "chmod 0644 docker-provision") != 1 {
						t.Fatalf("repeated bootstrap changed existing data: %v\n%s", err, out)
					}
				}
			}
			if tc.wantExport || tc.mode == "--enable-docker" || tc.scenario == "tools" || tc.scenario == "inactive" {
				watch := read(units + "/" + watcher)
				if !strings.Contains(watch, "PathChanged="+app+"/state/docker.request\nUnit="+exporter+"\n") ||
					strings.Contains(watch, "Exec") || !strings.Contains(calls, "enable --now "+watcher+"\nis-active --quiet "+watcher) ||
					!strings.Contains(calls, "chmod 0644 docker-provision") || read(app+"/docker-provision") != "1\n" {
					t.Fatalf("missing watcher or permission\n%s\n%s", watch, calls)
				}
			}
			for _, unit := range []string{client, server, exporter} {
				wantStart := unit == primary && tc.mode != "--enable-docker" || unit == exporter && tc.wantExport
				start := strings.Index(calls, "enable --now "+unit)
				active := strings.Index(calls, "is-active --quiet "+unit)
				reload := strings.Index(calls, "daemon-reload")
				if (start >= 0) != wantStart || (active >= 0) != wantStart || wantStart && !(reload >= 0 && reload < start && start < active) {
					t.Fatalf("unexpected service actions for %s\n%s", unit, calls)
				}
				wantActive := unit != server && wantStart && !(unit == primary && tc.wantExit == 1 || unit == exporter && tc.wantExit == 3)
				if strings.Contains(string(output), unit+" ist aktiv") != wantActive {
					t.Fatalf("incorrect status for %s\n%s", unit, output)
				}
			}
			if tc.wantExit == 3 && !strings.Contains(string(output), "--repair") {
				t.Fatalf("missing repair hint: %s", output)
			}
			if tc.scenario == "existing" || tc.scenario == "foreign-export" {
				if read(root+"/logs/"+prefix+"/docker.jsonl") != "existing log" || strings.Contains(calls, "setup") {
					t.Fatal("existing export replaced")
				}
			}
			wantPackages := tc.wantExit == 3 || tc.scenario == "apt" || tc.scenario == "dnf"
			install := "apt-get update\napt-get install -y --no-install-recommends --no-remove acl logrotate\n"
			if manager == "dnf" {
				install = "dnf install -y acl logrotate\n"
			}
			if strings.Contains(calls, manager+" ") != wantPackages || wantPackages && !strings.Contains(calls, install) {
				t.Fatalf("wrong dependencies\n%s", calls)
			}
		})
	}
}

func serverStateFixture(t *testing.T, app, scenario string) {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	state := app + "/state"
	users := state + "/users"
	database := users + "/users.sqlite"
	must(os.Mkdir(users, 0700))
	if scenario == "missing" {
		return
	}
	must(os.WriteFile(database, []byte("account data"), 0600))
	switch scenario {
	case "empty":
		must(os.Truncate(database, 0))
	case "marker":
		must(os.WriteFile(state+"/.users-initialized", nil, 0600))
	case "extra":
		must(os.WriteFile(users+"/users.sqlite-journal", nil, 0600))
	case "state-link":
		must(os.Rename(state, app+"/elsewhere"))
		must(os.Symlink(app+"/elsewhere", state))
	case "directory-link":
		must(os.Rename(users, app+"/elsewhere"))
		must(os.Symlink(app+"/elsewhere", users))
	case "file-link":
		must(os.Rename(database, app+"/elsewhere"))
		must(os.Symlink(app+"/elsewhere", database))
	case "hard-link":
		must(os.Link(database, app+"/elsewhere"))
	case "public":
		must(os.Chmod(database, 0644))
	case "public-users":
		must(os.Chmod(users, 0755))
	}
}

// Keep the real state checks, but replace every privileged tool and use
// a temporary Library tree. The shell can only resolve the mocks below.
func TestMacServerServiceActivation(t *testing.T) {
	const mocks = `
id() { case "$*" in '-u') echo 0 ;; '-u svc_test'|'-G svc_test') echo 501 ;; *) exit 1 ;; esac; }
stat() { echo 0:755; }
find() { if [ "$1" = state ]; then /usr/bin/find "$@"; fi; }
dscl() { echo 'UniqueID: 501'; }
launchctl() { return 1; }
mktemp() { echo "$ROOT/service.plist"; }
plutil() { if [ "$1" = -extract ]; then echo server; fi; }
chown() { echo "chown $*"; }
chmod() { echo "chmod $*"; }
ln() { echo published; }
rm() { :; }
`
	for _, scenario := range []string{"fresh", "legacy", "marker", "extra", "missing", "empty", "state-link", "directory-link", "file-link", "hard-link", "public", "public-users"} {
		t.Run(scenario, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			app := root + "/Library/ArgusWacht"
			for _, dir := range []string{app + "/state", app + "/private/server", root + "/Library/LaunchDaemons"} {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			serverStateFixture(t, app, scenario)
			if scenario == "legacy" {
				if err := os.WriteFile(root+"/Library/LaunchDaemons/de.smart-psa.server.plist", nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			for _, path := range []string{"monitor", "register-server-macos.sh", "installation.json", "private/admin-password.txt",
				"private/server/ca.pem", "private/server/cert.pem", "private/server/key.pem"} {
				if err := os.WriteFile(app+"/"+path, []byte("fixture"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			script := strings.NewReplacer(
				"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "PATH=/nonexistent",
				"/usr/bin/", "", "/usr/sbin/", "", "/bin/", "",
				"/Library", `"$ROOT"/Library`, "</dev/tty", "", ">/dev/tty", "",
			).Replace(string(registerMac))
			if !strings.Contains(script, "PATH=/nonexistent") || strings.Contains(script, "/bin/") ||
				strings.Contains(script, "/sbin/") || strings.Contains(script, "/dev/tty") {
				t.Fatal("registration script escaped the sandbox")
			}
			cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", mocks+script, app+"/register-server-macos.sh", "-ExistingAccount")
			cmd.Dir, cmd.Env = root, []string{"ROOT=" + root, "PATH=/nonexistent"}
			cmd.Stdin = strings.NewReader("svc_test\n")
			output, err := cmd.CombinedOutput()
			calls := string(output)
			if scenario == "fresh" {
				if err != nil || !strings.Contains(calls, "chown 501 ") || !strings.Contains(calls, "de.arguswacht.server.plist") ||
					!strings.Contains(calls, " state/users/users.sqlite state/users state\n") || !strings.Contains(calls, "published") {
					t.Fatalf("database handoff failed: %v\n%s", err, calls)
				}
			} else if scenario == "legacy" {
				if err == nil || !strings.Contains(calls, "de.smart-psa.server.plist") || strings.Contains(calls, "chown") || strings.Contains(calls, "published") {
					t.Fatalf("modified an existing installation: %v\n%s", err, calls)
				}
			} else if err == nil || !strings.Contains(calls, "Benutzerdatenbank") || strings.Contains(calls, "chown") || strings.Contains(calls, "published") {
				t.Fatalf("unsafe server state: %v\n%s", err, calls)
			}
		})
	}
}

const activationMock = `#!/bin/sh
set -eu
name=${0##*/}
case "$name" in
    uname) if [ "$1" = -m ]; then echo x86_64; else echo Linux; fi ;;
    id) [ "$1" = -u ] || exit 1; if [ "$#" = 1 ]; then echo 0; else echo 501; fi ;;
    sudo)
        [ "$1" = -- ] && [ "$2" = /bin/sh ] && [ "$3" = "$ROOT/examples/register-service.sh" ] || exit 1
        shift; exec "$@" ;;
    go)
        case "$1" in
            version) echo "go version go1.26.12 linux/amd64" ;;
            mod) exit 0 ;;
            run) [ "$5" = ./tools/clientupdates ] && [ "$6" = -print-version ] && echo v0.1.0-rc.12 ;;
            build) [ "$5" = "-ldflags=-X main.versionFile=v0.1.0-rc.12" ] && [ "$6" = -o ] && ln "$ROOT/stub-monitor" "$7" ;;
            *) exit 1 ;;
        esac ;;
    install)
        [ "$PWD" = "$ROOT/apps/$PREFIX-client" ] && [ "$7" = -- ] || exit 1
        sed -n p "$8" > "$9" ;;
    mv)
        [ "$PWD" = "$ROOT/apps/$PREFIX-client" ] && [ "$4" = monitor ] || exit 1
        /bin/mv "$3" monitor ;;
    rm) exit 0 ;; # The enclosing Go test removes the entire private directory.
    getent) [ "$*" = 'group systemd-journal' ] ;;
    stat)
        if [ "$2" = %u:%a:%h ]; then echo 0:644:1; exit 0; fi
        if [ "$2" = %u:%a ]; then echo 501:700; exit 0; fi
        if [ "$2" = %u:%h ]; then echo 0:1; exit 0; fi
        if [ "$SCENARIO" = foreign ] && [ "$3" = state/users/users.sqlite ]; then echo 501; else echo 0; fi ;;
    realpath) [ "$1" = -e ] && echo "$2" ;;
    find)
        if [ "$1" = state ]; then exec /usr/bin/find "$@"; fi
        exit 0 ;;
    runuser)
        [ "$4" = /bin/sh ] && [ "$5" = -c ] && [ "$7" = sh ] || exit 1
        if [ "$8" = "$ROOT/docker.sock" ]; then
            [ "$6" = '[ -S "$1" ] && [ ! -w "$1" ]' ] && [ "$SCENARIO" != socket-access ]; exit
        fi
        [ "$6" = ': < "$1"' ] || [ "$6" = '[ -r "$1" ]' ] || exit 1
        [ -f "$8" ] ;;
    chown|chmod|useradd) echo "$name $*" >>"$ROOT/calls" ;;
    apt-get|dnf)
        echo "$name $*" >>"$ROOT/calls"
        if [ "$1" = install ]; then
            [ "$SCENARIO" != package-failure ] || exit 1
            : >"$ROOT/packages"
        fi ;;
    systemctl)
        echo "$*" >>"$ROOT/calls"
        case "$*" in
            "--system show --property=Version --value"|"enable $PREFIX-client.service"|"restart $PREFIX-client.service") exit 0 ;;
            "is-active --quiet $PREFIX-client.service")
                if [ "$SCENARIO" = rollback ] && [ ! -e "$ROOT/failed" ]; then : >"$ROOT/failed"; exit 1; fi
                [ "$SCENARIO" != inactive ] ;;
            "show -p LoadState --value "*) echo not-found ;;
            "show -p FragmentPath --value "*) echo "$ROOT/units/$5" ;;
            "show -p DropInPaths --value "*) if [ "$SCENARIO" = drop-in ] || [ "$SCENARIO/$5" = export-override/$PREFIX-docker-events.service ]; then echo custom.conf; fi ;;
            daemon-reload) exit 0 ;;
            "enable --now "*) [ -f "$ROOT/units/$3" ] ;;
            "is-active --quiet "*) [ "$SCENARIO/$3" != export-inactive/$PREFIX-docker-events.service ] && [ "$SCENARIO/$3" != inactive-path/$PREFIX-docker-events.path ] ;;
            *) exit 1 ;;
        esac ;;
    *) exit 1 ;;
esac
`

const activationExporter = `#!/bin/sh
set -eu
echo "setup $*" >>"$ROOT/calls"
{ [ "$1" = svc_test ] || [ "$1" = "$PREFIX-client" ]; } && [ -f "$ROOT/packages" ] || exit 1
if [ "$#" = 2 ]; then
    [ "$2" = "$PREFIX" ] && grep -Fq "try-restart $PREFIX-docker-events.service" "$PREFIX-docker-logrotate" || exit 1
fi
[ "$SCENARIO" != skip ] || exit 0
sed -n p "$PREFIX-docker-events.service" >"$ROOT/units/$PREFIX-docker-events.service"
: >"$ROOT/logs/$PREFIX/docker.jsonl"
`
