// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestReleasePlan(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s (%v)", args, out, err)
		}
		return strings.TrimSpace(string(out))
	}
	commit := func() string {
		git("add", "VERSION")
		git("commit", "--allow-empty", "-qm", "merge")
		head := git("rev-parse", "HEAD")
		t.Setenv("GITHUB_SHA", head)
		return head
	}
	check := func(want string) {
		t.Helper()
		var out strings.Builder
		err := planRelease(&out)
		if want == "" {
			if err == nil || out.Len() != 0 {
				t.Fatalf("unexpected release: %q", out.String())
			}
			return
		}
		if err != nil || !strings.HasPrefix(out.String(), "version="+want+"\nclient_build=") {
			t.Fatalf("want %q, got %q, %v", want, out.String(), err)
		}
	}
	git("init", "-q")
	git("config", "user.name", "Release Test")
	git("config", "user.email", "test@example.invalid")
	put(t, "VERSION", []byte("v0.1.0-rc.7"))
	commit()
	git("tag", "v0.1.0-rc.7")
	git("tag", "v0.1.0-rc.090")
	git("tag", "v0.0.9-rc.99")
	put(t, "VERSION", []byte("v0.1.0-rc.8"))
	first := commit()
	check("v0.1.0-rc.8\nexisting=false")
	git("tag", "-a", "v0.1.0-rc.8", "-m", "annotated")
	check("v0.1.0-rc.8\nexisting=true")
	old := commit()
	check("v0.1.0-rc.9\nexisting=false")
	commit()
	git("tag", "v0.1.0-rc.9")
	check("v0.1.0-rc.9\nexisting=true")
	head := commit()
	check("v0.1.0-rc.10\nexisting=false")
	t.Setenv("GITHUB_SHA", first)
	check("") // wrong checkout
	git("checkout", "-q", first)
	check("v0.1.0-rc.8\nexisting=true") // retry after a newer RC
	git("checkout", "-q", old)
	t.Setenv("GITHUB_SHA", old)
	check("") // never give stale code a newer number
	git("checkout", "-q", head)
	put(t, "VERSION", []byte("v0.1.0"))
	commit()
	check("v0.1.0\nexisting=false")
	git("tag", "v0.1.0")
	check("v0.1.0\nexisting=true")
	commit()
	check("") // stable version already used
	put(t, "VERSION", []byte("v0.1.0-rc.11"))
	commit()
	check("") // series closed
	put(t, "VERSION", []byte("v0.1.1-rc.1"))
	commit()
	check("v0.1.1-rc.1\nexisting=false")
}

func TestPackageVersion(t *testing.T) {
	t.Chdir(t.TempDir())
	put(t, "VERSION", []byte("v1.2.3-rc.8"))
	for _, raw := range []string{"", "v1.2.3-rc.7", "v1.2.3-rc.09", "v1.2.3", "v1.2.4-rc.1", "v1.2.3-rc.9\nBAD=x"} {
		t.Setenv(releaseVersionEnv, raw)
		if _, err := packageVersion(true); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	t.Setenv(releaseVersionEnv, "v1.2.3-rc.10")
	if v, err := packageVersion(false); err != nil || v != "v1.2.3-rc.8" {
		t.Fatalf("manual version %s: %v", v, err)
	}
	if v, err := packageVersion(true); err != nil || v != "v1.2.3-rc.10" {
		t.Fatalf("automatic version %s: %v", v, err)
	}
	put(t, "VERSION", []byte("v1.2.3"))
	if _, err := packageVersion(true); err == nil {
		t.Fatal("stable version overridden")
	}
}

func TestClientBuildNumber(t *testing.T) {
	for history, want := range map[string]int64{"100 100 99": 102, "100 120": 120, "": 0, "0": 0, "253402300799 123": 0} {
		got, err := clientBuildNumber(history)
		if got != want || (err != nil) != (want == 0) {
			t.Errorf("history %s: got %d, %v, want %d", history, got, err, want)
		}
	}
}
