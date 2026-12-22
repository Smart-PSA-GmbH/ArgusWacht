// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package link

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"
)

// The authenticated host can only fetch its own enabled input IDs. Neither
// paths nor executable commands are distributed by the control plane.
func sourcePlan(hosts Registry) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 || len(r.TLS.VerifiedChains[0]) == 0 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		cert := r.TLS.VerifiedChains[0][0]
		h, ok := hosts.Collector(cert.Subject.CommonName, cert.Raw)
		if !ok || h.Platform != r.PathValue("platform") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		inputs := []string{}
		for _, kind := range h.Inputs() {
			if inputEnabled(hosts, h, kind) {
				inputs = append(inputs, kind)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(inputs)
	}
}

func (c *Client) Sources(ctx context.Context) ([]string, error) {
	endpoint, err := url.JoinPath(c.base, "..", "sources")
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("Quellen konnten nicht abgerufen werden. Zertifikat und Serverzuordnung prüfen")
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1025))
	var ids []string
	if err != nil || len(raw) > 1024 || json.Unmarshal(raw, &ids) != nil || ids == nil {
		return nil, errors.New("Ungültige Quellenliste")
	}
	return ids, nil
}

// Failures are local to one reader. Only the fact of the failure crosses
// the wire, never file contents, paths or operating system diagnostics.
func (c *Client) Supervise(ctx context.Context, path string, watch Watch, log *slog.Logger) {
	for ctx.Err() == nil {
		err := c.collect(ctx, path, watch, log, 5*time.Second)
		if ctx.Err() != nil {
			return
		}
		log.Error("Quelle nicht verfügbar, erneuter Versuch in 30 Sekunden", "error", err)
		_, _ = c.postJSON(ctx, "unavailable", nil)
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
	}
}
