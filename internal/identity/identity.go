// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Package identity provisions a closed set of mutual TLS identities for one site.
package identity

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var dnsLabel = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)

func ValidDNSName(name string) bool {
	if len(name) > 253 {
		return false
	}
	for _, label := range strings.Split(name, ".") {
		if !dnsLabel.MatchString(label) {
			return false
		}
	}
	return true
}

// Provision writes only the leaf keys. Renewal requires a new set of identities.
func Provision(directory, serverName string, hosts []string) (err error) {
	ip := net.ParseIP(serverName)
	if ip == nil && !ValidDNSName(serverName) {
		return errors.New("DNS-Name oder IP-Adresse des Servers erwartet")
	}
	if err := os.Mkdir(directory, 0700); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.RemoveAll(directory))
		}
	}()
	clients := filepath.Join(directory, "clients")
	if err := os.Mkdir(clients, 0700); err != nil {
		return err
	}

	now := time.Now()
	ca := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Monitor CA"},
		NotBefore: now.Add(-time.Minute), NotAfter: now.AddDate(1, 0, 0),
		IsCA: true, BasicConstraintsValid: true, MaxPathLenZero: true, KeyUsage: x509.KeyUsageCertSign,
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	root, err := x509.CreateCertificate(rand.Reader, ca, ca, key.Public(), key)
	if err != nil {
		return err
	}
	// Use the encoded CA with its generated SubjectKeyId when issuing leaves.
	ca, err = x509.ParseCertificate(root)
	if err != nil {
		return err
	}
	for i, name := range append([]string{serverName}, hosts...) {
		cert := &x509.Certificate{
			SerialNumber: big.NewInt(int64(i) + 2), Subject: pkix.Name{CommonName: name},
			NotBefore: ca.NotBefore, NotAfter: ca.NotAfter, KeyUsage: x509.KeyUsageDigitalSignature,
		}
		dir := filepath.Join(directory, "server")
		if i == 0 {
			cert.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
			if ip != nil {
				cert.IPAddresses = []net.IP{ip}
			} else {
				cert.DNSNames = []string{name}
			}
		} else {
			if !filepath.IsLocal(name) || name == "." || filepath.Base(name) != name {
				return errors.New("ungültiger Host-Alias")
			}
			dir = filepath.Join(clients, name)
			cert.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
		}
		if err := os.Mkdir(dir, 0700); err != nil {
			return err
		}
		private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return err
		}
		leaf, err := x509.CreateCertificate(rand.Reader, cert, ca, private.Public(), key)
		if err != nil {
			return err
		}
		secret, err := x509.MarshalPKCS8PrivateKey(private)
		if err != nil {
			return err
		}
		for file, block := range map[string]pem.Block{
			"ca.pem":   {Type: "CERTIFICATE", Bytes: root},
			"cert.pem": {Type: "CERTIFICATE", Bytes: leaf},
			"key.pem":  {Type: "PRIVATE KEY", Bytes: secret},
		} {
			f, err := os.OpenFile(filepath.Join(dir, file), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				return err
			}
			if err := errors.Join(pem.Encode(f, &block), f.Close()); err != nil {
				return err
			}
		}
	}
	return nil
}

func Server(dir string) (*tls.Config, error) { return load(dir, true) }
func Client(dir string) (*tls.Config, error) { return load(dir, false) }

func load(dir string, server bool) (*tls.Config, error) {
	pair, err := tls.LoadX509KeyPair(filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem"))
	if err != nil {
		return nil, err
	}
	root, err := os.ReadFile(filepath.Join(dir, "ca.pem"))
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(root) {
		return nil, errors.New("ungültiges CA-Zertifikat")
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{pair}}
	if server {
		cfg.ClientAuth = tls.RequireAndVerifyClientCert
		cfg.ClientCAs = pool
	} else {
		cfg.RootCAs = pool
	}
	return cfg, nil
}
