// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package incidents

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/policy"
	"feuerwache.local/monitor/internal/transformer"
)

const (
	trainingEventLimit   = 8192
	trainingSessionLimit = 2048
	trainingPageSize     = 128
)

type trainingRow struct {
	seq   int64
	data  []byte
	level int
	label string
}

// Each query releases the store's single connection before JSON decoding
// and fitting. A fixed high-water mark prevents chasing concurrent inserts.
func (s *Store) trainingPage(ctx context.Context, after, through, cutoff int64) ([]trainingRow, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT e.seq,e.data,e.level,coalesce(f.label,'')
 FROM events e LEFT JOIN feedback f ON f.event_seq=e.seq
 WHERE e.seq>? AND e.seq<=? AND e.received>=?
 ORDER BY e.seq LIMIT ?`, after, through, cutoff, trainingPageSize)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	page := make([]trainingRow, 0, trainingPageSize)
	for rows.Next() {
		var row trainingRow
		if err := rows.Scan(&row.seq, &row.data, &row.level, &row.label); err != nil {
			return nil, err
		}
		page = append(page, row)
	}
	return page, rows.Err()
}

func trainingToken(e Event, row trainingRow) string {
	if !e.Successful || e.Account == "" || e.At.IsZero() || e.Risk != "low" || row.level != 0 ||
		e.Rule != "" || e.Suppressed || e.Route != "" && e.Route != "local" ||
		e.Result != string(policy.Allowed) && e.Result != "adaptive" ||
		row.label != "" && row.label != "legitimate" {
		return ""
	}
	// A model disagreement may be local and low-risk, but it is not a
	// clean example of normal behaviour.
	if e.Analysis != nil {
		for _, model := range e.Analysis.Models {
			if model.Unusual {
				return ""
			}
		}
	}
	record := event.Record{Service: e.Service, Action: e.Action, Scope: e.Scope, Success: true}
	token := record.SequenceToken(true)
	if !transformer.ValidToken(token) {
		return ""
	}
	return token
}

// TrainingSessions returns only service.action.ok labels, in order of
// session end. Never reconstruct identity links from account names or IPs.
// The opaque key is computed at ingestion, when identity mappings are known.
func (s *Store) TrainingSessions(ctx context.Context) ([][]string, error) {
	var through int64
	if err := s.db.QueryRowContext(ctx, "SELECT coalesce(max(seq),0) FROM events").Scan(&through); err != nil {
		return nil, err
	}
	cutoff := time.Now().Add(-time.Duration(s.retention.Normal) * 24 * time.Hour).UnixMilli()
	type session struct {
		last   time.Time
		seq    int64
		labels []string
	}
	var sessions []*session
	open := make(map[string]*session)
	for after := max(0, through-trainingEventLimit); after < through; {
		page, err := s.trainingPage(ctx, after, through, cutoff)
		if err != nil {
			return nil, err
		}
		if len(page) == 0 {
			break
		}
		for _, row := range page {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			after = row.seq
			var e Event
			if json.Unmarshal(row.data, &e) != nil {
				return nil, errors.New("Ereignis für das lokale Training nicht lesbar")
			}
			key := e.TrainingKey
			if key == "" {
				if e.Account != "" {
					// An unattributed account event (including a legacy row)
					// could belong to any open sequence.
					clear(open)
				}
				continue
			}
			p := open[key]
			token := trainingToken(e, row)
			if token == "" || p != nil && e.At.Before(p.last) {
				delete(open, key)
				continue
			}
			if p == nil || e.At.Sub(p.last) > 10*time.Minute || len(p.labels) == transformer.Window+1 {
				p = &session{}
				open[key] = p
			}
			p.last, p.seq = e.At, row.seq
			p.labels = append(p.labels, token)
			if len(p.labels) == 2 {
				sessions = append(sessions, p)
			}
		}
	}
	slices.SortFunc(sessions, func(a, b *session) int {
		if c := a.last.Compare(b.last); c != 0 {
			return c
		}
		return cmp.Compare(a.seq, b.seq)
	})
	sessions = sessions[max(0, len(sessions)-trainingSessionLimit):]
	out := make([][]string, len(sessions))
	for i, p := range sessions {
		out[i] = p.labels
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
