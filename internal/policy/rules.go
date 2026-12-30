// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package policy

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
)

// Rule describes one built-in detection and its effective settings.
type Rule struct {
	Code             string `json:"code"`
	Title            string `json:"title"`
	Description      string `json:"description"`
	Group            string `json:"group"`
	Route            string `json:"route"`
	DefaultRoute     string `json:"default_route"`
	ThresholdUnit    string `json:"threshold_unit,omitempty"`
	Threshold        int    `json:"threshold,omitempty"`
	DefaultThreshold int    `json:"default_threshold,omitempty"`
	Min              int    `json:"min,omitempty"`
	Max              int    `json:"max,omitempty"`
}

// Zero seconds means immediate notification. Keep zero visible in the
// editor while leaving rules without a threshold free of timing fields.
func (r Rule) MarshalJSON() ([]byte, error) {
	type plain Rule
	if r.Max == 0 || r.Min > 0 {
		return json.Marshal(plain(r))
	}
	return json.Marshal(struct {
		plain
		Threshold        int `json:"threshold"`
		DefaultThreshold int `json:"default_threshold"`
		Min              int `json:"min"`
	}{plain(r), r.Threshold, r.DefaultThreshold, r.Min})
}

type RuleSetting struct {
	Route     string `json:"route"`
	Threshold int    `json:"threshold,omitempty"`
}

// Rules stores only explicit overrides. A nil map uses the built-in defaults.
type Rules map[string]RuleSetting

var ruleCatalog = map[string]Rule{
	"spectrum_warning": {
		Group: "Funkspektrum", Title: "Anhaltende Abweichung im Funkband", DefaultRoute: "messenger",
		Description: "Eine Frequenz bleibt belegt oder ein Pegel weicht anhaltend vom gelernten Profil ab. Die Warnzeit wird pro Band festgelegt.",
	},
	"spectrum_escalation": {
		Group: "Funkspektrum", Title: "Anhaltende Funkauffälligkeit", DefaultRoute: "alarm",
		Description: "Nach dem Hinweis bestätigt eine weitere Messung die Abweichung bis zur Alarmzeit des Bands. Die Ursache bleibt offen.",
	},
	"spectrum_recovered": {
		Group: "Funkspektrum", Title: "Funkpegel wieder unauffällig", DefaultRoute: "local",
		Description: "Mehrere frische Messungen bestätigen die Erholung nach einer Warnung oder einem Alarm.",
	},
	"spectrum_missing": {
		Group: "Funkspektrum", Title: "Funkmessung ausgefallen", DefaultRoute: "messenger",
		Description: "Seit über 45 Sekunden liegt kein vollständiger Durchlauf vor. Die Funklage ist unbekannt.",
	},
	"spectrum_restored": {
		Group: "Funkspektrum", Title: "Funkmessung wieder verfügbar", DefaultRoute: "local",
		Description: "Der Empfänger liefert wieder Messwerte. Die Prüfung des Funkpegels läuft separat.",
	},
	"provider_unavailable": {
		Group: "Anbieterstatus", Title: "Anbieter meldet eine Störung", DefaultRoute: "messenger",
		Description: "Einmal bei der ersten Einschränkung oder dem ersten Ausfall auf einer aktivierten Statusseite. Die Meldung kann auch andere Regionen betreffen.",
	},
	"provider_escalation": {
		Group: "Anbieterstatus", Title: "Anbieter bestätigt anhaltende Störung", DefaultRoute: "alarm",
		ThresholdUnit: "Minuten", DefaultThreshold: 5, Min: 5, Max: 1440,
		Description: "Die Zentrale prüft alle fünf Minuten. Erst ein neuer Abruf nach der Wartezeit kann den Alarm auslösen. Wartung oder ein fehlgeschlagener Abruf unterbrechen die Frist.",
	},
	"provider_recovered": {
		Group: "Anbieterstatus", Title: "Anbieter meldet wieder Normalbetrieb", DefaultRoute: "local",
		Description: "Nach einer Störung bestätigt die Statusseite den Normalbetrieb. Wartung und fehlgeschlagene Abrufe lösen keine Meldung aus.",
	},
	"server_unavailable": {
		Group: "Ausfälle · Server", Title: "Server nicht erreichbar", DefaultRoute: "messenger",
		ThresholdUnit: "Sekunden", DefaultThreshold: 90, Min: 60, Max: 3600,
		Description: "Die Frist beginnt mit dem letzten Kontakt über SSH oder den lokalen Client. Sie gilt auch beim Einschalten der Überwachung.",
	},
	"server_escalation": {
		Group: "Ausfälle · Server", Title: "Server weiterhin nicht erreichbar", DefaultRoute: "alarm",
		ThresholdUnit: "Minuten", DefaultThreshold: 5, Min: 1, Max: 1440,
		Description: "Die Wartezeit beginnt mit der ersten Meldung. Bleibt der Kontakt aus, folgt einmalig die zweite Meldung.",
	},
	"server_recovered": {
		Group: "Ausfälle · Server", Title: "Server wieder erreichbar", DefaultRoute: "local",
		Description: "Nach einem gemeldeten Ausfall hat die Zentrale wieder Kontakt zum Server.",
	},
	"service_unavailable": {
		Group: "Ausfälle · Dienste", Title: "Dienst nicht mehr aktiv", DefaultRoute: "messenger",
		ThresholdUnit: "Sekunden", Min: 0, Max: 3600,
		Description: "Die Frist beginnt, sobald ein zuvor laufender Dienst in einer erfolgreichen Abfrage fehlt. 0 Sekunden bedeutet sofort. Das gilt auch für manuell ausgewählte Dienste. Für die Quellen Nginx und Apache gelten die Webserver-Regeln.",
	},
	"service_escalation": {
		Group: "Ausfälle · Dienste", Title: "Dienst weiterhin inaktiv", DefaultRoute: "alarm",
		ThresholdUnit: "Minuten", DefaultThreshold: 5, Min: 1, Max: 1440,
		Description: "Die Wartezeit beginnt mit der ersten Meldung. Ab Fristende muss eine neue Dienstabfrage den Ausfall bestätigen. Eine vorherige Rückkehr hebt die Eskalation auf.",
	},
	"service_recovered": {
		Group: "Ausfälle · Dienste", Title: "Dienst wieder aktiv", DefaultRoute: "local",
		Description: "Ein zuvor als ausgefallen gemeldeter Dienst läuft wieder.",
	},
	"web_denied": {
		Group: "Webserver", Title: "Gehäufte HTTP-Ablehnungen", DefaultRoute: "messenger", DefaultThreshold: 10, Min: 1, Max: 10000,
		Description: "HTTP 401 oder 403 von derselben Adresse je Website und Kalenderminute. Das sind keine bestätigten Fehlanmeldungen.",
	},
	"web_missing": {
		Group: "Webserver", Title: "Viele nicht gefundene Seiten", DefaultRoute: "messenger", DefaultThreshold: 30, Min: 1, Max: 10000,
		Description: "HTTP 404 von derselben Adresse je Website und Kalenderminute. Mögliche automatisierte Suche oder fehlerhafte Links.",
	},
	"web_sensitive": {
		Group: "Webserver", Title: "Anfrage nach sensibler Datei", DefaultRoute: "messenger", DefaultThreshold: 1, Min: 1, Max: 10000,
		Description: "Auffällige Dateianfragen von derselben Adresse je Website und Kalenderminute. Ein Datenabfluss ist damit nicht belegt.",
	},
	"web_injection": {
		Group: "Webserver", Title: "Verdächtiges Eingabemuster", DefaultRoute: "messenger", DefaultThreshold: 1, Min: 1, Max: 10000,
		Description: "Hinweise auf SQL-Injection oder Cross-Site-Scripting im protokollierten Anfrageziel von derselben Adresse je Website und Kalenderminute.",
	},
	"web_rate_limited": {
		Group: "Webserver", Title: "Wiederholte Anfragelimits", DefaultRoute: "messenger", DefaultThreshold: 5, Min: 1, Max: 10000,
		Description: "Wiederholt begrenzte Anfragen von derselben Adresse je Website und Kalenderminute.",
	},
	"web_server_error": {
		Group: "Webserver", Title: "Gehäufte Serverfehler", DefaultRoute: "messenger", DefaultThreshold: 10, Min: 1, Max: 100000,
		Description: "HTTP 5xx und passende Fehlerprotokolleinträge je Website und Kalenderminute. Eine Störung kann mehrere Einträge erzeugen.",
	},
	"web_request": {
		Group: "Webserver", Title: "Hohes Anfrageaufkommen", DefaultRoute: "messenger", DefaultThreshold: 1000, Min: 1, Max: 10000000,
		Description: "Gesamtzahl der Zugriffe je Website und Kalenderminute. Schwelle an die übliche Last anpassen.",
	},
	"web_stopped": {
		Group: "Webserver", Title: "Stopp im Fehlerprotokoll", DefaultRoute: "local",
		Description: "Der Webserver protokolliert ein Stoppsignal. Auch Wartung oder ein Neustart können diese Meldung auslösen.",
	},
	"web_started": {
		Group: "Webserver", Title: "Start im Fehlerprotokoll", DefaultRoute: "local",
		Description: "Der Webserver protokolliert einen Start oder die Wiederaufnahme des Betriebs.",
	},
	"web_unavailable": {
		Group: "Ausfälle · Webserver", Title: "Webdienst nicht mehr aktiv", DefaultRoute: "messenger",
		ThresholdUnit: "Sekunden", Min: 0, Max: 3600,
		Description: "Die Frist beginnt, sobald ein zuvor laufender Nginx- oder Apache-Dienst in einer erfolgreichen Dienstabfrage fehlt. Bei 0 Sekunden meldet die Zentrale den Ausfall sofort.",
	},
	"web_escalation": {
		Group: "Ausfälle · Webserver", Title: "Webdienst weiterhin inaktiv", DefaultRoute: "alarm",
		ThresholdUnit: "Minuten", DefaultThreshold: 5, Min: 1, Max: 1440,
		Description: "Die Wartezeit beginnt mit der ersten Meldung. Ab Fristende muss eine neue Dienstabfrage den Ausfall des Webservers bestätigen. Eine vorherige Rückkehr hebt die Eskalation auf.",
	},
	"web_recovered": {
		Group: "Ausfälle · Webserver", Title: "Webdienst wieder aktiv", DefaultRoute: "local",
		Description: "Ein zuvor als ausgefallen gemeldeter Webdienst läuft wieder.",
	},
	"web_before_login": {
		Group: "Webserver", Title: "Anmeldung nach auffälligen Webanfragen", DefaultRoute: "messenger",
		Description: "Im adaptiven Modus gelingt innerhalb von zehn Minuten eine Anmeldung von einer zuvor auffälligen Web-Quelladresse. Geteilte IP-Adressen sind möglich.",
	},
	"source_unavailable": {
		Group: "Selbstüberwachung", Title: "Überwachungsquelle ausgefallen", DefaultRoute: "local",
		Description: "Eine Quelle meldet einen Lesefehler oder bleibt 90 Sekunden ohne Kontakt. Diese zusätzliche Meldung ist unabhängig von den Ausfallregeln für Server und Dienste.",
	},
	"source_recovered": {
		Group: "Selbstüberwachung", Title: "Überwachungsquelle wieder erreichbar", DefaultRoute: "local",
		Description: "Nach einem Ausfall meldet sich die Quelle wieder. Der erste reguläre Kontakt nach dem Einschalten löst keine Meldung aus.",
	},
	"foreign_ip": {
		Group: "Anmeldungen", Title: "Quell-IP außerhalb Deutschlands", DefaultRoute: "local",
		Description: "Eine öffentliche Quell-IP ist einem anderen Land zugeordnet. Der Verdacht erhöht den Risikowert um bis zu 10 Punkte. Greift bereits eine andere Regel, bleibt deren Versandweg erhalten.",
	},
	"repeated_login_failures": {
		Group: "Anmeldungen", Title: "Wiederholte Fehlanmeldungen", DefaultRoute: "messenger", DefaultThreshold: 3, Min: 1, Max: 99,
		Description: "Mehrere Anmeldungen am selben Dienst scheitern innerhalb von zehn Minuten.",
	},
	"brute_force": {
		Group: "Anmeldungen", Title: "Brute-Force-Verdacht", DefaultRoute: "alarm", DefaultThreshold: 10, Min: 2, Max: 100,
		Description: "Innerhalb von zehn Minuten scheitern Anmeldungen für dasselbe Konto von derselben IP-Adresse.",
	},
	"possible_account_takeover": {
		Group: "Anmeldungen", Title: "Mögliche Kontoübernahme", DefaultRoute: "alarm",
		Description: "Nach einem Brute-Force-Verdacht gelingt die Anmeldung für dasselbe Konto von derselben IP-Adresse innerhalb von zehn Minuten.",
	},
	"success_after_failures": {
		Group: "Anmeldungen", Title: "Erfolg nach Fehlanmeldungen", DefaultRoute: "messenger",
		Description: "Im adaptiven Modus gelingt eine Anmeldung nach mindestens drei Fehlversuchen innerhalb von zehn Minuten. Die Schwelle ist fest.",
	},
	"ssh_key": {
		Group: "Anmeldungen", Title: "SSH-Anmeldung mit Schlüssel", DefaultRoute: "local",
		Description: "Ein Benutzer meldet sich erfolgreich mit einem SSH-Schlüssel an.",
	},
	"sudo_failures": {
		Group: "Anmeldungen", Title: "Fehlgeschlagene sudo-Versuche", DefaultRoute: "messenger", DefaultThreshold: 3, Min: 1, Max: 100,
		Description: "Nach einer SSH-Anmeldung scheitern innerhalb von zehn Minuten Versuche, mit sudo erhöhte Rechte zu erhalten.",
	},
	"escalation_after_failures": {
		Group: "Berechtigungen", Title: "Erhöhte Rechte nach Fehlanmeldungen", DefaultRoute: "alarm",
		Description: "Im adaptiven Modus folgen innerhalb von zehn Minuten auf mindestens drei Fehlanmeldungen eine erfolgreiche Anmeldung und eine privilegierte Aktion. Die Schwelle ist fest.",
	},
	"privilege_change": {
		Group: "Berechtigungen", Title: "Änderung von Berechtigungen", DefaultRoute: "messenger",
		Description: "Ein Konto ändert Berechtigungen ohne passende Freigabe.",
	},
	"disabled_account": {
		Group: "Berechtigungen", Title: "Zugriff mit deaktiviertem Konto", DefaultRoute: "messenger",
		Description: "Der Zugriff gelingt, obwohl das Kontoverzeichnis das Konto als deaktiviert meldet.",
	},
	"admin_action": {
		Group: "Berechtigungen", Title: "Administrative Aktion in Keycloak", DefaultRoute: "messenger",
		Description: "Ein Konto führt in Keycloak eine administrative Aktion ohne passende Freigabe aus.",
	},
	"source_not_allowed": {
		Group: "Freigaben", Title: "Zugriff von außerhalb des erlaubten Netzes", DefaultRoute: "alarm",
		Description: "Ein Zugriff gelingt von einer IP-Adresse außerhalb der für diese Aktion freigegebenen Netze.",
	},
	"account_not_allowed": {
		Group: "Freigaben", Title: "Konto ohne Freigabe", DefaultRoute: "alarm",
		Description: "Bei manuellen Freigaben greift ein nicht eingetragenes Konto erfolgreich zu.",
	},
	"service_not_allowed": {
		Group: "Freigaben", Title: "Dienst ohne Freigabe", DefaultRoute: "alarm",
		Description: "Bei manuellen Freigaben nutzt ein Konto einen Dienst ohne die dafür nötige Freigabe.",
	},
	"action_not_allowed": {
		Group: "Freigaben", Title: "Aktion ohne Freigabe", DefaultRoute: "alarm",
		Description: "Bei manuellen Freigaben führt ein Konto eine nicht freigegebene Aktion aus.",
	},
	"source_unknown": {
		Group: "Fehlende Angaben", Title: "Fehlende Quelladresse", DefaultRoute: "messenger",
		Description: "Dem Ereignis fehlt die IP-Adresse, die für die Prüfung benötigt wird.",
	},
	"account_unknown": {
		Group: "Fehlende Angaben", Title: "Fehlende Kontokennung", DefaultRoute: "messenger",
		Description: "Das Ereignis enthält keine Angaben zum verwendeten Konto.",
	},
	"client_unknown": {
		Group: "Fehlende Angaben", Title: "Fehlende MQTT-Client-ID", DefaultRoute: "messenger",
		Description: "Die MQTT-Meldung enthält keine Kennung des Clients.",
	},
	"ban": {
		Group: "IP-Sperren", Title: "IP-Adresse gesperrt", DefaultRoute: "local",
		Description: "Fail2Ban oder IPBan meldet eine neue IP-Sperre.",
	},
	"unban": {
		Group: "IP-Sperren", Title: "IP-Adresse wieder freigegeben", DefaultRoute: "local",
		Description: "Fail2Ban oder IPBan meldet die Aufhebung einer IP-Sperre.",
	},
	"access_after_ban": {
		Group: "IP-Sperren", Title: "Zugriff nach IP-Sperre", DefaultRoute: "messenger",
		Description: "Ein Zugriff von derselben IP-Adresse gelingt innerhalb von 15 Minuten nach einer gemeldeten Sperre.",
	},
	"observed_unverified": {
		Group: "MQTT", Title: "Unbestätigte Veröffentlichung", DefaultRoute: "messenger",
		Description: "Der Broker meldet einen Sendeversuch ohne passende Freigabe. Der Ausgang ist unbekannt.",
	},
	"mqtt_wildcard": {
		Group: "MQTT", Title: "Abonnement mit Platzhalter", DefaultRoute: "messenger",
		Description: "Ein Client abonniert ohne passende Freigabe MQTT-Themen mit einem Platzhalter.",
	},
	"lateral_secrets": {
		Group: "Container und Kubernetes", Title: "Zugriff auf Secrets nach Serverwechseln", DefaultRoute: "alarm",
		Description: "Dieselbe Identität greift innerhalb von zehn Minuten auf zwei andere Server und anschließend auf Kubernetes-Secrets zu.",
	},
	"shared_source_secrets": {
		Group: "Container und Kubernetes", Title: "Zugriff auf Secrets von einer gemeinsamen IP", DefaultRoute: "messenger",
		Description: "Zugriffe auf zwei andere Server und auf Kubernetes-Secrets kommen innerhalb von zehn Minuten von derselben IP-Adresse.",
	},
	"anonymous_access": {
		Group: "Container und Kubernetes", Title: "Anonymer Kubernetes-Zugriff", DefaultRoute: "messenger",
		Description: "Kubernetes meldet einen erfolgreichen anonymen Zugriff.",
	},
	"sensitive_resource": {
		Group: "Container und Kubernetes", Title: "Sensible Kubernetes-Ressource", DefaultRoute: "messenger",
		Description: "Ein Konto liest Secrets oder startet eine Befehlsausführung in einem Container ohne passende Freigabe.",
	},
	"container_review": {
		Group: "Container und Kubernetes", Title: "Docker-Aktion ohne Zuordnung", DefaultRoute: "messenger",
		Description: "Eine Docker-Aktion ohne passende Freigabe lässt sich keinem Konto zuordnen.",
	},
	"unusual_sequence": {
		Group: "Verhaltensanalyse", Title: "Ungewöhnliche Ereignisfolge", DefaultRoute: "messenger",
		Description: "Das lokale Modell bewertet die Reihenfolge der beobachteten Aktionen als ungewöhnlich.",
	},
	"behavior_change": {
		Group: "Verhaltensanalyse", Title: "Abweichendes Verhalten", DefaultRoute: "messenger",
		Description: "Der Zugriff weicht etwa bei Quelle, Uhrzeit, Gerät oder Aktion vom gelernten Profil ab.",
	},
}

var ruleOrder = slices.SortedFunc(maps.Keys(ruleCatalog), func(a, b string) int {
	x, y := ruleCatalog[a], ruleCatalog[b]
	return cmp.Or(cmp.Compare(x.Group, y.Group), cmp.Compare(x.Title, y.Title), cmp.Compare(a, b))
})

func RuleTitle(code string) string { return ruleCatalog[code].Title }

func (r Rules) Get(code string) RuleSetting {
	if value, ok := r[code]; ok {
		return value
	}
	rule := ruleCatalog[code]
	return RuleSetting{Route: rule.DefaultRoute, Threshold: rule.DefaultThreshold}
}

func (r Rules) View() []Rule {
	out := make([]Rule, 0, len(ruleCatalog))
	for _, code := range ruleOrder {
		rule := ruleCatalog[code]
		setting := r.Get(code)
		rule.Code, rule.Route, rule.Threshold = code, setting.Route, setting.Threshold
		out = append(out, rule)
	}
	return out
}

// UnmarshalJSON checks the shape of a partial change. A threshold of zero
// on a rule without one is not equivalent to omitting the field.
func (r *Rules) UnmarshalJSON(data []byte) error {
	var entries map[string]struct {
		Route     *string         `json:"route"`
		Threshold json.RawMessage `json:"threshold"`
	}
	invalid := errors.New("ungültige Regeleinstellungen")
	if DecodeJSON(data, &entries) != nil || entries == nil {
		return invalid
	}
	changes := make(Rules, len(entries))
	for code, entry := range entries {
		rule, ok := ruleCatalog[code]
		// Existing web_unavailable overrides have no threshold. A zero
		// delay is also omitted when persisting a route-only override.
		if !ok || entry.Route == nil ||
			(rule.Max == 0 && entry.Threshold != nil) || (rule.Min > 0 && entry.Threshold == nil) {
			return invalid
		}
		setting := RuleSetting{Route: *entry.Route}
		if entry.Threshold != nil && (bytes.Equal(entry.Threshold, []byte("null")) || json.Unmarshal(entry.Threshold, &setting.Threshold) != nil) {
			return invalid
		}
		changes[code] = setting
	}
	*r = changes
	return nil
}

// With validates the complete result before publishing either threshold.
// Returning to a built-in value removes the corresponding override.
func (r Rules) With(changes Rules) (Rules, error) {
	next := make(Rules, len(r)+len(changes))
	maps.Copy(next, r)
	maps.Copy(next, changes)
	for code, value := range next {
		rule, ok := ruleCatalog[code]
		if !ok {
			return nil, errors.New("unbekannte Regel")
		}
		switch value.Route {
		case "local", "messenger", "alarm", "both":
		default:
			return nil, fmt.Errorf("Ungültiger Meldeweg für „%s“", rule.Title)
		}
		if value.Threshold < rule.Min || value.Threshold > rule.Max {
			if rule.Max == 0 {
				return nil, fmt.Errorf("Für „%s“ ist keine Schwelle vorgesehen", rule.Title)
			}
			if rule.ThresholdUnit != "" {
				return nil, fmt.Errorf("Für „%s“ einen Wert von %d bis %d %s eingeben", rule.Title, rule.Min, rule.Max, rule.ThresholdUnit)
			}
			return nil, fmt.Errorf("Für „%s“ eine Schwelle von %d bis %d eingeben", rule.Title, rule.Min, rule.Max)
		}
		if value == Rules(nil).Get(code) {
			delete(next, code)
		}
	}
	if next.Get("repeated_login_failures").Threshold >= next.Get("brute_force").Threshold {
		return nil, errors.New("Die Schwelle für wiederholte Fehlanmeldungen muss unter der Schwelle für den Brute-Force-Verdacht liegen")
	}
	if len(next) == 0 {
		return nil, nil
	}
	return next, nil
}
