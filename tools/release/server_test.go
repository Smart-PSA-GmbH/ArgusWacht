// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"feuerwache.local/monitor/internal/serverupdate"
	"feuerwache.local/monitor/internal/updates"
)

const testVersion = "v1.2.3-rc.10"
const testBuild = 1760000000

func put(t *testing.T, path string, raw []byte) {
	t.Helper()
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func unsignedBuild(t *testing.T, assets bool) (string, ed25519.PrivateKey, ed25519.PublicKey) {
	t.Helper()
	t.Chdir(t.TempDir())
	put(t, "VERSION", []byte(testVersion))
	dir := "arguswacht-" + testVersion
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := bundle(dir, "compose", ".zip", []file{{"compose.yaml", []byte("example"), 0644}}); err != nil {
		t.Fatal(err)
	}
	for _, target := range targets {
		exe, _ := nativeNames(target)
		put(t, filepath.Join(dir, exe), []byte("program "+target))
		if err := packageNative(dir, target, nil, assets); err != nil {
			t.Fatal(err)
		}
	}
	revision := strings.Repeat("a", 40)
	t.Setenv("GITHUB_SHA", revision)
	t.Setenv(clientBuildEnv, strconv.Itoa(testBuild))
	info := manifest{Version: testVersion, Revision: revision, Go: runtime.Version(), Modules: map[string]string{"module": "sum"}}
	if assets {
		info.ClientBuild = testBuild
	}
	if err := checksums(dir, info); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, testVersion); err != nil {
		t.Fatal(err)
	}
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(signingSeed, hex.EncodeToString(key.Seed()))
	pub, clientKey, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(clientSigningSeed, hex.EncodeToString(clientKey.Seed()))
	return testVersion, key, pub
}

func TestOptionalServerAssets(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			dir, _, _ := unsignedBuild(t, enabled)
			if files, err := filepath.Glob(filepath.Join(dir, "arguswacht-client-*")); err != nil || len(files) > 0 {
				t.Fatal("client assets created outside signing mode")
			}
			if !enabled && bytes.Contains(get(t, filepath.Join(dir, "manifest.json")), []byte("client_build")) {
				t.Fatal("unexpected build field in normal candidate")
			}
			for _, target := range targets {
				path := filepath.Join(dir, "arguswacht-server-"+target)
				if !enabled {
					if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("unexpected asset %s: %v", target, err)
					}
					continue
				}
				archive := filepath.Join(dir, "arguswacht-"+testVersion+"-"+target)
				var binary io.Reader
				if target == "windows-amd64" {
					z, err := zip.OpenReader(archive + ".zip")
					if err != nil {
						t.Fatal(err)
					}
					defer z.Close()
					f, err := z.Open(filepath.Base(archive) + "/monitor.exe")
					if err != nil {
						t.Fatal(err)
					}
					defer f.Close()
					binary = f
				} else {
					g, err := gzip.NewReader(bytes.NewReader(get(t, archive+".tar.gz")))
					if err != nil {
						t.Fatal(err)
					}
					defer g.Close()
					r := tar.NewReader(g)
					h, err := r.Next()
					if err != nil || h.Name != filepath.Base(archive)+"/monitor" {
						t.Fatalf("unexpected archive for %s: %v", target, err)
					}
					binary = r
				}
				b, err := io.ReadAll(binary)
				if err != nil || !bytes.Equal(b, get(t, path)) {
					t.Fatalf("archive and raw asset differ: %s", target)
				}
			}
		})
	}
}

func TestBuildRejectsSigningSeeds(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, name := range []string{signingSeed, clientSigningSeed} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, "unavailable-during-build")
			if err := prepare(".", nil, false); err == nil || !strings.Contains(err.Error(), "-sign-server") {
				t.Fatal("build did not reject signing credentials before reading VERSION")
			}
		})
	}
}

func TestClientBuildRequiresCommitTimestamp(t *testing.T) {
	for _, raw := range []string{"", "0", "-1", "+1", "001", "1\n", "253402300800", "1760000000000"} {
		t.Setenv(clientBuildEnv, raw)
		if _, err := clientBuildTime(); err == nil {
			t.Errorf("accepted build time %q", raw)
		}
	}
}

func TestSignAllServerAndClientAssets(t *testing.T) {
	dir, key, pub := unsignedBuild(t, true)
	put(t, "VERSION", []byte("v1.2.3-rc.8"))
	t.Setenv(releaseVersionEnv, testVersion)
	// Neither executable lookup nor Git access is needed for signing.
	t.Setenv("PATH", t.TempDir())
	calls := 0
	verify := func(r serverupdate.Release, platform, arch string) error {
		calls++
		want, err := serverupdate.Sign(filepath.Join(dir, serverName(platform+"-"+arch)), platform, arch, testVersion, key)
		if err != nil || !reflect.DeepEqual(r, want) {
			return errors.New("signature does not match test key")
		}
		return nil
	}
	if err := signAssets(".", verify, pub); err != nil {
		t.Fatal(err)
	}
	if os.Getenv(signingSeed) != "" || os.Getenv(clientSigningSeed) != "" || calls != 5 {
		t.Fatal("seed retained or missing signature checks")
	}
	var info manifest
	if err := json.Unmarshal(get(t, filepath.Join(dir, "manifest.json")), &info); err != nil {
		t.Fatal(err)
	}
	if len(info.Artifacts) != 22 || info.ClientBuild != testBuild || info.Artifacts["manifest.json"] != "" || info.Artifacts["SHA256SUMS"] != "" {
		t.Fatal("incorrect manifest membership")
	}
	for _, target := range []string{"linux-amd64", "linux-arm64", "windows-amd64"} {
		platform, arch, _ := strings.Cut(target, "-")
		client := "arguswacht-client-" + target
		if platform == "windows" {
			client += ".exe"
		}
		path := filepath.Join(dir, client)
		if !bytes.Equal(get(t, path), get(t, filepath.Join(dir, serverName(target)))) {
			t.Fatalf("client differs from server for %s", target)
		}
		var r updates.Release
		if err := json.Unmarshal(get(t, path+".json"), &r); err != nil ||
			r.Build != testBuild || r.Version != testVersion || r.SHA256 != info.Artifacts[client] ||
			updates.VerifyRelease(r, platform, arch, pub) != nil || updates.VerifyBinary(path, r) != nil ||
			updates.VerifyRelease(r, platform, arch, key.Public().(ed25519.PublicKey)) == nil {
			t.Fatalf("invalid client release for %s", target)
		}
	}
	for _, target := range targets {
		raw := get(t, filepath.Join(dir, "arguswacht-server-"+target+".json"))
		var r serverupdate.Release
		platform, arch, _ := strings.Cut(target, "-")
		if err := json.Unmarshal(raw, &r); err != nil || verify(r, platform, arch) != nil {
			t.Fatalf("invalid release for %s", target)
		}
	}
	sums := string(get(t, filepath.Join(dir, "SHA256SUMS")))
	if strings.Count(sums, "\n") != len(info.Artifacts)+1 || strings.Contains(sums, "  SHA256SUMS") {
		t.Fatal("incorrect checksum membership")
	}
	for line := range strings.Lines(sums) {
		digest, file, _ := strings.Cut(strings.TrimSpace(line), "  ")
		if digest != fmt.Sprintf("%x", sha256.Sum256(get(t, filepath.Join(dir, file)))) ||
			file != "manifest.json" && info.Artifacts[file] != digest {
			t.Fatalf("wrong digest for %s", file)
		}
	}
}

func TestRefuseInvalidSigning(t *testing.T) {
	for _, name := range []string{
		"missing seed", "short seed", "non-hex seed", "wrong key", "missing client seed",
		"wrong client key", "invalid client seed", "shared key", "missing publisher",
		"no assets", "missing manifest", "changed manifest", "changed checksums", "changed binary", "extra file",
		"missing revision", "wrong revision", "missing build", "invalid build", "wrong build", "late verification failure",
	} {
		t.Run(name, func(t *testing.T) {
			dir, key, pub := unsignedBuild(t, name != "no assets")
			path := filepath.Join(dir, "manifest.json")
			verifications := 0
			verify := func(r serverupdate.Release, platform, arch string) error {
				verifications++
				if name == "late verification failure" && verifications == 5 {
					return errors.New("test rejection")
				}
				return nil
			}
			switch name {
			case "missing seed":
				t.Setenv(signingSeed, "")
			case "short seed":
				t.Setenv(signingSeed, "deadbeef")
			case "non-hex seed":
				t.Setenv(signingSeed, strings.Repeat("z", 64))
			case "wrong key":
				verify = serverupdate.Verify
			case "missing client seed":
				t.Setenv(clientSigningSeed, "")
			case "wrong client key":
				t.Setenv(clientSigningSeed, strings.Repeat("fe", ed25519.SeedSize))
			case "invalid client seed":
				t.Setenv(clientSigningSeed, strings.Repeat("z", 64))
			case "shared key":
				pub = key.Public().(ed25519.PublicKey)
				t.Setenv(clientSigningSeed, hex.EncodeToString(key.Seed()))
			case "missing publisher":
				pub = nil
			case "missing manifest":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "changed manifest":
				put(t, path, bytes.Replace(get(t, path), []byte(testVersion), []byte("v9.9.9"), 1))
			case "changed checksums":
				put(t, filepath.Join(dir, "SHA256SUMS"), nil)
			case "changed binary":
				put(t, filepath.Join(dir, "arguswacht-server-windows-amd64"), []byte("different"))
			case "extra file":
				put(t, filepath.Join(dir, "unexpected"), nil)
			case "wrong revision":
				t.Setenv("GITHUB_SHA", strings.Repeat("f", 40))
			case "missing revision":
				t.Setenv("GITHUB_SHA", "")
			case "missing build":
				t.Setenv(clientBuildEnv, "")
			case "invalid build":
				t.Setenv(clientBuildEnv, "0"+strconv.Itoa(testBuild))
			case "wrong build":
				t.Setenv(clientBuildEnv, strconv.Itoa(testBuild+1))
			}
			if err := signAssets(".", verify, pub); err == nil {
				t.Fatal("accepted invalid release")
			}
			if os.Getenv(signingSeed) != "" || os.Getenv(clientSigningSeed) != "" {
				t.Fatal("retained signing input on failure")
			}
			if name != "late verification failure" && verifications != 0 {
				t.Fatal("started signing before input validation")
			}
			if files, err := filepath.Glob(filepath.Join(dir, "arguswacht-server-*.json")); err != nil || len(files) > 0 {
				t.Fatalf("partial signatures: %v (%v)", files, err)
			}
			if files, err := filepath.Glob(filepath.Join(dir, "arguswacht-client-*")); err != nil || len(files) > 0 {
				t.Fatalf("partial client assets: %v (%v)", files, err)
			}
		})
	}
}
