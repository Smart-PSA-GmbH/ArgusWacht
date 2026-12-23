// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package transformer

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"

	"feuerwache.local/monitor/internal/sequence"
)

// Both final actions and all seven intervening steps occur equally often.
// Even the full three-event frequency context cannot identify the export.
func TestSiteLongContext(t *testing.T) {
	const shared = " portal.select.ok portal.preview.ok portal.layout.ok portal.columns.ok portal.sort.ok portal.format.ok portal.confirm.ok "
	var rows [][]string
	for range 12 {
		for _, ending := range []string{" portal.close.ok", ""} {
			for _, via := range []string{"ssh.login.ok ", "rdp.login.ok ", "interactive.login.ok "} {
				if ending == "" && via == "interactive.login.ok " {
					via = ""
				}
				for _, kind := range []string{"roster", "vehicle"} {
					rows = append(rows, strings.Fields(via+"portal.read_"+kind+".ok"+shared+"portal.export_"+kind+".ok"+ending))
				}
			}
		}
	}
	m, r, err := TrainSite(t.Context(), rows)
	if err != nil {
		t.Fatal(err, r)
	}
	split, err := siteSplit(t.Context(), rows)
	if err != nil {
		t.Fatal(err)
	}
	var training strings.Builder
	for _, row := range split.train {
		training.WriteString(strings.Join(row, " ") + "\n")
	}
	baseline, err := sequence.Train(strings.NewReader(training.String()))
	if err != nil {
		t.Fatal(err)
	}
	for _, access := range []string{"rdp.login.ok ssh.login.ok ", "interactive.login.ok rdp.login.ok "} {
		for _, pair := range [][2]string{{"roster", "vehicle"}, {"vehicle", "roster"}} {
			history := strings.Fields(access + "portal.read_" + pair[0] + ".ok" + shared)
			a, b := "portal.export_"+pair[0]+".ok", "portal.export_"+pair[1]+".ok"
			p, ok := m.Score(history, a)
			q, known := m.Score(history, b)
			x, u := baseline.Score(history, a)
			y, v := baseline.Score(history, b)
			t.Logf("earlier read %s: matching %.5f, swapped %.5f, threshold %.5f, frequency %.5f/%.5f", pair[0], p, q, r.Threshold, x, y)
			if !ok || !known || !u || !v || x != y || p < r.Threshold || q >= r.Threshold {
				t.Fatal("missing long-range context")
			}
		}
	}
}

func TestSiteGradientAndAccelerator(t *testing.T) {
	m, r, err := TrainSite(t.Context(), siteSample())
	if err != nil {
		t.Fatal(err)
	}
	ids := []int{1, 2, 3, 4, 0, 1}
	next := []int{2, 3, 4, 0, 1, 2}
	grad := make([]float64, r.Parameters)
	loss := backwardWithPrior(m.weights, grad, r.Vocabulary, ids, next, m.transitions)
	check := func() float64 {
		var sum float64
		for i, tok := range next {
			sum -= math.Log(m.infer(ids[:i+1], tok)[tok])
		}
		return sum
	}
	if math.Abs(check()-loss) > 1e-10 {
		t.Fatal("teacher forcing disagrees with inference")
	}
	for i := 0; i < len(grad); i += 97 {
		const eps = 1e-5
		old := m.weights[i]
		m.weights[i] = old + eps
		plus := check()
		m.weights[i] = old - eps
		minus := check()
		m.weights[i] = old
		if math.Abs((plus-minus)/(2*eps)-grad[i]) > 1e-6 {
			t.Fatalf("gradient %d", i)
		}
	}
	if !slices.Equal(m.infer(ids, 2), m.WithDevice(testDevice{}, r.Threshold).infer(ids, 2)) {
		t.Fatal("missing transition prior on accelerated path")
	}
}

func TestSiteModelRejectsInvalidPrior(t *testing.T) {
	m, _, err := TrainSite(t.Context(), siteSample())
	if err != nil {
		t.Fatal(err)
	}
	raw := serialize(t, m)
	for _, change := range []func(*modelFile){
		func(f *modelFile) { f.Format = modelFormat },
		func(f *modelFile) { f.Transitions = nil },
		func(f *modelFile) { f.Transitions = f.Transitions[1:] },
		func(f *modelFile) { f.Transitions[0] = -1 },
		func(f *modelFile) { f.Transitions[0] = 1e6 },
	} {
		var file modelFile
		if err = json.Unmarshal(raw, &file); err != nil {
			t.Fatal(err)
		}
		change(&file)
		file.Checksum, err = file.checksum()
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(file)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = Load(bytes.NewReader(data)); err == nil {
			t.Fatal("invalid transition data accepted")
		}
	}
}

func TestSiteFinalEvaluationDoesNotTuneModel(t *testing.T) {
	rows := siteSample()
	m, r, err := TrainSite(t.Context(), rows)
	if err != nil {
		t.Fatal(err)
	}
	for i := 10; i < len(rows); i += 12 {
		for j := i; j < i+2; j++ {
			rows[j] = append([]string{"ssh.login.ok", "rdp.login.ok", "keycloak.login.ok", "javascript.dashboard_open.ok"}, rows[j]...)
		}
	}
	_, other, err := TrainSite(t.Context(), rows)
	if !errors.Is(err, ErrSiteValidation) || other.Threshold != r.Threshold || other.Epochs != r.Epochs || other.After != r.After {
		t.Fatalf("final data influenced selection or calibration: %v %+v", err, other)
	}
	if m == nil {
		t.Fatal("missing reference")
	}
}

func TestSiteQualityChecks(t *testing.T) {
	r := SiteReport{Vocabulary: 12, Known: 100, Flagged: 10, ValidationLoss: 1, BaselineLoss: 1.5}
	if err := r.checkQuality(); err != nil {
		t.Fatal(err)
	}
	r.Flagged++
	if !errors.Is(r.checkQuality(), ErrSiteValidation) {
		t.Fatal("noisy model accepted")
	}
	r.Flagged = 0
	r.ValidationLoss = r.BaselineLoss
	if !errors.Is(r.checkQuality(), ErrSiteValidation) {
		t.Fatal("no benefit over unconditional counts")
	}
}

func TestSiteReportMatchesTraining(t *testing.T) {
	m, r, err := TrainSite(t.Context(), siteSample())
	if err != nil || !m.ValidSiteReport(&r) {
		t.Fatal(r, err)
	}
	for _, change := range []func(*SiteReport){
		func(r *SiteReport) { r.Epochs++ },
		func(r *SiteReport) { r.Known, r.Unseen = r.Validation*Window, 1 },
		func(r *SiteReport) { r.CalibrationKnown, r.CalibrationUnseen = r.Calibration*Window, 1 },
		func(r *SiteReport) { r.ValidationNovel = 0 },
		func(r *SiteReport) { r.ValidationNovel = r.ValidationUnique + 1 },
		func(r *SiteReport) { r.Parameters++ },
		func(r *SiteReport) { r.Calibration = 0 },
		func(r *SiteReport) { r.CalibrationUnique = r.CalibrationKnown + 1 },
		func(r *SiteReport) { r.Threshold = .00001 },
		func(r *SiteReport) { r.Flagged = r.Known },
		func(r *SiteReport) { r.Vocabulary++ },
		func(r *SiteReport) { r.ValidationLoss = r.BaselineLoss },
	} {
		copy := r
		change(&copy)
		if m.ValidSiteReport(&copy) {
			t.Fatal("accepted inconsistent saved calibration", copy)
		}
	}
}

func TestSiteRejectsFinalChecksThatOnlyRepeatTrainingPrefixes(t *testing.T) {
	rows := siteSample()
	for i := 10; i < len(rows); i += 12 {
		for j := i; j < i+2; j++ {
			// New complete sessions, but every scored step is already a training example.
			rows[j] = rows[j-10][:len(rows[j-10])-1]
		}
	}
	m, report, err := TrainSite(t.Context(), rows)
	if m != nil || !errors.Is(err, ErrInsufficientSiteData) || report.ValidationUnique != 5 || report.ValidationNovel != 0 {
		t.Fatalf("repeated prefixes accepted as new steps: %v %+v", err, report)
	}
}
