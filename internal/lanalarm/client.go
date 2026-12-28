// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package lanalarm

import (
	"crypto/subtle"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"feuerwache.local/monitor/internal/policy"
)

func readBody(r *http.Request, target any) bool {
	kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if kind != "application/json" || len(r.Header.Values("Content-Type")) != 1 {
		return false
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1025))
	return err == nil && len(raw) <= 1024 && policy.DecodeJSON(raw, target) == nil
}

func reply(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(data)
}

// No other handlers, static files or administrator sessions on this port.
func (h *Hub) serve(s *http.Server, w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Header.Get("Origin") != "" || r.URL.RawPath != "" {
		w.WriteHeader(403)
		return
	}
	if r.Method == http.MethodPost && r.URL.Path == "/v1/pair" && r.URL.RawQuery == "" {
		var body struct {
			Code string `json:"code"`
		}
		if !readBody(r, &body) {
			w.WriteHeader(400)
			return
		}
		h.enroll(s, w, body.Code)
		return
	}
	auth := r.Header.Values("Authorization")
	if len(auth) != 1 || !strings.HasPrefix(auth[0], "Bearer ") || len(auth[0]) != 50 {
		w.WriteHeader(401)
		return
	}
	hash := digest(auth[0][7:])
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/v1/alarms":
		wait := 0
		if r.URL.RawQuery != "" {
			n, err := strconv.Atoi(r.URL.Query().Get("wait"))
			if err != nil || n < 0 || n > 25 || r.URL.RawQuery != "wait="+strconv.Itoa(n) {
				w.WriteHeader(400)
				return
			}
			wait = n
		}
		h.poll(s, w, r, hash, time.Duration(wait)*time.Second)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/received" && r.URL.RawQuery == "":
		var body struct {
			ID string `json:"id"`
		}
		if !readBody(r, &body) || len(body.ID) != 24 {
			w.WriteHeader(400)
			return
		}
		h.received(s, w, hash, body.ID)
	default:
		w.WriteHeader(404)
	}
}

func (h *Hub) active(s *http.Server) bool {
	return !h.closed && h.cfg.Enabled && s != nil && h.server == s
}

func (h *Hub) enroll(s *http.Server, w http.ResponseWriter, code string) {
	h.mu.Lock()
	if !h.active(s) || len(code) != 43 {
		h.mu.Unlock()
		w.WriteHeader(401)
		return
	}
	id, name, status := h.matchInvite(digest(code))
	if status != 0 {
		h.mu.Unlock()
		w.WriteHeader(status)
		return
	}
	if len(h.cfg.Devices) >= maxDevices || slices.ContainsFunc(h.cfg.Devices, func(d device) bool {
		return d.ID == id || d.Name == name
	}) {
		h.mu.Unlock()
		w.WriteHeader(http.StatusConflict)
		return
	}
	token := secret()
	d := device{ID: id, Name: name, Hash: digest(token)}
	if id == "" {
		d.ID = secret()[:22]
	} else {
		d.Hash = linkedHash + d.Hash
	}
	next := h.cfg
	next.Devices = append(slices.Clone(next.Devices), d)
	next.Revision++
	if err := h.commit(next); err != nil {
		h.mu.Unlock()
		w.WriteHeader(503)
		return
	}
	if id == "" {
		h.invite = invitation{}
	} else {
		delete(h.appInvites, id)
	}
	h.seen[d.ID] = h.now()
	h.mu.Unlock()
	reply(w, map[string]string{"id": d.ID, "token": token})
}

// A stopped listener is temporary. A 401 means the device was revoked.
func (h *Hub) authorized(s *http.Server, hash string) (string, int) {
	if !h.active(s) {
		return "", http.StatusServiceUnavailable
	}
	for _, d := range h.cfg.Devices {
		stored, linked := strings.CutPrefix(d.Hash, linkedHash)
		if subtle.ConstantTimeCompare([]byte(stored), []byte(hash)) == 1 {
			if linked {
				if status := h.checkApp(d.ID); status != 0 {
					return "", status
				}
			}
			h.seen[d.ID] = h.now()
			return d.ID, 0
		}
	}
	return "", http.StatusUnauthorized
}

func (h *Hub) poll(s *http.Server, w http.ResponseWriter, r *http.Request, hash string, wait time.Duration) {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		h.mu.Lock()
		id, code := h.authorized(s, hash)
		if id == "" {
			h.mu.Unlock()
			w.WriteHeader(code)
			return
		}
		changed := h.changed
		alarms := []Alarm{}
		now := h.now()
		// Prioritize critical alarms before applying the batch limit. Keep
		// FIFO order within each priority and chronological storage for expiry.
	batch:
		for _, notices := range []bool{false, true} {
			for _, p := range h.cfg.Queue {
				if p.notice() != notices || expired(p, now) || !slices.Contains(p.For, id) {
					continue
				}
				alarms = append(alarms, p.Alert)
				if len(alarms) == 20 {
					break batch
				}
			}
		}
		// Keep the real alarm batch independent of test channel permissions.
		if test, ok := h.tests[id]; ok && len(alarms) == 0 && test.status(now) == "pending" {
			alarms = append(alarms, test.alarm)
		}
		h.mu.Unlock()
		if len(alarms) > 0 || wait == 0 {
			reply(w, map[string][]Alarm{"alarms": alarms})
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-changed:
		case <-timer.C:
			wait = 0
		}
	}
}

func (h *Hub) received(s *http.Server, w http.ResponseWriter, hash, incident string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	id, code := h.authorized(s, hash)
	if id == "" {
		w.WriteHeader(code)
		return
	}
	if test, ok := h.tests[id]; ok && test.alarm.ID == incident {
		if test.status(h.now()) == "pending" {
			test.received = true
			h.tests[id] = test
			h.wake()
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	next := h.cfg
	for _, p := range next.Queue {
		if p.Alert.ID == incident && slices.Contains(p.For, id) {
			next.Queue = remaining(next.Queue, h.now(), id, incident)
			if err := h.commit(next); err != nil {
				w.WriteHeader(503)
				return
			}
			break
		}
	}
	w.WriteHeader(204)
}
