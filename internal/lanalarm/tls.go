// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package lanalarm

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"time"
)

const port = "9643"

func private(addr string) bool {
	ip, err := netip.ParseAddr(addr)
	return err == nil && ip.Is4() && ip.IsPrivate()
}

func (h *Hub) addresses() []string {
	if h.bridgeIP != "" {
		return []string{h.bridgeIP}
	}
	var result = []string{}
	addrs, _ := net.InterfaceAddrs()
	for _, addr := range addrs {
		prefix, err := netip.ParsePrefix(addr.String())
		if err == nil && private(prefix.Addr().String()) {
			result = append(result, prefix.Addr().String())
		}
	}
	slices.Sort(result)
	return slices.Compact(result)
}

// Every device pins this LAN-only leaf from the administrator's QR code.
// It does not share the server key or trust root of the collector network.
func generateIdentity(c *settings, now time.Time) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return err
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: "ArgusWacht LAN"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(2, 0, 0),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true, IPAddresses: []net.IP{net.ParseIP(c.Address)},
	}
	c.Certificate, err = x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return err
	}
	c.Key, err = x509.MarshalECPrivateKey(key)
	return err
}

func identity(c settings, now time.Time) (tls.Certificate, error) {
	cert, err := x509.ParseCertificate(c.Certificate)
	if err != nil || now.Before(cert.NotBefore) || !now.Before(cert.NotAfter) || cert.VerifyHostname(c.Address) != nil {
		return tls.Certificate{}, errors.New("Ungültiges LAN-Zertifikat")
	}
	key, err := x509.ParseECPrivateKey(c.Key)
	if err != nil || !key.PublicKey.Equal(cert.PublicKey) {
		return tls.Certificate{}, errors.New("Ungültiger LAN-Schlüssel")
	}
	return tls.Certificate{Certificate: [][]byte{c.Certificate}, PrivateKey: key, Leaf: cert}, nil
}

func (h *Hub) listen(c settings) error {
	if !private(c.Address) || !slices.Contains(h.addresses(), c.Address) {
		return errors.New("Keine passende LAN-Adresse")
	}
	cert, err := identity(c, h.now())
	if err != nil {
		return err
	}
	bind := c.Address
	if h.bridgeIP != "" {
		bind = "0.0.0.0"
	}
	ln, err := net.Listen("tcp4", net.JoinHostPort(bind, port))
	if err != nil {
		return err
	}
	s := &http.Server{
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}},
		ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 8 * time.Second, WriteTimeout: 35 * time.Second,
		IdleTimeout: 40 * time.Second, MaxHeaderBytes: 8192, ErrorLog: log.New(io.Discard, "", 0),
	}
	s.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil || !private(host) || r.TLS == nil || r.Host != net.JoinHostPort(c.Address, port) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		h.serve(s, w, r)
	})
	h.server = s
	go func() {
		defer ln.Close()
		if err := s.ServeTLS(ln, "", ""); !errors.Is(err, http.ErrServerClosed) {
			h.mu.Lock()
			defer h.mu.Unlock()
			if h.server == s {
				h.server = nil
				h.wake()
				h.log.Warn("LAN-Empfang beendet, neuer Startversuch folgt")
			}
		}
	}()
	return nil
}
