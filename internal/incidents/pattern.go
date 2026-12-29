// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package incidents

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"feuerwache.local/monitor/internal/behavior"
)

// Pattern is a snapshot at ingestion. The matching key is private and is
// indexed separately so that the archive never has to scan all events.
type Pattern struct {
	ID              string    `json:"id"`
	Since           time.Time `json:"since"`
	Count           int       `json:"count"`
	IntervalSeconds float64   `json:"interval_seconds,omitempty"`
	Reason          string    `json:"reason,omitempty"`

	signature []byte
	paired    bool
}

type observation struct {
	Event
	paired bool
}

const (
	reminder  = 15 * time.Minute
	maxSeries = 24 * time.Hour
)

// The caller serializes observations per monitor. Failed lookups must leave
// ordinary rule delivery intact. Never infer a successful delivery from the
// existence of an archive entry, a preview, or an outstanding POST.
func (s *Store) Recognize(e Event, context string, bundle bool, cooldown time.Duration) (*Pattern, error) {
	action := e.Action
	exec := e.Service == "docker" && e.Rule == "container_review" &&
		(action == "exec_start" || action == "exec_create")
	if exec {
		action = "exec_create/start"
	}
	key, err := json.Marshal([]string{context, e.Host, e.Service, e.Rule, action, e.Scope, e.Account, e.IP, e.Result, e.Risk, e.Route})
	if err != nil {
		return nil, err
	}
	sig := sha256.Sum256(key)
	p := &Pattern{ID: e.ID, Since: e.At, Count: 1, signature: sig[:]}
	recent, err := s.recentPattern(sig[:])
	if err != nil || len(recent) == 0 {
		return p, err
	}
	last := recent[0]
	gap := e.At.Sub(last.At)
	if gap < 0 || gap > 30*time.Minute {
		return p, nil
	}
	if e.At.Sub(last.Pattern.Since) >= maxSeries {
		return p, nil
	}
	if exec && e.Action == "exec_start" && last.Action == "exec_create" && gap <= 2*time.Second {
		p.ID, p.Since, p.Count = last.Pattern.ID, last.Pattern.Since, last.Pattern.Count+1
		p.paired, p.IntervalSeconds = true, last.Pattern.IntervalSeconds
	} else if last.Pattern.IntervalSeconds > 0 {
		previous := last
		if last.paired {
			if len(recent) < 2 || recent[1].paired {
				return p, nil
			}
			previous = recent[1]
		}
		period := time.Duration(last.Pattern.IntervalSeconds * float64(time.Second))
		if previous.Action != e.Action || !behavior.MatchesCadence(period, e.At.Sub(previous.At)) {
			return p, nil
		}
		p.ID, p.Since, p.Count = last.Pattern.ID, last.Pattern.Since, last.Pattern.Count+1
		p.IntervalSeconds = last.Pattern.IntervalSeconds
	} else {
		// Paired phases are one observation of the recurrence, not two.
		times := []time.Time{e.At}
		var positions []int
		for i, prev := range recent {
			if prev.paired {
				continue
			}
			if prev.Pattern.IntervalSeconds > 0 || prev.Action != e.Action || e.At.Sub(prev.At) >= maxSeries || len(times) == 25 {
				break
			}
			positions = append(positions, i)
			times = append(times, prev.At)
		}
		slices.Reverse(times)
		start, interval := behavior.DetectCadence(times)
		if interval == 0 {
			return p, nil
		}
		oldest := positions[len(positions)-1-start]
		p.ID, p.Since, p.Count = recent[oldest].ID, times[start], oldest+2
		p.IntervalSeconds = interval.Seconds()
	}
	if !bundle || e.Risk != "medium" || e.Route != "messenger" {
		return p, nil
	}
	// If a create was already rate-limited, look back for its accepted
	// notification within the configured cooldown, even before a stable
	// cadence is available. The next start must not open a second channel.
	if !p.paired || !last.Suppressed {
		cooldown = 0
	}
	if err := s.bundle(p, e.At, cooldown); err != nil {
		return nil, err
	}
	return p, nil
}

func (s *Store) recentPattern(sig []byte) ([]observation, error) {
	rows, err := s.db.Query(`SELECT e.data,p.paired FROM pattern_events p JOIN events e ON p.event_seq=e.seq
 WHERE p.signature=? ORDER BY p.event_seq DESC LIMIT 48`, sig)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []observation
	for rows.Next() {
		var raw []byte
		var prev observation
		if err := rows.Scan(&raw, &prev.paired); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &prev.Event); err != nil || prev.Pattern == nil || prev.Pattern.ID == "" {
			return nil, errors.New("ungültige Ereignisfolge im Archiv")
		}
		out = append(out, prev)
		// Once a period is established only its anchor and the previous
		// cycle are needed. Do not decode a whole page on every warning.
		if !prev.paired && prev.Pattern.IntervalSeconds > 0 {
			break
		}
	}
	return out, rows.Err()
}

func (s *Store) bundle(p *Pattern, at time.Time, cooldown time.Duration) error {
	var accepted, inSeries bool
	var sent int64
	var feedback string
	err := s.db.QueryRow(`SELECT e.at,p.event_seq>=first.seq,
 (e.messenger='accepted' OR (e.messenger='preview' AND coalesce(json_extract(CAST(e.data AS TEXT),'$.local_alarm'),'')='queued')),
 coalesce((SELECT f.label FROM feedback f JOIN pattern_events r ON r.event_seq=f.event_seq
   WHERE r.signature=p.signature AND f.event_seq>=first.seq
   ORDER BY (f.label='incident') DESC, f.updated_at DESC, f.event_seq DESC LIMIT 1),'')
 FROM events first JOIN pattern_events p ON p.event_seq>=first.seq OR ?
 JOIN events e ON e.seq=p.event_seq
 WHERE first.id=? AND p.signature=? AND p.dispatched=1 ORDER BY p.event_seq DESC LIMIT 1`,
		cooldown > 0, p.ID, p.signature).Scan(&sent, &inSeries, &accepted, &feedback)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil || !accepted || feedback != "" && feedback != "false_positive" {
		return err
	}
	age := at.Sub(time.UnixMilli(sent))
	switch {
	case age < 0 || age >= maxSeries || !inSeries && age >= cooldown:
		return nil
	case p.paired:
		p.Reason = "pair"
	case feedback == "false_positive":
		p.Reason = "false_positive"
	case age < reminder:
		p.Reason = "recurring"
	}
	return nil
}
