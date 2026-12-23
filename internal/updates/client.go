// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package updates

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"time"

	"feuerwache.local/monitor/internal/policy"
)

// A local rollback never lowers the floor for future network offers.
type clientRecord struct {
	Publisher []byte   `json:"publisher"`
	Highest   int64    `json:"highest"`
	Active    *Release `json:"active,omitempty"`
	Previous  *Release `json:"previous,omitempty"`
	Failure   string   `json:"failure,omitempty"`
	Attempt   int64    `json:"attempt,omitempty"`
}

type nativeClient struct {
	root, dir, endpoint string
	base                Report
	web                 *http.Client
	log                 *slog.Logger
	record              clientRecord
	poll, startup       time.Duration
	launch              func(context.Context, string, func()) error
}

// Run supervises exactly one unprivileged collector. The installed service
// binary stays in place and is the last fallback, including on offline boots.
func Run(ctx context.Context, root, server string, tlsConfig *tls.Config, baseVersion string, baseBuild int64, log *slog.Logger, ready func(), runBase func(context.Context, func()) error) error {
	base := Report{Platform: runtime.GOOS, Arch: runtime.GOARCH, Version: baseVersion, Build: baseBuild, Status: "current"}
	c, err := openNativeClient(root, server, tlsConfig, base, log)
	if err != nil {
		log.Warn("Client-Updates deaktiviert. Lokale Update-Daten und Zugriffsrechte prüfen.")
		return runBase(ctx, ready)
	}
	defer c.web.CloseIdleConnections()
	return c.supervise(ctx, sync.OnceFunc(ready), runBase)
}

func openNativeClient(root, server string, tc *tls.Config, base Report, log *slog.Logger) (*nativeClient, error) {
	host, port, err := net.SplitHostPort(server)
	if err != nil || host == "" || port == "" || tc == nil || tc.InsecureSkipVerify || tc.RootCAs == nil || len(tc.Certificates) == 0 ||
		!filepath.IsAbs(root) || !ValidTarget(base.Platform, base.Arch) || !ValidVersion(base.Version) || base.Build < 0 {
		return nil, invalid
	}
	state := filepath.Join(root, "state")
	dir := filepath.Join(state, "client-updates")
	for _, path := range []string{root, state, dir} {
		if path == dir {
			if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
				return nil, err
			}
		}
		fi, err := os.Lstat(path)
		if err != nil || !fi.IsDir() || (path == dir && runtime.GOOS != "windows" && fi.Mode().Perm()&0077 != 0) {
			return nil, invalid
		}
	}
	cfg := tc.Clone()
	cfg.ServerName = host
	cfg.MinVersion = tls.VersionTLS13
	u := url.URL{Scheme: "https", Host: server, Path: "/v1/updates/"}
	c := &nativeClient{root: root, dir: dir, endpoint: u.String(), base: base, log: log, poll: 30 * time.Second, startup: 6 * time.Second}
	c.web = &http.Client{
		Timeout: 2 * time.Minute,
		Transport: &http.Transport{
			TLSClientConfig: cfg, DisableCompression: true, TLSHandshakeTimeout: 10 * time.Second,
			ResponseHeaderTimeout: 15 * time.Second, IdleConnTimeout: 45 * time.Second,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	c.launch = c.child
	data, err := readSmall(filepath.Join(dir, "client.json"), 8192)
	if !errors.Is(err, os.ErrNotExist) {
		s := &c.record
		if err != nil || policy.DecodeJSON(data, s) != nil || len(s.Publisher) != ed25519.PublicKeySize || s.Highest < 0 ||
			(s.Active != nil && s.Active.Build > s.Highest) || (s.Previous != nil && (s.Active == nil || s.Previous.Build >= s.Active.Build)) ||
			(s.Failure != "" && s.Failure != "rollback" && s.Failure != "failed") {
			return nil, invalid
		}
		// A later manual installation supersedes older saved workers, even
		// after a subsequent reversion of the service executable.
		discard := s.Active != nil && s.Active.Build <= base.Build
		if discard {
			s.Active, s.Previous = nil, nil
		}
		if s.Attempt <= base.Build {
			s.Failure, s.Attempt = "", 0
		}
		if discard || s.Highest < base.Build {
			s.Highest = max(s.Highest, base.Build)
			if err := c.save(*s); err != nil {
				return nil, err
			}
		}
	}
	return c, nil
}

func (c *nativeClient) save(next clientRecord) error {
	path := filepath.Join(c.dir, "client.json")
	if fi, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) && (err != nil || !fi.Mode().IsRegular()) {
		return invalid
	}
	f, err := os.CreateTemp(c.dir, ".record-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := errors.Join(json.NewEncoder(f).Encode(next), f.Sync(), f.Close()); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	c.record = next
	return nil
}

func (c *nativeClient) path(build int64) string {
	name := "monitor-" + strconv.FormatInt(build, 10)
	if c.base.Platform == "windows" {
		name += ".exe"
	}
	return filepath.Join(c.dir, name)
}

func (c *nativeClient) report() Report {
	r := c.base
	if a := c.record.Active; a != nil {
		r.Version, r.Build = a.Version, a.Build
	}
	if c.record.Failure != "" {
		r.Status, r.Attempt = c.record.Failure, c.record.Attempt
	}
	return r
}

func (c *nativeClient) check(ctx context.Context, r Report) (*Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	raw, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint+"check", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.web.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, invalid
	}
	raw, err = io.ReadAll(io.LimitReader(resp.Body, 8193))
	var offer Offer
	if err != nil || len(raw) > 8192 || policy.DecodeJSON(raw, &offer) != nil {
		return nil, invalid
	}
	if len(offer.Publisher) == 0 && offer.Release == nil {
		return nil, nil
	}
	if len(offer.Publisher) != ed25519.PublicKeySize {
		return nil, invalid
	}
	// Pin the first key received over the pre-existing authenticated site
	// channel even when there is no approved release yet.
	if len(c.record.Publisher) == 0 {
		if err := c.save(clientRecord{Publisher: offer.Publisher, Highest: c.base.Build}); err != nil {
			return nil, err
		}
	}
	if !bytes.Equal(offer.Publisher, c.record.Publisher) {
		return nil, invalid
	}
	if offer.Release != nil && VerifyRelease(*offer.Release, c.base.Platform, c.base.Arch, c.record.Publisher) != nil {
		return nil, invalid
	}
	return offer.Release, nil
}

// download stages opaque bytes. The local name is derived solely from the
// validated integer build, never from a URL or Content-Disposition header.
func (c *nativeClient) download(ctx context.Context, r Release) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint+"package?build="+strconv.FormatInt(r.Build, 10), nil)
	if err != nil {
		return "", err
	}
	resp, err := c.web.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusNotFound {
		return "", nil
	}
	if resp.StatusCode != http.StatusOK || (resp.ContentLength >= 0 && resp.ContentLength != r.Size) {
		return "", invalid
	}
	f, err := os.CreateTemp(c.dir, ".download-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	n, err := io.Copy(f, io.LimitReader(resp.Body, r.Size+1))
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return "", err
	}
	if n != r.Size || VerifyBinary(f.Name(), r) != nil {
		return "", invalid
	}
	if err := os.Chmod(f.Name(), 0700); err != nil {
		return "", err
	}
	path := c.path(r.Build)
	if fi, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) && (err != nil || !fi.Mode().IsRegular()) {
		return "", invalid
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return "", err
	}
	return path, nil
}

func (c *nativeClient) stage(ctx context.Context) (bool, error) {
	r := c.report()
	offer, err := c.check(ctx, r)
	if err != nil || offer == nil || offer.Build <= max(r.Build, c.record.Highest, c.record.Attempt) {
		return false, err
	}
	if !CanUpgrade(r.Version, offer.Version) {
		return false, invalid
	}
	path, err := c.download(ctx, *offer)
	if err != nil {
		if ctx.Err() == nil && errors.Is(err, invalid) {
			next := c.record
			next.Failure, next.Attempt = "failed", offer.Build
			if saveErr := c.save(next); saveErr != nil {
				return false, saveErr
			}
		}
		return false, err
	}
	if path == "" {
		return false, nil
	}
	// Record the attempt before consuming approval. A lost response or a
	// power cut must not silently retry a build the site considers installed.
	before := c.record
	attempt := before
	attempt.Failure, attempt.Attempt = "failed", offer.Build
	if err := c.save(attempt); err != nil {
		os.Remove(path)
		return false, err
	}
	r.Status, r.Attempt = "installing", offer.Build
	final, err := c.check(ctx, r)
	if err != nil || ctx.Err() != nil {
		os.Remove(path)
		return false, errors.Join(err, ctx.Err())
	}
	if final == nil {
		// Explicitly withdrawn during transfer. No installation was attempted.
		os.Remove(path)
		return false, c.save(before)
	}
	if !bytes.Equal(final.Signature, offer.Signature) {
		os.Remove(path)
		return false, invalid
	}
	old := c.record.Previous
	next := clientRecord{Publisher: c.record.Publisher, Highest: offer.Build, Active: offer, Previous: c.record.Active}
	if err := c.save(next); err != nil {
		os.Remove(path)
		return false, err
	}
	if old != nil {
		os.Remove(c.path(old.Build))
	}
	return true, nil
}

func (c *nativeClient) rollback() error {
	next := c.record
	failed := next.Active.Build
	next.Failure, next.Attempt = "rollback", max(next.Highest, next.Attempt)
	next.Active, next.Previous = next.Previous, nil
	if next.Active != nil && next.Active.Build <= c.base.Build {
		next.Active = nil
	}
	c.log.Warn("Client-Update zurückgenommen. Vorherigen Stand starten.", "build", failed)
	if err := c.save(next); err != nil {
		return err
	}
	os.Remove(c.path(failed))
	return nil
}

func (c *nativeClient) supervise(ctx context.Context, ready func(), runBase func(context.Context, func()) error) error {
	for ctx.Err() == nil {
		active := c.record.Active
		if active != nil && (VerifyRelease(*active, c.base.Platform, c.base.Arch, c.record.Publisher) != nil || VerifyBinary(c.path(active.Build), *active) != nil) {
			if c.rollback() != nil {
				return runBase(ctx, ready)
			}
			continue
		}
		runCtx, stop := context.WithCancel(ctx)
		started, done := make(chan struct{}), make(chan error, 1)
		signal := sync.OnceFunc(func() { close(started) })
		go func() {
			defer stop()
			if active == nil {
				done <- runBase(runCtx, signal)
			} else {
				done <- c.launch(runCtx, c.path(active.Build), signal)
			}
		}()
		switched := false
		timer := time.NewTimer(c.startup)
		select {
		case <-runCtx.Done():
		case <-timer.C:
		case <-started:
			ready()
			for runCtx.Err() == nil {
				changed, err := c.stage(runCtx)
				if changed {
					switched = true
					break
				}
				if err != nil && runCtx.Err() == nil {
					c.log.Warn("Client-Updateprüfung fehlgeschlagen. Überwachung läuft weiter.")
				}
				select {
				case <-runCtx.Done():
				case <-time.After(c.poll):
				}
			}
		}
		timer.Stop()
		stop()
		err := <-done
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if switched {
			continue
		}
		if active == nil {
			return err
		}
		if c.rollback() != nil {
			return runBase(ctx, ready)
		}
	}
	return ctx.Err()
}

// The child never receives the updater's network parameters or configuration
// over a command channel. Only the installed client root is passed by argv.
func (c *nativeClient) child(ctx context.Context, path string, ready func()) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "_updated-client", c.root)
	cmd.Dir = c.root
	cmd.Env = []string{}
	for _, key := range []string{"PATH", "SystemRoot", "WINDIR", "TEMP", "TMP", "TMPDIR", "HOME", "USERPROFILE", "LOCALAPPDATA", "ProgramData"} {
		if value, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	if runtime.GOOS != "windows" {
		cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	}
	cmd.WaitDelay = 2 * time.Second
	cmd.Stdout = &childOutput{ready: ready, stop: cancel, log: c.log}
	return cmd.Run()
}

type childOutput struct {
	line        []byte
	ready, stop func()
	log         *slog.Logger
}

func (w *childOutput) Write(b []byte) (int, error) {
	n := len(b)
	for len(b) > 0 {
		line, rest, found := bytes.Cut(b, []byte{'\n'})
		if len(w.line)+len(line) > 65536 {
			w.stop()
			return 0, invalid
		}
		w.line = append(w.line, line...)
		if !found {
			break
		}
		if w.ready != nil {
			if !bytes.Equal(bytes.TrimSuffix(w.line, []byte{'\r'}), []byte("ARGUSWACHT_READY")) {
				w.stop()
				return 0, invalid
			}
			w.ready()
			w.ready = nil
		} else {
			w.log.Info("Client", "event", string(w.line))
		}
		w.line = w.line[:0]
		b = rest
	}
	return n, nil
}
