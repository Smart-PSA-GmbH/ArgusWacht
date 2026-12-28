// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

//go:build linux || darwin

package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Exercise the real checksum and extraction steps with a local archive. Only
// the commands explicitly placed in the test PATH can run, including fake sudo.
func TestSourceInstaller(t *testing.T) {
	dir := t.TempDir()
	write := func(name, data string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"awk", "bash", "cp", "dirname", "gzip", "mkdir", "mktemp", "mv", "rm", "tar"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"sha256sum", "shasum"} {
		if path, err := exec.LookPath(name); err == nil {
			if err := os.Symlink(path, filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	write("uname", "#!/bin/sh\nif [ \"$1\" = -s ]; then echo Linux; else echo \"$ARCH\"; fi\n")
	write("systemctl", "#!/bin/sh\nexit 0\n")
	write("sudo", "#!/bin/sh\n[ \"$1\" = -- ] || exit 1\nshift\necho sudo-invoked\nexec \"$@\"\n")
	write("curl", `#!/bin/sh
set -eu
while [ "$1" != --output ]; do shift; done
echo "download $3"
cp "$HOME/$PAYLOAD" "$2"
`)
	write("monitor", `#!/bin/sh
if [ "$1" = install ]; then
    read -r choice
    printf 'choice=%s\n' "$choice"
    printf '<%s>\n' "$@"
fi
`)
	const compiler = `#!/bin/sh
set -eu
test "$GOTOOLCHAIN" = local
case "$1" in
    version) echo "go version go1.26.3 linux/amd64" ;;
    mod) echo "mod $2" ;;
    run)
        test -f main.go
        test "$*" = "run -mod=readonly -trimpath -buildvcs=false ./tools/clientupdates -print-version"
        echo v0.1.0-rc.12 ;;
    build)
        if [ "$PAYLOAD" = fail ]; then exit 8; fi
        test "$5" = "-ldflags=-X main.versionFile=v0.1.0-rc.12"
        while [ "$1" != -o ]; do shift; done
        cp "$HOME/monitor" "$2" ;;
    *) exit 1 ;;
esac
`
	write("go/bin/go", compiler)
	cmd := exec.Command("tar", "-czf", "sdk.tar.gz", "go")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	archive, err := os.ReadFile(filepath.Join(dir, "sdk.tar.gz"))
	if err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	pin := regexp.MustCompile(`linux-amd64\) +expected=[a-f0-9]{64}`)
	write("src/install.sh", pin.ReplaceAllString(string(script), fmt.Sprintf("linux-amd64) expected=%x", sha256.Sum256(archive))))
	write("src/main.go", "")
	write("src/go.mod", "module test\n\ngo 1.26.2\n")
	write("bad", "damaged")
	write("old/go", strings.Replace(compiler, "1.26.3", "1.26.1", 1))
	write("current/go", compiler)

	for _, tc := range []struct {
		name, path, arch, payload, want string
		success, download               bool
	}{
		{"unsupported", "missing", "armv7l", "", "64-Bit", false, false},
		{"current", "current", "x86_64", "", "mod verify", true, false},
		{"build error", "current", "x86_64", "fail", "mod verify", false, false},
		{"corrupt", "missing", "aarch64", "bad", "SHA-256", false, true},
		{"old patch", "old", "x86_64", "sdk.tar.gz", "linux-amd64.tar.gz", true, true},
		{"missing", "missing", "x86_64", "sdk.tar.gz", "linux-amd64.tar.gz", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := t.TempDir()
			run := func(args ...string) (string, error) {
				cmd := exec.Command(filepath.Join(dir, "src/install.sh"), args...)
				cmd.Dir = dir
				cmd.Env = []string{"HOME=" + dir, "XDG_DATA_HOME=" + data, "PATH=" + filepath.Join(dir, tc.path) + ":" + dir,
					"ARCH=" + tc.arch, "PAYLOAD=" + tc.payload}
				cmd.Stdin = strings.NewReader("2\n")
				output, err := cmd.CombinedOutput()
				return string(output), err
			}
			got, err := run("-sources", "native", "-zip", "test file.zip")
			if (err == nil) != tc.success || !strings.Contains(got, tc.want) ||
				strings.Contains(got, "download https://") != tc.download ||
				strings.Contains(got, "sudo-invoked") != (tc.success && os.Geteuid() != 0) ||
				strings.Contains(got, "choice=2\n<install>\n<-sources>\n<native>\n<-zip>\n<test file.zip>") != tc.success {
				t.Fatalf("unexpected installer result (%v)\n%s", err, got)
			}
			if tc.download && tc.success {
				got, err = run("--no-service")
				if err != nil || strings.Contains(got, "download https://") || strings.Contains(got, "sudo-invoked") ||
					!strings.Contains(got, "<install>\n<-account>\n<none>") {
					t.Fatalf("reusing Go without a service failed (%v)\n%s", err, got)
				}
			}
			if leftovers, _ := filepath.Glob(filepath.Join(data, "arguswacht/.install.*")); len(leftovers) != 0 {
				t.Fatalf("temporary files left behind: %v", leftovers)
			}
		})
	}
}
