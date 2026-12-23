# Synthetische Ereignisfolgen

Die Beispiele enthalten ausschließlich erfundene Abläufe. Jede Zeile beschreibt
eine Sitzung. Leerzeichen trennen die Ereignisse im Format `dienst.aktion.ergebnis`.
Einzelne Fehlanmeldungen mit anschließendem Erfolg gehören hier zum Normalbetrieb.

`train.txt` enthält 152 verschiedene Abläufe mit je 3 bis 10 Ereignissen aus
einem Wortschatz von 20 Tokens. Die Beispiele zeigen Portalzugriffe auf Dienstplan
und Fahrzeuge sowie Wartungsarbeiten über SSH. Nach der Keycloak-Anmeldung wird
immer das Dashboard geöffnet. Ein sofortiger Export überspringt diesen Schritt.

`eval.txt` enthält 16 Paare. Das erste Wort jeder Zeile (`normal` oder
`unusual`) bewertet ausschließlich das letzte Ereignis. Jedes Paar hat denselben
Verlauf bis zur letzten Aktion. Keiner dieser vollständigen Verläufe kommt als
Präfix einer Trainingszeile vor. Alle Ereignistypen sind aus dem Training bekannt.

Bei acht Paaren folgen auf das Lesen eines Datensatzes `javascript.export_open.ok`
und `php.access_check.ok`. Erst der Blick auf das drittletzte Ereignis vor dem
Export zeigt, ob der Nutzer zuletzt den Dienstplan oder ein Fahrzeug geöffnet hat.
Eine Verwechslung gilt hier als ungewöhnlich.

Die Häufigkeiten sind für diesen Funktionstest gewählt. Aus den Ergebnissen
lässt sich keine Erkennungsrate für reale Netze ableiten. Für eigene Sitzungen
benötigen die beteiligten Dienste eine gemeinsame Zuordnung der Benutzerkonten.
Die Beispielrichtlinie im Elternverzeichnis deckt nur einen Teil der Aktionen ab.

## Zusätzliche Kontrolle

Die Epochenzahl wurde anhand von `eval.txt` gewählt. `check.txt` enthält weitere
20 Normalfälle und 20 ungewöhnliche Folgen zu Ansichtswechseln, Exporten und
SSH-Wartung. Die Kontrollfälle wurden ohne Abfrage der Modellgewichte
zusammengestellt. Keine der 20 vollständigen Vorgeschichten tritt als
zusammenhängende Folge in Training oder erster Auswertung auf. Die Ergebnisse
und der Trainingsbefehl stehen in der [Projektanleitung](../../docs/wiki/Ereignis-Transformer.md).

## Prüfung des lokalen Trainings

`go run . ai-check -details` trainiert die lokale Variante mit den ausschließlich erfolgreichen Sitzungen aus `train.txt` und `extra.txt`. Der getrennte Satz `site-test.txt` enthält 24 Paare mit identischer Vorgeschichte und unterschiedlichen Schlussaktionen sowie sechs Beispiele mit bisher unbekannten Ereignistypen. Die Kennzeichnung `unknown` prüft, ob sich das Modell enthält. Dieser Satz ist für `ai-check` vorgesehen.

Der Standardlauf trennt 81 Trainingssitzungen und jeweils elf Sitzungen für Epochenwahl, Kalibrierung und Abschlussprüfung. `go run . ai-check -stability` mischt dieselben 114 Sitzungen anschließend mit 20 festen Startwerten neu. Die [Ergebnisse](../../docs/wiki/Ereignis-Transformer.md#training-offline-testen) nennen auch Enthaltungen bei bekannten Ereignissen. Die früheren Aktionen in `site-test.txt` haben kein eigenes Prüfurteil.

Die fachlichen Annahmen gelten ausschließlich für diese synthetischen Abläufe. Die Beispiele setzen verknüpfte Konten, eine vollständige Erfassung und die im Training gezeigte Abfolge von Portal-, Wartungs-, MQTT- und Kubernetes-Aktionen voraus. Die Prüffälle steuern weder die Wahl der Gewichte noch die Meldeschwelle.

## Eigene Daten

`model.json` enthält die mit 20 Epochen und Seed 42 aus `train.txt` trainierten Gewichte.
Die optionalen Dateien `extra.txt` und `extra-check.txt` demonstrieren das Erweitern um MQTT und Kubernetes.
Für lokale Daten nur Kopien im privaten Verzeichnis `local/` bearbeiten. Die [Anleitung](../../docs/wiki/Ereignis-Transformer.md#ein-modell-vor-ort-erweitern) zeigt den vollständigen Befehl.

Copyright (c) 2026 Smart PSA GmbH · MIT
