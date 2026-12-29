// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package incidents

import "time"

// Repetitions describes additional archived events, never the displayed
// original. It is calculated for the compact list only, not at ingestion.
type Repetitions struct {
	Count          int       `json:"count"`
	LastAt         time.Time `json:"last_at"`
	FalsePositives int       `json:"false_positives"`
}

// The signature includes host generation, identity, scope, decision and
// delivery settings. An ID alone misses the first cycles before the detector
// established a cadence. Use the same signature across those cycles and
// start a new display group at EVERY unsuppressed warning. A suppressed row
// with its own receipt or a different review always remains independent.
const withRepetitions = `WITH repeats AS NOT MATERIALIZED (
 SELECT p.event_seq AS child, p.signature, e.at AS happened, review.label AS verdict
 FROM pattern_events p JOIN events e ON e.seq=p.event_seq
 LEFT JOIN feedback review ON review.event_seq=p.event_seq
 WHERE p.dispatched=0 AND e.level=1 AND e.alarm='' AND e.messenger=''
 AND (review.label IS NULL OR review.label='false_positive')
 AND json_extract(CAST(e.data AS TEXT),'$.local_alarm') IS NULL
 AND json_extract(CAST(e.data AS TEXT),'$.risk')='medium'
 AND json_extract(CAST(e.data AS TEXT),'$.route')='messenger'
 AND json_extract(CAST(e.data AS TEXT),'$.result')<>'failed'
 AND json_extract(CAST(e.data AS TEXT),'$.action')<>'sudo_failure'
 AND json_extract(CAST(e.data AS TEXT),'$.rule') NOT IN ('repeated_login_failures','brute_force','sudo_failures')
) `

// Apply before the page cursor and LIMIT. If retention removed the original,
// the remaining rows are visible individually again.
const omitRepetitions = ` AND NOT EXISTS (
 SELECT 1 FROM repeats r WHERE r.child=events.seq
 AND EXISTS (SELECT 1 FROM pattern_events prior
   WHERE prior.signature=r.signature AND prior.dispatched=1 AND prior.event_seq<r.child)
)`

// Both the drill-down and the counts use the same indexed, half-open range.
// No separate history or additional writes are necessary for older archives.
const repetitionRange = ` FROM pattern_events original JOIN repeats r
 ON r.signature=original.signature AND r.child>original.event_seq
 AND r.child<coalesce((SELECT after.event_seq FROM pattern_events after
   WHERE after.signature=original.signature AND after.dispatched=1 AND after.event_seq>original.event_seq
   ORDER BY after.event_seq LIMIT 1),9223372036854775807)
 WHERE original.dispatched=1 AND original.event_seq=`

const repetitionSummary = `,(SELECT json_array(count(*),coalesce(max(r.happened),0),
 count(*) FILTER (WHERE r.verdict='false_positive'))` + repetitionRange + `events.seq HAVING count(*)>0)`

const onlyRepetitions = ` AND events.seq IN (SELECT ? UNION ALL SELECT r.child` + repetitionRange + `?)`
