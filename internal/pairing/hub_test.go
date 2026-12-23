// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package pairing

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/identity"
	"feuerwache.local/monitor/internal/policy"
)

func site(t *testing.T) (*Hub, string, *x509.CertPool) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "temp-site")
	if err := identity.Provision(root, "127.0.0.1", nil); err != nil {
		t.Fatal(err)
	}
	server := filepath.Join(root, "server")
	config, err := identity.Server(server)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := os.ReadFile(filepath.Join(server, "ca.pem"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := control.Open("", nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	r := control.Registration{Host: policy.Host{Name: "station", Platform: "linux", Allow: []policy.Grant{}, Collectors: []string{"native"}}, Method: "collector"}
	if _, err := cfg.Configure(control.ServerChange{Revision: 1, Operation: "create", Server: r}, nil); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{TLSConfig: identity.Dynamic(config, cfg.Certificates), ErrorLog: log.New(io.Discard, "", 0),
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if len(r.TLS.VerifiedChains) == 0 || len(r.TLS.PeerCertificates) != 1 {
				t.Error("unauthenticated request reached HTTP")
			}
			w.WriteHeader(204)
		})}
	h, err := Attach(t.Context(), srv, cfg, "station.example:9443", ca)
	if err != nil {
		t.Fatal(err)
	}
	go srv.ServeTLS(ln, "", "")
	t.Cleanup(func() { srv.Close(); ln.Close() })
	return h, ln.Addr().String(), config.ClientCAs
}

func openWindow(t *testing.T, h *Hub, addr string) Target {
	t.Helper()
	if err := h.Change(Change{Operation: "open", Name: "station", Revision: h.cfg.View().Revision}); err != nil {
		t.Fatal(err)
	}
	tgt, err := Parse(h.View().Address)
	if err != nil {
		t.Fatal(err)
	}
	tgt.Server = addr // The test listener and CA are restricted to loopback.
	return tgt
}

func action(h *Hub, op string) Change {
	v := h.View()
	return Change{Name: v.Name, ID: v.ID, Revision: v.Revision, Operation: op}
}

func TestPairingTLS(t *testing.T) {
	h, addr, roots := site(t)
	target := openWindow(t, h, addr)
	early := action(h, "confirm")
	if h.Change(early) == nil {
		t.Fatal("approved an empty window")
	}
	untrusted, err := identity.NewCollector("station")
	if err != nil {
		t.Fatal(err)
	}
	normal := &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{untrusted}}
	httpOK := func(cfg *tls.Config) bool {
		client := http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{TLSClientConfig: cfg, DisableKeepAlives: true}}
		resp, err := client.Get("https://" + addr + "/")
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		return resp.StatusCode == 204
	}
	if httpOK(normal) {
		t.Fatal("new collector accepted before approval")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var confirm Change
	archive, err := Join(ctx, target, func(code string) {
		v := h.View()
		if len(code) != 8 || v.Code != code || v.Peer != "127.0.0.1" || len(h.cfg.Certificates()) != 0 {
			t.Fatal("bad comparison state")
		}
		if h.Change(early) == nil {
			t.Fatal("stale browser could confirm")
		}
		if _, err := Join(ctx, target, func(string) { t.Error("second client received a code") }); err == nil {
			t.Fatal("second client admitted")
		}
		confirm = action(h, "confirm")
		if err := h.Change(confirm); err != nil {
			t.Fatal(err)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if h.Change(confirm) == nil || h.View().Name != "" || h.cfg.Enabled(target.Name, "") {
		t.Fatal("approval was reusable or activated monitoring")
	}
	dir := filepath.Join(t.TempDir(), "identity")
	if name, err := identity.ImportClientData(archive, dir); err != nil || name != target.Name {
		t.Fatal("import", name, err)
	}
	client, err := identity.Client(dir)
	if err != nil || !httpOK(client) || httpOK(normal) {
		t.Fatal("post-approval mTLS", err)
	}
	if _, err := Join(ctx, target, func(string) { t.Error("replayed") }); err == nil {
		t.Fatal("closed window accepted")
	}
}

func TestRejectedPairings(t *testing.T) {
	h, addr, _ := site(t)
	target := openWindow(t, h, addr)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for _, change := range []func(*Target){
		func(t *Target) { t.root[0] ^= 1 },
		func(t *Target) { t.Name = "other" },
		func(t *Target) { t.window[0] ^= 1 },
	} {
		bad := target
		change(&bad)
		if _, err := Join(ctx, bad, func(string) { t.Error("unexpected code") }); err == nil || h.View().Code != "" {
			t.Fatal("wrong site, name or window accepted")
		}
	}
	for _, op := range []string{"cancel", "timeout", "revision", "disconnect"} {
		clientCtx, stop := context.WithCancel(ctx)
		seen := false
		data, err := Join(clientCtx, target, func(code string) {
			seen = true
			confirm := action(h, "confirm")
			switch op {
			case "cancel":
				if err := h.Change(action(h, "cancel")); err != nil {
					t.Fatal(err)
				}
			case "timeout":
				h.mu.Lock()
				h.active.Expires = time.Now().Add(-time.Second)
				h.mu.Unlock()
			case "revision":
				if err := h.cfg.Update(control.Patch{Revision: h.cfg.View().Revision}); err != nil {
					t.Fatal(err)
				}
			case "disconnect":
				stop()
				return
			}
			if h.Change(confirm) == nil {
				t.Fatal("accepted after", op)
			}
		})
		stop()
		if err == nil || data != nil || !seen || len(h.cfg.Certificates()) != 0 {
			t.Fatal(op, err, seen)
		}
		for h.View().Name != "" && ctx.Err() == nil {
			time.Sleep(time.Millisecond)
		}
		if h.View().Name != "" {
			t.Fatal("candidate retained", op)
		}
		target = openWindow(t, h, addr)
	}
}

func TestParsePairingAddress(t *testing.T) {
	for _, server := range []string{"client.example:9443", "192.0.2.1:9443", "[fd12::1]:9443"} {
		target := Target{Server: server, Name: "test"}
		if got, err := Parse(target.address()); err != nil || got != target {
			t.Fatal(server, err)
		}
	}
	for _, value := range []string{"", "t@localhost:9443", "t@127.0.0.1:9443", "t@::1:9443", "Bad@site:9443", "bad!@site:9443", "t@site:65536", "t@site:0", "t@site", "t@bad/site:9443", "t@https://site:9443"} {
		if _, err := Parse(value + "#" + strings.Repeat("A", 64)); err == nil {
			t.Error("accepted", value)
		}
	}
}
