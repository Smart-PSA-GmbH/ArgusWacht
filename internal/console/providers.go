// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"errors"
	"net/http"

	"feuerwache.local/monitor/internal/policy"
	"feuerwache.local/monitor/internal/provider"
)

func providerSettings(w http.ResponseWriter, r *http.Request, m *provider.Monitor, demo bool) {
	if !consoleRequest(r) {
		reject(w, 403, "Anfrage nicht zugelassen")
		return
	}
	if m == nil {
		reject(w, 503, "Anbieterstatus nicht verfügbar. Einstellungen und Dateirechte prüfen.")
		return
	}
	switch r.Method {
	case http.MethodGet:
		reply(w, 200, m.View())
	case http.MethodPost:
		if demo {
			reject(w, 403, "Die Beispieldaten sind schreibgeschützt.")
			return
		}
		raw, ok := jsonBody(w, r, 1024)
		if !ok {
			return
		}
		var change struct {
			Revision int             `json:"revision"`
			ID       string          `json:"id"`
			Enabled  *bool           `json:"enabled"`
			Rules    *provider.Rules `json:"rules"`
			Inherit  *bool           `json:"inherit"`
		}
		if policy.DecodeJSON(raw, &change) != nil || change.Revision < 1 || change.ID == "" {
			reject(w, 400, "Ungültige Anbieter-Einstellungen")
			return
		}
		var view provider.View
		var err error
		switch {
		case change.Enabled != nil && change.Rules == nil && change.Inherit == nil:
			view, err = m.Set(change.Revision, change.ID, *change.Enabled)
		case change.Enabled == nil && change.Rules != nil && change.Inherit == nil:
			view, err = m.SetRules(change.Revision, change.ID, change.Rules)
		case change.Enabled == nil && change.Rules == nil && change.Inherit != nil && *change.Inherit:
			view, err = m.SetRules(change.Revision, change.ID, nil)
		default:
			reject(w, 400, "Eine Änderung pro Anfrage erforderlich")
			return
		}
		if errors.Is(err, provider.ErrConflict) {
			reject(w, 409, err.Error())
			return
		}
		if err != nil {
			reject(w, 422, err.Error())
			return
		}
		reply(w, 200, view)
	default:
		reject(w, 405, "Methode nicht erlaubt")
	}
}
