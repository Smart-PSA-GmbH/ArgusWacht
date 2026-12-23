// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package updates

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/identity"
	"feuerwache.local/monitor/internal/policy"
)

var testBaseReport = Report{Platform: "linux", Arch: "amd64", Version: "v0.1.0", Status: "current"}

type nativeSite struct {
	t            *testing.T
	root, server string
	tls          *tls.Config
	pub          ed25519.PublicKey
	key          ed25519.PrivateKey
}

func testNativeSite(t *testing.T, h http.Handler) *nativeSite {
	t.Helper()
	root := t.TempDir()
	keys := filepath.Join(root, "keys")
	if err := identity.Provision(keys, "127.0.0.1", []string{"keller"}); err != nil {
		t.Fatal(err)
	}
	tc, err := identity.Server(filepath.Join(keys, "server"))
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.TLS.VerifiedChains) == 0 || r.TLS.PeerCertificates[0].Subject.CommonName != "keller" {
			t.Error("missing mTLS")
		}
		h.ServeHTTP(w, r)
	}))
	s.TLS = tc
	s.StartTLS()
	t.Cleanup(s.Close)
	ct, err := identity.Client(filepath.Join(keys, "clients", "keller"))
	if err != nil {
		t.Fatal(err)
	}
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "state"), 0700); err != nil {
		t.Fatal(err)
	}
	return &nativeSite{t, root, s.Listener.Addr().String(), ct, pub, key}
}

func (s *nativeSite) open() *nativeClient {
	s.t.Helper()
	c, err := openNativeClient(s.root, s.server, s.tls, testBaseReport, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(c.web.CloseIdleConnections)
	c.poll = 10 * time.Millisecond
	return c
}

func (s *nativeSite) release(build int64, platform, arch string) (Release, []byte) {
	s.t.Helper()
	b := []byte("synthetic-v" + strconv.FormatInt(build, 10))
	path := filepath.Join(s.root, "test-package")
	if err := os.WriteFile(path, b, 0600); err != nil {
		s.t.Fatal(err)
	}
	r, err := SignRelease(path, platform, arch, "v0.2.0", build, s.key)
	if err != nil {
		s.t.Fatal(err)
	}
	return r, b
}

func readClientReport(t *testing.T, r *http.Request) Report {
	t.Helper()
	raw, err := io.ReadAll(r.Body)
	var report Report
	if r.Method != "POST" || r.URL.RequestURI() != "/v1/updates/check" || r.Header.Get("Content-Type") != "application/json" || err != nil ||
		policy.DecodeJSON(raw, &report) != nil || bytes.Contains(raw, []byte("keller")) {
		t.Errorf("wrong report: %s %s %s", r.Method, r.URL, raw)
	}
	return report
}

func TestNativeApprovalAndRollback(t *testing.T) {
	var offer Offer
	var body []byte
	var running, gets atomic.Int32
	reports := make(chan Report, 12)
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	s := testNativeSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if running.Load() != 1 {
			t.Error("collector was not running during transfer")
		}
		if r.Method == "GET" {
			if r.URL.RequestURI() != "/v1/updates/package?build=20" {
				t.Errorf("unexpected path %s", r.URL)
			}
			gets.Add(1)
			w.Write(body)
			return
		}
		report := readClientReport(t, r)
		reports <- report
		json.NewEncoder(w).Encode(offer)
		if report.Status == "rollback" {
			cancel()
		}
	}))
	release, data := s.release(20, "linux", "amd64")
	offer, body = Offer{s.pub, &release}, data
	c := s.open()
	var ready, base, launched atomic.Int32
	c.launch = func(ctx context.Context, path string, signal func()) error {
		launched.Add(1)
		if running.Load() != 0 || path != c.path(20) || VerifyBinary(path, release) != nil {
			t.Error("child started without a verified handover")
		}
		return errors.New("startup error")
	}
	err := c.supervise(ctx, sync.OnceFunc(func() { ready.Add(1) }), func(ctx context.Context, signal func()) error {
		base.Add(1)
		running.Add(1)
		defer running.Add(-1)
		signal()
		<-ctx.Done()
		return ctx.Err()
	})
	if !errors.Is(err, context.Canceled) || ready.Load() != 1 || base.Load() != 2 || running.Load() != 0 || launched.Load() != 1 || gets.Load() != 1 {
		t.Fatal("failed handover", err)
	}
	for _, want := range []string{"current", "installing", "rollback"} {
		select {
		case r := <-reports:
			if r.Status != want || r.Build != 0 || want != "current" && r.Attempt != 20 {
				t.Fatal(r)
			}
		default:
			t.Fatal("missing", want)
		}
	}
	restart := s.open()
	if restart.record.Highest != 20 || restart.record.Active != nil || restart.report().Status != "rollback" {
		t.Fatal("rollback floor lost")
	}
	running.Store(1)
	if changed, err := restart.stage(t.Context()); err != nil || changed || gets.Load() != 1 {
		t.Fatal("replayed failed build", err)
	}
}

func TestNativeApprovalChecks(t *testing.T) {
	for _, mode := range []string{"no offer", "legacy", "redirect", "extra field", "wrong key", "wrong target", "wrong signature", "denied", "cancel", "swapped", "bad hash", "oversize", "interrupted", "valid"} {
		t.Run(mode, func(t *testing.T) {
			var first, final Offer
			var data []byte
			var gets, calls atomic.Int32
			s := testNativeSite(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" {
					gets.Add(1)
					if r.URL.RequestURI() != "/v1/updates/package?build=22" {
						t.Error("followed redirect or used a nonlocal path")
					}
					if mode == "denied" {
						w.WriteHeader(403)
						return
					}
					w.Write(data)
					return
				}
				report := readClientReport(t, r)
				switch calls.Add(1) {
				case 1:
					if report != testBaseReport {
						t.Error("initial report", report)
					}
					json.NewEncoder(w).Encode(Offer{Publisher: first.Publisher})
				case 2:
					switch mode {
					case "legacy":
						http.NotFound(w, r)
					case "redirect":
						http.Redirect(w, r, "/unexpected", 307)
					case "extra field":
						io.WriteString(w, `{"url":"https://other.invalid"}`)
					case "wrong key":
						json.NewEncoder(w).Encode(Offer{make([]byte, 32), first.Release})
					default:
						json.NewEncoder(w).Encode(first)
					}
				case 3:
					if report.Status != "installing" || report.Attempt != 22 {
						t.Error("missing approval check")
					}
					if mode == "interrupted" {
						panic(http.ErrAbortHandler)
					}
					json.NewEncoder(w).Encode(final)
				default:
					t.Error("unexpected request")
				}
			}))
			r, b := s.release(22, "linux", "amd64")
			data = b
			first, final = Offer{s.pub, &r}, Offer{s.pub, &r}
			switch mode {
			case "no offer":
				first.Release = nil
			case "wrong target":
				r, _ = s.release(22, "windows", "amd64")
			case "wrong signature":
				r.Signature[0] ^= 1
			case "swapped":
				next, _ := s.release(23, "linux", "amd64")
				final.Release = &next
			case "cancel":
				final.Release = nil
			case "bad hash":
				data[0] ^= 1
			case "oversize":
				data = append(data, 0)
			}
			if changed, err := s.open().stage(t.Context()); err != nil || changed {
				t.Fatal("pinning", err)
			}
			c := s.open()
			if !bytes.Equal(c.record.Publisher, s.pub) {
				t.Fatal("key not pinned before approval")
			}
			changed, err := c.stage(t.Context())
			if changed != (mode == "valid") {
				t.Fatal("unexpected install", changed, err)
			}
			switch mode {
			case "legacy", "no offer", "denied", "cancel", "valid":
				if err != nil {
					t.Fatal("disrupted collection", err)
				}
			}
			switch mode {
			case "denied", "cancel", "swapped", "bad hash", "oversize", "interrupted", "valid":
				if gets.Load() != 1 {
					t.Fatal("expected a single authorized download")
				}
			default:
				if gets.Load() != 0 {
					t.Fatal("downloaded an unauthenticated release")
				}
			}
			restart := s.open()
			if changed {
				if restart.report().Build != 22 || VerifyBinary(c.path(22), r) != nil {
					t.Fatal("failed to persist release")
				}
			} else if _, err := os.Lstat(c.path(22)); !errors.Is(err, os.ErrNotExist) || restart.report().Build != 0 {
				t.Fatal("unapproved update persisted")
			}
			if mode == "cancel" && restart.report() != testBaseReport {
				t.Fatal("canceled approval consumed a build")
			}
			if mode == "bad hash" || mode == "oversize" || mode == "interrupted" || mode == "swapped" {
				if r := restart.report(); r.Status != "failed" || r.Attempt != 22 {
					t.Fatal("missing failure", r)
				}
			}
		})
	}
}

func TestNativeLocalFallback(t *testing.T) {
	for _, mode := range []string{"modified", "wrong signature", "timeout", "healthy", "wrong platform", "symlink"} {
		t.Run(mode, func(t *testing.T) {
			s := testNativeSite(t, http.NotFoundHandler())
			c := s.open()
			first, a := s.release(30, "linux", "amd64")
			second, b := s.release(40, "linux", "amd64")
			switch mode {
			case "modified":
				b[0] ^= 1
			case "wrong signature":
				second.Signature[0] ^= 1
			case "wrong platform":
				second, _ = s.release(40, "windows", "amd64")
			}
			if err := os.WriteFile(c.path(30), a, 0700); err != nil {
				t.Fatal(err)
			}
			if mode == "symlink" {
				if runtime.GOOS == "windows" {
					t.Skip("requires local symlink permission")
				}
				if err := os.Symlink(filepath.Join(s.root, "test-package"), c.path(40)); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(c.path(40), b, 0700); err != nil {
				t.Fatal(err)
			}
			if err := c.save(clientRecord{Publisher: s.pub, Highest: 40, Active: &second, Previous: &first}); err != nil {
				t.Fatal(err)
			}
			restart := s.open()
			restart.startup = 80 * time.Millisecond
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			want := c.path(30)
			if mode == "healthy" {
				want = c.path(40)
			}
			var ready atomic.Bool
			restart.launch = func(ctx context.Context, path string, signal func()) error {
				if path == c.path(40) && mode == "timeout" {
					<-ctx.Done()
					return ctx.Err()
				}
				if path != want {
					t.Error("untrusted release launched", path)
				}
				signal()
				<-ctx.Done()
				return ctx.Err()
			}
			err := restart.supervise(ctx, func() { ready.Store(true); cancel() }, func(context.Context, func()) error { return errors.New("previous release lost") })
			if !errors.Is(err, context.Canceled) || !ready.Load() || s.open().record.Highest != 40 || (restart.report().Status == "current") != (mode == "healthy") {
				t.Fatal("unexpected local fallback", err)
			}
		})
	}
}

func TestNativeMarker(t *testing.T) {
	var ready, stopped int
	var out bytes.Buffer
	w := &childOutput{log: slog.New(slog.NewJSONHandler(&out, nil)), ready: func() { ready++ }, stop: func() { stopped++ }}
	w.Write([]byte("ARGUSWACHT_"))
	w.Write([]byte("READY\n{}\n"))
	if ready != 1 || stopped != 0 || out.Len() == 0 {
		t.Fatal("valid marker lost")
	}
	w.ready = func() { ready++ }
	if _, err := w.Write([]byte("other\nARGUSWACHT_READY\n")); err == nil || ready != 1 || stopped != 1 {
		t.Fatal("invalid marker admitted")
	}
}

func TestNativeSuccessiveFailures(t *testing.T) {
	for _, base := range []int64{0, 35, 50} {
		t.Run(strconv.FormatInt(base, 10), func(t *testing.T) {
			s := testNativeSite(t, http.NotFoundHandler())
			c := s.open()
			next := clientRecord{Publisher: s.pub, Highest: 40}
			for _, build := range []int64{30, 40} {
				r, data := s.release(build, "linux", "amd64")
				next.Previous, next.Active = next.Active, &r
				if err := os.WriteFile(c.path(build), data, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := c.save(next); err != nil {
				t.Fatal(err)
			}
			installed := testBaseReport
			installed.Build = base
			c, err := openNativeClient(s.root, s.server, s.tls, installed, c.log)
			if err != nil {
				t.Fatal(err)
			}
			defer c.web.CloseIdleConnections()
			var attempts atomic.Int32
			c.launch = func(ctx context.Context, path string, ready func()) error {
				attempts.Add(1)
				if base >= 40 || (path == c.path(30) && base >= 30) {
					t.Error("launched older worker")
				}
				return errors.New("startup error")
			}
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			if err := c.supervise(ctx, cancel, func(ctx context.Context, ready func()) error { ready(); <-ctx.Done(); return ctx.Err() }); !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			after := s.open()
			if after.record.Active != nil || after.record.Highest != max(base, 40) {
				t.Fatal("lost rollback floor")
			}
			if attempts.Load() != map[int64]int32{0: 2, 35: 1, 50: 0}[base] {
				t.Fatal("wrong number of attempts", attempts.Load())
			}
			if base < 40 && (after.report().Status != "rollback" || after.report().Attempt != 40) {
				t.Fatal("lost highest failure", after.report())
			}
		})
	}
}

func TestNativeRejectsUntrustedState(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires local symlink permission")
	}
	for _, name := range []string{"state", "state/client-updates", "state/client-updates/client.json"} {
		t.Run(name, func(t *testing.T) {
			s := testNativeSite(t, http.NotFoundHandler())
			path := filepath.Join(s.root, name)
			if name == "state" {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(t.TempDir(), path); err != nil {
				t.Fatal(err)
			}
			if _, err := openNativeClient(s.root, s.server, s.tls, testBaseReport, slog.Default()); err == nil {
				t.Fatal("accepted linked update path")
			}
		})
	}
}
