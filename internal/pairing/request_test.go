// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package pairing

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/identity"
)

func listen(t *testing.T, h *Hub) View {
	t.Helper()
	if err := h.Change(Change{Operation: "listen", Revision: h.cfg.View().Revision}); err != nil {
		t.Fatal(err)
	}
	v := h.View()
	if !v.Requests || v.Name != "" || v.ID == "" || v.Address != "" || v.Code != "" ||
		time.Until(v.Expires) <= 4*time.Minute || time.Until(v.Expires) > 5*time.Minute {
		t.Fatal("invalid request window")
	}
	return v
}

func TestUnattendedWindowClosesOnSettingsChange(t *testing.T) {
	h, _, _ := site(t)
	listen(t, h)
	v, changed := h.Watch()
	if err := h.cfg.Update(control.Patch{Revision: v.Revision}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changed:
		if h.View() != (View{}) {
			t.Fatal("window still open after revision change")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("closing the window depended on a dashboard refresh")
	}
}

func TestRequestTLS(t *testing.T) {
	h, addr, roots := site(t)
	before := listen(t, h)
	_, arrival := h.Watch()
	stale := action(h, "confirm")
	if h.Change(stale) == nil || h.Change(Change{Operation: "open", Name: "station", Revision: before.Revision}) == nil {
		t.Fatal("empty or overlapping approval")
	}
	httpOK := func(tc *tls.Config) bool {
		client := &http.Client{Timeout: time.Second, Transport: &http.Transport{TLSClientConfig: tc, DisableKeepAlives: true}}
		resp, err := client.Get("https://" + addr)
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		return resp.StatusCode == http.StatusNoContent
	}
	untrusted, err := identity.NewCollector("keller")
	if err != nil {
		t.Fatal(err)
	}
	normal := &tls.Config{RootCAs: roots, Certificates: []tls.Certificate{untrusted}, MinVersion: tls.VersionTLS13}
	if httpOK(normal) {
		t.Fatal("request window allowed HTTP")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	intro := introduction{"localhost", "linux", []string{"native", "docker"}}
	approved, acknowledged, probed := false, false, false
	data, err := request(ctx, addr, "keller", intro, func(code string) {
		select {
		case <-arrival:
		default:
			t.Fatal("missing console notification")
		}
		v, done := h.Watch()
		if !v.Requests || v.Name != "keller" || v.Hostname != "localhost" || v.Platform != "linux" || v.Peer != "127.0.0.1" ||
			v.Sources != "native,docker" || len(code) != 8 || v.Code != code || v.ID == before.ID || v.Address != "" || v.Expires != before.Expires {
			t.Fatal("invalid request snapshot")
		}
		if _, ok := h.cfg.Host(v.Name); ok || len(h.cfg.Certificates()) != 0 || h.Change(stale) == nil {
			t.Fatal("premature registration")
		}
		if _, err := Request(ctx, addr, "other", "other", "linux", []string{"native"}, func(string) { t.Error("another arrival") }, func() bool { return true }); err == nil {
			t.Fatal("second request admitted")
		}
		confirm := action(h, "confirm")
		if err := h.Change(confirm); err != nil {
			t.Fatal(err)
		}
		if h.Change(confirm) == nil || !h.View().Approved || h.View().ID == confirm.ID || h.Change(action(h, "confirm")) == nil {
			t.Fatal("reusable confirmation")
		}
		select {
		case <-done:
		default:
			t.Fatal("missing confirmation notification")
		}
		approved = true
	}, func() bool {
		if !approved || probed || len(h.cfg.Certificates()) != 0 {
			t.Fatal("wrong confirmation order")
		}
		acknowledged = true
		return true
	}, func(context.Context) ([]string, error) {
		if !acknowledged || probed || len(h.cfg.Certificates()) != 1 || h.View() != (View{}) {
			t.Fatal("premature or repeated service probe")
		}
		probed = true
		return []string{"ssh.service", "docker.service", "ssh.service"}, nil
	})
	if err != nil || !probed {
		t.Fatal("client request", err)
	}
	dir := filepath.Join(t.TempDir(), "client")
	if name, err := identity.ImportClientData(data, dir); err != nil || name != "keller" {
		t.Fatal("import", err)
	}
	tc, err := identity.Client(dir)
	if err != nil || !httpOK(tc) || httpOK(normal) {
		t.Fatal("wrong mTLS identity", err)
	}
	if h.cfg.Enabled("keller", "") || h.cfg.View().Revision != before.Revision+1 {
		t.Fatal("monitoring activated or wrong revision")
	}
	view := registered(t, h, "keller")
	if v := view.RunningServices; v == nil || v.State != "preview" || !slices.Equal(v.Names, []string{"docker.service", "ssh.service"}) {
		t.Fatal("missing preview")
	}
}

func registered(t *testing.T, h *Hub, name string) control.ServerView {
	t.Helper()
	for _, v := range h.cfg.Servers() {
		if v.Name == name {
			return v
		}
	}
	t.Fatal("missing registration")
	return control.ServerView{}
}

func TestRequestRejection(t *testing.T) {
	for _, op := range []string{"closed", "targeted", "duplicate", "cancel", "timeout", "revision", "disconnect", "decline-local", "withdraw", "changed"} {
		t.Run(op, func(t *testing.T) {
			h, addr, _ := site(t)
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			name := "keller"
			switch op {
			case "closed":
			case "targeted":
				openWindow(t, h, addr)
			case "duplicate":
				name = "station"
				fallthrough
			default:
				listen(t, h)
			}
			before := h.View()
			shown, asked := false, false
			data, err := request(ctx, addr, name, introduction{"station", "windows", []string{"native"}}, func(string) {
				shown = true
				confirm := action(h, "confirm")
				switch op {
				case "duplicate":
					if !h.View().Conflict || h.Change(confirm) == nil {
						t.Fatal("duplicate did not block confirmation")
					}
					fallthrough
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
					cancel()
					return
				case "decline-local", "withdraw", "changed":
					if err := h.Change(confirm); err != nil {
						t.Fatal(err)
					}
					return
				default:
					t.Fatal("unexpected code")
				}
				if h.Change(confirm) == nil {
					t.Fatal("stale confirmation")
				}
			}, func() bool {
				asked = true
				switch op {
				case "withdraw":
					if err := h.Change(action(h, "cancel")); err != nil {
						t.Fatal(err)
					}
					return true
				case "changed":
					if err := h.cfg.Update(control.Patch{Revision: h.cfg.View().Revision}); err != nil {
						t.Fatal(err)
					}
					return true
				}
				return false
			}, func(context.Context) ([]string, error) {
				t.Fatal("transmitted services on rejection")
				return nil, nil
			})
			if err == nil || data != nil || asked != (op == "decline-local" || op == "withdraw" || op == "changed") {
				t.Fatal("unexpected outcome", err)
			}
			switch op {
			case "closed", "targeted":
				if shown || before != h.View() {
					t.Fatal("wrong window", err)
				}
			default:
				until := time.Now().Add(time.Second)
				for h.View().Requests && time.Now().Before(until) {
					time.Sleep(time.Millisecond)
				}
				if !shown || h.View() != (View{}) {
					t.Fatal("request not removed")
				}
			}
			if len(h.cfg.Certificates()) != 0 || len(h.cfg.Servers()) != 1 {
				t.Fatal("unapproved identity registered")
			}
		})
	}
}

func TestRequestInventory(t *testing.T) {
	for _, mode := range []string{"probe-error", "invalid", "other-source"} {
		t.Run(mode, func(t *testing.T) {
			h, addr, _ := site(t)
			listen(t, h)
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			intro := introduction{"client", "windows", []string{"native"}}
			if mode == "other-source" {
				intro.Sources = []string{"ipban"}
			}
			data, err := request(ctx, addr, "client", intro, func(string) {
				if err := h.Change(action(h, "confirm")); err != nil {
					t.Fatal(err)
				}
			}, func() bool { return true }, func(context.Context) ([]string, error) {
				switch mode {
				case "probe-error":
					return []string{"sensitive"}, errors.New("probe error")
				case "invalid":
					return []string{"broken\nservice"}, nil
				default:
					t.Fatal("unexpected inventory")
					return nil, nil
				}
			})
			if err != nil || len(data) == 0 {
				t.Fatal("inventory error discarded identity", err)
			}
			v := registered(t, h, "client").RunningServices
			if mode == "other-source" {
				if v != nil {
					t.Fatal("unexpected inventory")
				}
			} else if v == nil || v.State != "preview_error" || len(v.Names) != 0 {
				t.Fatal("missing probe status")
			}
		})
	}
}

func TestRequestMetadata(t *testing.T) {
	h, addr, _ := site(t)
	before := listen(t, h)
	cert, err := identity.NewCollector("keller")
	if err != nil {
		t.Fatal(err)
	}
	host, _, _ := net.SplitHostPort(addr)
	for _, body := range []string{
		`{"hostname":"client","platform":"linux","sources":["native"],"name":"spoof"}`,
		`{"hostname":"client","platform":"linux","sources":["native"],"peer":"spoof"}`,
		`{"hostname":"client","platform":"linux","sources":["native","native"]}`,
		`{"hostname":"client","platform":"windows","sources":["fail2ban"]}`,
		`{"hostname":"client.domain","platform":"windows","sources":["native"]}`,
		`{"hostname":"client","platform":"windows","sources":["json"]}`,
		`{"hostname":"client","platform":"unknown","sources":["native"]}`,
		`{"hostname":"client","platform":"linux","sources":[]}`,
		strings.Repeat("x", maxIntro+1),
	} {
		c, err := tls.Dial("tcp", addr, collectorTLS(host, requestProtocol, nil, cert))
		if err != nil {
			t.Fatal(err)
		}
		c.SetDeadline(time.Now().Add(time.Second))
		var b bytes.Buffer
		binary.Write(&b, binary.BigEndian, uint32(len(body)))
		b.WriteString(body)
		c.Write(b.Bytes())
		reply := status(c)
		c.Close()
		if reply != 0 || h.View() != before {
			t.Fatal("admitted malformed metadata")
		}
	}
}
