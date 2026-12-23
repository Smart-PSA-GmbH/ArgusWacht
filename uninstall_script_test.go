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

func TestUninstallLinuxClient(t *testing.T) {
	script, err := os.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	write := func(t *testing.T, path, contents string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0700); err != nil {
			t.Fatal(err)
		}
	}

	// Only these tools are on PATH. Guard file operations separately from sudo
	// because the installer bypasses sudo when the tests run as root.
	bin := t.TempDir()
	for _, name := range []string{"awk", "bash", "grep", "mktemp", "mv"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if name == "mktemp" || name == "mv" {
			name = "real-" + name
		}
		if err := os.Symlink(path, filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	redirected := strings.ReplaceAll(string(script), "/opt/", `"$HOME"/opt/`)
	redirected = strings.ReplaceAll(redirected, "/etc/systemd/system/", `"$HOME"/etc/systemd/system/`)
	write(t, bin+"/install.sh", redirected)
	write(t, bin+"/uname", "#!/bin/sh\necho Linux\n")
	write(t, bin+"/sudo", `#!/bin/sh
[ "$1" = -- ] || exit 1
shift
case "$1" in systemctl|mktemp|mv) exec "$@" ;; *) exit 1 ;; esac
`)
	write(t, bin+"/mktemp", `#!/bin/sh
[ "$*" = "-d $CLIENT-backup.XXXXXXXX" ] || exit 1
backup=$(real-mktemp -d "$CLIENT-backup.XXXXXXXX") || exit 1
echo "$backup" > "$HOME/backup"
echo "$backup"
`)
	write(t, bin+"/mv", `#!/bin/sh
read -r backup < "$HOME/backup" || exit 1
[ "$1" = -- ] && [ "$3" = "$backup/" ] || exit 1
case "$2" in "$UNIT"|"$CLIENT") exec real-mv "$2" "$backup/" ;; *) exit 1 ;; esac
`)
	write(t, bin+"/systemctl", `#!/bin/sh
echo "$*" >> "$HOME/calls"
case "$*" in
    "show -p FragmentPath --value smart-psa-client.service") echo "$UNIT" ;;
    "show -p DropInPaths --value smart-psa-client.service") echo "$DROPINS" ;;
    "disable --now smart-psa-client.service") [ "$STOP" != fail ] ;;
    "daemon-reload") [ ! -e "$UNIT" ] && [ -f "$CLIENT/monitor" ] ;;
    *) exit 1 ;;
esac
`)
	const unit = `[Unit]
Description=Smart PSA Systemüberwachung
[Service]
User=smart-psa-client
ExecStart="/opt/smart-psa-client/monitor" start
`
	for _, tc := range []struct {
		name, unit, answer, stop, dropIns string
		wantErr, removed                  bool
	}{
		{"missing unit", "", "ja", "", "", false, false},
		{"declined", unit, "n", "", "", false, false},
		{"default decline", unit, "", "", "", false, false},
		{"foreign unit", strings.Replace(unit, "Smart PSA Systemüberwachung", "Other", 1), "j", "", "", true, false},
		{"different path", strings.Replace(unit, "/monitor", "/other", 1), "j", "", "", true, false},
		{"drop-in", unit, "j", "", "override.conf", true, false},
		{"stop failed", unit, "j", "fail", "", true, false},
		{"confirmed", unit, "ja", "", "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			client := root + "/opt/smart-psa-client"
			units := root + "/etc/systemd/system"
			service := units + "/smart-psa-client.service"
			wantUnit := strings.ReplaceAll(tc.unit, "/opt/", root+"/opt/")
			write(t, root+"/calls", "")
			write(t, units+"/smart-psa-docker-events.service", "export")
			write(t, units+"/smart-psa-server.service", "server")
			if tc.unit != "" {
				write(t, service, wantUnit)
			}
			files := []string{"monitor", "installation.json", "smart-psa.service", "private/identity/key.pem"}
			for _, name := range files {
				write(t, client+"/"+name, name)
			}
			read := func(path string) string {
				t.Helper()
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return string(data)
			}
			run := func(wantErr bool) {
				t.Helper()
				cmd := exec.Command(bin+"/install.sh", "--uninstall")
				cmd.Dir = root
				cmd.Env = []string{"PATH=" + bin, "HOME=" + root, "CLIENT=" + client, "UNIT=" + service,
					"STOP=" + tc.stop, "DROPINS=" + tc.dropIns}
				cmd.Stdin = strings.NewReader(tc.answer + "\n")
				if out, err := cmd.CombinedOutput(); (err != nil) != wantErr {
					t.Fatalf("unexpected result (%v)\n%s\n%s", err, out, read(root+"/calls"))
				}
			}
			run(tc.wantErr)
			calls := read(root + "/calls")
			if tc.unit == "" && calls != "" ||
				strings.Contains(calls, "disable --now smart-psa-client.service") != (tc.removed || tc.stop == "fail") ||
				strings.Contains(calls, "daemon-reload") != tc.removed {
				t.Fatalf("unexpected systemctl calls: %q", calls)
			}
			if tc.removed {
				run(false)
				if read(root+"/calls") != calls {
					t.Fatal("second uninstall invoked systemctl")
				}
			}
			backups, err := filepath.Glob(client + "-backup.*")
			if err != nil || len(backups) > 1 || (len(backups) == 1) != tc.removed {
				t.Fatalf("unexpected backups: %v (%v)", backups, err)
			}
			if tc.removed {
				for _, path := range []string{client, service} {
					if _, err := os.Lstat(path); !os.IsNotExist(err) {
						t.Fatalf("expected %s to be moved (%v)", path, err)
					}
				}
				client = backups[0] + "/smart-psa-client"
				service = backups[0] + "/smart-psa-client.service"
			}
			for _, name := range files {
				if read(client+"/"+name) != name {
					t.Errorf("client file changed: %s", name)
				}
			}
			if tc.unit != "" && read(service) != wantUnit ||
				read(units+"/smart-psa-docker-events.service") != "export" ||
				read(units+"/smart-psa-server.service") != "server" {
				t.Fatal("unexpected change to client data or unrelated services")
			}
		})
	}
}
