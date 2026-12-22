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
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"regexp"
	"time"
)

var collectorAlias = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// Only copy a single CA certificate into the download. pem.Decode alone
// would silently skip arbitrary data before the certificate, including keys.
func validServerCA(data []byte, now time.Time) bool {
	raw := bytes.TrimSpace(data)
	if !bytes.HasPrefix(raw, []byte("-----BEGIN CERTIFICATE-----")) || bytes.Count(raw, []byte("-----BEGIN ")) != 1 {
		return false
	}
	block, rest := pem.Decode(raw)
	if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 || len(rest) != 0 {
		return false
	}
	ca, err := x509.ParseCertificate(block.Bytes)
	if err != nil || !ca.BasicConstraintsValid || !ca.IsCA || (ca.KeyUsage != 0 && ca.KeyUsage&x509.KeyUsageCertSign == 0) {
		return false
	}
	if now.Before(ca.NotBefore) || now.After(ca.NotAfter) {
		return false
	}
	return !bytes.Equal(ca.RawSubject, ca.RawIssuer) || ca.CheckSignatureFrom(ca) == nil
}

// Enroll creates a one-time download for the collector. Only clientDER, the
// public certificate, is needed by the monitor to trust this exact client.
func Enroll(serverCA []byte, name string) (bundleZIP, clientDER []byte, err error) {
	if !collectorAlias.MatchString(name) {
		return nil, nil, errors.New("ungültiger Host-Alias")
	}
	now := time.Now().UTC()
	if !validServerCA(serverCA, now) {
		return nil, nil, errors.New("ungültiges CA-Zertifikat des Servers")
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, nil, err
	}
	leaf := &x509.Certificate{
		SerialNumber:          serial.Add(serial, big.NewInt(1)),
		Subject:               pkix.Name{CommonName: name},
		NotBefore:             now.Add(-time.Minute),
		NotAfter:              now.AddDate(1, 0, 0),
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	clientDER, err = x509.CreateCertificate(rand.Reader, leaf, leaf, key.Public(), key)
	if err != nil {
		return nil, nil, err
	}
	secret, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	for _, file := range []struct {
		name string
		data []byte
	}{
		{"cert.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: clientDER})},
		{"key.pem", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: secret})},
		{"ca.pem", serverCA},
	} {
		header := &zip.FileHeader{Name: "identity/" + file.name}
		header.SetMode(0600)
		dst, err := archive.CreateHeader(header)
		if err != nil {
			return nil, nil, err
		}
		if _, err := dst.Write(file.data); err != nil {
			return nil, nil, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, nil, err
	}
	return buf.Bytes(), clientDER, nil
}

func enrolledLeaf(der []byte) *x509.Certificate {
	cert, err := x509.ParseCertificate(der)
	if err != nil || !cert.BasicConstraintsValid || cert.IsCA || cert.KeyUsage != x509.KeyUsageDigitalSignature ||
		len(cert.ExtKeyUsage) != 1 || cert.ExtKeyUsage[0] != x509.ExtKeyUsageClientAuth || len(cert.UnknownExtKeyUsage) != 0 ||
		!collectorAlias.MatchString(cert.Subject.CommonName) || !bytes.Equal(cert.RawIssuer, cert.RawSubject) {
		return nil
	}
	// CheckSignatureFrom requires a CA. These certificates are deliberately
	// self-signed end entities, unable to sign other trusted identities.
	if cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature) != nil {
		return nil
	}
	return cert
}

// Dynamic preserves the site's original CA and adds the current enrolled
// leaves for each handshake. The caller must also check active connections
// against current pins on every request after a rotation or revocation.
func Dynamic(server *tls.Config, clients func() [][]byte) *tls.Config {
	base := server.Clone()
	base.ClientAuth = tls.RequireAndVerifyClientCert
	base.SessionTicketsDisabled = true
	base.GetConfigForClient = func(*tls.ClientHelloInfo) (*tls.Config, error) {
		cfg := base.Clone()
		cfg.GetConfigForClient = nil
		if base.ClientCAs == nil {
			cfg.ClientCAs = x509.NewCertPool()
		} else {
			cfg.ClientCAs = base.ClientCAs.Clone()
		}
		if clients != nil {
			for _, der := range clients() {
				if leaf := enrolledLeaf(der); leaf != nil {
					cfg.ClientCAs.AddCert(leaf)
				}
			}
		}
		return cfg, nil
	}
	return base
}
