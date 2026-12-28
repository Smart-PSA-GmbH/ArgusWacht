// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"feuerwache.local/monitor/internal/updates"
)

func TestSourceVersion(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PATH", dir)
	t.Setenv("GIT_DIR", "/another/checkout")
	check := func(base, want string) {
		t.Helper()
		if err := os.WriteFile("VERSION", []byte(base+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := sourceVersion()
		if got != want || (err != nil) != (want == "") {
			t.Fatalf("base %q: got %q, %v, want %q", base, got, err, want)
		}
	}
	const base = "v0.1.0-rc.7"
	check("v0.1.0-rc.0", "")
	if err := os.Mkdir(".git", 0700); err != nil {
		t.Fatal(err)
	}
	check(base, base) // Git unavailable.
	if runtime.GOOS == "windows" {
		return
	}
	const git = `#!/bin/sh
set -eu
test "${GIT_DIR:-}" = ""
test "$GIT_ALLOW_PROTOCOL" = ""
test "$GIT_NO_LAZY_FETCH" = 1
test "$*" = '--git-dir=.git for-each-ref --points-at=HEAD --format=%(refname:lstrip=2) refs/tags/'
printf '%s\n' v0.1.0-rc.6 v0.1.0-rc.10 v0.1.0-rc.9 v0.1.0-rc.011 v0.1.0-rc.11+dev v0.1.0 v0.2.0-rc.42
`
	if err := os.WriteFile("git", []byte(git), 0700); err != nil {
		t.Fatal(err)
	}
	check(base, "v0.1.0-rc.10")
	check("v0.1.0-rc.12", "v0.1.0-rc.12")
	check("v0.1.0", "v0.1.0")
	if err := os.Remove(".git"); err != nil {
		t.Fatal(err)
	}
	check(base, base) // Source archive inside another repository.
}

func TestPrepareSignedUpdates(t *testing.T) {
	root := t.TempDir()
	out := filepath.Join(root, "state", "updates")
	key := filepath.Join(root, "keys", "test.key")
	const version = "v0.1.0-rc.3"
	compile := func(target, path, v string, build int64) error {
		if v != version {
			t.Fatalf("built %s with wrong version %q", target, v)
		}
		return os.WriteFile(path, []byte(target), 0600)
	}
	if err := prepare(out, key, version, 123, compile); err != nil {
		t.Fatal(err)
	}
	pub, err := updates.ReadPublisher(out)
	if err != nil {
		t.Fatal(err)
	}
	path := updates.BinaryPath(out, "linux", "arm64")
	check := func(build int64) {
		t.Helper()
		r, err := updates.LoadRelease(out, "linux", "arm64", pub)
		if err != nil || r.Version != version || r.Build != build || updates.VerifyBinary(path, r) != nil {
			t.Fatal("wrong catalog", err)
		}
		if r, err := updates.LoadRelease(out, "windows", "amd64", pub); err != nil || r.Build != build {
			t.Fatal("missing windows package", err)
		}
	}
	check(123)
	if err := prepare(out, key, version, 123, compile); err == nil {
		t.Fatal("non-increasing build accepted")
	}
	if err := prepare(out, key, version, 124, func(string, string, string, int64) error { return errors.New("build failed") }); err == nil {
		t.Fatal("missing build failure")
	}
	check(123)
	if err := prepare(out, key, version, 125, compile); err != nil {
		t.Fatal(err)
	}
	check(125)
	if err := os.WriteFile(filepath.Join(out, "unrelated"), []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := prepare(out, key, version, 126, compile); err == nil {
		t.Fatal("replaced foreign directory")
	}
	check(125)
	if err := os.Remove(key); err != nil {
		t.Fatal(err)
	}
	if err := prepare(out, key, version, 127, compile); err == nil {
		t.Fatal("lost signing key regenerated")
	}
	if _, err := os.Stat(key); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("new key on existing site")
	}
}

func TestCentralInstallation(t *testing.T) {
	for _, name := range []string{"", "arguswacht-data"} {
		root := t.TempDir()
		dir := filepath.Join(root, name)
		state := filepath.Join(dir, "state")
		if err := os.MkdirAll(state, 0700); err != nil {
			t.Fatal(err)
		}
		write := func(path, text string) {
			t.Helper()
			if err := os.WriteFile(path, []byte(text), 0700); err != nil {
				t.Fatal(err)
			}
		}
		config := filepath.Join(dir, "installation.json")
		write(config, `{"role":"client"}`)
		if _, err := serverState(root); err == nil {
			t.Fatal("client accepted as central")
		}
		write(config, `{"role":"server"}`)
		if s, err := serverState(root); err != nil || s != state {
			t.Fatal("missing server state", err)
		}
		program := filepath.Join(root, "monitor")
		src := filepath.Join(root, "build")
		write(program, "old")
		write(src, "new")
		if err := replaceProgram(root, src); err != nil {
			t.Fatal(err)
		}
		backup, _ := filepath.Glob(filepath.Join(root, ".monitor-*.previous"))
		if len(backup) != 1 {
			t.Fatal("missing backup")
		}
		for path, want := range map[string]string{program: "new", backup[0]: "old", config: `{"role":"server"}`} {
			b, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(b, []byte(want)) {
				t.Fatal("file mismatch", err)
			}
		}
	}
}
