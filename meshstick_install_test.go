// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

//go:build linux || darwin

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLinuxMeshstickSetup(t *testing.T) {
	for _, scenario := range []string{"new", "legacy", "stopped", "old-usb", "missing-bind", "missing-lib", "apt", "dnf", "conflict", "override", "foreign", "failed-start", "unsafe", "bad-rule", "broad-rule"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			bin, units := root+"/bin", root+"/etc/systemd/system"
			prefix, description := "arguswacht", "ArgusWacht"
			if scenario == "legacy" {
				prefix, description = "smart-psa", "Smart PSA"
			}
			name := prefix + "-server"
			app, unit := root+"/opt/"+name, units+"/"+name+".service"
			rules := root + "/etc/udev/rules.d"
			target := rules + "/99-zz-arguswacht-meshstick.rules"
			for _, dir := range []string{app, bin, units, rules, root + "/examples"} {
				if err := os.MkdirAll(dir, 0700); err != nil {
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
			write := func(path, body string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(body), 0700); err != nil {
					t.Fatal(err)
				}
			}
			for _, command := range []string{"awk", "bash", "cmp", "cp", "chmod", "dirname", "grep", "mktemp", "mv", "sed"} {
				path, err := exec.LookPath(command)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(path, bin+"/"+command); err != nil {
					t.Fatal(err)
				}
			}
			manager := "apt-get"
			if scenario == "dnf" {
				manager = "dnf"
			}
			for _, command := range []string{"systemctl", "sudo", "stat", "flock", "uname", "id", "getent", "groupadd", "ldconfig", "udevadm", manager} {
				write(bin+"/"+command, meshstickSetupMock)
			}
			rewrite := strings.NewReplacer("PATH=/usr/sbin:/usr/bin:/sbin:/bin", "PATH="+bin, "/opt", root+"/opt", "/etc", root+"/etc", "[[ -d /dev/bus/usb ]]", "[[ -d "+root+"/bus ]]", "/proc/$pid/root/dev/bus/usb", root+"/proc/$pid")
			for _, file := range []string{"install.sh", "examples/arguswacht.service", "examples/70-arguswacht-meshstick.rules", "examples/setup-meshstick.sh"} {
				write(root+"/"+file, rewrite.Replace(read(file)))
			}
			if !strings.Contains(read(root+"/examples/setup-meshstick.sh"), "PATH="+bin+"\n") {
				t.Fatal("unsandboxed PATH")
			}
			template := app + "/" + prefix + ".service"
			original := strings.NewReplacer("/opt/arguswacht/", app+"/", "ArgusWacht System", description+" System").Replace(read("examples/arguswacht.service"))
			if scenario == "old-usb" {
				original = strings.Replace(original, "PrivateDevices=yes", "PrivateDevices=yes\nBindPaths=-/dev/bus/usb\nDeviceAllow=char-usb_device rw", 1)
			}
			write(template, original)
			write(app+"/monitor", "previous binary")
			write(unit, strings.Replace(original, "User=svc_monitor", "User="+name, 1))
			switch scenario {
			case "conflict":
				write(units+"/smart-psa-server.service", "existing")
			case "foreign":
				write(unit, read(unit)+"Environment=custom\n")
			case "bad-rule":
				write(target, "foreign rule")
			case "broad-rule":
				write(root+"/examples/70-arguswacht-meshstick.rules", "SUBSYSTEM==\"usb\", MODE=\"0666\"\n")
			}
			if scenario == "missing-bind" {
				if err := os.Mkdir(root+"/bus", 0700); err != nil {
					t.Fatal(err)
				}
			}
			before := read(unit)
			write(root+"/calls", "")
			run := func() (string, error) {
				cmd := exec.CommandContext(t.Context(), root+"/install.sh", "--enable-meshstick")
				if scenario == "new" {
					cmd = exec.CommandContext(t.Context(), bin+"/bash", root+"/examples/setup-meshstick.sh", "--prepare")
				}
				cmd.Dir = root
				cmd.Env = []string{"ROOT=" + root, "PATH=" + bin, "CASE=" + scenario, "NAME=" + name}
				out, err := cmd.CombinedOutput()
				return string(out), err
			}
			output, err := run()
			calls := read(root + "/calls")
			switch scenario {
			case "conflict", "foreign", "override", "unsafe", "bad-rule", "broad-rule", "failed-start":
				if err == nil || read(unit) != before || read(template) != original {
					t.Fatalf("changed installation on failed setup: %v\n%s\n%s", err, output, calls)
				}
				if scenario == "failed-start" {
					if strings.Count(calls, "systemctl restart "+name+".service\n") != 2 {
						t.Fatalf("failed to restore service: %s", calls)
					}
				} else if strings.Contains(calls, "udevadm") || strings.Contains(calls, "groupadd") || strings.Contains(calls, "restart") {
					t.Fatalf("failed preflight had side effects: %s", calls)
				}
				return
			}
			if err != nil {
				t.Fatalf("setup failed: %v\n%s\n%s", err, output, calls)
			}
			if !strings.Contains(read(target), `SUBSYSTEM=="usb", ENV{DEVTYPE}=="usb_device", ATTR{idVendor}=="1a86", ATTR{idProduct}=="5512", GROUP="meshstick-usb", MODE="0660"`) ||
				!strings.Contains(calls, "udevadm trigger --action=change --subsystem-match=usb --attr-match=idVendor=1a86 --attr-match=idProduct=5512 --settle\n") ||
				strings.Contains(calls, "apt-get install -y --no-install-recommends --no-remove libusb-1.0-0") != (scenario == "apt" || scenario == "missing-lib") ||
				strings.Contains(calls, "dnf install -y libusb1") != (scenario == "dnf") {
				t.Fatalf("unexpected USB setup: %s", calls)
			}
			if scenario == "new" {
				if strings.Contains(calls, "systemctl") {
					t.Fatalf("preparation touched a service: %s", calls)
				}
				return
			}
			if got := read(unit); !strings.Contains(got, "PrivateDevices=yes\nBindPaths=-/dev/bus/usb\nDeviceAllow=char-usb_device rw\nSupplementaryGroups=meshstick-usb\n") ||
				strings.Count(got, "BindPaths=") != 1 || got != strings.Replace(read(template), "User=svc_monitor", "User="+name, 1) ||
				read(app+"/monitor") != "previous binary" {
				t.Fatalf("unexpected service: %s", got)
			}
			if scenario == "missing-lib" {
				if err := os.Remove(root + "/lib"); err != nil {
					t.Fatal(err)
				}
			}
			initial, err := os.Stat(target)
			if err != nil {
				t.Fatal(err)
			}
			if output, err := run(); err != nil {
				t.Fatalf("repeated setup failed: %v\n%s", err, output)
			}
			if again, err := os.Stat(target); err != nil || !os.SameFile(initial, again) {
				t.Fatal("replaced existing rule")
			}
			restarts := 1
			if scenario == "missing-bind" || scenario == "missing-lib" {
				restarts++
			}
			if scenario == "stopped" {
				restarts = 0
			}
			if calls = read(root + "/calls"); strings.Count(calls, "systemctl restart "+name+".service\n") != restarts ||
				strings.Count(calls, "systemctl daemon-reload\n") != 1 || strings.Count(calls, "groupadd ") != 1 {
				t.Fatalf("unexpected repeated activation: %s", calls)
			}
		})
	}
}

const meshstickSetupMock = `#!/bin/sh
set -eu
tool=${0##*/}
echo "$tool $*" >>"$ROOT/calls"
case "$tool" in
    uname) echo Linux ;;
    sudo) [ "$*" = "-- /bin/bash $ROOT/examples/setup-meshstick.sh --enable-meshstick" ] && shift && exec "$@" ;;
    stat) if [ "$CASE/$4" = "unsafe/$ROOT/opt/$NAME" ]; then echo 0:777; else echo 0:755; fi ;;
    id) if [ "$#" = 1 ]; then echo 0; else echo 948; fi ;;
    flock) exit 0 ;;
    getent) [ -e "$ROOT/group" ] || exit 2; echo 'meshstick-usb:x:927:' ;;
    groupadd) [ "$*" = "--system meshstick-usb" ] && : >"$ROOT/group" ;;
    ldconfig) if [ -e "$ROOT/lib" ] || { [ "$CASE" != missing-lib ] && [ "$CASE" != apt ] && [ "$CASE" != dnf ]; }; then echo 'libusb-1.0.so.0 (libc6)'; fi ;;
    apt-get|dnf) if [ "$1" = install ]; then : >"$ROOT/lib"; fi ;;
    udevadm) exit 0 ;;
    systemctl)
        case "$*" in
            "show -p FragmentPath --value $NAME.service") echo "$ROOT/etc/systemd/system/$NAME.service" ;;
            "show -p DropInPaths --value $NAME.service") if [ "$CASE" = override ]; then echo custom.conf; fi ;;
            "show -p ActiveState --value $NAME.service") if [ "$CASE" = stopped ]; then echo inactive; else echo active; fi ;;
            "show -p MainPID --value $NAME.service") echo 998 ;;
            daemon-reload|"restart $NAME.service") exit 0 ;;
            "is-active --quiet $NAME.service") [ "$CASE" != failed-start ] ;;
            *) exit 1 ;;
        esac ;;
    *) exit 1 ;;
esac
`
