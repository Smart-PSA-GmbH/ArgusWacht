// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"feuerwache.local/monitor/internal/event"
)

// KubernetesStream reads trusted kube-apiserver audit events, one per line.
// The producer owns replay. Both streaming stages carry the same event ID.
func KubernetesStream(r io.Reader) func(context.Context, string, func(string, *event.Record) error) error {
	return func(ctx context.Context, cursor string, emit func(string, *event.Record) error) error {
		if cursor != "" {
			return errors.New("Kubernetes-Auditstream unterstützt keine Leseposition")
		}
		if closer, ok := r.(io.ReadCloser); ok {
			stop := context.AfterFunc(ctx, func() { closer.Close() })
			defer stop()
		}
		scanner := bufio.NewScanner(r)
		scanner.Buffer(make([]byte, 8192), 4<<20)
		// A watch may outlive the monitor's regular replay window.
		started := make(map[string]bool)
		var recent [4096]string
		next := 0
		for n := 1; ctx.Err() == nil && scanner.Scan(); n++ {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			rec, stage, err := kubernetesEvent(scanner.Bytes())
			if err != nil {
				return fmt.Errorf("ungültiges Kubernetes-Auditereignis in Zeile %d", n)
			}
			if rec == nil || started[rec.ID] {
				continue
			}
			if err := emit("", rec); err != nil {
				return err
			}
			if stage == "ResponseStarted" {
				delete(started, recent[next])
				recent[next], started[rec.ID] = rec.ID, true
				next = (next + 1) % len(recent)
			}
		}
		if ctx.Err() == nil && scanner.Err() != nil {
			return errors.New("Kubernetes-Auditstream nicht lesbar oder Zeile zu lang")
		}
		return ctx.Err()
	}
}

// Only decode selected metadata, rejecting repeated keys such as a second
// responseStatus.code. Request URIs, objects, annotations and extras stay opaque.
type auditFields map[string]any
type ignoredAuditField struct{}

func (*ignoredAuditField) UnmarshalJSON([]byte) error { return nil }

func (fields auditFields) UnmarshalJSON(data []byte) error {
	d := json.NewDecoder(bytes.NewReader(data))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return errors.New("Auditobjekt erwartet")
	}
	for d.More() {
		k, _ := d.Token()
		name, _ := k.(string)
		dst, known := fields[name]
		switch {
		case !known:
			dst = &ignoredAuditField{}
		case dst == nil:
			return errors.New("doppeltes Auditfeld")
		default:
			fields[name] = nil
		}
		if err := d.Decode(dst); err != nil {
			return err
		}
	}
	return nil
}

func kubernetesEvent(line []byte) (*event.Record, string, error) {
	var version, kind, id, stage, verb, user, status string
	var namespace, resource, name, subresource string
	var received, at time.Time
	var ips []string
	var code int
	fields := auditFields{
		"apiVersion": &version, "kind": &kind, "auditID": &id, "stage": &stage, "verb": &verb,
		"requestReceivedTimestamp": &received, "stageTimestamp": &at, "sourceIPs": &ips,
		"user":           &auditFields{"username": &user},
		"responseStatus": &auditFields{"code": &code, "status": &status},
		"objectRef":      &auditFields{"namespace": &namespace, "resource": &resource, "name": &name, "subresource": &subresource},
	}
	if !utf8.Valid(line) || json.Unmarshal(line, &fields) != nil || version != "audit.k8s.io/v1" || kind != "Event" || id == "" || stage == "" {
		return nil, "", errors.New("ungültige Auditmetadaten")
	}
	if (stage != "ResponseComplete" && stage != "ResponseStarted") || resource == "" {
		return nil, "", nil
	}
	verb = strings.ToLower(verb)
	scope := strings.Join([]string{cmp.Or(namespace, "-"), resource, cmp.Or(name, "-"), cmp.Or(subresource, "-")}, "/")
	if !event.ValidKubernetes(verb, scope) {
		return nil, "", nil
	}
	upgrade := subresource == "exec" || subresource == "attach" || subresource == "portforward" || subresource == "proxy" || verb == "connect"
	switch verb {
	case "get", "list", "watch":
		if resource != "secrets" && !upgrade && subresource != "log" && code != 401 && code != 403 {
			return nil, "", nil
		}
	}
	// Success means the server accepted the request or protocol upgrade.
	// It does not imply that a command completed or a write was persisted.
	success := code >= 200 && code < 300 || code == 101 && upgrade
	failure := code >= 400 && code < 600
	if !(success && (status == "" || status == "Success") || failure && (status == "" || status == "Failure")) {
		return nil, "", nil
	}
	if at.IsZero() {
		at = received
	}
	if at.IsZero() {
		return nil, "", errors.New("Auditzeitpunkt fehlt")
	}
	if len(user) > 512 || strings.IndexFunc(user, unicode.IsControl) >= 0 {
		user = ""
	}
	rec := &event.Record{
		ID: fmt.Sprintf("k8s-%x", sha256.Sum256([]byte(id))), Time: at.UTC(),
		Service: "kubernetes", Action: verb, Scope: scope, User: user, Success: success,
	}
	// The first addresses of a forwarded chain can be supplied by the client.
	if len(ips) == 1 {
		if ip, err := netip.ParseAddr(ips[0]); err == nil && ip.Zone() == "" && !ip.Unmap().IsUnspecified() {
			rec.IP = ip.Unmap().String()
		}
	}
	return rec, stage, nil
}
