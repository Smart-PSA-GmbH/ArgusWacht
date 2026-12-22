// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package identity

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestMutualTLS(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "site")
	if err := Provision(dir, "monitor.example", []string{"wache-1", "wache-2"}); err != nil {
		t.Fatal(err)
	}
	server, err := Server(filepath.Join(dir, "server"))
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS.Version < tls.VersionTLS13 || len(r.TLS.VerifiedChains) == 0 {
			t.Error("unverified client or outdated TLS")
			return
		}
		io.WriteString(w, r.TLS.VerifiedChains[0][0].Subject.CommonName)
	}))
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.TLS = server
	s.StartTLS()
	defer s.Close()

	request := func(cfg *tls.Config, want string) {
		t.Helper()
		c := &http.Client{Transport: &http.Transport{TLSClientConfig: cfg.Clone()}, Timeout: 3 * time.Second}
		defer c.CloseIdleConnections()
		resp, err := c.Get(s.URL)
		if err != nil {
			if want != "" {
				t.Fatal(err)
			}
			return
		}
		defer resp.Body.Close()
		got, err := io.ReadAll(resp.Body)
		if want == "" || err != nil || string(got) != want {
			t.Fatalf("unexpected TLS success with identity %q, want %q", got, want)
		}
	}
	for _, host := range []string{"wache-1", "wache-2"} {
		cfg, err := Client(filepath.Join(dir, "clients", host))
		if err != nil {
			t.Fatal(err)
		}
		request(cfg, "") // IP address does not match the DNS name.
		cfg.ServerName = "monitor.example"
		request(cfg, host)
		cfg.Certificates = server.Certificates
		request(cfg, "") // A server certificate cannot identify a collector.
		cfg.Certificates = nil
		request(cfg, "")
	}

	other := filepath.Join(t.TempDir(), "other")
	if err := Provision(other, "monitor.example", []string{"wache-1"}); err != nil {
		t.Fatal(err)
	}
	foreign, err := Client(filepath.Join(other, "clients", "wache-1"))
	if err != nil {
		t.Fatal(err)
	}
	foreign.ServerName = "monitor.example"
	foreign.RootCAs = server.ClientCAs
	request(foreign, "") // Correct alias, wrong issuing CA.
}

func TestProvision(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "site")
	for _, host := range []string{"../outside", "."} {
		if err := Provision(dir, "127.0.0.1", []string{host}); err == nil {
			t.Fatal("invalid host accepted")
		}
	}
	if err := Provision(dir, "127.0.0.1", []string{"host"}); err != nil {
		t.Fatal(err)
	}
	if err := Provision(dir, "new.example", []string{"host"}); !os.IsExist(err) {
		t.Fatalf("expected existing directory error, got %v", err)
	}
	cfg, err := Server(filepath.Join(dir, "server"))
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(cfg.Certificates[0].Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(leaf.AuthorityKeyId) == 0 {
		t.Fatal("missing issuing key identifier")
	}
	if err := leaf.VerifyHostname("127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	files := 0
	err = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
			t.Errorf("insecure permissions on %s", path)
		}
		if !info.IsDir() {
			files++
		}
		return nil
	})
	if err != nil || files != 6 {
		t.Fatalf("expected six PEM files, got %d (%v)", files, err)
	}
}
