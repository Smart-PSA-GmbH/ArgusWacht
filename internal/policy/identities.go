// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package policy

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"feuerwache.local/monitor/internal/event"
)

// Identity links a confirmed account to an actor for correlation only.
// Deliberately omit actions and networks. Evaluate consults only Allow.
type Identity struct {
	Service   string `json:"service"`
	User      string `json:"user"`
	Scope     string `json:"scope,omitempty"`
	ClientID  string `json:"client_id,omitempty"`
	Principal string `json:"principal"`
}

var ErrIdentity = errors.New("Kontozuordnung")

func (h Host) sameUser(service, a, b string) bool {
	return a == b || h.Platform == "windows" && slices.Contains(h.Native(), service) && strings.EqualFold(a, b)
}

func identityScope(service, scope string) string {
	// MQTT topics and Kubernetes resource paths do not identify a realm.
	if service == "mqtt" || service == "kubernetes" {
		return ""
	}
	return scope
}

func (h Host) validIdentity(id Identity) bool {
	if !slices.Contains(h.Services(), id.Service) || !alias.MatchString(id.Principal) ||
		!validUser(id.User) || strings.TrimSpace(id.User) == "" || id.Service != "mqtt" && id.ClientID != "" {
		return false
	}
	switch id.Service {
	case "docker", "fail2ban", "ipban", "nginx", "apache":
		return false
	case "mqtt":
		return strings.TrimSpace(id.ClientID) != "" && event.ValidMQTT("connect", id.Scope, id.ClientID)
	case "kubernetes":
		return id.Scope == "" && id.User != "system:anonymous"
	case "keycloak":
		return scope.MatchString(id.Scope)
	}
	return id.Scope == "" || !slices.Contains(h.Native(), id.Service) && scope.MatchString(id.Scope)
}

func (h Host) validateIdentities() error {
	if !h.Adaptive() {
		if len(h.Identities) > 0 {
			return fmt.Errorf("%w nur bei lokaler Verhaltensanalyse möglich", ErrIdentity)
		}
		return nil
	}
	// Legacy grants can also name an actor for all actions. An empty
	// client ID on an MQTT grant overlaps every client of that account.
	all := slices.Clone(h.Identities)
	for _, g := range h.Allow {
		if g.Principal != "" {
			all = append(all, Identity{g.Service, g.User, identityScope(g.Service, g.Scope), g.ClientID, g.Principal})
		}
	}
	for i, id := range all {
		explicit := i < len(h.Identities)
		if explicit && !h.validIdentity(id) {
			return fmt.Errorf("%w %d prüfen. Dienst, Konto und Kennung sowie bei Keycloak die Realm-ID und bei MQTT die Client-ID angeben", ErrIdentity, i+1)
		}
		for _, prev := range all[:i] {
			if prev.Service != id.Service || prev.Scope != id.Scope || !h.sameUser(id.Service, prev.User, id.User) ||
				prev.ClientID != "" && id.ClientID != "" && prev.ClientID != id.ClientID {
				continue
			}
			if prev.Principal != id.Principal {
				return fmt.Errorf("%w widersprüchlich. Kennungen desselben Kontos auch in den Freigaben prüfen", ErrIdentity)
			}
			if explicit {
				return fmt.Errorf("%w %d ist doppelt", ErrIdentity, i+1)
			}
		}
	}
	return nil
}
