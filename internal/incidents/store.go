// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Package incidents stores normalized events, the short-lived context used
// after restarts, and per-channel HTTP acceptance. It never stores endpoints.
package incidents

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"feuerwache.local/monitor/internal/policy"
	_ "modernc.org/sqlite"
)

type Event struct {
	// Only the local training reader needs this grouping key. It is
	// removed before returning events to the web administration.
	TrainingKey string       `json:"training_key,omitempty"`
	Successful  bool         `json:"successful,omitempty"`
	Analysis    *Analysis    `json:"analysis,omitempty"`
	Seq         int64        `json:"seq"`
	ID          string       `json:"id"`
	At          time.Time    `json:"at"`
	Host        string       `json:"host"`
	Service     string       `json:"service"`
	Action      string       `json:"action"`
	Account     string       `json:"account"`
	Linked      bool         `json:"linked,omitempty"`
	Principal   string       `json:"-"`
	IP          string       `json:"ip"`
	Scope       string       `json:"scope"`
	Result      string       `json:"result"`
	Risk        string       `json:"risk"`
	Rule        string       `json:"rule"`
	Reason      string       `json:"reason"`
	Route       string       `json:"route"`
	Suppressed  bool         `json:"suppressed"`
	LocalAlarm  string       `json:"local_alarm,omitempty"`
	Alarm       string       `json:"alarm"`
	Messenger   string       `json:"messenger"`
	Feedback    *Feedback    `json:"feedback,omitempty"`
	Pattern     *Pattern     `json:"pattern,omitempty"`
	Repetitions *Repetitions `json:"repetitions,omitempty"`

	IPOrigin
	IPPublic         bool   `json:"ip_public,omitempty"`
	IPCountryCurrent bool   `json:"ip_country_current,omitempty"`
	IPASN            uint32 `json:"ip_asn,omitempty"`
	IPNetwork        string `json:"ip_network,omitempty"`
	IPPrefix         string `json:"ip_prefix,omitempty"`
	IPNetworkEdition string `json:"ip_network_edition,omitempty"`
}

type Retention struct {
	Normal   int `json:"normal"`
	Warning  int `json:"warning"`
	Incident int `json:"incident"`
	Receipts int `json:"receipts"`
}

type Store struct {
	db        *sql.DB
	retention Retention
}

const schema = `
PRAGMA busy_timeout=5000;
PRAGMA journal_mode=WAL;
PRAGMA synchronous=FULL;
PRAGMA secure_delete=ON;
CREATE TABLE IF NOT EXISTS availability (
 host TEXT NOT NULL,
 service TEXT NOT NULL,
 state BLOB NOT NULL,
 PRIMARY KEY(host,service)
);
CREATE TABLE IF NOT EXISTS events (
 seq INTEGER PRIMARY KEY AUTOINCREMENT,
 id TEXT NOT NULL UNIQUE,
 received INTEGER NOT NULL,
 at INTEGER NOT NULL,
 host TEXT NOT NULL,
 account TEXT NOT NULL,
 actor BLOB,
 level INTEGER NOT NULL,
 data BLOB NOT NULL,
 resume BLOB,
 alarm TEXT NOT NULL,
 messenger TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS feedback (
 event_seq INTEGER PRIMARY KEY REFERENCES events(seq) ON DELETE CASCADE,
 label TEXT NOT NULL CHECK (label IN ('legitimate','incident','false_positive','maintenance','unclear')),
 revision INTEGER NOT NULL CHECK (revision>0),
 updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS feedback_recent ON feedback(updated_at,event_seq);
CREATE INDEX IF NOT EXISTS feedback_label ON feedback(label,event_seq);
CREATE INDEX IF NOT EXISTS events_age ON events(level,received);
CREATE INDEX IF NOT EXISTS events_host ON events(host,seq);
CREATE INDEX IF NOT EXISTS events_account ON events(account,seq);
CREATE INDEX IF NOT EXISTS events_actor ON events(actor,seq) WHERE actor IS NOT NULL;
CREATE INDEX IF NOT EXISTS events_time ON events(at);
CREATE INDEX IF NOT EXISTS events_window ON events(received) WHERE resume IS NOT NULL;
CREATE INDEX IF NOT EXISTS events_pending ON events(seq) WHERE alarm='pending' OR messenger='pending';
CREATE TABLE IF NOT EXISTS pattern_events (
 event_seq INTEGER PRIMARY KEY REFERENCES events(seq) ON DELETE CASCADE,
 signature BLOB NOT NULL,
 paired INTEGER NOT NULL,
 dispatched INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS pattern_recent ON pattern_events(signature,event_seq);
CREATE INDEX IF NOT EXISTS pattern_dispatched ON pattern_events(signature,event_seq) WHERE dispatched=1;
`

func Open(state string) (*Store, error) {
	if state == "" {
		return nil, errors.New("Datenverzeichnis für Sicherheitsvorfälle fehlt")
	}
	if err := os.MkdirAll(state, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(state)
	if err != nil || !info.IsDir() || (runtime.GOOS != "windows" && info.Mode().Perm()&0022 != 0) {
		return nil, errors.New("Datenverzeichnis muss vor fremden Änderungen geschützt sein")
	}
	r := Retention{Normal: 30, Warning: 90, Incident: 365, Receipts: 365}
	if b, err := os.ReadFile(filepath.Join(state, "retention.json")); err == nil {
		var next Retention
		if len(b) > 4096 || policy.DecodeJSON(b, &next) != nil || min(next.Normal, next.Warning, next.Incident, next.Receipts) < 1 || max(next.Normal, next.Warning, next.Incident, next.Receipts) > 3650 {
			return nil, errors.New("retention.json benötigt normal, warning, incident und receipts in ganzen Tagen von 1 bis 3650")
		}
		r = next
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	path, err := filepath.Abs(filepath.Join(state, "incidents.sqlite"))
	if err != nil {
		return nil, err
	}
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		info, err := os.Lstat(path + suffix)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
			return nil, errors.New("Sicherheitsdatenbank und private Dateirechte prüfen")
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = f.Close(); err != nil {
		return nil, err
	}
	path = filepath.ToSlash(path)
	if runtime.GOOS == "windows" {
		path = "/" + path
	}
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "mode=rw&_pragma=busy_timeout(5000)&_pragma=synchronous(FULL)&_pragma=secure_delete(ON)&_pragma=foreign_keys(ON)"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, retention: r}
	if _, err = db.Exec(schema); err == nil {
		err = s.Prune(time.Now())
	}
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("Ereignisdatenbank öffnen: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Public history and transient replay data are committed in the same row.
// The timestamp for expiry is local receipt time, independent of host clocks.
func (s *Store) Add(e Event, resume []byte) error {
	if e.Pattern == nil || e.Pattern.signature == nil {
		return addEvent(s.db, e, resume)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := addEvent(tx, e, resume); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO pattern_events(event_seq,signature,paired,dispatched)
 VALUES(last_insert_rowid(),?,?,?)`, e.Pattern.signature, e.Pattern.paired, !e.Suppressed); err != nil {
		return err
	}
	return tx.Commit()
}

func addEvent(q interface {
	Exec(string, ...any) (sql.Result, error)
}, e Event, resume []byte) error {
	if e.LocalAlarm != "" && !validLocalAlarm(e.LocalAlarm) {
		return errLocalAlarm
	}
	level := 0
	switch e.Risk {
	case "critical":
		level = 2
	case "medium", "high":
		level = 1
	case "low":
	default:
		return errors.New("unbekannte Risikostufe")
	}
	var actor []byte
	e.Linked = e.Principal != ""
	if e.Linked {
		key := sha256.Sum256([]byte(e.Principal))
		actor = key[:]
	}
	e.Repetitions = nil // Calculated from the current archive on read.
	e.Feedback = nil    // Only an administrator can review an archived event.
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_, err = q.Exec(`INSERT INTO events(id,received,at,host,account,actor,level,data,resume,alarm,messenger)
 VALUES(?,?,?,?,?,?,?,?,?,?,?)`, e.ID, time.Now().UnixMilli(), e.At.UnixMilli(), e.Host, e.Account, actor, level, b, resume, e.Alarm, e.Messenger)
	return err
}

var errLocalAlarm = errors.New("Ungültiger Status der lokalen Alarmierung")

func validLocalAlarm(status string) bool {
	return status == "queued" || status == "failed" || status == "no_devices"
}

// SetLocalAlarm records local availability, not receipt by a device. Updating
// the JSON in place preserves unknown fields and keeps HTTP receipts separate.
// The same statement prevents a late failure from undoing a successful queue.
func (s *Store) SetLocalAlarm(id, status string) error {
	if !validLocalAlarm(status) {
		return errLocalAlarm
	}
	result, err := s.db.Exec(`UPDATE events SET data=CASE
 WHEN json_extract(CAST(data AS TEXT),'$.local_alarm')='queued' THEN data
 ELSE CAST(json_set(CAST(data AS TEXT),'$.local_alarm',?) AS BLOB)
 END WHERE id=?`, status, id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return ErrEventMissing
	}
	return err
}

func (s *Store) Exists(id string) (bool, error) {
	var found bool
	err := s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM events WHERE id=?)", id).Scan(&found)
	return found, err
}

// Restore visits the short-term context only. No callbacks may query the store.
func (s *Store) Restore(now time.Time, visit func(string, time.Time, []byte) error) error {
	rows, err := s.db.Query(`SELECT id,received,resume FROM events WHERE resume IS NOT NULL AND received>=? ORDER BY seq`, now.Add(-time.Hour).UnixMilli())
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var ms int64
		var b []byte
		if err := rows.Scan(&id, &ms, &b); err != nil {
			return err
		}
		if err := visit(id, time.UnixMilli(ms), b); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (s *Store) Prune(now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("UPDATE events SET resume=NULL WHERE resume IS NOT NULL AND received<?", now.Add(-time.Hour).UnixMilli()); err != nil {
		return err
	}
	for level, days := range []int{s.retention.Normal, s.retention.Warning, s.retention.Incident} {
		if _, err = tx.Exec(`DELETE FROM events WHERE level=? AND received<? AND alarm!='pending' AND messenger!='pending'`, level, now.Add(-time.Duration(days)*24*time.Hour).UnixMilli()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type Filter struct {
	Level, Host, Account, Feedback string
	Since, Until                   time.Time
	Before                         int64
	RelatedTo, RepeatOf            int64
	Compact                        bool
	Limit                          int
}
type Page struct {
	Available bool      `json:"available"`
	Items     []Event   `json:"items"`
	Next      int64     `json:"next"`
	Pending   int       `json:"pending"`
	Retention Retention `json:"retention"`
}

var ErrFilter = errors.New("Filter oder Zeitraum für Sicherheitsvorfälle prüfen")

func (s *Store) List(ctx context.Context, f Filter) (Page, error) {
	page := Page{Items: []Event{}}
	if s == nil {
		return page, nil
	}
	if f.Limit == 0 {
		f.Limit = 50
	}
	if f.Limit < 1 || f.Limit > 100 || f.Before < 0 || f.RelatedTo < 0 || len(f.Host) > 63 || len(f.Account) > 512 || (!f.Until.IsZero() && f.Since.After(f.Until)) {
		return page, ErrFilter
	}
	if f.RepeatOf < 0 || f.Compact && (f.RepeatOf != 0 || f.Level != "" && f.Level != "incident" ||
		f.Feedback != "" || !f.Since.IsZero() || !f.Until.IsZero() || f.RelatedTo != 0) {
		return page, ErrFilter
	}
	query := `SELECT seq,data,alarm,messenger,coalesce(f.label,''),coalesce(f.revision,0),coalesce(f.updated_at,0)`
	if f.Compact || f.RepeatOf > 0 {
		query = withRepetitions + query
	}
	if f.Compact {
		query += repetitionSummary
	} else {
		query += ",NULL"
	}
	query += ` FROM events LEFT JOIN feedback f ON f.event_seq=events.seq WHERE 1=1`
	var args []any
	if f.Compact {
		query += omitRepetitions
	} else if f.RepeatOf > 0 {
		query += onlyRepetitions
		args = append(args, f.RepeatOf, f.RepeatOf)
	}
	switch f.Level {
	case "", "incident":
		query += " AND level>0"
	case "critical":
		query += " AND level=2"
	case "all":
	case "pending":
		query += " AND (alarm='pending' OR messenger='pending')"
	default:
		return page, ErrFilter
	}
	add := func(clause string, value any) { query += " AND " + clause; args = append(args, value) }
	switch f.Feedback {
	case "":
	case "unreviewed":
		query += " AND f.event_seq IS NULL"
	default:
		if !validFeedbackLabel(f.Feedback) {
			return page, ErrFilter
		}
		add("f.label=?", f.Feedback)
	}
	if f.Before > 0 {
		add("seq<?", f.Before)
	}
	if f.RelatedTo > 0 {
		add("actor=(SELECT actor FROM events WHERE seq=?)", f.RelatedTo)
	}
	if f.Host != "" {
		add("host=?", f.Host)
	}
	if f.Account != "" {
		add("account=?", f.Account)
	}
	if !f.Since.IsZero() {
		add("at>=?", f.Since.UnixMilli())
	}
	if !f.Until.IsZero() {
		add("at<=?", f.Until.UnixMilli())
	}
	query += " ORDER BY seq DESC LIMIT ?"
	args = append(args, f.Limit+1)
	page.Available = true
	page.Retention = s.retention
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM events WHERE alarm='pending' OR messenger='pending'`).Scan(&page.Pending); err != nil {
		return Page{}, err
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(page.Items) == f.Limit {
			page.Next = page.Items[len(page.Items)-1].Seq
			break
		}
		var e Event
		var data, summary []byte
		var seq, updated int64
		var review Feedback
		var alarm, messenger string
		if err := rows.Scan(&seq, &data, &alarm, &messenger, &review.Label, &review.Revision, &updated, &summary); err != nil {
			return Page{}, err
		}
		if err := json.Unmarshal(data, &e); err != nil {
			return Page{}, err
		}
		e.Repetitions = nil
		if summary != nil {
			var totals [3]int64
			if err := json.Unmarshal(summary, &totals); err != nil {
				return Page{}, err
			}
			e.Repetitions = &Repetitions{Count: int(totals[0]), LastAt: time.UnixMilli(totals[1]).UTC(), FalsePositives: int(totals[2])}
		}
		e.TrainingKey = ""
		e.sourceDetails()
		e.Seq, e.Alarm, e.Messenger = seq, alarm, messenger
		e.Feedback = nil
		if review.Revision > 0 {
			review.UpdatedAt = time.UnixMilli(updated).UTC()
			e.Feedback = &review
		}
		if alarm != "" && messenger != "" {
			e.Route = "both"
		}
		page.Items = append(page.Items, e)
	}
	return page, rows.Err()
}
