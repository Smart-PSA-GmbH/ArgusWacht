// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"net/http"

	"feuerwache.local/monitor/internal/localai"
	"feuerwache.local/monitor/internal/policy"
)

func siteModel(w http.ResponseWriter, r *http.Request, m *localai.Manager, demo bool) {
	if !consoleRequest(r) {
		reject(w, 403, "Anfrage nicht zugelassen")
		return
	}
	switch r.Method {
	case http.MethodGet:
		if demo || m == nil {
			reply(w, 200, map[string]string{"mode": "fixed"})
			return
		}
	case http.MethodPost:
		if demo || m == nil {
			reject(w, 403, "Das Modell ist in dieser Ansicht fest vorgegeben.")
			return
		}
		raw, ok := jsonBody(w, r, 1024)
		if !ok {
			return
		}
		var change struct {
			Action  string `json:"action"`
			Version string `json:"version"`
		}
		if policy.DecodeJSON(raw, &change) != nil || change.Version == "" {
			reject(w, 400, "Aktion und Modellversion erforderlich")
			return
		}
		switch change.Action {
		case "train", "activate", "shadow", "disable", "enable", "delete":
			if err := m.Action(change.Action, change.Version); err != nil {
				reject(w, 409, err.Error())
				return
			}
		default:
			reject(w, 400, "Unbekannte Modellaktion")
			return
		}
	default:
		reject(w, 405, "Methode nicht erlaubt")
		return
	}
	reply(w, 200, m.Status())
}
