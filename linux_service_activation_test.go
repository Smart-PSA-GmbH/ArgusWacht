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
	const (
		client   = "smart-psa-client.service"
		server   = "smart-psa-server.service"
		exporter = "smart-psa-docker-events.service"
	)
	for _, tc := range []struct {
		name, role, sources, mode, scenario string
		wantExit                            int
		wantExport                          bool
	}{
		{"new client", "client", "native", "-NewAccount", "", 0, false},
		{"server", "server", "", "-ExistingAccount", "", 0, false},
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
			app := root + "/apps/smart-psa-" + tc.role
			primary, identity := client, "identity"
			if tc.role == "server" {
				primary, identity = server, "server"
			}
			for _, d := range []string{bin, units, root + "/examples", root + "/logs/smart-psa", app + "/state", app + "/private/" + identity} {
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
			for _, command := range []string{"id", "uname", "sudo", "getent", "nologin", "useradd", "runuser", "stat", "find", "chown", "chmod", "systemctl", "docker", "setpriv", "go", "install", "mv", "rm", manager} {
				write(bin+"/"+command, activationMock)
			}
			if tc.scenario == "tools" {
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
			c := installation{Role: tc.role, Sources: tc.sources}
			if err := c.serviceFiles(app, "linux"); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(tc.sources, "docker") {
				write(app+"/setup-docker-export.sh", activationExporter)
			}
			rewrite := strings.NewReplacer(
				"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "PATH="+bin,
				"/opt/", root+"/apps/", "/etc/systemd/system/", units+"/",
				"/var/log/", root+"/logs/", "/var/run/docker.sock", root+"/docker.sock",
				"/usr/bin/", bin+"/", "cd / || exit 1", "cd \"$ROOT\" || exit 1",
			)
			script := read(app + "/register-service.sh")
			tool, args := "/bin/sh", []string{app + "/register-service.sh", tc.mode}
			existing := tc.mode == "--repair" || tc.mode == "--update-client"
			if existing {
				script = registerLinux
				if tc.mode == "--update-client" {
					write(root+"/go.mod", "go 1.26\n")
					write(root+"/main.go", "package main\n")
					write(root+"/stub-monitor", "#!/bin/sh\n[ \"$*\" = version ]\n")
				}
				unit := strings.Replace(read(app+"/smart-psa.service"), "User=svc_monitor", "User=svc_test", 1)
				if tc.scenario == "foreign-client" {
					unit += "ExecStartPost=/other\n"
				}
				write(units+"/"+primary, unit)
				write(app+"/state/preserved", "history")
				if tc.scenario == "existing" || tc.scenario == "foreign-export" {
					export := read(app + "/" + exporter)
					if tc.scenario == "foreign-export" {
						export = "unrelated service"
					}
					write(units+"/"+exporter, export)
					write(root+"/logs/smart-psa/docker.jsonl", "existing log")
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
			cmd.Env = []string{"PATH=" + bin, "ROOT=" + root, "HOME=" + root, "SCENARIO=" + tc.scenario}
			cmd.Stdin = strings.NewReader("svc_test\n")
			output, err := cmd.CombinedOutput()
			calls := read(root + "/calls")
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.wantExit {
				t.Fatalf("exit %v, want %d\n%s\n%s", err, tc.wantExit, output, calls)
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
			for _, unit := range []string{client, server, exporter} {
				wantStart := unit == primary || unit == exporter && tc.wantExport
				start := strings.Index(calls, "enable --now "+unit)
				active := strings.Index(calls, "is-active --quiet "+unit)
				reload := strings.Index(calls, "daemon-reload")
				if (start >= 0) != wantStart || (active >= 0) != wantStart || wantStart && !(reload >= 0 && reload < start && start < active) {
					t.Fatalf("unexpected service actions for %s\n%s", unit, calls)
				}
				wantActive := wantStart && !(unit == primary && tc.wantExit == 1 || unit == exporter && tc.wantExit == 3)
				if strings.Contains(string(output), unit+" ist aktiv") != wantActive {
					t.Fatalf("incorrect status for %s\n%s", unit, output)
				}
			}
			if tc.wantExit == 3 && !strings.Contains(string(output), "--repair") {
				t.Fatalf("missing repair hint: %s", output)
			}
			if tc.scenario == "existing" || tc.scenario == "foreign-export" {
				if read(root+"/logs/smart-psa/docker.jsonl") != "existing log" || strings.Contains(calls, "setup") {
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
            build) [ "$5" = -o ] && ln "$ROOT/stub-monitor" "$6" ;;
            *) exit 1 ;;
        esac ;;
    install)
        [ "$PWD" = "$ROOT/apps/smart-psa-client" ] && [ "$7" = -- ] || exit 1
        sed -n p "$8" > "$9" ;;
    mv)
        [ "$PWD" = "$ROOT/apps/smart-psa-client" ] && [ "$4" = monitor ] || exit 1
        /bin/mv "$3" monitor ;;
    rm) exit 0 ;; # The enclosing Go test removes the entire private directory.
    getent) [ "$*" = 'group systemd-journal' ] ;;
    stat) echo 0 ;;
    find) exit 0 ;;
    runuser) [ "$4" = test ] && [ "$5" = -r ] && [ -f "$6" ] ;;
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
            "--system show --property=Version --value"|"enable smart-psa-client.service"|"restart smart-psa-client.service") exit 0 ;;
            "is-active --quiet smart-psa-client.service")
                if [ "$SCENARIO" = rollback ] && [ ! -e "$ROOT/failed" ]; then : >"$ROOT/failed"; exit 1; fi
                [ "$SCENARIO" != inactive ] ;;
            "show -p LoadState --value "*) echo not-found ;;
            "show -p FragmentPath --value "*) echo "$ROOT/units/$5" ;;
            "show -p DropInPaths --value "*) if [ "$SCENARIO" = drop-in ]; then echo custom.conf; fi ;;
            daemon-reload) exit 0 ;;
            "enable --now "*) [ -f "$ROOT/units/$3" ] ;;
            "is-active --quiet "*) [ "$SCENARIO/$3" != export-inactive/smart-psa-docker-events.service ] ;;
            *) exit 1 ;;
        esac ;;
    *) exit 1 ;;
esac
`

const activationExporter = `#!/bin/sh
set -eu
echo "setup $*" >>"$ROOT/calls"
[ "$1" = svc_test ] && [ -f "$ROOT/packages" ] || exit 1
[ "$SCENARIO" != skip ] || exit 0
sed -n p smart-psa-docker-events.service >"$ROOT/units/smart-psa-docker-events.service"
: >"$ROOT/logs/smart-psa/docker.jsonl"
`
