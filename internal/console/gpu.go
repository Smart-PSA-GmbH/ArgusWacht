// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"net/http"

	"feuerwache.local/monitor/internal/gpu"
	"feuerwache.local/monitor/internal/policy"
)

func gpuSettings(w http.ResponseWriter, r *http.Request, engine *gpu.Engine, demo bool) {
	if !consoleRequest(r) {
		reject(w, 403, "Anfrage nicht zugelassen")
		return
	}
	if r.URL.RawQuery != "" {
		reject(w, 400, "Keine Abfrageparameter für GPU-Einstellungen vorgesehen")
		return
	}
	switch r.Method {
	case http.MethodGet:
		if demo || engine == nil {
			reply(w, 200, map[string]bool{"available": false})
			return
		}
	case http.MethodPost:
		if demo || engine == nil {
			reject(w, 403, "Die GPU ist in dieser Ansicht nicht konfigurierbar.")
			return
		}
		raw, ok := jsonBody(w, r, 1024)
		if !ok {
			return
		}
		var change struct {
			Enabled *bool  `json:"enabled"`
			Version string `json:"version"`
		}
		if policy.DecodeJSON(raw, &change) != nil || change.Enabled == nil || change.Version == "" {
			reject(w, 400, "GPU-Einstellung und Versionsnummer erforderlich")
			return
		}
		if err := engine.Configure(*change.Enabled, change.Version); err != nil {
			reject(w, 409, err.Error())
			return
		}
	default:
		reject(w, 405, "Methode nicht erlaubt")
		return
	}
	reply(w, 200, engine.Status())
}
