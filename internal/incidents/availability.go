// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package incidents

import (
	"encoding/json"
	"errors"
	"time"
)

// An empty Service denotes the server itself. For selected system units only
// the operator's technical alias is recorded. No process or login data.
type AvailabilityKey struct {
	Host, Service string
}

// A stored service with no Since is the running baseline. A healthy server
// needs no row. Only transitions are written, never individual heartbeats.
type AvailabilityState struct {
	Instance, Start int
	Since, Warned   time.Time
	Escalated       bool
}

func (s *Store) Availability() (map[AvailabilityKey]AvailabilityState, error) {
	rows, err := s.db.Query("SELECT host, service, state FROM availability")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[AvailabilityKey]AvailabilityState)
	for rows.Next() {
		var key AvailabilityKey
		var b []byte
		var state AvailabilityState
		if err := rows.Scan(&key.Host, &key.Service, &b); err != nil {
			return nil, err
		}
		if key.Host == "" || json.Unmarshal(b, &state) != nil || state.Start < 1 ||
			state.Warned.IsZero() && state.Escalated || !state.Warned.IsZero() && (state.Since.IsZero() || state.Warned.Before(state.Since)) {
			return nil, errors.New("Ungültiger Zustand der Verfügbarkeitsüberwachung")
		}
		result[key] = state
	}
	return result, rows.Err()
}

// Commit the stage and its incident together before dispatch. A restart
// cannot repeat a pending or accepted stage. Start zero removes the state.
func (s *Store) SaveAvailability(key AvailabilityKey, state AvailabilityState, item *Event) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if state.Start == 0 {
		_, err = tx.Exec("DELETE FROM availability WHERE host=? AND service=?", key.Host, key.Service)
	} else {
		b, encodeErr := json.Marshal(state)
		if encodeErr != nil {
			return encodeErr
		}
		_, err = tx.Exec("INSERT OR REPLACE INTO availability(host,service,state) VALUES(?,?,?)", key.Host, key.Service, b)
	}
	if err != nil {
		return err
	}
	if item != nil {
		if err := addEvent(tx, *item, nil); err != nil {
			return err
		}
	}
	return tx.Commit()
}
