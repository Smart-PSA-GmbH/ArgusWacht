// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package incidents

import (
	"context"
	"encoding/json"
	"regexp"
	"time"
)

var siteModelID = regexp.MustCompile(`^[0-9a-f]{16}$`)

func ValidSiteModelID(id string) bool { return siteModelID.MatchString(id) }

// SiteQuality uses a receipt window, independently of the hybrid review window.
// This includes unreviewed and unscored events in the coverage denominator.
type SiteQuality struct {
	Limit    int          `json:"limit"`
	Examined int          `json:"examined"`
	Groups   []*SiteGroup `json:"groups"`
}

type SiteGroup struct {
	ModelID                 string    `json:"model_id"`
	Mode                    string    `json:"mode"`
	FirstReceived           time.Time `json:"first_received"`
	LastReceived            time.Time `json:"last_received"`
	Total                   int       `json:"total"`
	Known                   int       `json:"known"`
	NoVerdict               int       `json:"no_verdict"`
	Flagged                 int       `json:"flagged"`
	Reviewed                int       `json:"reviewed"`
	KnownIncidents          int       `json:"known_incidents"`
	ConfirmedHits           int       `json:"confirmed_hits"`
	IncidentsWithoutVerdict int       `json:"incidents_without_verdict"`
	KnownNormal             int       `json:"known_normal"`
	FalseHints              int       `json:"false_hints"`
}

func (g *SiteGroup) add(known, unusual bool, label string) {
	g.Total++
	if label != "" {
		g.Reviewed++
	}
	if !known {
		g.NoVerdict++
		if label == "incident" {
			g.IncidentsWithoutVerdict++
		}
		return
	}
	g.Known++
	if unusual {
		g.Flagged++
	}
	// Only explicit decisions enter the two quality denominators.
	// Maintenance and unresolved reviews remain visible in coverage.
	switch label {
	case "incident":
		g.KnownIncidents++
		if unusual {
			g.ConfirmedHits++
		}
	case "legitimate", "false_positive":
		g.KnownNormal++
		if unusual {
			g.FalseHints++
		}
	}
}

func (s *Store) siteQuality(ctx context.Context) (SiteQuality, error) {
	out := SiteQuality{Limit: 1000, Groups: []*SiteGroup{}}
	rows, err := s.db.QueryContext(ctx, `SELECT e.received,e.data,coalesce(f.label,'')
 FROM events e LEFT JOIN feedback f ON f.event_seq=e.seq
 ORDER BY e.seq DESC LIMIT ?`, out.Limit)
	if err != nil {
		return SiteQuality{}, err
	}
	defer rows.Close()
	type key struct {
		id     string
		shadow bool
	}
	groups := make(map[key]*SiteGroup)
	for rows.Next() {
		var received int64
		var raw []byte
		var label string
		if err := rows.Scan(&received, &raw, &label); err != nil {
			return SiteQuality{}, err
		}
		out.Examined++
		var entry struct {
			Analysis struct {
				Models []struct {
					ModelID string `json:"model_id"`
					Shadow  bool   `json:"shadow"`
					Known   bool   `json:"known"`
					Unusual bool   `json:"unusual"`
				} `json:"models"`
			} `json:"analysis"`
		}
		if err := json.Unmarshal(raw, &entry); err != nil {
			return SiteQuality{}, err
		}
		if len(entry.Analysis.Models) != 1 {
			continue
		}
		m := entry.Analysis.Models[0]
		if !ValidSiteModelID(m.ModelID) {
			continue
		}
		k := key{m.ModelID, m.Shadow}
		t := time.UnixMilli(received).UTC()
		g := groups[k]
		if g == nil {
			g = &SiteGroup{ModelID: m.ModelID, Mode: "active", LastReceived: t}
			if m.Shadow {
				g.Mode = "shadow"
			}
			groups[k] = g
			out.Groups = append(out.Groups, g)
		}
		g.FirstReceived = t
		g.add(m.Known, m.Unusual, label)
	}
	return out, rows.Err()
}
