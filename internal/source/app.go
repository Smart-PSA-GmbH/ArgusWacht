// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"feuerwache.local/monitor/internal/event"
)

var (
	appID    = regexp.MustCompile(`^[a-zA-Z0-9._:-]{1,128}$`)
	appName  = regexp.MustCompile(`^[a-z][a-z0-9._-]{0,62}$`)
	appScope = regexp.MustCompile(`^[a-zA-Z0-9._:@-]{1,128}$`)
	kcActor  = regexp.MustCompile(`^[a-zA-Z0-9._:@-]{1,512}$`)
)

// ApplicationStream consumes one trusted JSON object per line. The producer
// owns replay and must preserve event IDs across deliveries.
func ApplicationStream(kind string, r io.Reader) func(context.Context, string, func(string, *event.Record) error) error {
	return func(ctx context.Context, cursor string, emit func(string, *event.Record) error) error {
		if cursor != "" || (kind != "json" && kind != "keycloak" && kind != "mqtt") {
			return errors.New("ungültiges Eingabeformat oder Leseposition für JSON Lines")
		}
		if closer, ok := r.(io.ReadCloser); ok {
			stop := context.AfterFunc(ctx, func() { closer.Close() })
			defer stop()
		}
		scanner := bufio.NewScanner(r)
		scanner.Buffer(make([]byte, 8192), 1<<20)
		for n := 1; ctx.Err() == nil && scanner.Scan(); n++ {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			line := scanner.Bytes()
			var rec *event.Record
			var ok bool
			if utf8.Valid(line) {
				if kind == "keycloak" {
					rec, ok = keycloakEvent(line)
				} else {
					rec, ok = normalizedEvent(kind, line)
				}
			}
			if !ok {
				return fmt.Errorf("ungültiges Anwendungsereignis in Zeile %d", n)
			}
			if rec == nil {
				continue
			}
			if err := emit("", rec); err != nil {
				return err
			}
		}
		if ctx.Err() == nil && scanner.Err() != nil {
			return errors.New("JSON Lines nicht lesbar oder Zeile zu lang")
		}
		return ctx.Err()
	}
}

func normalizeOrigin(r *event.Record) bool {
	if r.Service == "mqtt" {
		if !event.ValidMQTT(r.Action, r.Scope, r.ClientID) {
			return false
		}
	} else if r.Scope != "" && !appScope.MatchString(r.Scope) {
		return false
	}
	if r.IP != "" {
		addr, err := netip.ParseAddr(r.IP)
		if err != nil || addr.Zone() != "" {
			return false
		}
		r.IP = addr.Unmap().String()
	}
	return true
}

// Read the exact, case-sensitive schema once per key. A missing or null
// success flag must never turn a successful access into a failed attempt.
func normalizedEvent(kind string, line []byte) (*event.Record, bool) {
	var r event.Record
	fields := map[string]any{
		"id": &r.ID, "time": &r.Time, "service": &r.Service, "action": &r.Action,
		"user": &r.User, "ip": &r.IP, "scope": &r.Scope, "success": &r.Success,
	}
	if kind == "mqtt" {
		fields["client_id"] = &r.ClientID
	} else if kind == "json" {
		fields["device"] = &r.Device
	}
	d := json.NewDecoder(bytes.NewReader(line))
	if t, err := d.Token(); err != nil || t != json.Delim('{') || !json.Valid(line) {
		return nil, false
	}
	for d.More() {
		k, _ := d.Token()
		key, _ := k.(string)
		dst := fields[key]
		var v json.RawMessage
		if dst == nil || d.Decode(&v) != nil || bytes.Equal(v, []byte("null")) || json.Unmarshal(v, dst) != nil {
			return nil, false
		}
		delete(fields, key)
	}
	if fields["success"] != nil || !appID.MatchString(r.ID) || r.Time.IsZero() ||
		!appName.MatchString(r.Service) || !appName.MatchString(r.Action) || (kind == "mqtt") != (r.Service == "mqtt") ||
		len(r.User) > 512 || strings.IndexFunc(r.User, unicode.IsControl) >= 0 || !normalizeOrigin(&r) {
		return nil, false
	}
	if kind == "json" && (fields["device"] == nil && !event.ValidDevice(r.Device) || strings.TrimSpace(r.User) == "" || fields["scope"] == nil && r.Scope == "") {
		return nil, false
	}
	return &r, true
}

var adminActions = map[[2]string]string{
	{"REALM_ROLE_MAPPING", "CREATE"}:  "role_assign",
	{"CLIENT_ROLE_MAPPING", "CREATE"}: "role_assign",
	{"REALM_ROLE_MAPPING", "DELETE"}:  "role_revoke",
	{"CLIENT_ROLE_MAPPING", "DELETE"}: "role_revoke",
	{"CLIENT", "CREATE"}:              "client_create",
	{"CLIENT", "UPDATE"}:              "client_update",
	{"CLIENT", "DELETE"}:              "client_delete",
	{"USER", "CREATE"}:                "user_create",
	{"USER", "UPDATE"}:                "user_update",
	{"USER", "DELETE"}:                "user_delete",
	{"REALM", "UPDATE"}:               "realm_update",
}

func keycloakEvent(line []byte) (*event.Record, bool) {
	var k struct {
		ID, RealmID, Type, UserID, IPAddress, ClientID   string
		OperationType, ResourceType, ResourcePath, Error string
		Time                                             int64
		AuthDetails                                      struct{ UserID, IPAddress string }
	}
	if json.Unmarshal(line, &k) != nil || k.Time <= 0 {
		return nil, false
	}
	r := event.Record{Time: time.UnixMilli(k.Time).UTC(), Service: "keycloak", Scope: k.RealmID, Success: k.Error == ""}
	switch {
	case k.Type != "" && k.ResourceType == "" && k.OperationType == "":
		switch strings.ToUpper(k.Type) {
		case "LOGIN_ERROR":
			r.Success = false
		case "LOGIN":
		default:
			return nil, true
		}
		r.Action, r.User, r.IP = "login", k.UserID, k.IPAddress
	case k.Type == "" && k.ResourceType != "" && k.OperationType != "":
		r.Action = adminActions[[2]string{k.ResourceType, k.OperationType}]
		if r.Action == "" {
			return nil, true
		}
		r.User, r.IP = k.AuthDetails.UserID, k.AuthDetails.IPAddress
	default:
		return nil, false
	}
	if r.Time.Year() > 9999 || !normalizeOrigin(&r) {
		return nil, false
	}
	if !kcActor.MatchString(r.User) {
		r.User = ""
	}
	// Older exports may omit the native ID. Use a stable subset independent
	// of JSON formatting, details, credentials and resource representations.
	key := []any{k.RealmID, k.ID}
	if k.ID == "" {
		key = append(key, k.Time, k.Type, k.ResourceType, k.OperationType, k.ResourcePath, k.ClientID, r.User, r.IP, r.Success)
	}
	data, _ := json.Marshal(key)
	r.ID = fmt.Sprintf("kc-%x", sha256.Sum256(data))
	return &r, true
}
