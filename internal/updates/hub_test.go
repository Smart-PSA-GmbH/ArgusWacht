// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package updates

import (
	"bytes"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/identity"
	"feuerwache.local/monitor/internal/policy"
)

const hubVersion = "v0.1.0-rc.3"
const hubProgram = "signed binary fixture"
const hubDownload = "/v1/updates/package?build=123"

func hubCatalog(t *testing.T) (string, ed25519.PublicKey) {
	t.Helper()
	state := t.TempDir()
	dir := filepath.Join(state, "updates")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "publisher.pub"), pub, 0600); err != nil {
		t.Fatal(err)
	}
	path := BinaryPath(dir, "linux", "amd64")
	if err = os.WriteFile(path, []byte(hubProgram), 0600); err != nil {
		t.Fatal(err)
	}
	release, err := SignRelease(path, "linux", "amd64", "v0.1.0-rc.4", 123, priv)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(release)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path+".json", data, 0600); err != nil {
		t.Fatal(err)
	}
	return state, pub
}

func hubClient(t *testing.T, cfg *control.Control, name, platform string) tls.Certificate {
	t.Helper()
	cert, err := identity.NewCollector(name)
	if err != nil {
		t.Fatal(err)
	}
	if err = cfg.AcceptCollector(cfg.View().Revision, name, platform, []string{"native"}, cert.Leaf.Raw); err != nil {
		t.Fatal(err)
	}
	return cert
}

func hubRequest(h *Hub, leaf *x509.Certificate, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "https://localhost"+path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if leaf != nil {
		r.TLS.VerifiedChains = [][]*x509.Certificate{{leaf}}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestHubMutualTLS(t *testing.T) {
	state, pub := hubCatalog(t)
	cfg, err := control.Open("", policy.Hosts{"fixed": {Name: "fixed", Platform: "linux"}}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	primary := hubClient(t, cfg, "keller", "linux")
	second := hubClient(t, cfg, "wache", "linux")
	h := Open(state, cfg)
	approve := Change{Operation: "approve", Name: "keller", Build: 123}
	cancel := Change{Operation: "cancel", Name: "keller", Build: 123}
	if v := h.View(); !v.Ready || len(v.Clients) != 2 || v.Clients[0].Status != "unknown" || h.Change(approve) == nil {
		t.Fatal("unreported and static clients must not receive offers")
	}
	site := filepath.Join(t.TempDir(), "site")
	if err := identity.Provision(site, "127.0.0.1", []string{"fixed"}); err != nil {
		t.Fatal(err)
	}
	tc, err := identity.Server(filepath.Join(site, "server"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(h)
	srv.TLS = identity.Dynamic(tc, cfg.Certificates)
	srv.StartTLS()
	defer srv.Close()
	client := func(cert tls.Certificate) *http.Client {
		return &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: tc.ClientCAs, Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13}}}
	}
	a, b := client(primary), client(second)
	legacy, err := identity.Client(filepath.Join(site, "clients", "fixed"))
	if err != nil {
		t.Fatal(err)
	}
	post := func(c *http.Client, status string, build, attempt int64, want int) Offer {
		t.Helper()
		report := Report{Platform: "linux", Arch: "amd64", Version: hubVersion, Build: build, Attempt: attempt, Status: status}
		body, err := json.Marshal(report)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := c.Post(srv.URL+"/v1/updates/check", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want || resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("status %d for report %s, expected %d", resp.StatusCode, status, want)
		}
		var offer Offer
		if want == 200 && (json.NewDecoder(resp.Body).Decode(&offer) != nil || !bytes.Equal(offer.Publisher, pub)) {
			t.Fatal("missing authenticated publisher")
		}
		return offer
	}
	get := func(c *http.Client, want int) {
		t.Helper()
		resp, err := c.Get(srv.URL + hubDownload)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != want || (string(data) == hubProgram) != (want == 200) {
			t.Fatalf("download status %d, want %d", resp.StatusCode, want)
		}
	}
	post(client(legacy.Certificates[0]), "current", 0, 0, 403)
	if post(a, "current", 0, 0, 200).Release != nil || post(b, "current", 0, 0, 200).Release != nil {
		t.Fatal("implicit rollout")
	}
	if v := h.View().Clients[0]; v.Status != "available" || v.AvailableBuild != 123 || v.Arch != "amd64" || v.LastSeen.IsZero() {
		t.Fatal("invalid update view")
	}
	get(a, 403)
	if h.Change(Change{Operation: "approve", Name: "keller", Build: 122}) == nil || h.Change(approve) != nil || h.Change(approve) == nil {
		t.Fatal("wrong build or replayed approval")
	}
	if h.View().Clients[0].Status != "pending" || post(a, "current", 0, 0, 200).Release == nil || post(b, "current", 0, 0, 200).Release != nil {
		t.Fatal("wrong target")
	}
	get(b, 403)
	if post(a, "installing", 0, 123, 200).Release != nil {
		t.Fatal("activation without download")
	}
	get(a, 200)
	if h.Change(cancel) != nil || post(a, "installing", 0, 123, 200).Release != nil {
		t.Fatal("cancellation during download was ignored")
	}
	get(a, 403)
	if h.Change(approve) != nil {
		t.Fatal("could not approve after cancellation")
	}
	get(a, 200)
	if post(a, "installing", 0, 123, 200).Release == nil || h.View().Clients[0].Status != "installing" || h.Change(cancel) == nil {
		t.Fatal("invalid final confirmation")
	}
	get(a, 403)
	if post(a, "current", 123, 0, 200).Release != nil || h.View().Clients[0].Status != "current" || h.Change(approve) == nil {
		t.Fatal("same build offered twice")
	}
}

func TestHubRotationAndCatalogChanges(t *testing.T) {
	state, _ := hubCatalog(t)
	cfg, err := control.Open("", nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	cert := hubClient(t, cfg, "client", "linux")
	h := Open(state, cfg)
	report := Report{Platform: "linux", Arch: "amd64", Version: hubVersion, Status: "current"}
	approval := Change{Operation: "approve", Name: "client", Build: 123}
	if _, ok := h.check("client", cert.Leaf.Raw, report); !ok || h.Change(approval) != nil {
		t.Fatal("first approval failed")
	}
	if w := hubRequest(Open(state, cfg), cert.Leaf, "GET", hubDownload, ""); w.Code != 403 {
		t.Fatal("approval persisted across restart")
	}
	other, err := identity.NewCollector("client")
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.PairCollector(cfg.View().Revision, "client", other.Leaf.Raw); err != nil {
		t.Fatal(err)
	}
	for _, leaf := range []*x509.Certificate{nil, cert.Leaf, other.Leaf} {
		if w := hubRequest(h, leaf, "GET", hubDownload, ""); w.Code != 403 {
			t.Fatal("approval reused after rotation")
		}
	}
	if v := h.View().Clients[0]; v.Status != "unknown" || v.Version != "" || h.Change(approval) == nil {
		t.Fatal("new collector inherited old status")
	}
	if _, ok := h.check("client", cert.Leaf.Raw, report); ok {
		t.Fatal("previous TLS connection still authorized")
	}
	if _, ok := h.check("client", other.Leaf.Raw, report); !ok || h.Change(approval) != nil {
		t.Fatal("new collector could not request approval")
	}
	report.Arch = "arm64"
	if offer, ok := h.check("client", other.Leaf.Raw, report); !ok || offer.Release != nil || h.View().Clients[0].Status != "unavailable" {
		t.Fatal("architecture mismatch")
	}
	report.Arch = "amd64"
	if offer, _ := h.check("client", other.Leaf.Raw, report); offer.Release != nil || h.Change(approval) != nil {
		t.Fatal("platform change retained approval")
	}
	path := BinaryPath(filepath.Join(state, "updates"), "linux", "amd64")
	if err := os.WriteFile(path, bytes.Repeat([]byte{'x'}, len(hubProgram)), 0600); err != nil {
		t.Fatal(err)
	}
	if w := hubRequest(h, other.Leaf, "GET", hubDownload, ""); w.Code != 503 || w.Body.Len() != 0 {
		t.Fatal("served a substituted package")
	}
	if Open(state, cfg).View().Ready {
		t.Fatal("catalog admitted a signed manifest with altered binary")
	}
}

func TestHubFailedBuildAndInputGuards(t *testing.T) {
	state, _ := hubCatalog(t)
	cfg, err := control.Open("", nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	cert := hubClient(t, cfg, "host", "linux")
	h := Open(state, cfg)
	r := Report{Platform: "linux", Arch: "amd64", Version: hubVersion, Status: "current"}
	if v, ok := Open(t.TempDir(), cfg).check("host", cert.Leaf.Raw, r); !ok || v.Release != nil || v.Publisher != nil {
		t.Fatal("missing catalog must permit reports only")
	}
	raw, _ := json.Marshal(r)
	valid := string(raw)
	const endpoint = "/v1/updates/check"
	for _, tc := range []struct {
		path, method, body string
		want               int
	}{
		{endpoint, "GET", "", 405},
		{endpoint, "POST", strings.Repeat("x", 2049), 413},
		{endpoint, "POST", strings.Replace(valid, `"build":0`, `"build":1,"build":0`, 1), 400},
		{endpoint, "POST", strings.Replace(valid, `"build":0,`, "", 1), 400},
		{endpoint, "POST", strings.Replace(valid, `"build":0`, `"build":null`, 1), 400},
		{endpoint, "POST", strings.Replace(valid, `"build":0`, `"build":-1`, 1), 400},
		{endpoint, "POST", strings.Replace(valid, `"build":0`, `"build":0,"name":"other"`, 1), 400},
		{endpoint, "POST", strings.Replace(valid, `"current"`, `"installing"`, 1), 400},
		{endpoint, "POST", strings.Replace(valid, `"linux"`, `"windows"`, 1), 403},
		{hubDownload + "&build=122", "GET", "", 400},
		{hubDownload + "&path=/private", "GET", "", 400},
		{"/v1/updates/key.pem", "GET", "", 404},
	} {
		if w := hubRequest(h, cert.Leaf, tc.method, tc.path, tc.body); w.Code != tc.want {
			t.Errorf("%s %s: %d want %d", tc.method, tc.path, w.Code, tc.want)
		}
	}
	if h.View().Clients[0].Status != "unknown" {
		t.Fatal("invalid input changed status")
	}
	for _, status := range []string{"failed", "rollback"} {
		h := Open(state, cfg)
		r.Status, r.Attempt = status, 123
		h.check("host", cert.Leaf.Raw, r)
		r.Status, r.Attempt = "current", 0
		h.check("host", cert.Leaf.Raw, r)
		if h.View().Clients[0].Status != status || h.Change(Change{"approve", "host", 123}) == nil {
			t.Fatal("failed build can be retried", status)
		}
		r.Status, r.Attempt = status, 122
		h = Open(state, cfg)
		h.check("host", cert.Leaf.Raw, r)
		if h.Change(Change{"approve", "host", 123}) != nil {
			t.Fatal("higher build blocked", status)
		}
		if offer, _ := h.check("host", cert.Leaf.Raw, r); offer.Release == nil {
			t.Fatal("higher build was not offered", status)
		}
	}
	r.Status, r.Attempt, r.Build = "current", 0, 124
	h.check("host", cert.Leaf.Raw, r)
	if h.Change(Change{"approve", "host", 123}) == nil {
		t.Fatal("approved downgrade")
	}
}
