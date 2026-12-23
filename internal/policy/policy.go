// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Package policy evaluates normalized events against explicit per-host grants.
package policy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"feuerwache.local/monitor/internal/event"
)

type Host struct {
	Detection   string `json:"detection,omitempty"`
	Critical    bool   `json:"critical,omitempty"`
	Sensitivity string `json:"sensitivity,omitempty"`
	// Instance separates managed targets that reuse the same display name.
	Instance     int        `json:"-"`
	Name         string     `json:"name"`
	Platform     string     `json:"platform"`
	Collectors   []string   `json:"collectors,omitempty"`
	Applications []string   `json:"applications,omitempty"`
	Identities   []Identity `json:"identities,omitempty"`
	Allow        []Grant    `json:"allow"`
}

type Grant struct {
	ClientID  string         `json:"client_id,omitempty"`
	Service   string         `json:"service"`
	User      string         `json:"user"`
	Action    string         `json:"action,omitempty"`
	Scope     string         `json:"scope,omitempty"`
	Principal string         `json:"principal,omitempty"`
	Sources   []netip.Prefix `json:"sources,omitempty"`
}

type Hosts map[string]Host

func (hosts Hosts) Host(name string) (Host, bool) { h, ok := hosts[name]; return h, ok }

var alias = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
var eventID = regexp.MustCompile(`^[a-zA-Z0-9._:-]{1,128}$`)
var scope = regexp.MustCompile(`^[a-zA-Z0-9._:@-]{1,128}$`)
var label = regexp.MustCompile(`^[a-z][a-z0-9._-]{0,62}$`)

func (h Host) Adaptive() bool { return h.Detection == "adaptive" }

func (h Host) Inputs() []string {
	if len(h.Collectors) == 0 {
		return []string{"native"}
	}
	return h.Collectors
}

// ValidCollectors checks the same per-platform source list during pairing
// and when loading the site's policy.
func (h Host) ValidCollectors() bool {
	for i, c := range h.Collectors {
		if slices.Contains(h.Collectors[:i], c) || !(event.IsWeb(c) || c == "native" || c == "json" || c == "keycloak" || c == "mqtt" || c == "docker" || c == "kubernetes" || (c == "fail2ban" && h.Platform == "linux") || (c == "ipban" && h.Platform == "windows")) {
			return false
		}
	}
	return true
}

func (h Host) Native() []string {
	switch h.Platform {
	case "linux":
		return []string{"ssh"}
	case "windows":
		return []string{"rdp", "network", "interactive"}
	}
	return nil
}

func (h Host) Services() []string {
	var names []string
	for _, c := range h.Inputs() {
		switch c {
		case "native":
			names = append(names, h.Native()...)
		case "json":
			names = append(names, h.Applications...)
		default:
			names = append(names, c)
		}
	}
	return names
}

func (h Host) Accepts(source string, e event.Record) bool {
	if event.IsWeb(source) || event.IsWeb(e.Service) {
		return source == e.Service && slices.Contains(h.Inputs(), source) && e.ValidWeb()
	}
	if e.Count != 0 {
		return false
	}
	if e.Device != "" && (!event.ValidDevice(e.Device) || !(source == "json" || source == "native" && h.Platform == "windows")) {
		return false
	}
	if !slices.Contains(h.Inputs(), source) || source != "mqtt" && (e.ClientID != "" || e.Observed) {
		return false
	}
	if source == "native" && h.Platform == "linux" && e.Service == "ssh" {
		return e.ValidSSH()
	}
	if e.HasSSHMetadata() {
		return false
	}
	switch source {
	case "native":
		return slices.Contains(h.Native(), e.Service) && (e.Action == "" || e.Action == "login") && e.Scope == ""
	case "fail2ban", "ipban":
		return e.Service == source && e.Success && e.User == "" && e.IP != "" && (e.Action == "ban" || e.Action == "unban")
	case "docker":
		return e.Service == source && e.Success && e.User == "" && e.IP == "" && event.ValidDocker(e.Action, e.Scope)
	case "kubernetes":
		return e.Service == source && event.ValidKubernetes(e.Action, e.Scope)
	case "mqtt":
		return e.Service == "mqtt" && event.ValidMQTT(e.Action, e.Scope, e.ClientID) && (!e.Observed || e.Action == "publish" && !e.Success)
	case "keycloak":
		return e.Service == "keycloak" && label.MatchString(e.Action)
	case "json":
		return slices.Contains(h.Applications, e.Service) && label.MatchString(e.Action)
	}
	return false
}

func validUser(user string) bool {
	return len(user) <= 512 && utf8.ValidString(user) && strings.IndexFunc(user, unicode.IsControl) == -1
}

// Reject ambiguous keys before encoding/json can merge or override grants.
func checkKeys(d *json.Decoder) error {
	token, err := d.Token()
	if err != nil {
		return err
	}
	if token != json.Delim('{') && token != json.Delim('[') {
		return nil
	}
	seen := make(map[string]bool)
	for d.More() {
		if token == json.Delim('{') {
			k, err := d.Token()
			if err != nil {
				return err
			}
			name, ok := k.(string)
			if !ok || name != strings.ToLower(name) || seen[name] {
				return errors.New("doppeltes oder uneindeutiges Feld in den Freigaben")
			}
			seen[name] = true
		}
		if err := checkKeys(d); err != nil {
			return err
		}
	}
	_, err = d.Token()
	return err
}

func Read(r io.Reader) (Hosts, error) {
	var config struct {
		Hosts []Host `json:"hosts"`
	}
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	if err := DecodeJSON(raw, &config); err != nil {
		return nil, fmt.Errorf("Freigaben lesen: %w", err)
	}
	if len(config.Hosts) == 0 {
		return nil, errors.New("mindestens ein Host erwartet")
	}
	hosts := make(Hosts)
	for _, h := range config.Hosts {
		if !slices.Contains([]string{"", "manual", "adaptive"}, h.Detection) || !slices.Contains([]string{"", "low", "normal", "high"}, h.Sensitivity) {
			return nil, fmt.Errorf("%s: Erkennungsmodus oder Empfindlichkeit prüfen", h.Name)
		}
		if h.Adaptive() && h.Allow == nil {
			h.Allow = []Grant{}
		}
		if !alias.MatchString(h.Name) || hosts[h.Name].Name != "" || len(h.Native()) == 0 || h.Allow == nil {
			return nil, fmt.Errorf("Host %q prüfen (eindeutiger Alias, platform und allow erforderlich)", h.Name)
		}
		if !h.ValidCollectors() {
			return nil, fmt.Errorf("%s: unbekannte oder doppelte Quelle", h.Name)
		}
		if slices.Contains(h.Collectors, "json") != (len(h.Applications) > 0) {
			return nil, fmt.Errorf("%s: JSON-Quelle und Anwendungen zusammen angeben", h.Name)
		}
		for i, s := range h.Applications {
			if !label.MatchString(s) || event.IsWeb(s) || slices.Contains(h.Applications[:i], s) || slices.Contains([]string{"ssh", "network", "rdp", "interactive", "ipban", "fail2ban", "keycloak", "mqtt", "docker", "kubernetes"}, s) {
				return nil, fmt.Errorf("%s: ungültiger Anwendungsname", h.Name)
			}
		}
		for i, g := range h.Allow {
			if !h.validGrant(g) {
				return nil, fmt.Errorf("%s: Konto, Aktion, Dienst und Quellnetze der Freigabe %d prüfen", h.Name, i+1)
			}
			for _, p := range g.Sources {
				if !p.IsValid() || p.Addr().Is4In6() || p != p.Masked() {
					return nil, fmt.Errorf("%s: ungültiges oder nicht ausgerichtetes Quellnetz in Freigabe %d", h.Name, i+1)
				}
			}
		}
		if err := h.validateIdentities(); err != nil {
			return nil, fmt.Errorf("%s: %w", h.Name, err)
		}
		hosts[h.Name] = h
	}
	return hosts, nil
}

func (h Host) validGrant(g Grant) bool {
	if !slices.Contains(h.Services(), g.Service) || g.Principal != "" && !alias.MatchString(g.Principal) || g.Service != "mqtt" && g.ClientID != "" {
		return false
	}
	if g.Service == "docker" {
		return g.User == "" && g.Principal == "" && len(g.Sources) == 0 && event.ValidDocker(g.Action, g.Scope)
	}
	if !validUser(g.User) || strings.TrimSpace(g.User) == "" {
		return false
	}
	switch g.Service {
	case "fail2ban", "ipban", "nginx", "apache":
		return false
	case "mqtt":
		return event.ValidMQTT(g.Action, g.Scope, g.ClientID)
	case "kubernetes":
		return event.ValidKubernetes(g.Action, g.Scope)
	}
	if slices.Contains(h.Native(), g.Service) {
		return g.Action == "" && g.Scope == "" && (g.Service == "interactive") == (len(g.Sources) == 0)
	}
	return label.MatchString(g.Action) && (g.Scope == "" || scope.MatchString(g.Scope))
}

type Result string

const (
	WebObservation  Result = "web_observation"
	ContainerReview Result = "container_review"
	ObservedAllowed Result = "observed_allowed"
	ObservedDenied  Result = "observed_unverified"
	MissingClient   Result = "client_unknown"
	Failed          Result = "failed"
	Allowed         Result = "allowed"
	UnknownAccount  Result = "account_not_allowed"
	ServiceDenied   Result = "service_not_allowed"
	ActionDenied    Result = "action_not_allowed"
	MissingAccount  Result = "account_unknown"
	MissingIP       Result = "source_unknown"
	OutsideNetwork  Result = "source_not_allowed"
	Block           Result = "ban"
	Release         Result = "unban"
)

func (r Result) IsIncident() bool {
	return r != WebObservation && r != ObservedAllowed && r != Failed && r != Allowed && r != Block && r != Release
}
func (r Result) Text() string {
	switch r {
	case WebObservation:
		return "Webserver-Beobachtung"
	case ContainerReview:
		return "Docker-Aktion ohne Freigabe, ausführendes Konto unbekannt"
	case ObservedAllowed:
		return "MQTT-Publish beobachtet, Freigabe vorhanden"
	case ObservedDenied:
		return "MQTT-Publish ohne passende Freigabe beobachtet, Ausgang unbestätigt"
	case MissingClient:
		return "MQTT-Client-ID fehlt, Freigabe nicht prüfbar"
	case UnknownAccount:
		return "Konto nicht freigegeben"
	case ServiceDenied:
		return "Dienst für dieses Konto nicht freigegeben"
	case ActionDenied:
		return "Aktion für dieses Konto nicht freigegeben"
	case MissingAccount:
		return "Konto fehlt, Freigabe nicht prüfbar"
	case MissingIP:
		return "Quelladresse fehlt, Freigabe nicht prüfbar"
	case OutsideNetwork:
		return "Quelle außerhalb der freigegebenen Netze"
	case Block:
		return "IP-Sperre gemeldet"
	case Release:
		return "Aufhebung der IP-Sperre gemeldet"
	case Allowed:
		return "Freigabe vorhanden"
	default:
		return "Vorgang fehlgeschlagen"
	}
}

func (h Host) matches(g Grant, e event.Record) bool {
	return h.sameUser(e.Service, g.User, e.User)
}

// Principal links identities across hosts only when explicitly mapped by an administrator.
func (h Host) Principal(e event.Record) string {
	if e.User == "" {
		return ""
	}
	if h.Adaptive() {
		for _, id := range h.Identities {
			if id.Service == e.Service && id.ClientID == e.ClientID && id.Scope == identityScope(e.Service, e.Scope) && h.sameUser(e.Service, id.User, e.User) {
				return id.Principal
			}
		}
	}
	// A login grant may name the same actor who later assigns a role.
	// Resolve one unambiguous mapping across actions, while keeping realms
	// and clients separate. This does not broaden the grant itself.
	mapped := ""
	for _, g := range h.Allow {
		if g.Principal == "" || g.Service != e.Service || !h.matches(g, e) || g.ClientID != "" && g.ClientID != e.ClientID {
			continue
		}
		if !h.Adaptive() {
			if g.Scope == e.Scope && (g.Action == "" || g.Action == e.Action) {
				return g.Principal
			}
			continue
		}
		if identityScope(g.Service, g.Scope) != identityScope(e.Service, e.Scope) {
			continue
		}
		if mapped != "" && g.Principal != mapped {
			mapped = ""
			break
		}
		mapped = g.Principal
	}
	if mapped != "" {
		return mapped
	}
	scope := e.Scope
	switch e.Service {
	case "mqtt":
		scope = e.ClientID
	case "kubernetes":
		scope = ""
	}
	user := e.User
	if h.Adaptive() && h.Platform == "windows" && slices.Contains(h.Native(), e.Service) {
		user = strings.ToLower(user)
	}
	return h.Name + "\x00" + e.Service + "\x00" + scope + "\x00" + user
}

func (h Host) Evaluate(e event.Record) (Result, error) {
	result, err := h.evaluate(e)
	if !e.Observed || err != nil {
		return result, err
	}
	if result == Allowed {
		return ObservedAllowed, nil
	}
	return ObservedDenied, nil
}
func (h Host) evaluate(e event.Record) (Result, error) {
	if !eventID.MatchString(e.ID) || e.Time.IsZero() || !validUser(e.User) || (e.Service != "mqtt" && e.Service != "kubernetes" && e.Service != "docker" && e.Scope != "" && !scope.MatchString(e.Scope)) || !slices.ContainsFunc(h.Inputs(), func(source string) bool { return h.Accepts(source, e) }) {
		return "", errors.New("ungültiges Ereignis")
	}
	var ip netip.Addr
	if e.IP != "" {
		var err error
		ip, err = netip.ParseAddr(e.IP)
		if err != nil || ip.Zone() != "" {
			return "", errors.New("ungültige Quelladresse")
		}
		ip = ip.Unmap()
	}
	if event.IsWeb(e.Service) {
		return WebObservation, nil
	}
	if e.Service == "fail2ban" || e.Service == "ipban" {
		if !ip.IsValid() || ip.IsUnspecified() {
			return "", errors.New("IP fehlt")
		}
		return Result(e.Action), nil
	}
	if e.Service == "ssh" && (e.Action == "ssh_session" || e.Action == "ssh_closed") {
		return Allowed, nil
	}
	if e.Service == "docker" {
		for _, g := range h.Allow {
			if g.Service == "docker" && g.Scope == e.Scope && g.Action == e.Action {
				return Allowed, nil
			}
		}
		return ContainerReview, nil
	}
	if !e.Success && !e.Observed {
		return Failed, nil
	}
	if e.User == "" {
		return MissingAccount, nil
	}
	reason := UnknownAccount
	missingClient := false
	for _, g := range h.Allow {
		if !h.matches(g, e) {
			continue
		}
		if reason == UnknownAccount {
			reason = ServiceDenied
		}
		if g.Service != e.Service {
			continue
		}
		if g.Scope != e.Scope || (g.Action != "" && g.Action != e.Action) {
			if reason == ServiceDenied {
				reason = ActionDenied
			}
			continue
		}
		if g.ClientID != "" && e.ClientID != "" && e.ClientID != g.ClientID {
			if reason == ServiceDenied {
				reason = ActionDenied
			}
			continue
		}
		if len(g.Sources) > 0 {
			if !ip.IsValid() || ip.IsUnspecified() {
				reason = MissingIP
				continue
			}
			if !slices.ContainsFunc(g.Sources, func(network netip.Prefix) bool { return network.Contains(ip) }) {
				reason = OutsideNetwork
				continue
			}
		}
		if g.ClientID != "" && e.ClientID == "" {
			missingClient = true
			continue
		}
		return Allowed, nil
	}
	if missingClient {
		return MissingClient, nil
	}
	return reason, nil
}

// DecodeJSON also checks nested grant objects for repeated or ambiguous keys.
func DecodeJSON(raw []byte, dst any) error {
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return errors.New("ungültiges JSON")
	}
	if err := checkKeys(json.NewDecoder(bytes.NewReader(raw))); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(dst)
}
