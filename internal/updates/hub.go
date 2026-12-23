// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package updates

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/policy"
)

// Hub keeps the startup catalog immutable. Approvals are local to this process
// and to one enrolled leaf. They never survive a restart or certificate change.
type Hub struct {
	cfg       *control.Control
	dir       string
	publisher []byte
	releases  map[string]*Release
	mu        sync.Mutex
	clients   map[string]*clientState
}

type clientState struct {
	Report
	cert     []byte
	lastSeen time.Time
	approved int64
	fetched  bool
	// A delayed report of an old version must not re-enable a build that
	// has been installed, attempted or rolled back on this client.
	floor int64
}

type View struct {
	Ready   bool         `json:"ready"`
	Clients []ClientView `json:"clients"`
}

type ClientView struct {
	Name           string    `json:"name"`
	Platform       string    `json:"platform"`
	Arch           string    `json:"arch,omitempty"`
	Version        string    `json:"version,omitempty"`
	Build          int64     `json:"build,omitempty"`
	Available      string    `json:"available,omitempty"`
	AvailableBuild int64     `json:"available_build,omitempty"`
	Status         string    `json:"status"`
	LastSeen       time.Time `json:"last_seen,omitzero"`
}

type Change struct {
	Operation string `json:"operation"`
	Name      string `json:"name"`
	Build     int64  `json:"build"`
}

func Open(state string, cfg *control.Control) *Hub {
	h := &Hub{cfg: cfg, dir: filepath.Join(state, "updates"), releases: make(map[string]*Release), clients: make(map[string]*clientState)}
	if state == "" || cfg.View().Demo {
		return h
	}
	info, err := os.Lstat(h.dir)
	if err != nil || !info.IsDir() {
		return h
	}
	pub, err := ReadPublisher(h.dir)
	if err != nil {
		return h
	}
	h.publisher = pub
	for _, target := range [][2]string{{"linux", "amd64"}, {"linux", "arm64"}, {"windows", "amd64"}} {
		platform, arch := target[0], target[1]
		r, err := LoadRelease(h.dir, platform, arch, pub)
		if err == nil && VerifyBinary(BinaryPath(h.dir, platform, arch), r) == nil {
			h.releases[platform+"/"+arch] = &r
		}
	}
	return h
}

func (h *Hub) release(c *clientState) *Release {
	return h.releases[c.Platform+"/"+c.Arch]
}

func (c *clientState) status(r *Release) string {
	switch {
	case c.Status == "installing":
		return "installing"
	case c.approved != 0:
		return "pending"
	case r != nil && r.Build > c.floor && CanUpgrade(c.Version, r.Version):
		return "available"
	case c.Status == "rollback" || c.Status == "failed":
		return c.Status
	case r == nil:
		return "unavailable"
	default:
		return "current"
	}
}

// A site CA can also authenticate static clients. Only explicitly enrolled,
// managed collectors are allowed to receive executable packages.
func (h *Hub) enrolled(name string, der []byte) (string, bool) {
	host, ok := h.cfg.Collector(name, der)
	if !ok || !slices.ContainsFunc(h.cfg.Certificates(), func(pin []byte) bool { return bytes.Equal(pin, der) }) {
		return "", false
	}
	return host.Platform, true
}

// The caller holds h.mu. Prune withdrawn clients even when no browser is open.
func (h *Hub) prune() {
	for name, c := range h.clients {
		if host, ok := h.cfg.Collector(name, c.cert); !ok || host.Platform != c.Platform {
			delete(h.clients, name)
		}
	}
}

func (h *Hub) View() View {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.prune()
	v := View{Ready: len(h.releases) > 0, Clients: []ClientView{}}
	for _, s := range h.cfg.Servers() {
		if !s.Managed || s.Method != "collector" || !s.Enrolled {
			continue
		}
		item := ClientView{Name: s.Name, Platform: s.Platform, Status: "unknown"}
		if c := h.clients[s.Name]; c != nil {
			r := h.release(c)
			item.Arch, item.Version, item.Build, item.LastSeen = c.Arch, c.Version, c.Build, c.lastSeen
			item.Status = c.status(r)
			if r != nil {
				item.Available, item.AvailableBuild = r.Version, r.Build
			}
		}
		v.Clients = append(v.Clients, item)
	}
	return v
}

func (h *Hub) Change(change Change) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.prune()
	c := h.clients[change.Name]
	if c == nil || change.Build <= 0 {
		return errors.New("Keine aktuelle Versionsmeldung dieses Clients")
	}
	r := h.release(c)
	if r == nil || r.Build != change.Build {
		return errors.New("Das ausgewählte Update ist nicht verfügbar")
	}
	switch change.Operation {
	case "approve":
		if c.status(r) != "available" {
			return errors.New("Nur einen neueren, noch nicht versuchten Build freigeben")
		}
		c.approved = r.Build
		c.fetched = false
	case "cancel":
		if c.approved != r.Build {
			return errors.New("Die Freigabe ist nicht mehr offen")
		}
		c.approved = 0
		c.fetched = false
	default:
		return errors.New("Ungültige Updateaktion")
	}
	return nil
}

func validReport(r Report) bool {
	if !ValidTarget(r.Platform, r.Arch) || !ValidVersion(r.Version) || r.Build < 0 || r.Build > 253402300799 || r.Attempt > 253402300799 {
		return false
	}
	switch r.Status {
	case "current":
		return r.Attempt == 0
	case "failed":
		return r.Attempt == 0 || r.Attempt > r.Build
	case "rollback", "installing":
		return r.Attempt > r.Build
	}
	return false
}

func (h *Hub) check(name string, der []byte, r Report) (Offer, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	platform, ok := h.enrolled(name, der)
	if !ok || platform != r.Platform {
		return Offer{}, false
	}
	offer := Offer{Publisher: h.publisher}
	c := h.clients[name]
	if c == nil || !bytes.Equal(der, c.cert) {
		h.prune()
		if r.Status == "installing" {
			return offer, true
		}
		c = &clientState{cert: bytes.Clone(der)}
		h.clients[name] = c
	}
	if c.Arch != r.Arch || c.Build != r.Build || c.Version != r.Version {
		c.approved, c.fetched = 0, false
	}
	if r.Status == "installing" {
		// The client rechecks approval after verifying its download. A cancel
		// during transfer must stop the installation before the binary swap.
		if c.approved != r.Attempt || !c.fetched {
			return offer, true
		}
		offer.Release = h.release(c)
		c.approved, c.fetched = 0, false
	}
	if r.Status == "failed" && r.Attempt == 0 {
		r.Attempt = c.approved
	}
	c.floor = max(c.floor, r.Build, r.Attempt)
	if c.approved <= c.floor {
		c.approved, c.fetched = 0, false
	}
	if r.Status == "current" && r.Build < c.floor {
		r.Status = "failed"
		if c.Status == "rollback" {
			r.Status = "rollback"
		}
	}
	c.Report, c.lastSeen = r, time.Now().UTC()
	if c.approved != 0 {
		offer.Release = h.release(c)
	}
	return offer, true
}

func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 || len(r.TLS.VerifiedChains[0]) == 0 || h.cfg.View().Demo {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	leaf := r.TLS.VerifiedChains[0][0]
	if leaf == nil || time.Now().Before(leaf.NotBefore) || !time.Now().Before(leaf.NotAfter) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	name, der := leaf.Subject.CommonName, leaf.Raw
	switch r.URL.Path {
	case "/v1/updates/check":
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.URL.RawQuery != "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" || len(r.Header.Values("Content-Type")) != 1 {
			w.WriteHeader(http.StatusUnsupportedMediaType)
			return
		}
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2048))
		if err != nil {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		var report Report
		var required struct {
			Build *int64 `json:"build"`
		}
		if policy.DecodeJSON(b, &report) != nil || !validReport(report) || json.Unmarshal(b, &required) != nil || required.Build == nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		offer, ok := h.check(name, der, report)
		if !ok {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(offer)
	case "/v1/updates/package":
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		build, err := strconv.ParseInt(r.URL.Query().Get("build"), 10, 64)
		if err != nil || build <= 0 || r.URL.RawQuery != "build="+strconv.FormatInt(build, 10) || r.ContentLength != 0 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		h.download(w, name, der, build)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (h *Hub) authorized(name string, der []byte, build int64) *Release {
	c := h.clients[name]
	if c == nil || !bytes.Equal(c.cert, der) || c.approved != build {
		return nil
	}
	if platform, ok := h.enrolled(name, der); !ok || c.Platform != platform {
		return nil
	}
	return h.release(c)
}

// Hash the opened file before serving it. Files may have been replaced since
// startup. No package is buffered in memory and no URL selects a local path.
func (h *Hub) download(w http.ResponseWriter, name string, der []byte, build int64) {
	h.mu.Lock()
	r := h.authorized(name, der, build)
	h.mu.Unlock()
	if r == nil {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	path := BinaryPath(h.dir, r.Platform, r.Arch)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != r.Size {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	defer f.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(f, r.Size+1))
	if err != nil || n != r.Size || hex.EncodeToString(hash.Sum(nil)) != r.SHA256 {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	h.mu.Lock()
	ok := h.authorized(name, der, build) == r
	if ok {
		h.clients[name].fetched = true
	}
	h.mu.Unlock()
	if !ok {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	// Match the native updater's download budget without extending the
	// deadlines of ordinary collector requests on this listener.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(2 * time.Minute))
	w.Header().Set("Content-Type", "application/octet-stream")
	// Slow WAN links can take longer than the ordinary event response timeout.
	http.NewResponseController(w).SetWriteDeadline(time.Now().Add(2 * time.Minute))
	w.Header().Set("Content-Length", strconv.FormatInt(r.Size, 10))
	_, _ = io.Copy(w, io.NewSectionReader(f, 0, r.Size))
}
