// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Package pairing connects one new collector to an administrator-approved site.
package pairing

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"feuerwache.local/monitor/internal/identity"
)

const (
	protocol         = "arguswacht-pair/1"
	lifetime         = 5 * time.Minute
	handshakeTimeout = 12 * time.Second
)

// The address contains only public information. Possession never authorizes a client.
type Target struct {
	Server, Name string
	root         [sha256.Size]byte
	window       [16]byte
}

func (t Target) address() string {
	return t.Name + "@" + t.Server + "#" + base64.RawURLEncoding.EncodeToString(append(t.root[:], t.window[:]...))
}

func Parse(value string) (Target, error) {
	invalid := errors.New("Vollständige Kopplungsadresse aus der Zentrale übernehmen")
	if len(value) > 512 {
		return Target{}, invalid
	}
	name, rest, ok := strings.Cut(value, "@")
	if !ok || !identity.ValidAlias(name) {
		return Target{}, invalid
	}
	server, encoded, ok := strings.Cut(rest, "#")
	if !ok || len(encoded) != 64 {
		return Target{}, invalid
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil || len(raw) != 48 {
		return Target{}, invalid
	}
	host, port, err := net.SplitHostPort(server)
	n, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || portErr != nil || n == 0 || len(port) > 5 || net.JoinHostPort(host, port) != server {
		return Target{}, invalid
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if !ip.IsGlobalUnicast() || ip.Zone() != "" || ip.Is4In6() {
			return Target{}, invalid
		}
	} else if !identity.ValidDNSName(host) || strings.EqualFold(host, "localhost") || strings.Trim(host, "0123456789.") == "" {
		return Target{}, invalid
	}
	t := Target{Name: name, Server: server}
	copy(t.root[:], raw[:sha256.Size])
	copy(t.window[:], raw[sha256.Size:])
	return t, nil
}

func (t Target) tlsConfig(cert tls.Certificate) *tls.Config {
	host, _, _ := net.SplitHostPort(t.Server)
	return collectorTLS(host, protocol, &t.root, cert)
}

func collectorTLS(host, proto string, pin *[sha256.Size]byte, cert tls.Certificate) *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS13, NextProtos: []string{proto},
		ServerName: host, Certificates: []tls.Certificate{cert},
		// The site CA is not installed yet. Verify the chain, usage, time and
		// DNS/IP here. Only the interactive request protocol can defer CA
		// trust to human comparison of the two TLS channel bindings.
		InsecureSkipVerify: true,
		VerifyConnection: func(cs tls.ConnectionState) error {
			if cs.NegotiatedProtocol != proto || len(cs.PeerCertificates) != 2 || (pin == nil && proto != requestProtocol) {
				return errors.New("Kopplung an dieser Zentrale nicht verfügbar")
			}
			root := cs.PeerCertificates[1]
			if !root.IsCA || (pin != nil && sha256.Sum256(root.Raw) != *pin) {
				return errors.New("Fingerabdruck der Zentrale stimmt nicht überein")
			}
			roots := x509.NewCertPool()
			roots.AddCert(root)
			_, err := cs.PeerCertificates[0].Verify(x509.VerifyOptions{DNSName: host, Roots: roots})
			return err
		},
	}
}

// Join returns the locally assembled credential bundle only after confirmation
// on the same connection. No private key or ZIP is sent over the network.
func Join(ctx context.Context, t Target, show func(string)) ([]byte, error) {
	cert, err := identity.NewCollector(t.Name)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, lifetime)
	defer cancel()
	dialer := tls.Dialer{Config: t.tlsConfig(cert), NetDialer: &net.Dialer{Timeout: handshakeTimeout}}
	raw, err := dialer.DialContext(ctx, "tcp", t.Server)
	if err != nil {
		return nil, errors.New("Zentrale nicht verifiziert. Kopplung in der Zentrale öffnen, Adresse, Uhrzeit und Erreichbarkeit prüfen")
	}
	c := raw.(*tls.Conn)
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	c.SetDeadline(time.Now().Add(handshakeTimeout))
	state := c.ConnectionState()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: state.PeerCertificates[1].Raw})
	bundle, err := identity.CollectorBundle(ca, cert)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			clear(bundle)
		}
	}()
	unavailable := errors.New("Kopplung nicht verfügbar oder bereits belegt. In der Zentrale erneut öffnen")
	if _, err := c.Write(t.window[:]); err != nil {
		return nil, unavailable
	}
	var code [8]byte
	if _, err := io.ReadFull(c, code[:]); err != nil || strings.Trim(string(code[:]), "0123456789") != "" {
		return nil, unavailable
	}
	show(string(code[:]))
	deadline, _ := ctx.Deadline()
	c.SetDeadline(deadline)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var approved [1]byte
	if _, err := io.ReadFull(c, approved[:]); err != nil || approved[0] != 1 {
		return nil, errors.New("Kopplung abgebrochen, abgelaufen oder nicht bestätigt")
	}
	ok = true
	return bundle, nil
}
