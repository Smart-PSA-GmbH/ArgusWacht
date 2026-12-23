// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVersionIsSafePathAndDockerTag(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, raw := range []string{"", "v1.0.0", "v1.0.0-rc.0", "../v1.2.3-rc.4", "v1.2.3-rc.4/ex", "v1.02.3-rc.1", "v1.2.3-rc.4\nbad", "v1.2.3-rc.4\n"} {
		if err := os.WriteFile("VERSION", []byte(raw), 0644); err != nil {
			t.Fatal(err)
		}
		v, err := version()
		if raw == "v1.2.3-rc.4\n" {
			if err != nil || v != "v1.2.3-rc.4" {
				t.Fatalf("valid version failed %q, %v", v, err)
			}
		} else if err == nil {
			t.Errorf("accepted version %q", raw)
		}
	}
}

func TestReleaseArchivesAndChecksums(t *testing.T) {
	dir := t.TempDir()
	files := []file{{"monitor", []byte("demo"), 0755}}
	for _, ext := range []string{".tar.gz", ".zip"} {
		name := filepath.Base(dir) + "-test"
		path := filepath.Join(dir, name+ext)
		var prev []byte
		for range 2 {
			if err := bundle(dir, "test", ext, files); err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if prev != nil && !bytes.Equal(b, prev) {
				t.Fatalf("%s changed between runs", ext)
			}
			prev = b
		}
		if ext == ".tar.gz" {
			g, err := gzip.NewReader(bytes.NewReader(prev))
			if err != nil {
				t.Fatal(err)
			}
			h, err := tar.NewReader(g).Next()
			if err != nil || h.Name != name+"/monitor" || h.Mode != 0755 {
				t.Fatalf("invalid tar header %v %v", h, err)
			}
			g.Close()
		} else {
			z, err := zip.NewReader(bytes.NewReader(prev), int64(len(prev)))
			if err != nil || len(z.File) != 1 || z.File[0].Name != name+"/monitor" || z.File[0].Mode().Perm() != 0755 {
				t.Fatalf("invalid ZIP %v", err)
			}
		}
	}
	if err := checksums(dir, manifest{Artifacts: map[string]string{}}); err != nil {
		t.Fatal(err)
	}
	lines, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	if err != nil || bytes.Count(lines, []byte("\n")) != 3 {
		t.Fatalf("sums %s %v", lines, err)
	}
	for line := range strings.Lines(string(lines)) {
		want, name, _ := strings.Cut(strings.TrimSpace(line), "  ")
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != want {
			t.Errorf("wrong checksum for %s", name)
		}
	}
}

func TestDockerMetadataBeforeIncludingImage(t *testing.T) {
	var raw bytes.Buffer
	w := tar.NewWriter(&raw)
	for name, text := range map[string]string{
		"manifest.json": `[{"Config":"config.json","RepoTags":["docker.io/library/arguswacht:v1.2.3-rc.4"],"Layers":["layer.tar"]}]`,
		"config.json":   `{"architecture":"arm64","os":"linux"}`,
		"layer.tar":     "test layer",
	} {
		if err := w.WriteHeader(&tar.Header{Name: name, Size: int64(len(text))}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	image := filepath.Join(dir, "candidate.tar")
	if err := os.WriteFile(image, raw.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if saveImage(dir, image, "v1.2.3-rc.4", "amd64") == nil || saveImage(dir, image, "v1.2.3-rc.5", "arm64") == nil {
		t.Fatal("wrong platform or tag accepted")
	}
	if err := saveImage(dir, image, "v1.2.3-rc.4", "arm64"); err != nil {
		t.Fatal(err)
	}
}
