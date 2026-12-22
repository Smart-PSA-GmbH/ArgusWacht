// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package identity

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestImportClientZIP(t *testing.T) {
	ca, _, _ := enrollmentSite(t)
	const alias = "wache-3"
	bundle, der, err := Enroll(ca, alias)
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	path, dir := filepath.Join(base, "download.zip"), filepath.Join(base, "identity")
	if err := os.WriteFile(path, bundle, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := ImportClientZIP(path, dir)
	if err != nil || got != alias {
		t.Fatalf("imported %q, error %v", got, err)
	}
	if _, err := ImportClientZIP(path, dir); !errors.Is(err, os.ErrExist) {
		t.Fatalf("expected existing directory error, got %v", err)
	}
	cfg, err := Client(dir)
	if err != nil || !bytes.Equal(cfg.Certificates[0].Certificate[0], der) {
		t.Fatalf("imported identity cannot use enrolled certificate: %v", err)
	}
	if imported, err := os.ReadFile(filepath.Join(dir, "ca.pem")); err != nil || !bytes.Equal(imported, ca) {
		t.Fatalf("site CA changed: %v", err)
	}
	if runtime.GOOS != "windows" {
		for name, mode := range map[string]os.FileMode{"": 0700, "ca.pem": 0600, "cert.pem": 0600, "key.pem": 0600} {
			info, err := os.Stat(filepath.Join(dir, name))
			if err != nil || info.Mode().Perm() != mode {
				t.Fatalf("unexpected permissions for %q: %v", name, err)
			}
		}
	}
}

func TestImportClientZIPRejectsInvalidDownloads(t *testing.T) {
	ca, _, _ := enrollmentSite(t)
	der, files := enrollmentBundle(t, ca, "station")
	_, other := enrollmentBundle(t, ca, "station")
	const root, cert, key = "identity/ca.pem", "identity/cert.pem", "identity/key.pem"
	expired, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	expired.NotBefore, expired.NotAfter = time.Now().Add(-2*time.Hour), time.Now().Add(-time.Hour)
	block, _ := pem.Decode(files[key])
	signer, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	signed, err := x509.CreateCertificate(rand.Reader, expired, expired, expired.PublicKey, signer)
	if err != nil {
		t.Fatal(err)
	}

	type entry struct {
		name string
		data []byte
		mode os.FileMode
	}
	site := entry{root, ca, 0600}
	leaf := entry{cert, files[cert], 0600}
	secret := entry{key, files[key], 0600}
	for name, entries := range map[string][]entry{
		"missing":    {site, leaf},
		"additional": {site, leaf, secret, {"identity/unexpected", ca, 0600}},
		"duplicate":  {site, leaf, leaf},
		"traversal":  {site, leaf, {"identity/../key.pem", files[key], 0600}},
		"symlink":    {site, leaf, {key, files[key], os.ModeSymlink | 0600}},
		"oversized":  {site, leaf, {key, make([]byte, 33<<10), 0600}},
		"badCA":      {{root, files[cert], 0600}, leaf, secret},
		"wrongKey":   {site, leaf, {key, other[key], 0600}},
		"extraPEM":   {site, leaf, {key, bytes.Join([][]byte{files[key], files[key]}, nil), 0600}},
		"expired":    {site, {cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: signed}), 0600}, secret},
	} {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			archive := zip.NewWriter(&buf)
			for _, e := range entries {
				header := &zip.FileHeader{Name: e.name}
				header.SetMode(e.mode)
				w, err := archive.CreateHeader(header)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := w.Write(e.data); err != nil {
					t.Fatal(err)
				}
			}
			if err := archive.Close(); err != nil {
				t.Fatal(err)
			}
			base := t.TempDir()
			path, dir := filepath.Join(base, "download.zip"), filepath.Join(base, "identity")
			if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			if got, err := ImportClientZIP(path, dir); err == nil || got != "" {
				t.Fatalf("unexpected import %q (%v)", got, err)
			}
			if entries, err := os.ReadDir(base); err != nil || len(entries) != 1 || entries[0].Name() != "download.zip" {
				t.Fatalf("unexpected files after failed import: %v, %v", entries, err)
			}
		})
	}
}
