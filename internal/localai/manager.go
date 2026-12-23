// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Package localai manages a private, site-trained event transformer. The
// scheduler never promotes a model or replaces one in active service.
package localai

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/incidents"
	"feuerwache.local/monitor/internal/transformer"
)

type Source interface {
	TrainingSessions(context.Context) ([][]string, error)
}

type Status struct {
	Mode      string                  `json:"mode"`
	ModelID   string                  `json:"model_id,omitempty"`
	Version   string                  `json:"version"`
	Busy      bool                    `json:"busy"`
	Error     string                  `json:"error,omitempty"`
	Available int                     `json:"available"`
	Patterns  int                     `json:"patterns"`
	TrainedAt string                  `json:"trained_at,omitempty"`
	Report    *transformer.SiteReport `json:"report,omitempty"`
	Seen      uint64                  `json:"seen"`
	Scored    uint64                  `json:"scored"`
	Flagged   uint64                  `json:"flagged"`

	ResourceClasses bool `json:"resource_classes,omitempty"`
}

// The decision threshold must always travel with the exact same weights.
// The checksum covers the operating mode and calibration as well as weights.
type snapshot struct {
	Mode      string                  `json:"mode"`
	ModelID   string                  `json:"model_id,omitempty"`
	TrainedAt string                  `json:"trained_at,omitempty"`
	Report    *transformer.SiteReport `json:"report,omitempty"`
	Model     json.RawMessage         `json:"model,omitempty"`
	Checksum  string                  `json:"sha256,omitempty"`

	ResourceClasses bool `json:"resource_classes,omitempty"`
}

func (s snapshot) digest() (string, error) {
	s.Checksum = ""
	body, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), nil
}

type device interface {
	transformer.Accelerator
	Clear()
}

type Manager struct {
	device  device
	mu      sync.Mutex
	path    string
	request chan struct{}
	status  Status
	model   *transformer.Model
}

var errState = errors.New("Lokaler KI-Stand fehlt oder ist ungültig. Datei und Zugriffsrechte prüfen")

func Open(state string) (*Manager, error) {
	m := &Manager{
		path:    filepath.Join(state, "site-model.json"),
		request: make(chan struct{}, 1),
		status:  Status{Mode: "collecting", Version: rand.Text()},
	}
	info, err := os.Lstat(m.path)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil || !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
		return nil, errState
	}
	f, err := os.Open(m.path)
	if err != nil {
		return nil, errState
	}
	defer f.Close()
	const maxFile = 4 << 20
	data, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil || len(data) > maxFile {
		return nil, errState
	}
	var saved snapshot
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&saved) != nil || dec.Decode(new(any)) != io.EOF {
		return nil, errState
	}
	digest, err := saved.digest()
	if err != nil || saved.Checksum != digest {
		return nil, errState
	}
	switch saved.Mode {
	case "disabled":
	case "collecting":
		if len(saved.Model) != 0 {
			return nil, errState
		}
	case "active", "shadow":
		if len(saved.Model) == 0 {
			return nil, errState
		}
	default:
		return nil, errState
	}
	if len(saved.Model) > 0 {
		r := saved.Report
		if _, err := time.Parse(time.RFC3339, saved.TrainedAt); err != nil {
			return nil, errState
		}
		m.model, err = transformer.Load(bytes.NewReader(saved.Model))
		if err != nil || !m.model.ValidSiteReport(r) {
			return nil, errState
		}
		// Old snapshots predate per-fit IDs. Derive a stable identifier once,
		// independent of mode, without rewriting the state file at startup.
		if saved.ModelID == "" {
			legacy := saved
			legacy.Mode = ""
			sum, err := legacy.digest()
			if err != nil {
				return nil, errState
			}
			saved.ModelID = sum[:16]
		}
		if !incidents.ValidSiteModelID(saved.ModelID) {
			return nil, errState
		}
		m.status.ModelID = saved.ModelID
		m.status.ResourceClasses = saved.ResourceClasses
		m.status.Report = r
		m.status.TrainedAt = saved.TrainedAt
		m.status.Available, m.status.Patterns = r.Sessions, r.Patterns
	} else if saved.Report != nil || saved.TrainedAt != "" || saved.ModelID != "" || saved.ResourceClasses {
		return nil, errState
	}
	m.status.Mode = saved.Mode
	return m, nil
}

func (m *Manager) save(s Status, model *transformer.Model) error {
	file := snapshot{Mode: s.Mode, ModelID: s.ModelID, TrainedAt: s.TrainedAt, Report: s.Report, ResourceClasses: s.ResourceClasses}
	if model != nil {
		var buf bytes.Buffer
		if err := model.Save(&buf); err != nil {
			return err
		}
		file.Model = buf.Bytes()
	}
	digest, err := file.digest()
	if err != nil {
		return err
	}
	file.Checksum = digest
	tmp, err := os.CreateTemp(filepath.Dir(m.path), ".site-model-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	err = json.NewEncoder(tmp).Encode(file)
	if err == nil {
		err = tmp.Sync()
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), m.path)
}

// UseDevice runs before the first event or training job.
func (m *Manager) UseDevice(a device) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.device = a
	if m.model != nil {
		m.model = m.model.WithDevice(a, m.status.Report.Threshold)
	}
}

func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.status
	if s.Report != nil {
		r := *s.Report
		s.Report = &r
	}
	return s
}

func (m *Manager) Name() string {
	switch m.Status().Mode {
	case "active":
		return "ArgusWacht · lokaler Transformer"
	case "shadow":
		return "ArgusWacht · lokaler Transformer im Testbetrieb"
	case "collecting":
		return "Lokale KI · Lernphase"
	default:
		return ""
	}
}

func (m *Manager) Action(action, version string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.status.Version != version || m.status.Busy {
		return errors.New("Stand der KI hat sich geändert. Bitte neu laden")
	}
	s, model := m.status, m.model
	switch {
	case action == "train" && (s.Mode == "collecting" || s.Mode == "shadow"):
		m.schedule()
		return nil
	case action == "activate" && s.Mode == "shadow":
		s.Mode = "active"
	case action == "shadow" && s.Mode == "active":
		s.Mode = "shadow"
	case action == "disable" && s.Mode != "disabled":
		s.Mode = "disabled"
	case action == "enable" && s.Mode == "disabled":
		s.Mode = "collecting"
		if model != nil {
			s.Mode = "shadow"
		}
	case action == "delete" && s.Mode == "disabled" && model != nil:
		s = Status{Mode: "disabled"}
		model = nil
	default:
		return errors.New("Diese Aktion ist für den aktuellen KI-Stand nicht verfügbar")
	}
	if err := m.save(s, model); err != nil {
		return errors.New("KI-Stand konnte nicht gespeichert werden")
	}
	s.Error = ""
	s.Version = rand.Text()
	m.status, m.model = s, model
	if action == "delete" && m.device != nil {
		m.device.Clear()
	}
	if s.Mode == "collecting" {
		m.schedule()
	}
	return nil
}

func (m *Manager) schedule() {
	m.status.Busy = true
	m.status.Error = ""
	m.status.Version = rand.Text()
	m.request <- struct{}{}
}

// Run owns all training jobs. Training and validation never hold the inference
// lock and cannot block normal event processing or open network connections.
func (m *Manager) Run(ctx context.Context, source Source) {
	tick := time.NewTicker(15 * time.Minute)
	defer tick.Stop()
	auto := func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if !m.status.Busy && m.status.Mode == "collecting" {
			m.schedule()
		}
	}
	auto()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			auto()
		case <-m.request:
			m.fit(ctx, source)
		}
	}
}

func (m *Manager) Tracking() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status.Mode != "disabled"
}

func (m *Manager) fit(ctx context.Context, source Source) {
	work, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	rows, err := source.TrainingSessions(work)
	var candidate *transformer.Model
	var report transformer.SiteReport
	if err == nil {
		candidate, report, err = transformer.TrainSite(work, rows)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.status
	s.Busy = false
	s.Available, s.Patterns = report.Sessions, report.Patterns
	s.Version = rand.Text()
	switch {
	case ctx.Err() != nil:
		m.status = s
		return
	case errors.Is(err, transformer.ErrInsufficientSiteData):
		s.Error = "Für das Training fehlen noch geeignete Abläufe oder auswertbare Übergänge in den getrennten Prüfgruppen."
		if report.ValidationUnique != 0 && report.ValidationNovel == 0 {
			s.Error = "Alle Schritte der Abschlussprüfung kamen bereits in früheren Abläufen vor. Weitere unterschiedliche Sitzungen abwarten."
		}
	case errors.Is(err, transformer.ErrSiteValidation):
		s.Error = "Die Kontrollfälle reichen für ein verlässliches Modell noch nicht aus."
		if report.Flagged*10 > report.Known {
			s.Error = "Über 10 % der auswertbaren Schritte in der Abschlussprüfung waren auffällig. Das neue Modell wurde verworfen."
		}
	case err != nil || work.Err() != nil:
		s.Error = "Training abgebrochen. Ereignisarchiv und Ressourcen prüfen."
	default:
		// The action token changes with every status update. The model ID
		// changes only when a new candidate has been saved successfully.
		var id [8]byte
		rand.Read(id[:])
		next := Status{Mode: "shadow", ResourceClasses: true, Version: s.Version, ModelID: hex.EncodeToString(id[:]),
			Available: s.Available, Patterns: s.Patterns, Report: &report, TrainedAt: time.Now().UTC().Format(time.RFC3339)}
		if m.save(next, candidate) == nil {
			m.status, m.model = next, candidate.WithDevice(m.device, report.Threshold)
			return
		}
		s.Error = "Modell konnte nicht gespeichert werden."
	}
	m.status = s
}

func (m *Manager) ContextSize() int { return transformer.Window }

func (m *Manager) Score(history []string, next string) (float64, bool) {
	v := m.Predict(history, next)
	return v.Probability, v.Known
}

func (m *Manager) Predict(history []string, next string) incidents.ModelValue {
	v, _ := m.PredictSite(history, next)
	return v
}

// PredictSite returns the exact sequence used for the archived explanation.
// Keep the monitor's context classified even while an older model is active
// so a newly trained model gets the same context live and after a restart.
func (m *Manager) PredictSite(history []string, next string) (incidents.ModelValue, []string) {
	m.mu.Lock()
	s, model := m.status, m.model
	m.mu.Unlock()
	if model == nil || s.Mode == "disabled" {
		return incidents.ModelValue{}, nil
	}
	history = history[max(0, len(history)-transformer.Window):]
	sequence := make([]string, len(history)+1)
	copy(sequence, history)
	sequence[len(history)] = next
	if !s.ResourceClasses {
		for i, token := range sequence {
			sequence[i] = event.LegacySequenceToken(token)
		}
	}
	v := incidents.ModelValue{ModelID: s.ModelID, Name: "ArgusWacht · lokaler Transformer", Shadow: s.Mode == "shadow", Threshold: s.Report.Threshold}
	knownHistory := model.KnownHistory(sequence[:len(history)])
	v.Probability, v.Known, v.Expected = model.Predict(knownHistory, sequence[len(history)])
	sequence = sequence[len(history)-len(knownHistory):]
	v.Unusual = v.Known && v.Probability < v.Threshold
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.model != model || m.status.Mode == "disabled" {
		return incidents.ModelValue{}, nil
	}
	// A concurrent pause or promotion must not release an in-flight score
	// under a mode which the operator has just changed.
	v.Shadow = v.Shadow || m.status.Mode != "active" || s.Version != m.status.Version
	m.status.Seen++
	if v.Known {
		m.status.Scored++
	}
	if v.Unusual {
		m.status.Flagged++
	}
	return v, sequence
}
