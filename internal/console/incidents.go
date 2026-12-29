// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"feuerwache.local/monitor/internal/incidents"
	"feuerwache.local/monitor/internal/policy"
)

func incidentFilter(q url.Values) (incidents.Filter, error) {
	var f incidents.Filter
	for key, values := range q {
		if len(values) != 1 {
			return f, incidents.ErrFilter
		}
		v := values[0]
		if v == "" {
			continue
		}
		var err error
		switch key {
		case "view":
			if v != "compact" {
				return f, incidents.ErrFilter
			}
			f.Compact = true
		case "repeat_of":
			f.RepeatOf, err = strconv.ParseInt(v, 10, 64)
			if f.RepeatOf < 1 {
				return f, incidents.ErrFilter
			}
		case "level":
			f.Level = v
		case "feedback":
			f.Feedback = v
		case "host":
			f.Host = v
		case "account":
			f.Account = v
		case "before":
			f.Before, err = strconv.ParseInt(v, 10, 64)
		case "related_to":
			f.RelatedTo, err = strconv.ParseInt(v, 10, 64)
			if f.RelatedTo < 1 {
				return f, incidents.ErrFilter
			}
		case "limit":
			f.Limit, err = strconv.Atoi(v)
			if f.Limit < 1 {
				return f, incidents.ErrFilter
			}
		case "since":
			f.Since, err = time.Parse(time.RFC3339, v)
		case "until":
			f.Until, err = time.Parse(time.RFC3339, v)
		default:
			return f, incidents.ErrFilter
		}
		if err != nil {
			return f, incidents.ErrFilter
		}
	}
	return f, nil
}

func listIncidents(w http.ResponseWriter, r *http.Request, store *incidents.Store) {
	if !consoleRequest(r) {
		reject(w, 403, "Anfrage nicht zugelassen")
		return
	}
	q, parseErr := url.ParseQuery(r.URL.RawQuery)
	f, err := incidentFilter(q)
	if err != nil || parseErr != nil {
		reject(w, 400, incidents.ErrFilter.Error())
		return
	}
	p, err := store.List(r.Context(), f)
	if errors.Is(err, incidents.ErrFilter) {
		reject(w, 400, err.Error())
		return
	}
	if err != nil {
		reject(w, 503, "Ereignisdatenbank nicht lesbar")
		return
	}
	reply(w, 200, p)
}

func incidentFeedback(w http.ResponseWriter, r *http.Request, store *incidents.Store, demo bool) {
	if demo || !consoleRequest(r) {
		reject(w, 403, "Anfrage nicht zugelassen")
		return
	}
	if store == nil {
		reject(w, 503, "Ereignisdatenbank nicht verfügbar")
		return
	}
	if r.URL.RawQuery != "" {
		reject(w, 400, "Keine Abfrageparameter für Bewertungen vorgesehen")
		return
	}
	if r.URL.Path == "/api/incidents/feedback/models" {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			reject(w, 405, "GET erforderlich")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		comparison, err := store.CompareFeedback(ctx)
		if err != nil {
			reject(w, 503, "Modellvergleich konnte nicht geladen werden")
			return
		}
		reply(w, 200, comparison)
		return
	}
	switch r.Method {
	case http.MethodGet:
		counts, err := store.FeedbackCounts(r.Context())
		if err != nil {
			reject(w, 503, "Bewertungen konnten nicht geladen werden")
			return
		}
		reply(w, 200, counts)
	case http.MethodPost:
		raw, ok := jsonBody(w, r, 2048)
		if !ok {
			return
		}
		var change struct {
			Seq      int64  `json:"seq"`
			ID       string `json:"id"`
			Label    string `json:"label"`
			Revision *int64 `json:"revision"`
		}
		if policy.DecodeJSON(raw, &change) != nil || change.Revision == nil {
			reject(w, 400, incidents.ErrFeedback.Error())
			return
		}
		f, err := store.SetFeedback(r.Context(), change.Seq, change.ID, change.Label, *change.Revision)
		switch {
		case err == nil:
			reply(w, 200, f)
		case errors.Is(err, incidents.ErrFeedback):
			reject(w, 400, incidents.ErrFeedback.Error())
		case errors.Is(err, incidents.ErrEventMissing):
			reject(w, 404, incidents.ErrEventMissing.Error())
		case errors.Is(err, incidents.ErrFeedbackConflict):
			reject(w, 409, incidents.ErrFeedbackConflict.Error())
		default:
			reject(w, 503, "Bewertung konnte nicht gespeichert werden")
		}
	default:
		w.Header().Set("Allow", "GET, POST")
		reject(w, 405, "GET oder POST erforderlich")
	}
}
