// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package control

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"feuerwache.local/monitor/internal/identity"
	"feuerwache.local/monitor/internal/policy"
	"golang.org/x/crypto/ssh"
)

// Registration contains public connection settings only. Account is the
// reader identity, never an implicit grant for the monitored system.
type Registration struct {
	policy.Host
	SSHAuth     string `json:"ssh_auth,omitempty"`
	PublicSSH   bool   `json:"public_ssh,omitempty"`
	Method      string `json:"method"`
	Address     string `json:"address,omitempty"`
	Port        int    `json:"port,omitempty"`
	Account     string `json:"account,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

type managed struct {
	DisplayName  string         `json:"display_name,omitempty"`
	SourceStarts map[string]int `json:"source_starts,omitempty"`
	Generation   int            `json:"generation,omitempty"`
	Registration
	PasswordPending bool   `json:"password_pending,omitempty"`
	SealedPassword  []byte `json:"ssh_password_box,omitempty"`
	LoginRevision   int    `json:"login_revision,omitempty"`
	Seed            []byte `json:"ssh_seed,omitempty"`
	Certificate     []byte `json:"client_der,omitempty"`
}

type ServerView struct {
	Registration
	DisplayName     string                `json:"display_name,omitempty"`
	WatchedServices map[string]string     `json:"watched_services,omitempty"`
	DetectedSources map[string]string     `json:"detected_sources,omitempty"`
	SourceStatus    map[string]Connection `json:"source_status,omitempty"`
	RunningServices *RunningServices      `json:"running_services,omitempty"`
	Connection      *Connection           `json:"connection,omitempty"`
	Services        []string              `json:"services"`
	Managed         bool                  `json:"managed"`
	Enrolled        bool                  `json:"enrolled"`
	PasswordSet     bool                  `json:"password_set,omitempty"`
	PublicKey       string                `json:"public_key,omitempty"`
}

type Target struct {
	Public                                        bool `json:"-"`
	Generation                                    int  `json:"-"`
	Name, Platform, Address, Account, Fingerprint string
	Port                                          int
	Signer                                        ssh.Signer `json:"-"`
	Password                                      string     `json:"-"`
	LoginRevision                                 int        `json:"-"`
}

// Keep credentials out of diagnostic formatting as well as JSON.
func (t Target) String() string   { return "SSH-Ziel " + t.Name }
func (t Target) GoString() string { return t.String() }

var (
	dnsLabel       = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
	linuxAccount   = regexp.MustCompile(`^[a-z_][a-z0-9_.-]{0,63}$`)
	windowsAccount = regexp.MustCompile(`^([a-zA-Z0-9_.-]{1,63}\\[a-zA-Z0-9_.-]{1,64}|[a-zA-Z0-9_.-]{1,64}@[a-zA-Z0-9.-]{1,253})$`)
	displayName    = regexp.MustCompile(`^[\pL\p{Nd} ._()-]{1,64}$`)
)

func validAddress(s string) bool {
	if ip, err := netip.ParseAddr(s); err == nil {
		return ip.IsPrivate() && ip.Zone() == "" && !ip.Is4In6()
	}
	return len(s) > 0 && len(s) <= 253 && strings.Trim(s, "0123456789.") != "" && !strings.EqualFold(s, "localhost") && !slices.ContainsFunc(strings.Split(s, "."), func(part string) bool { return !dnsLabel.MatchString(part) })
}

func (r Registration) validate(demo bool) error {
	data, err := json.Marshal(map[string][]policy.Host{"hosts": {r.Host}})
	if err != nil {
		return errors.New("Netzangaben prüfen")
	}
	if _, err = policy.Read(bytes.NewReader(data)); err != nil {
		if errors.Is(err, policy.ErrIdentity) {
			return err
		}
		return errors.New("Alias, Plattform, Quellen, Konten und Freigaben prüfen. Für SSH, RDP und Netzwerk ist ein ausgerichtetes Quellnetz erforderlich.")
	}
	if r.Method == "collector" {
		if r.PublicSSH || r.Address != "" || r.Port != 0 || r.Account != "" || r.Fingerprint != "" || r.SSHAuth != "" {
			return errors.New("Sammler benötigen nur ein Zertifikat")
		}
		return nil
	}
	if r.Method != "ssh" || !slices.Contains(r.Inputs(), "native") || slices.Contains(r.Inputs(), "json") {
		return errors.New("Für den SSH-Direktzugriff Systemprotokolle und unterstützte Dienstquellen wählen")
	}
	if r.Port < 1 || r.Port > 65535 {
		return errors.New("SSH-Port zwischen 1 und 65535 eingeben")
	}
	if r.PublicSSH {
		if ip, err := netip.ParseAddr(r.Address); err == nil {
			if !PublicSSHAddress(ip) {
				return errors.New("Für ein öffentliches SSH-Ziel eine öffentliche IP-Adresse angeben")
			}
		} else if !strings.Contains(r.Address, ".") || !validAddress(r.Address) {
			return errors.New("Öffentliche IP oder vollständigen DNS-Namen ohne https:// eingeben")
		}
	} else if !validAddress(r.Address) {
		return errors.New("Lokalen DNS-Namen oder private IP und SSH-Port prüfen")
	}
	if r.Platform == "linux" && (!linuxAccount.MatchString(r.Account) || r.Account == "root") || r.Platform == "windows" && !windowsAccount.MatchString(r.Account) {
		return errors.New(`Linux-Dienstkonto oder Windows-Domänenkonto wie wache\svc_monitor angeben`)
	}
	if r.SSHAuth != "" && r.SSHAuth != "key" && (r.SSHAuth != "password" || r.Platform != "linux") {
		return errors.New("Passwortanmeldung ist nur für Linux-Dienstkonten verfügbar")
	}
	if (demo || r.SSHAuth == "password") && r.Fingerprint == "" {
		return nil
	}
	fp, ok := strings.CutPrefix(r.Fingerprint, "SHA256:")
	digest, err := base64.RawStdEncoding.Strict().DecodeString(fp)
	if !ok || err != nil || len(digest) != 32 || len(fp) != 43 {
		return errors.New("Geprüften SHA256-Fingerabdruck des Ed25519-Hostschlüssels angeben")
	}
	return nil
}

func (s managed) signer() ssh.Signer {
	key, err := ssh.NewSignerFromKey(ed25519.NewKeyFromSeed(s.Seed))
	if err != nil {
		panic(err)
	} // a validated Ed25519 seed always yields a supported signer
	return key
}

func (c *Control) validateServers(servers map[string]managed) (policy.Hosts, error) {
	hosts := maps.Clone(c.base)
	if hosts == nil {
		hosts = make(policy.Hosts)
	}
	// Reserve every ID, including those of hosts with an explicit display
	// name, so resetting a label or adding a new client is unambiguous.
	labels := make(map[string]bool)
	for name, s := range servers {
		if name != s.Name || hosts[name].Name != "" {
			return nil, errors.New("ungültiger oder bereits vergebener Servername")
		}
		if label := s.DisplayName; label != "" {
			if label != strings.Trim(label, " ") || !displayName.MatchString(label) || strings.Trim(label, " ._()-") == "" {
				return nil, errors.New("Anzeigename mit mindestens einem Buchstaben oder einer Ziffer und höchstens 64 Zeichen. Erlaubt sind außerdem Leerzeichen, Punkte, Bindestriche, Unterstriche und Klammern.")
			}
			key := strings.ToLower(label)
			if labels[key] || key != name && (c.base[key].Name != "" || servers[key].Name != "") {
				return nil, errors.New("Dieser Anzeigename oder diese Server-ID ist bereits vergeben")
			}
			labels[key] = true
		}
		if err := s.validate(c.demo); err != nil {
			return nil, err
		}
		if s.PasswordPending {
			// A draft imported from the demo has no usable credentials.
			if s.SSHAuth != "password" || s.Fingerprint != "" || s.LoginRevision != 0 || len(s.SealedPassword)+len(s.Certificate)+len(s.Seed) != 0 {
				return nil, errors.New("ungültiger Entwurf für den SSH-Zugang")
			}
		} else if s.SSHAuth == "password" {
			if len(s.Certificate) != 0 || len(s.Seed) != 0 || !c.demo && (len(s.SealedPassword) == 0 || s.LoginRevision < 1) {
				return nil, errors.New("ungültiger SSH-Passwortzugang")
			}
			if !c.demo {
				if err := c.initVault(false); err != nil {
					return nil, err
				}
				secret, err := c.unseal(s)
				clear(secret)
				if err != nil {
					return nil, err
				}
			}
		} else if len(s.SealedPassword) != 0 || s.LoginRevision != 0 {
			return nil, errors.New("unerwartetes Passwort für diesen Zugang")
		} else if s.Method == "ssh" {
			if len(s.Certificate) != 0 || len(s.Seed) != ed25519.SeedSize {
				return nil, errors.New("ungültiger SSH-Zugang")
			}
		} else {
			if len(s.Seed) != 0 {
				return nil, errors.New("ungültige Sammleridentität")
			}
			if len(s.Certificate) > 0 {
				cert, err := x509.ParseCertificate(s.Certificate)
				if err != nil || cert.Subject.CommonName != name || cert.IsCA || !slices.Equal(cert.ExtKeyUsage, []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}) {
					return nil, errors.New("ungültiges Sammlerzertifikat")
				}
			}
		}
		s.Host.Instance = s.Generation
		hosts[name] = s.Host
	}
	return hosts, nil
}

// Hosts returns a read-only snapshot. An update publishes a new map.
func (c *Control) Hosts() policy.Hosts {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.hosts
}
func (c *Control) Host(name string) (policy.Host, bool) {
	h, ok := c.Hosts()[name]
	return h, ok
}

// ServerIDInUse includes labels reserved for other hosts. Only the authenticated
// console should learn whether a proposed collector ID is available.
func (c *Control) ServerIDInUse(name string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if _, ok := c.hosts[name]; ok {
		return true
	}
	for _, s := range c.current.Servers {
		if s.DisplayName != "" && strings.ToLower(s.DisplayName) == name {
			return true
		}
	}
	return false
}

func (c *Control) Servers() []ServerView {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]ServerView, 0, len(c.hosts))
	for _, name := range slices.Sorted(maps.Keys(c.hosts)) {
		h := c.hosts[name]
		s, ok := c.current.Servers[name]
		v := ServerView{Registration: s.Registration, DisplayName: s.DisplayName, Managed: ok, Enrolled: len(s.Certificate) > 0, Services: h.Services()}
		if !ok {
			v.Registration = Registration{Host: policy.Host{Name: name, Platform: h.Platform, Detection: h.Detection, Critical: h.Critical, Sensitivity: h.Sensitivity, Applications: slices.Clone(h.Applications)}, Method: "collector"}
		}
		v.Collectors = h.Inputs()
		v.WatchedServices = maps.Clone(c.current.WatchedServices[name])
		v.RunningServices = c.serviceView(name)
		if v.RunningServices != nil {
			v.DetectedSources = detectedSources(h.Platform, v.RunningServices.Names)
		}
		v.SourceStatus = c.sourceView(name)
		if status, ok := c.connections[name]; ok {
			v.Connection = &status
		}
		if s.SSHAuth == "password" {
			v.PasswordSet = !c.demo && len(s.SealedPassword) > 0
		} else if s.Method == "ssh" && !c.demo {
			v.PublicKey = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(s.signer().PublicKey())))
		}
		out = append(out, v)
	}
	return out
}

func (c *Control) Certificates() [][]byte {
	c.mu.RLock()
	defer c.mu.RUnlock()
	var out [][]byte
	for _, s := range c.current.Servers {
		if len(s.Certificate) > 0 {
			out = append(out, s.Certificate)
		}
	}
	return out
}

func (c *Control) Collector(name string, der []byte) (policy.Host, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if s, ok := c.current.Servers[name]; ok {
		return c.hosts[name], s.Method == "collector" && len(der) > 0 && bytes.Equal(s.Certificate, der)
	}
	h, ok := c.base[name]
	return h, ok
}

func (c *Control) Targets() map[string]Target {
	c.mu.RLock()
	defer c.mu.RUnlock()
	result := make(map[string]Target)
	if !c.demo {
		for name, s := range c.current.Servers {
			if s.Method == "ssh" && c.inventoryActive(name) {
				if target, err := c.target(s); err == nil {
					result[name] = target
				}
			}
		}
	}
	return result
}

type ServerChange struct {
	WatchUnit  string `json:"watch_unit,omitempty"`
	WatchAlias string `json:"watch_alias,omitempty"`
	Source     string `json:"source,omitempty"`
	// Write-only. Never part of Registration, public views or JSON settings.
	Password  *string      `json:"password,omitempty"`
	Revision  int          `json:"revision"`
	Operation string       `json:"operation"`
	Server    Registration `json:"server"`
}

// Configure atomically persists the connection, grants and switches. A new
// or changed connection always requires a second, explicit activation.
func (c *Control) Configure(change ServerChange, serverCA []byte) ([]byte, error) {
	return c.configure(change, serverCA, nil)
}

// RenameServer changes only the console label. The stable ID is shared by
// credentials, policy, event history and running collectors.
func (c *Control) RenameServer(revision int, name, label string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	next := c.current
	if revision != next.Revision {
		return ErrConflict
	}
	s, ok := next.Servers[name]
	if !ok {
		return errors.New("Nur in der Zentrale verwaltete Server können umbenannt werden")
	}
	s.DisplayName = strings.Trim(label, " ")
	next.Servers = maps.Clone(next.Servers)
	next.Servers[name] = s
	next.Revision++
	return c.apply(next, true)
}

// PairCollector pins the client certificate approved in the pairing session.
// The certificate comes from TLS and is never read from a ServerChange.
func (c *Control) PairCollector(revision int, name string, der []byte) error {
	change := ServerChange{Revision: revision, Operation: "pair", Server: Registration{Host: policy.Host{Name: name}}}
	_, err := c.configure(change, nil, der)
	return err
}

// AcceptCollector commits a new registration and its approved TLS identity in
// a single revision. A client cannot replace a registration or supply grants.
func (c *Control) AcceptCollector(revision int, name, platform string, sources []string, der []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	next := c.current
	if revision != next.Revision {
		return ErrConflict
	}
	if _, exists := c.hosts[name]; c.demo || exists || !identity.ValidCollector(name, der) {
		return errors.New("Kopplung nur für neue Clients mit passendem Zertifikat möglich")
	}
	// JSON needs an administrator-defined list of application names. Never
	// substitute a native reader for an explicit JSON-only selection.
	inputs := slices.DeleteFunc(slices.Clone(sources), func(s string) bool { return s == "json" })
	if len(sources) == 0 {
		inputs = []string{"native"}
	} else if len(inputs) == 0 {
		return errors.New("Für reine JSON-Quellen zuerst einen Server mit Anwendungen einrichten")
	}
	next.Revision++
	next.Servers = maps.Clone(next.Servers)
	if next.Servers == nil {
		next.Servers = make(map[string]managed)
	}
	next.Servers[name] = managed{
		Generation: next.Revision, Certificate: bytes.Clone(der),
		Registration: Registration{Method: "collector", Host: policy.Host{
			Name: name, Platform: platform, Collectors: inputs, Allow: []policy.Grant{},
			Detection: "adaptive", Sensitivity: "normal",
		}},
	}
	next.Disabled = append(slices.Clone(next.Disabled), name)
	for _, kind := range inputs {
		if kind != "native" {
			next.Disabled = append(next.Disabled, name+"/"+kind)
		}
	}
	if err := c.apply(next, true); err != nil {
		return err
	}
	if slices.Contains(inputs, "native") {
		if c.previews == nil {
			c.previews = make(map[string]RunningServices)
		}
		c.previews[name] = RunningServices{}
	}
	return nil
}

func (c *Control) configure(change ServerChange, serverCA, pairedDER []byte) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	next := c.current
	if change.Revision != next.Revision {
		return nil, ErrConflict
	}
	r := change.Server
	if change.Password != nil && (r.SSHAuth != "password" || change.Operation != "create" && change.Operation != "update") {
		return nil, errors.New("Passwort nur bei Linux-Passwortanmeldung angeben")
	}
	name := r.Name
	if change.Operation == "watch_service" || change.Operation == "unwatch_service" {
		return nil, c.changeWatch(change)
	}
	if change.WatchUnit != "" || change.WatchAlias != "" {
		return nil, errors.New("Dienstauswahl nur für die Verfügbarkeitsüberwachung angeben")
	}
	old, exists := next.Servers[name]
	if _, fixed := c.base[name]; fixed {
		return nil, errors.New("Dieser Alias ist durch die Startkonfiguration belegt")
	}
	if (change.Operation == "create") == exists {
		return nil, errors.New("Server bereits vorhanden oder unbekannt")
	}
	next.Servers = maps.Clone(next.Servers)
	if next.Servers == nil {
		next.Servers = make(map[string]managed)
	}
	var bundle []byte
	switch change.Operation {
	case "probe_source", "enable_source":
		return nil, c.changeSource(change, old)
	case "create", "update":
		if err := r.validate(c.demo); err != nil {
			return nil, err
		}
		if exists && old.Platform != r.Platform {
			return nil, errors.New("Für eine andere Plattform einen neuen Alias verwenden")
		}
		if r.Method == "ssh" {
			for _, input := range r.Inputs() {
				if input != "native" && (old.Method != "ssh" || !slices.Contains(old.Inputs(), input)) {
					return nil, errors.New("Zusätzliche SSH-Quellen unter den erkannten Systemdiensten einschalten")
				}
			}
		}
		if r.SSHAuth == "password" && old.Method == "ssh" && old.Address == r.Address && old.Port == r.Port && old.PublicSSH == r.PublicSSH && r.Fingerprint == "" {
			r.Fingerprint = old.Fingerprint
		}
		s := managed{Registration: r, DisplayName: old.DisplayName, Generation: old.Generation}
		newTarget := !exists || old.Method != r.Method || old.Address != r.Address || old.Port != r.Port || old.PublicSSH != r.PublicSSH || old.Fingerprint != r.Fingerprint
		if newTarget || old.Adaptive() != r.Adaptive() {
			s.Generation = next.Revision + 1
		}
		if newTarget {
			next.removeWatches(name)
		}
		if r.SSHAuth == "password" {
			if !c.demo {
				if err := c.setPassword(&s, old, change.Password, next.Revision+1); err != nil {
					return nil, err
				}
			}
		} else if r.Method == "ssh" {
			s.Seed = old.Seed
			if len(s.Seed) == 0 || r.Fingerprint != old.Fingerprint || r.Account != old.Account || old.PublicSSH != r.PublicSSH {
				s.Seed = make([]byte, ed25519.SeedSize)
				if _, err := rand.Read(s.Seed); err != nil {
					return nil, errors.New("SSH-Schlüssel konnte nicht erstellt werden")
				}
			}
		} else {
			s.Certificate = old.Certificate
		}
		next.Servers[name] = s
	case "pin":
		if c.demo || old.PasswordPending || old.SSHAuth != "password" || old.Fingerprint != "" || r.Fingerprint == "" {
			return nil, errors.New("Bestätigung des SSH-Hostschlüssels ist für diesen Server nicht möglich")
		}
		if err := c.pin(&old, r.Fingerprint); err != nil {
			return nil, err
		}
		next.Servers[name] = old
	case "remove":
		delete(next.Servers, name)
		next.removeWatches(name)
	case "enroll", "pair":
		if c.demo || old.Method != "collector" {
			return nil, errors.New("Zertifikate sind nur für echte Sammler verfügbar")
		}
		if change.Operation == "pair" {
			if !identity.ValidCollector(name, pairedDER) {
				return nil, errors.New("Ungültiges Clientzertifikat für diese Kopplung")
			}
			old.Certificate = bytes.Clone(pairedDER)
		} else {
			var err error
			bundle, old.Certificate, err = identity.Enroll(serverCA, name)
			if err != nil {
				return nil, errors.New("Zertifikat konnte nicht ausgestellt werden")
			}
		}
		next.Servers[name] = old
	default:
		return nil, errors.New("Unbekannte Serveraktion")
	}
	next.Disabled = slices.DeleteFunc(slices.Clone(next.Disabled), func(k string) bool {
		return k == name || strings.HasPrefix(k, name+"/") && !slices.Contains(next.Servers[name].Services(), strings.TrimPrefix(k, name+"/"))
	})
	if change.Operation != "remove" {
		next.Disabled = append(next.Disabled, name)
	}
	if change.Operation == "update" && r.Method == "ssh" && (old.Fingerprint != r.Fingerprint || old.Account != r.Account || old.Address != r.Address || old.Port != r.Port || old.PublicSSH != r.PublicSSH) {
		for _, kind := range r.Inputs() {
			key := name + "/" + kind
			if kind != "native" && !slices.Contains(next.Disabled, key) {
				next.Disabled = append(next.Disabled, key)
			}
		}
	}
	next.Revision++
	if err := c.apply(next, true); err != nil {
		return nil, err
	}
	delete(c.connections, name)
	delete(c.sourceStatus, name)
	delete(c.running, name)
	delete(c.previews, name)
	return bundle, nil
}
