// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package identity

import (
	"archive/zip"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func enrollmentSite(t *testing.T) ([]byte, *tls.Config, *tls.Config) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "site")
	if err := Provision(dir, "127.0.0.1", []string{"legacy"}); err != nil {
		t.Fatal(err)
	}
	server, err := Server(filepath.Join(dir, "server"))
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := Client(filepath.Join(dir, "clients", "legacy"))
	if err != nil {
		t.Fatal(err)
	}
	ca, err := os.ReadFile(filepath.Join(dir, "server", "ca.pem"))
	if err != nil {
		t.Fatal(err)
	}
	return ca, server, legacy
}

func enrollmentBundle(t *testing.T, ca []byte, name string) ([]byte, map[string][]byte) {
	t.Helper()
	bundle, der, err := Enroll(ca, name)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(bundle), int64(len(bundle)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, file := range reader.File {
		if !file.Mode().IsRegular() || file.Mode().Perm() != 0600 {
			t.Fatalf("mode of %s is %s", file.Name, file.Mode())
		}
		stream, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		files[file.Name], err = io.ReadAll(stream)
		stream.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(reader.File) != 3 || !bytes.Equal(files["identity/ca.pem"], ca) {
		t.Fatal("expected exactly three files including the unchanged site CA")
	}
	pair, err := tls.X509KeyPair(files["identity/cert.pem"], files["identity/key.pem"])
	if err != nil || len(pair.Certificate) != 1 || !bytes.Equal(pair.Certificate[0], der) {
		t.Fatalf("downloaded key pair differs from public certificate: %v", err)
	}
	return der, files
}

func TestEnrollmentBundle(t *testing.T) {
	ca, _, _ := enrollmentSite(t)
	now := time.Now().UTC()
	der, files := enrollmentBundle(t, ca, "server-1")
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	if leaf.Subject.CommonName != "server-1" || !bytes.Equal(leaf.RawIssuer, leaf.RawSubject) ||
		leaf.CheckSignature(leaf.SignatureAlgorithm, leaf.RawTBSCertificate, leaf.Signature) != nil {
		t.Fatal("expected a self-signed certificate for server-1")
	}
	if leaf.IsCA || !leaf.BasicConstraintsValid || leaf.KeyUsage != x509.KeyUsageDigitalSignature ||
		len(leaf.ExtKeyUsage) != 1 || leaf.ExtKeyUsage[0] != x509.ExtKeyUsageClientAuth {
		t.Fatal("expected a client-only leaf")
	}
	if leaf.NotBefore.After(time.Now()) || leaf.NotAfter.Before(now.AddDate(1, 0, 0).Add(-time.Second)) ||
		leaf.NotAfter.After(time.Now().UTC().AddDate(1, 0, 0)) {
		t.Fatal("unexpected validity period")
	}
	next, rotated := enrollmentBundle(t, ca, "server-1")
	if bytes.Equal(next, der) {
		t.Fatal("certificate reused")
	}
	if _, err := tls.X509KeyPair(files["identity/cert.pem"], rotated["identity/key.pem"]); err == nil {
		t.Fatal("old certificate accepted a new private key")
	}
}

func TestEnrollmentValidation(t *testing.T) {
	ca, server, _ := enrollmentSite(t)
	for _, alias := range []string{"", "-", "-test", "../a", "foo.local", "a/b", "A", "name\n", strings.Repeat("a", 64)} {
		if zip, der, err := Enroll(ca, alias); err == nil || zip != nil || der != nil {
			t.Fatalf("unexpected result for invalid alias %q", alias)
		}
	}
	serverLeaf := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificates[0].Certificate[0]})
	for _, invalid := range [][]byte{
		nil, []byte("invalid"), serverLeaf, bytes.Join([][]byte{ca, ca}, nil),
		append([]byte("secret\n"), ca...), append(bytes.Clone(ca), []byte("secret\n")...),
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("invalid DER")}),
	} {
		if zip, der, err := Enroll(invalid, "valid"); err == nil || zip != nil || der != nil {
			t.Error("issued a bundle with invalid or extraneous CA data")
		}
	}
}

func TestLocalCollectorBundle(t *testing.T) {
	ca, _, _ := enrollmentSite(t)
	const name = "client-1"
	cert, err := NewCollector(name)
	if err != nil {
		t.Fatal(err)
	}
	if cert.Leaf == nil || !bytes.Equal(cert.Leaf.Raw, cert.Certificate[0]) || !ValidCollector(name, cert.Leaf.Raw) {
		t.Fatal("collector identity missing or inconsistent")
	}
	bundle, err := CollectorBundle(ca, cert)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "identity")
	if got, err := ImportClientData(bundle, dir); got != name || err != nil {
		t.Fatalf("unexpected import %q: %v", got, err)
	}
	cfg, err := Client(dir)
	if err != nil || !bytes.Equal(cfg.Certificates[0].Certificate[0], cert.Leaf.Raw) {
		t.Fatalf("client failed to reload the paired identity: %v", err)
	}
	if data, err := CollectorBundle(nil, cert); err == nil || data != nil {
		t.Fatal("bundled without a valid site CA")
	}
	other, err := NewCollector(name)
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []tls.Certificate{
		{},
		{Certificate: cert.Certificate},
		{Certificate: cert.Certificate, PrivateKey: other.PrivateKey, Leaf: other.Leaf},
		{Certificate: [][]byte{cert.Leaf.Raw, other.Leaf.Raw}, PrivateKey: cert.PrivateKey},
	} {
		if data, err := CollectorBundle(ca, invalid); err == nil || data != nil {
			t.Fatal("bundled missing, mismatched or extra credentials")
		}
	}
}

func TestPairingRequiresMatchingClientLeaf(t *testing.T) {
	const name = "client-2"
	cert, err := NewCollector(name)
	if err != nil {
		t.Fatal(err)
	}
	broken := bytes.Clone(cert.Leaf.Raw)
	broken[len(broken)-1] ^= 1
	if ValidCollector("other", cert.Leaf.Raw) || ValidCollector(name, nil) || ValidCollector(name, broken) {
		t.Fatal("accepted a different alias, missing certificate or bad signature")
	}
	reject := func(t *testing.T, leaf x509.Certificate, key *ecdsa.PrivateKey) {
		t.Helper()
		leaf.PublicKey = key.Public()
		der, err := x509.CreateCertificate(rand.Reader, &leaf, &leaf, key.Public(), key)
		if err != nil {
			t.Fatal(err)
		}
		if ValidCollector(name, der) {
			t.Fatal("invalid collector accepted")
		}
	}
	t.Run("other curve", func(t *testing.T) {
		key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		reject(t, *cert.Leaf, key)
	})
	now := time.Now()
	for reason, mutate := range map[string]func(*x509.Certificate){
		"expired":            func(c *x509.Certificate) { c.NotAfter = now.Add(-time.Second) },
		"future":             func(c *x509.Certificate) { c.NotBefore = now.Add(time.Hour) },
		"excessive lifetime": func(c *x509.Certificate) { c.NotAfter = now.AddDate(2, 0, 0) },
		"ca":                 func(c *x509.Certificate) { c.IsCA = true },
		"server":             func(c *x509.Certificate) { c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth} },
		"extra usage":        func(c *x509.Certificate) { c.KeyUsage |= x509.KeyUsageCertSign },
	} {
		t.Run(reason, func(t *testing.T) {
			leaf := *cert.Leaf
			mutate(&leaf)
			reject(t, leaf, cert.PrivateKey.(*ecdsa.PrivateKey))
		})
	}
}

func TestDynamicEnrollmentAndRotation(t *testing.T) {
	ca, server, legacy := enrollmentSite(t)
	issue := func(name string) ([]byte, *tls.Config) {
		t.Helper()
		der, files := enrollmentBundle(t, ca, name)
		dir := t.TempDir()
		for name, data := range files {
			if err := os.WriteFile(filepath.Join(dir, filepath.Base(name)), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
		cfg, err := Client(dir)
		if err != nil {
			t.Fatal(err)
		}
		cfg.ClientSessionCache = tls.NewLRUClientSessionCache(1)
		return der, cfg
	}
	firstDER, first := issue("alpha")
	secondDER, second := issue("beta")
	nextDER, next := issue("alpha")
	broken := bytes.Clone(firstDER)
	broken[len(broken)-1] ^= 1
	if enrolledLeaf(broken) != nil {
		t.Fatal("invalid self-signature trusted")
	}
	var pins atomic.Value
	pins.Store([][]byte{broken, nil, []byte("invalid")})
	dynamic := Dynamic(server, func() [][]byte { return pins.Load().([][]byte) })
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS.Version < tls.VersionTLS13 || len(r.TLS.VerifiedChains) == 0 || r.TLS.DidResume {
			t.Error("expected full mTLS verification")
			return
		}
		io.WriteString(w, r.TLS.VerifiedChains[0][0].Subject.CommonName)
	}))
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.TLS = dynamic
	s.StartTLS()
	defer s.Close()
	request := func(client *tls.Config, want string) {
		t.Helper()
		transport := &http.Transport{TLSClientConfig: client.Clone(), DisableKeepAlives: true}
		c := &http.Client{Transport: transport, Timeout: 3 * time.Second}
		resp, err := c.Get(s.URL)
		if err != nil {
			if want != "" {
				t.Fatal(err)
			}
			return
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || want == "" || string(body) != want {
			t.Fatalf("unexpected TLS success with %q, want %q (%v)", body, want, err)
		}
	}
	request(legacy, "legacy")
	request(first, "")
	pins.Store([][]byte{firstDER, secondDER})
	request(first, "alpha")
	request(second, "beta")
	request(next, "")
	request(legacy, "legacy")

	pins.Store([][]byte{nextDER, secondDER})
	request(first, "")
	request(next, "alpha")
	request(second, "beta")
	request(legacy, "legacy")

	// Accidentally supplying a CA, even one that issued a valid client,
	// must never expand trust to its descendants.
	foreignCA, _, foreign := enrollmentSite(t)
	foreign.RootCAs = legacy.RootCAs
	block, _ := pem.Decode(foreignCA)
	pins.Store([][]byte{block.Bytes, server.Certificates[0].Certificate[0]})
	request(foreign, "")
	request(next, "")
	request(second, "")
	request(legacy, "legacy")
	if server.GetConfigForClient != nil || len(server.ClientCAs.Subjects()) != 1 || server.SessionTicketsDisabled {
		t.Fatal("base TLS configuration mutated")
	}
}
