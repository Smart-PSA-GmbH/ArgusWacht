// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package incidents

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"
	"unicode"
)

type Feedback struct {
	Label     string    `json:"label"`
	Revision  int64     `json:"revision"`
	UpdatedAt time.Time `json:"updated_at"`
}

type FeedbackCounts struct {
	Unreviewed    int64 `json:"unreviewed"`
	Legitimate    int64 `json:"legitimate"`
	Incident      int64 `json:"incident"`
	FalsePositive int64 `json:"false_positive"`
	Maintenance   int64 `json:"maintenance"`
	Unclear       int64 `json:"unclear"`
}

var (
	ErrFeedback         = errors.New("Ereignis, Bewertung und Versionsnummer prüfen")
	ErrFeedbackConflict = errors.New("Bewertung wurde bereits geändert. Bitte neu laden")
	ErrEventMissing     = errors.New("Ereignis im Archiv nicht gefunden")
)

func validFeedbackLabel(label string) bool {
	switch label {
	case "legitimate", "incident", "false_positive", "maintenance", "unclear":
		return true
	}
	return false
}

// SetFeedback checks the event identity and previous revision in the same
// statement as the write. Only the latest decision survives a correction.
func (s *Store) SetFeedback(ctx context.Context, seq int64, id, label string, revision int64) (Feedback, error) {
	if seq < 1 || id == "" || len(id) > 128 || strings.TrimSpace(id) != id || strings.IndexFunc(id, unicode.IsControl) >= 0 ||
		!validFeedbackLabel(label) || revision < 0 || revision == math.MaxInt64 {
		return Feedback{}, ErrFeedback
	}
	f := Feedback{Label: label, Revision: revision + 1, UpdatedAt: time.Now().UTC().Truncate(time.Millisecond)}
	result, err := s.db.ExecContext(ctx, `INSERT INTO feedback(event_seq,label,revision,updated_at)
 SELECT e.seq,?,?,? FROM events e LEFT JOIN feedback f ON f.event_seq=e.seq
 WHERE e.seq=? AND e.id=? AND coalesce(f.revision,0)=?
 ON CONFLICT(event_seq) DO UPDATE SET label=excluded.label,revision=excluded.revision,updated_at=excluded.updated_at`,
		f.Label, f.Revision, f.UpdatedAt.UnixMilli(), seq, id, revision)
	if err != nil {
		return Feedback{}, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return Feedback{}, err
	}
	if n == 1 {
		return f, nil
	}
	var exists bool
	if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM events WHERE seq=? AND id=?)", seq, id).Scan(&exists); err != nil {
		return Feedback{}, err
	}
	if !exists {
		return Feedback{}, ErrEventMissing
	}
	return Feedback{}, ErrFeedbackConflict
}

// FeedbackCounts includes all retained events, regardless of risk or route.
func (s *Store) FeedbackCounts(ctx context.Context) (FeedbackCounts, error) {
	var totals FeedbackCounts
	err := s.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM events)-count(*),
 count(*) FILTER (WHERE label='legitimate'),count(*) FILTER (WHERE label='incident'),
 count(*) FILTER (WHERE label='false_positive'),count(*) FILTER (WHERE label='maintenance'),
 count(*) FILTER (WHERE label='unclear') FROM feedback`).Scan(&totals.Unreviewed, &totals.Legitimate, &totals.Incident,
		&totals.FalsePositive, &totals.Maintenance, &totals.Unclear)
	return totals, err
}
