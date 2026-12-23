// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package pairing

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"sync"
	"time"

	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/identity"
)

// View is only for the authenticated console. Never persist or log it.
type View struct {
	Name     string    `json:"name,omitempty"`
	Revision int       `json:"revision,omitempty"`
	ID       string    `json:"id,omitempty"`
	Address  string    `json:"address,omitempty"`
	Expires  time.Time `json:"expires,omitzero"`
	Code     string    `json:"code,omitempty"`
	Peer     string    `json:"peer,omitempty"`
}

type Change struct {
	Name      string `json:"name"`
	Revision  int    `json:"revision"`
	ID        string `json:"id,omitempty"`
	Operation string `json:"operation"`
}

type session struct {
	View
	window [16]byte
	cert   []byte
	result chan bool
}

type Hub struct {
	ctx    context.Context
	cfg    *control.Control
	target Target
	mu     sync.Mutex
	active *session
}

// Attach adds a separate ALPN protocol to the existing TLS listener. Only
// that protocol can present a new certificate. HTTP always uses the original
// mutual TLS configuration, even while the enrollment window is open.
func Attach(ctx context.Context, srv *http.Server, cfg *control.Control, address string, caPEM []byte) (*Hub, error) {
	block, _ := pem.Decode(caPEM)
	if block == nil || block.Type != "CERTIFICATE" || srv.TLSConfig == nil ||
		srv.TLSConfig.GetConfigForClient == nil || len(srv.TLSConfig.Certificates) != 1 ||
		len(srv.TLSConfig.Certificates[0].Certificate) != 1 {
		return nil, errors.New("CA-Zertifikat der Zentrale fehlt")
	}
	h := &Hub{ctx: ctx, cfg: cfg, target: Target{Server: address, root: sha256.Sum256(block.Bytes)}}
	normal := srv.TLSConfig
	chain := normal.Certificates[0]
	chain.Certificate = [][]byte{chain.Certificate[0], block.Bytes}
	srv.TLSConfig = normal.Clone()
	srv.TLSConfig.GetConfigForClient = func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
		if len(hello.SupportedProtos) != 1 || hello.SupportedProtos[0] != protocol {
			return normal.GetConfigForClient(hello)
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		s := h.current()
		if s == nil || s.cert != nil {
			return nil, errors.New("Kopplung geschlossen")
		}
		name := s.Name
		return &tls.Config{
			MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{chain},
			NextProtos: []string{protocol}, SessionTicketsDisabled: true,
			ClientAuth: tls.RequireAnyClientCert,
			VerifyConnection: func(cs tls.ConnectionState) error {
				if cs.NegotiatedProtocol != protocol || len(cs.PeerCertificates) != 1 ||
					!identity.ValidCollector(name, cs.PeerCertificates[0].Raw) {
					return errors.New("ungültige Kopplungsidentität")
				}
				return nil
			},
		}, nil
	}
	srv.TLSNextProto = map[string]func(*http.Server, *tls.Conn, http.Handler){protocol: h.serve}
	return h, nil
}

// All session transitions are serialized with approval. Reconfiguring or
// deleting a server invalidates any invitation created with the old revision.
func (h *Hub) current() *session {
	if s := h.active; s != nil && (h.ctx.Err() != nil || !time.Now().Before(s.Expires) || h.cfg.View().Revision != s.Revision) {
		h.finish(false)
	}
	return h.active
}

func (h *Hub) finish(approved bool) {
	h.active.result <- approved
	h.active = nil
}

func (h *Hub) View() View {
	h.mu.Lock()
	defer h.mu.Unlock()
	if s := h.current(); s != nil {
		return s.View
	}
	return View{}
}

func (h *Hub) Change(c Change) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.current()
	settings := h.cfg.View()
	if h.ctx.Err() != nil || settings.Demo || c.Revision != settings.Revision {
		return control.ErrConflict
	}
	if c.Operation == "open" {
		if s != nil || c.ID != "" {
			return errors.New("Eine Kopplung ist bereits geöffnet")
		}
		for _, server := range h.cfg.Servers() {
			if server.Managed && server.Method == "collector" && server.Name == c.Name {
				t := h.target
				t.Name = c.Name
				rand.Read(t.window[:])
				h.active = &session{
					View:   View{Name: c.Name, Revision: c.Revision, ID: rand.Text(), Address: t.address(), Expires: time.Now().Add(lifetime)},
					window: t.window, result: make(chan bool, 1),
				}
				return nil
			}
		}
		return errors.New("Nur für eingerichtete lokale Sammler verfügbar")
	}
	if s == nil || c.ID != s.ID || c.Name != s.Name || c.Revision != s.Revision {
		return errors.New("Kopplung abgelaufen oder geändert. Bitte neu öffnen")
	}
	switch c.Operation {
	case "cancel":
		h.finish(false)
		return nil
	case "confirm":
		if s.Code == "" || len(s.cert) == 0 {
			return errors.New("Noch kein Client zum Bestätigen verbunden")
		}
		err := h.cfg.PairCollector(c.Revision, c.Name, s.cert)
		h.finish(err == nil)
		return err
	default:
		return errors.New("Ungültige Kopplungsaktion")
	}
}

func (h *Hub) claim(c *tls.Conn) *session {
	c.SetDeadline(time.Now().Add(handshakeTimeout))
	var window [16]byte
	if _, err := io.ReadFull(c, window[:]); err != nil {
		return nil
	}
	cs := c.ConnectionState()
	leaf := cs.PeerCertificates[0]
	num, err := rand.Int(rand.Reader, big.NewInt(100000000))
	if err != nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.current()
	if s == nil || s.cert != nil || s.window != window || s.Name != leaf.Subject.CommonName {
		return nil
	}
	s.cert = leaf.Raw
	s.Peer, _, _ = net.SplitHostPort(c.RemoteAddr().String())
	// A browser looking at an earlier state can never approve a new arrival.
	s.ID = rand.Text()
	s.Code = fmt.Sprintf("%08d", num)
	c.SetDeadline(s.Expires)
	return s
}

func (h *Hub) serve(_ *http.Server, c *tls.Conn, _ http.Handler) {
	s := h.claim(c)
	if s == nil {
		return
	}
	defer func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.active == s {
			h.finish(false)
		}
	}()
	if _, err := io.WriteString(c, s.Code); err != nil {
		return
	}
	// The protocol accepts no further input. A disappearing terminal must
	// remove its candidate instead of leaving a stale approval on screen.
	disconnected := make(chan struct{})
	go func() {
		var b [1]byte
		c.Read(b[:])
		close(disconnected)
	}()
	select {
	case <-h.ctx.Done():
	case <-disconnected:
	case approved := <-s.result:
		if approved {
			c.Write([]byte{1})
		}
	}
}
