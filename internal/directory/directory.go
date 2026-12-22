// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Package directory loads account status independently of incoming events.
// An account's presence or enabled flag is never an access grant.
package directory

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"feuerwache.local/monitor/internal/policy"
)

const (
	refreshInterval = 5 * time.Minute
	maxAge          = 15 * time.Minute
	maxAccounts     = 25000
	pageSize        = 250
)

var (
	alias       = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	serviceName = regexp.MustCompile(`^[a-z][a-z0-9._-]{0,62}$`)
	scopeName   = regexp.MustCompile(`^[a-zA-Z0-9._:@-]{1,128}$`)
	envName     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	errData     = errors.New("unvollständige, veraltete oder mehrdeutige Kontodaten")
)

type Directory struct {
	log     *slog.Logger
	sources []*source
}

type config struct {
	Name     string          `json:"name"`
	Hosts    []string        `json:"hosts"`
	Services []string        `json:"services"`
	Scope    string          `json:"scope"`
	CAFile   string          `json:"ca_file"`
	Snapshot string          `json:"snapshot"`
	LDAP     *ldapConfig     `json:"ldap"`
	Keycloak *keycloakConfig `json:"keycloak"`
}

type account struct {
	User      string `json:"user"`
	Status    string `json:"status"`
	Principal string `json:"principal"`
}

type source struct {
	config
	tlsConfig *tls.Config
	mu        sync.RWMutex
	until     time.Time
	users     map[string]account
}

// Open checks local configuration only. Run populates the in-memory cache.
func Open(path string, log *slog.Logger) (*Directory, error) {
	if path == "" {
		return nil, nil
	}
	var cfg struct {
		Sources []config `json:"sources"`
	}
	if readJSON(path, 1<<20, &cfg) != nil || len(cfg.Sources) == 0 || len(cfg.Sources) > 64 {
		return nil, errors.New("Kontoverzeichnisse prüfen (1 bis 64 Quellen erwartet)")
	}
	if log == nil {
		log = slog.Default()
	}
	d := &Directory{log: log}
	names := map[string]bool{}
	for i, c := range cfg.Sources {
		s := &source{config: c, tlsConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
		if names[c.Name] || !s.prepare(filepath.Dir(path)) {
			return nil, fmt.Errorf("Kontoverzeichnis %d prüfen (Quelle, Zuordnung, CA und Zugangsdaten)", i+1)
		}
		names[c.Name] = true
		d.sources = append(d.sources, s)
	}
	return d, nil
}

func (s *source) prepare(dir string) bool {
	if !alias.MatchString(s.Name) || len(s.Hosts) == 0 || len(s.Services) == 0 ||
		(s.Scope != "" && !scopeName.MatchString(s.Scope)) {
		return false
	}
	for i, h := range s.Hosts {
		if !alias.MatchString(h) || slices.Contains(s.Hosts[:i], h) {
			return false
		}
	}
	for i, svc := range s.Services {
		if !serviceName.MatchString(svc) || slices.Contains(s.Services[:i], svc) || windows(svc) != windows(s.Services[0]) ||
			svc == "docker" || svc == "fail2ban" || svc == "ipban" || (svc == "keycloak" && s.Scope == "") ||
			(s.Scope != "" && (windows(svc) || svc == "ssh" || svc == "mqtt" || svc == "kubernetes")) {
			return false
		}
	}
	resolve := func(path string) string {
		if filepath.IsAbs(path) {
			return path
		}
		return filepath.Join(dir, path)
	}
	if s.Snapshot != "" {
		s.Snapshot = resolve(s.Snapshot)
		return s.LDAP == nil && s.Keycloak == nil && s.CAFile == ""
	}
	if (s.LDAP == nil) == (s.Keycloak == nil) {
		return false
	}
	if s.CAFile != "" {
		data, err := readFile(resolve(s.CAFile), 1<<20)
		s.tlsConfig.RootCAs = x509.NewCertPool()
		if err != nil || !s.tlsConfig.RootCAs.AppendCertsFromPEM(data) {
			return false
		}
	}
	if s.Keycloak != nil {
		return len(s.Services) == 1 && s.Services[0] == "keycloak" && s.Keycloak.valid()
	}
	return !slices.Contains(s.Services, "keycloak") && s.LDAP.valid(windows(s.Services[0]))
}

func windows(svc string) bool {
	return svc == "rdp" || svc == "network" || svc == "interactive"
}

func endpoint(raw, scheme string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == scheme && u.Hostname() != "" && u.User == nil &&
		!strings.ContainsAny(raw, "?#") && (scheme == "https" || u.Path == "" || u.Path == "/")
}

func (d *Directory) Run(ctx context.Context) {
	if d == nil {
		return
	}
	var wg sync.WaitGroup
	for _, s := range d.sources {
		wg.Go(func() {
			ticker := time.NewTicker(refreshInterval)
			defer ticker.Stop()
			for ctx.Err() == nil {
				s.refresh(ctx, d.log)
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		})
	}
	wg.Wait()
}

func (s *source) refresh(parent context.Context, log *slog.Logger) {
	ctx, cancel := context.WithTimeout(parent, 45*time.Second)
	defer cancel()
	until := time.Now().Add(maxAge)
	users := map[string]account{}
	add := func(a account) error {
		if len(users) >= maxAccounts || a.Status != "active" && a.Status != "disabled" ||
			len(a.User) > 512 || !utf8.ValidString(a.User) || strings.TrimSpace(a.User) == "" || strings.IndexFunc(a.User, unicode.IsControl) >= 0 {
			return errData
		}
		if windows(s.Services[0]) {
			a.User = strings.ToLower(a.User)
		}
		if _, ok := users[a.User]; ok {
			return errData
		}
		users[a.User] = a
		return nil
	}
	var err error
	switch {
	case s.LDAP != nil:
		err = s.loadLDAP(ctx, add)
	case s.Keycloak != nil:
		err = s.loadKeycloak(ctx, add)
	default:
		until, err = s.loadSnapshot(add)
	}
	if err != nil || ctx.Err() != nil {
		users = nil
		if parent.Err() == nil {
			// Network errors can include URLs, DNs and response bodies.
			log.Warn("Kontoverzeichnis nicht verfügbar, Kontostatus unbekannt", "directory", s.Name)
		}
	}
	s.mu.Lock()
	s.users, s.until = users, until
	s.mu.Unlock()
}

// Lookup never contacts a remote system. Unknown, stale and ambiguous matches
// have neither a status nor a principal.
func (d *Directory) Lookup(host, service, scope, user string) (status, principal string) {
	if d == nil || user == "" {
		return "", ""
	}
	if windows(service) {
		user = strings.ToLower(user)
	}
	// Topic and object paths are resources, not identity realms.
	if service == "kubernetes" || service == "mqtt" {
		scope = ""
	}
	now := time.Now()
	for _, s := range d.sources {
		if s.Scope != scope || !slices.Contains(s.Services, service) || !slices.Contains(s.Hosts, host) {
			continue
		}
		s.mu.RLock()
		a, ok := s.users[user]
		fresh := now.Before(s.until)
		s.mu.RUnlock()
		if ok && fresh {
			if status != "" {
				return "", ""
			}
			status, principal = a.Status, a.Principal
		}
	}
	return
}

func (s *source) loadSnapshot(add func(account) error) (time.Time, error) {
	var file struct {
		Generated time.Time `json:"generated_at"`
		Accounts  []account `json:"accounts"`
	}
	if readJSON(s.Snapshot, 16<<20, &file) != nil || file.Accounts == nil || file.Generated.After(time.Now()) || time.Since(file.Generated) >= maxAge {
		return time.Time{}, errData
	}
	for _, a := range file.Accounts {
		if a.Principal != "" {
			if !alias.MatchString(a.Principal) {
				return time.Time{}, errData
			}
			a.Principal = "directory/snapshot/" + a.Principal
		}
		if err := add(a); err != nil {
			return time.Time{}, err
		}
	}
	return file.Generated.Add(maxAge), nil
}

func readJSON(path string, limit int64, dst any) error {
	raw, err := readFile(path, limit)
	if err != nil {
		return err
	}
	return policy.DecodeJSON(raw, dst)
}

func readFile(path string, limit int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errData
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return nil, errData
	}
	return raw, nil
}
