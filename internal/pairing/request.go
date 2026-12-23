// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package pairing

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"feuerwache.local/monitor/internal/identity"
	"feuerwache.local/monitor/internal/policy"
	"feuerwache.local/monitor/internal/services"
)

const (
	requestProtocol = "arguswacht-request/1"
	maxIntro        = 1024
	maxInventory    = 2 << 20

	// Each transition stays on the same TLS connection.
	waitingForAdmin   = 'W'
	adminAccepted     = 'Y'
	clientAccepted    = 'A'
	registeredClient  = 'C'
	inventoryReceived = 'R'
)

type introduction struct {
	Hostname string   `json:"hostname"`
	Platform string   `json:"platform"`
	Sources  []string `json:"sources"`
}

func (i introduction) valid() bool {
	h := policy.Host{Platform: i.Platform, Collectors: i.Sources}
	return identity.ValidAlias(i.Hostname) && len(h.Native()) != 0 && len(i.Sources) != 0 &&
		!slices.Contains(i.Sources, "json") && h.ValidCollectors()
}

type inventory struct {
	Names  []string `json:"names"`
	Failed bool     `json:"failed"`
}

// The two terminals compute the digits independently. No comparison number
// travels over the as-yet untrusted connection (RFC 9266, tls-exporter).
func comparison(state tls.ConnectionState) (string, error) {
	b, err := state.ExportKeyingMaterial("EXPORTER-Channel-Binding", nil, 32)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%08d", binary.BigEndian.Uint64(b[:8])%100000000), nil
}

func writeFrame(w io.Writer, v any, limit int) error {
	b, err := json.Marshal(v)
	if err != nil || len(b) > limit {
		return errors.New("Ungültige Kopplungsdaten")
	}
	if err := binary.Write(w, binary.BigEndian, uint32(len(b))); err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}

func readFrame(r io.Reader, dst any, limit int) error {
	var size uint32
	if err := binary.Read(r, binary.BigEndian, &size); err != nil || size == 0 || size > uint32(limit) {
		return errors.New("Ungültige Kopplungsdaten")
	}
	b := make([]byte, size)
	if _, err := io.ReadFull(r, b); err != nil {
		return err
	}
	return policy.DecodeJSON(b, dst)
}

func status(r io.Reader) byte {
	var b [1]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return 0
	}
	return b[0]
}

// Request is interactive. The caller must only acknowledge after comparing
// the number in an independently authenticated site console.
func Request(ctx context.Context, server, name, hostname, platform string, sources []string, show func(string), acknowledge func() bool) ([]byte, error) {
	return request(ctx, server, name, introduction{hostname, platform, sources}, show, acknowledge, services.Local)
}

func request(ctx context.Context, server, name string, intro introduction, show func(string), acknowledge func() bool, probe func(context.Context) ([]string, error)) ([]byte, error) {
	host, _, err := net.SplitHostPort(server)
	if err != nil || host == "" || !intro.valid() || show == nil || acknowledge == nil {
		return nil, errors.New("Serveradresse, Rechnername und lokale Quellen für die Clientanfrage prüfen")
	}
	cert, err := identity.NewCollector(name)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, lifetime)
	defer cancel()
	dialer := tls.Dialer{Config: collectorTLS(host, requestProtocol, nil, cert), NetDialer: &net.Dialer{Timeout: handshakeTimeout}}
	raw, err := dialer.DialContext(ctx, "tcp", server)
	unavailable := errors.New("Clientanfrage nicht möglich. In der Zentrale unter Server „Neue Clientanfragen zulassen“ einschalten und Adresse, Port und Uhrzeit prüfen")
	if err != nil {
		return nil, unavailable
	}
	c := raw.(*tls.Conn)
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	c.SetDeadline(time.Now().Add(handshakeTimeout))
	state := c.ConnectionState()
	code, err := comparison(state)
	if err != nil || writeFrame(c, intro, maxIntro) != nil {
		return nil, unavailable
	}
	if status(c) != waitingForAdmin {
		return nil, unavailable
	}
	deadline, _ := ctx.Deadline()
	c.SetDeadline(deadline)
	show(code)
	if status(c) != adminAccepted || ctx.Err() != nil {
		return nil, errors.New("Clientanfrage abgelehnt, abgebrochen oder abgelaufen")
	}
	if !acknowledge() || ctx.Err() != nil {
		return nil, errors.New("Nummernvergleich vor Ort nicht bestätigt. Kein Zugang gespeichert")
	}
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: state.PeerCertificates[1].Raw})
	bundle, err := identity.CollectorBundle(ca, cert)
	if err != nil {
		return nil, err
	}
	if _, err := c.Write([]byte{clientAccepted}); err != nil || status(c) != registeredClient {
		clear(bundle)
		return nil, errors.New("Aufnahme nicht bestätigt. Servereintrag und Kopplungsfenster in der Zentrale prüfen")
	}
	// A failed service probe must not discard an already approved identity.
	if slices.Contains(intro.Sources, "native") {
		names, err := probe(ctx)
		if err != nil {
			names = nil
		}
		if writeFrame(c, inventory{names, err != nil}, maxInventory) == nil {
			c.SetReadDeadline(time.Now().Add(handshakeTimeout))
			status(c)
		}
	}
	return bundle, nil
}

func (h *Hub) serveRequest(_ *http.Server, c *tls.Conn, _ http.Handler) {
	h.mu.Lock()
	s := h.current()
	ready := s != nil && s.Requests && s.cert == nil
	h.mu.Unlock()
	if !ready {
		return
	}
	c.SetDeadline(time.Now().Add(handshakeTimeout))
	state := c.ConnectionState()
	code, err := comparison(state)
	var intro introduction
	if err != nil || readFrame(c, &intro, maxIntro) != nil || !intro.valid() {
		return
	}
	leaf := state.PeerCertificates[0]
	name := leaf.Subject.CommonName
	h.mu.Lock()
	if h.current() != s || s.cert != nil {
		h.mu.Unlock()
		return
	}
	// Only the authenticated console learns whether this alias exists.
	s.Conflict = h.cfg.ServerIDInUse(name)
	s.Name, s.Hostname, s.Platform, s.Sources = name, intro.Hostname, intro.Platform, strings.Join(intro.Sources, ",")
	h.bind(c, s, leaf.Raw, code)
	h.mu.Unlock()
	defer h.abandon(s)
	if _, err := c.Write([]byte{waitingForAdmin}); err != nil {
		return
	}
	// Monitor disconnection while waiting. The next protocol byte can only
	// arrive after both the administrator and the local operator have agreed.
	next := make(chan byte, 1)
	go func() { next <- status(c) }()
	select {
	case <-h.ctx.Done():
		return
	case <-next:
		return
	case <-s.done:
		return
	case <-s.offer:
	}
	if _, err := c.Write([]byte{adminAccepted}); err != nil {
		return
	}
	select {
	case <-h.ctx.Done():
		return
	case <-s.done:
		return
	case ack := <-next:
		if ack != clientAccepted {
			return
		}
	}
	h.mu.Lock()
	if h.current() != s || !s.Approved || s.Conflict {
		h.mu.Unlock()
		return
	}
	err = h.cfg.AcceptCollector(s.Revision, name, intro.Platform, intro.Sources, leaf.Raw)
	h.finish(err == nil)
	h.mu.Unlock()
	if err != nil {
		return
	}
	c.SetDeadline(time.Now().Add(2 * handshakeTimeout))
	if _, err := c.Write([]byte{registeredClient}); err != nil || !slices.Contains(intro.Sources, "native") {
		return
	}
	var sample inventory
	err = readFrame(c, &sample, maxInventory)
	names, invalid := services.Normalize(sample.Names)
	h.cfg.PreviewCollectorServices(name, leaf.Raw, names, err != nil || invalid != nil || sample.Failed)
	c.Write([]byte{inventoryReceived})
}
