// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package incidents

import (
	"context"
	"encoding/json"
)

type Tally struct {
	Known   int `json:"known"`
	Unusual int `json:"unusual"`
}

func (t *Tally) add(known, unusual bool) {
	if known {
		t.Known++
		if unusual {
			t.Unusual++
		}
	}
}

type ComparisonGroup struct {
	Total         int   `json:"total"`
	Transformer   Tally `json:"transformer"`
	Frequency     Tally `json:"frequency"`
	Combined      Tally `json:"combined"`
	Disagreements int   `json:"disagreements"`
}

type Comparison struct {
	Site     SiteQuality                 `json:"site"`
	Limit    int                         `json:"limit"`
	Reviewed int                         `json:"reviewed"`
	Hybrid   int                         `json:"hybrid"`
	Groups   map[string]*ComparisonGroup `json:"groups"`
}

// CompareFeedback uses only the predictions made at ingestion. The bound
// keeps a review query short while this database also accepts new events.
func (s *Store) CompareFeedback(ctx context.Context) (Comparison, error) {
	site, err := s.siteQuality(ctx)
	if err != nil {
		return Comparison{}, err
	}
	c := Comparison{Limit: 1000, Groups: make(map[string]*ComparisonGroup), Site: site}
	rows, err := s.db.QueryContext(ctx, `SELECT f.label,e.data FROM feedback f
 JOIN events e ON e.seq=f.event_seq
 ORDER BY f.updated_at DESC,f.event_seq DESC LIMIT ?`, c.Limit)
	if err != nil {
		return Comparison{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var label string
		var raw []byte
		if err := rows.Scan(&label, &raw); err != nil {
			return Comparison{}, err
		}
		c.Reviewed++
		var entry struct {
			Analysis *struct {
				Models   []ModelValue  `json:"models"`
				Combined *JointVerdict `json:"combined"`
			} `json:"analysis"`
		}
		if err := json.Unmarshal(raw, &entry); err != nil {
			return Comparison{}, err
		}
		a := entry.Analysis
		if a == nil || a.Combined == nil || len(a.Models) != 2 {
			continue
		}
		c.Hybrid++
		g := c.Groups[label]
		if g == nil {
			g = &ComparisonGroup{}
			c.Groups[label] = g
		}
		g.Total++
		neural, statistical := a.Models[0], a.Models[1]
		g.Transformer.add(neural.Known, neural.Unusual)
		g.Frequency.add(statistical.Known, statistical.Unusual)
		g.Combined.add(a.Combined.Known, a.Combined.Unusual)
		if neural.Known && statistical.Known && neural.Unusual != statistical.Unusual {
			g.Disagreements++
		}
	}
	return c, rows.Err()
}
