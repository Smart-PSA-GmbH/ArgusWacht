// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"fmt"
	"slices"

	"feuerwache.local/monitor/internal/incidents"
	"feuerwache.local/monitor/internal/transformer"
)

// Combine preserves single-model operation and uses the longer window for a
// pair. Each predictor receives only the tail that fits its own context.
func Combine(transformer, frequency Scorer) Scorer {
	if transformer == nil {
		return frequency
	}
	if frequency == nil {
		return transformer
	}
	return &hybrid{transformer, frequency}
}

type hybrid struct {
	transformer, frequency Scorer
}

func (h *hybrid) Name() string {
	return "Hybrid · " + h.transformer.Name() + " + " + h.frequency.Name()
}
func (h *hybrid) ContextSize() int {
	return max(h.transformer.ContextSize(), h.frequency.ContextSize())
}

// The maximum is a decision statistic, not a probability distribution. It
// falls below the threshold exactly when all available predictions do.
func (h *hybrid) Score(history []string, next string) (float64, bool) {
	return predict(h, history, next).statistic()
}

// Compare scores both inputs exactly once for the offline control set. Use
// the same per-model windows and abstention policy as the live monitor.
func Compare(models [2]Scorer, history []string, next string) ([2]incidents.ModelValue, float64, bool) {
	var values [2]incidents.ModelValue
	for i, model := range models {
		if model != nil {
			values[i] = predictOne(model, history, next)
		}
	}
	p, known := predictions(values[:]).statistic()
	return values, p, known
}

type predictions []incidents.ModelValue

func predictOne(m Scorer, history []string, next string) incidents.ModelValue {
	history = history[max(0, len(history)-m.ContextSize()):]
	if managed, ok := m.(interface {
		Predict([]string, string) incidents.ModelValue
	}); ok {
		return managed.Predict(history, next)
	}
	v := incidents.ModelValue{Name: m.Name()}
	var p float64
	var ok bool
	if neural, isModel := m.(*transformer.Model); isModel {
		p, ok, v.Expected = neural.Predict(history, next)
	} else {
		p, ok = m.Score(history, next)
	}
	if ok && p >= 0 && p <= 1 {
		v.Known, v.Probability, v.Unusual = true, p, p < UnusualThreshold
	}
	return v
}

func predict(model Scorer, history []string, next string) predictions {
	if pair, ok := model.(*hybrid); ok {
		return predictions{predictOne(pair.transformer, history, next), predictOne(pair.frequency, history, next)}
	}
	v := predictOne(model, history, next)
	if v.Name == "" {
		return nil
	}
	return predictions{v}
}

func (v predictions) signal() (float64, bool) {
	if len(v) == 1 {
		return v[0].Probability, v[0].Known && v[0].Unusual && !v[0].Shadow
	}
	p, known := v.statistic()
	return p, known && p < UnusualThreshold
}

func (v predictions) statistic() (float64, bool) {
	var value float64
	known := false
	for _, m := range v {
		if m.Known {
			value = max(value, m.Probability)
			known = true
		}
	}
	return value, known
}

func (v predictions) split() bool {
	return len(v) == 2 && v[0].Known && v[1].Known && v[0].Unusual != v[1].Unusual
}

func (v predictions) explain() string {
	if len(v) == 0 {
		return ""
	}
	p, known := v.statistic()
	switch {
	case len(v) == 1 && v[0].Shadow:
		return "Testbetrieb der lokalen KI. Das Modellurteil beeinflusst weder die Risikostufe noch den Versand."
	case !known:
		return "Für diese Aktion fehlt ein auswertbarer Vergleich."
	case v.split():
		return "Die Modelle sind sich uneinig. Allein daraus entsteht keine Warnung. Der Vorgang wird nicht als Normalverhalten gelernt."
	case len(v) == 2 && (!v[0].Known || !v[1].Known):
		return "Nur ein Modell kann die Aktion bewerten. Sein Ergebnis gilt für den Modellhinweis."
	case len(v) == 2 && p < UnusualThreshold:
		return "Beide Modelle bewerten diese Aktion als ungewöhnlich."
	case len(v) == 2:
		return "Beide Modelle bewerten diese Aktion als unauffällig."
	default:
		return "Ein Sequenzmodell ist aktiv."
	}
}

// The category and routing are decided by the existing rules. The numeric
// score orders the observations within that category for local review.
func (d decision) analysis(risk string) *incidents.Analysis {
	a := &incidents.Analysis{Models: append([]incidents.ModelValue{}, d.predictions...), Sequence: slices.Clone(d.labels), Explanation: d.predictions.explain()}
	if d.shortGap {
		a.Explanation += " Laut Zeitstempeln lagen die beiden letzten Ereignisse auf demselben Server weniger als eine Minute auseinander."
	}
	if len(d.predictions) == 2 {
		p, ok := d.predictions.statistic()
		a.Combined = &incidents.JointVerdict{Known: ok, Unusual: ok && p < UnusualThreshold}
	}
	if a.Sequence == nil {
		a.Sequence = []string{}
	}
	limit := 29
	add := func(label string, points int) {
		points = min(points, limit-a.Score)
		if points > 0 || len(a.Factors) == 0 {
			a.Factors = append(a.Factors, incidents.Factor{Label: label, Points: points})
			a.Score += points
		}
	}
	switch risk {
	case "critical":
		limit = 100
		add("Kritischer Regelbefund", 80)
	case "high":
		limit = 79
		add("Hohe Risikostufe", 60)
	case "medium":
		limit = 59
		add("Mittlere Risikostufe", 30)
	default:
		add("Geringe Risikostufe", 0)
	}
	if d.foreignSource() {
		add("Quell-IP außerhalb Deutschlands ("+d.origin.IPCountry+")", 10)
	}
	if n := max(d.failedAttempts, d.failures); n > 0 {
		add(fmt.Sprintf("Fehlanmeldungen im Regelkontext (%d)", n), min(n, 10))
	}
	if d.sudoFailures > 0 {
		add(fmt.Sprintf("Fehlgeschlagene sudo-Versuche (%d)", d.sudoFailures), min(d.sudoFailures, 10))
	}
	if d.code == "possible_account_takeover" {
		add("Erfolg nach Brute-Force-Verdacht", 5)
	}
	for _, m := range d.predictions {
		if m.Unusual && !m.Shadow {
			add(m.Name+" meldet eine seltene Aktion", 5)
		}
	}
	return a
}
