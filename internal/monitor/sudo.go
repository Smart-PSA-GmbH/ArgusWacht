// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package monitor

import (
	"fmt"
	"time"

	"feuerwache.local/monitor/internal/behavior"
	"feuerwache.local/monitor/internal/policy"
)

// Session events never count as additional logins or feed the learning model.
// Use the journal's boot-scoped session where available. A temporal match
// without a session is explicitly labelled and never supplies a source IP.
func sshActivity(history []attempt, current attempt, rule policy.RuleSetting, dispatch string) decision {
	a := &behavior.Assessment{Risk: "low"}
	d := decision{assessment: a}
	switch current.action {
	case "ssh_session":
		a.Reasons = []string{"SSH-Sitzung geöffnet"}
		return d
	case "ssh_closed":
		a.Reasons = []string{"SSH-Sitzung beendet"}
		return d
	}
	d.sudoFailures = current.sudoFailures
	d.sshMatch = "Keine passende SSH-Anmeldung"
	a.Reasons = []string{"sudo-Passwort abgelehnt"}
	start, fallback := -1, -1
	conflicting := false
	for i := len(history) - 1; i >= 0; i-- {
		prev := history[i]
		age := current.when.Sub(prev.when)
		if prev.service != "ssh" || prev.user != current.user || age < 0 || age > 10*time.Minute {
			continue
		}
		if prev.action == "ssh_closed" && (current.session == "" || current.session == prev.session) {
			break
		}
		if prev.action != "ssh_session" && !(prev.login && prev.result != policy.Failed) {
			continue
		}
		if prev.session != "" && current.session != "" {
			if prev.session == current.session {
				start = i
				break
			}
			conflicting = true
			continue
		}
		if current.session != "" && prev.process != "" && prev.process[:32] != current.session[:32] {
			continue
		}
		if fallback == -1 {
			fallback = i
		}
	}
	if start >= 0 {
		d.sshMatch = "Gleiche SSH-Sitzung"
	} else if fallback >= 0 && !conflicting {
		start = fallback
		d.sshMatch = "Gleiches Konto und Zeitfenster, Sitzung unbestätigt"
	} else {
		return d
	}
	for _, prev := range history[start+1:] {
		if prev.action != "sudo_failure" || prev.service != "ssh" || prev.user != current.user || prev.session != current.session || prev.when.Before(history[start].when) || prev.when.After(current.when) {
			continue
		}
		d.sudoFailures += prev.sudoFailures
		if prev.code == "sudo_failures" && prev.dispatch == dispatch {
			d.repeated = true
		}
	}
	if d.sudoFailures < rule.Threshold {
		return d
	}
	d.code, d.route, d.warning = "sudo_failures", rule.Route, true
	d.reason = fmt.Sprintf("%d fehlgeschlagene sudo-Passworteingaben nach SSH-Anmeldung. %s", d.sudoFailures, d.sshMatch)
	a.Risk, a.Code, a.Reasons = "high", d.code, []string{d.reason}
	return d
}
