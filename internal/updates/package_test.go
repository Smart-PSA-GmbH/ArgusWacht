// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package updates

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
)

func TestSignedReleaseFields(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "package")
	if err := os.WriteFile(path, []byte("test client"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := SignRelease(path, "linux", "amd64", "v1.0.0-rc.1", 42, key)
	if err != nil || VerifyRelease(r, "linux", "amd64", pub) != nil || VerifyBinary(path, r) != nil {
		t.Fatal("signature", err)
	}
	for _, change := range []func(*Release){
		func(r *Release) { r.Version = "v1.0.0" }, func(r *Release) { r.Build++ },
		func(r *Release) { r.Size++ }, func(r *Release) { r.SHA256 = "00" + r.SHA256[2:] },
		func(r *Release) { r.Arch = "arm64" }, func(r *Release) { r.Platform = "windows" },
		func(r *Release) { r.Signature = nil },
	} {
		m := r
		change(&m)
		if VerifyRelease(m, m.Platform, m.Arch, pub) == nil {
			t.Fatal("unsigned metadata accepted")
		}
	}
	if err := os.WriteFile(path, []byte("fake client"), 0600); err != nil {
		t.Fatal(err)
	}
	if VerifyBinary(path, r) == nil {
		t.Fatal("modified file accepted")
	}
	if BinaryPath("dir", "../linux", "amd64") != "" || VerifyRelease(r, "linux", "amd64", pub[:1]) == nil {
		t.Fatal("invalid input")
	}
}

func TestUpgradeOrder(t *testing.T) {
	versions := []string{"v0.1.0-rc.3", "v0.1.0-rc.10", "v0.1.0", "v0.1.1-rc.1", "v0.10.0", "v1.0.0"}
	for i, from := range versions {
		for j, to := range versions {
			if CanUpgrade(from, to) != (j >= i) {
				t.Errorf("unexpected version order %s to %s", from, to)
			}
		}
	}
	for _, bad := range []string{"", "v1.01.0", "v1.0.0-rc.0", "v1.0.0-dev"} {
		if CanUpgrade(bad, versions[0]) || CanUpgrade(versions[0], bad) {
			t.Error("accepted invalid version", bad)
		}
	}
}
