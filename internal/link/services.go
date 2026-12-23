// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package link

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"time"

	"feuerwache.local/monitor/internal/policy"
	"feuerwache.local/monitor/internal/services"
)

type serviceReporter interface {
	ReportCollectorServices(name string, der []byte, names []string, failed bool) bool
}

func decodeServices(body io.Reader) ([]string, bool, error) {
	invalid := errors.New("ungültige Diensteliste")
	data, err := io.ReadAll(body)
	var fields map[string]json.RawMessage
	if err != nil || policy.DecodeJSON(data, &fields) != nil || len(fields) != 1 {
		return nil, false, invalid
	}
	if bytes.Equal(fields["failed"], []byte("true")) {
		return nil, true, nil
	}
	var names []string
	if json.Unmarshal(fields["names"], &names) != nil || names == nil {
		return nil, false, invalid
	}
	names, err = services.Normalize(names)
	return names, false, err
}

// A native source owns one inventory worker for the entire activation.
// Retrying a failed Security log or journal reader must not interrupt probes.
func (c *Client) startServices(ctx context.Context, log *slog.Logger) func() {
	if c.serviceProbe == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.collectServices(ctx, log)
	}()
	return func() {
		cancel()
		<-done
	}
}

func (c *Client) collectServices(ctx context.Context, log *slog.Logger) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for ctx.Err() == nil {
		names, err := c.serviceProbe(ctx)
		if ctx.Err() != nil {
			return
		}
		// Never send command output or error text from a failed probe.
		data := []byte(`{"failed":true}`)
		if err == nil {
			if names == nil {
				names = []string{}
			}
			data, _ = json.Marshal(map[string][]string{"names": names})
		}
		if _, err := c.postJSON(ctx, "services", data); err != nil && ctx.Err() == nil {
			log.Warn("Diensteliste konnte nicht übertragen werden", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
