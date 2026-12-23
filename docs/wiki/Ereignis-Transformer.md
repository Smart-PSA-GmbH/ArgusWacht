<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Eigener Ereignis-Transformer

Der Smart PSA Event Transformer ist ein kleines, selbst trainiertes neuronales Modell für Ereignisfolgen. Er schätzt ohne Prompts die Wahrscheinlichkeit der nächsten Aktion. Sein Wortschatz besteht aus Ereignistypen. Er erzeugt keine freien Texte und bewertet keine Quellcodes. Der Go-Code für Training, Rückwärtsrechnung und Inferenz steht unter [internal/transformer](../../internal/transformer).

Das Beispiel hat 6.188 trainierbare Parameter, vier Attention-Köpfe und ein Kontextfenster von bis zu 16 Vorgängern. Die Gewichte starten mit einer zufälligen Initialisierung. Die Demo enthält die lokal mit 20 Epochen und Seed 42 trainierten [Beispielgewichte](../../examples/transformer/model.json). Im Projektverzeichnis mit Go ab 1.26.0 das Programm bauen und den Trainingslauf wiederholen.

```sh
go build -trimpath -o bin/monitor .
./bin/monitor train -data examples/transformer/train.txt -epochs 20 -seed 42 \
  -eval examples/transformer/check.txt -out state/transformer.json
./bin/monitor demo -model state/transformer.json
```

Der Befehl überschreibt keine vorhandenen Modelle. Mit `-eval` vergleicht er den neu trainierten Transformer, das aus denselben Sitzungen berechnete Häufigkeitsmodell und die gemeinsame Entscheidung.

## Hybridbetrieb

Unter **Lernen** siehst du, welche Modelle die Zentrale geladen hat. Die [synthetische Demo](Demo.md) lädt standardmäßig beide Modelle. Für den regulären Betrieb wählt die Administration die Eingaben selbst. Fehlende oder fehlerhafte ausdrücklich angegebene Dateien verhindern den Start.

| Auswertung | Zusätzliche Argumente für `serve` | Dateien beim installierten Server mit `start` |
| --- | --- | --- |
| Regeln und konfigurierte Verhaltensanalyse | Keine | Keine Modelldatei |
| Zusätzlich Transformer | `-model private/model.json` | `private/model.json` |
| Zusätzlich Häufigkeitsmodell | `-training private/training.txt` | `private/training.txt` |
| Beide Modelle gemeinsam | `-model private/model.json -training private/training.txt` | Beide Dateien |

Der folgende Aufruf nutzt nur die mitgelieferten Beispiele. Die Demo sendet keine Benachrichtigungen.

```sh
./bin/monitor demo -model examples/transformer/model.json -training examples/transformer/train.txt
```

Der Transformer verwendet bis zu 16 Vorgänger. Das Häufigkeitsmodell sucht die längste passende Folge aus bis zu drei Vorgängern, zu der mindestens fünf Beobachtungen vorliegen. Es weicht bei Bedarf auf kürzere bekannte Folgen aus. Bei einem unbekannten Ereignistyp im betrachteten Fenster enthält es sich. Die Statistik entsteht bei jedem Start aus der angegebenen Datei. Diese darf höchstens 32 MiB, 100.000 Sitzungen, 1.024 Ereignistypen und 262.144 unterschiedliche Übergänge über alle Kontextlängen enthalten.

Jedes Modell schätzt, wie wahrscheinlich die beobachtete nächste Aktion im bisherigen Ablauf war. Unter 10 % gilt sie für dieses Modell als ungewöhnlich. Die Zentrale wertet beide Einschätzungen für dasselbe Ereignis gemeinsam aus.

- Beide Modelle sehen eine ungewöhnliche Aktion. Es entsteht ein Modellhinweis nach der Regel für ungewöhnliche Ereignisfolgen.
- Die Modelle widersprechen sich. Die Zentrale dokumentiert beide Werte unter **Sicherheitsvorfälle → Alle Ereignisse**, lernt den Vorgang nicht als Normalverhalten und verschickt allein wegen des Widerspruchs keine Warnung.
- Nur ein Modell kann die Aktion einordnen. Dessen Ergebnis gilt für den Modellhinweis. Fehlen beide Werte, entscheiden die übrigen Prüfungen.

Fehlanmeldungen werden weiterhin nach den eingestellten Schwellen bewertet. Unabhängige Regeln etwa für Kontoübernahme, sudo oder eine Rechteerweiterung bleiben wirksam. Die Modellergebnisse ändern keine Berechtigungen. Modellwerte oder Feedback werden nicht an GroupAlarm übertragen.

## Trainingsdaten vorbereiten

Für das eigene Training nur geprüfte Normalabläufe verwenden. Eine Sitzung pro Zeile mit 2 bis 17 durch Leerzeichen getrennten Ereignissen, zum Beispiel `keycloak.login.ok javascript.dashboard_open.ok`. Keine Namen, IP-Adressen oder Rohprotokolle eingeben. Die Zentrale verknüpft Konten über Dienste hinweg über dieselbe ausdrücklich vergebene Kennung (`principal`) oder im adaptiven Modus über eine eindeutige Verzeichniszuordnung. Nach mehr als zehn Minuten Pause beginnt eine neue Folge. Ein unbekannter Ereignistyp unterbricht die auswertbare Folge. Der laufende Betrieb trainiert die Gewichte nicht nach.

## Ergebnisse des Demomodells

Ein Modellwert unter 10 % ist ein Prüfhinweis. Der Wert beschreibt die geschätzte Wahrscheinlichkeit der beobachteten Aktion im Kontext, keine Angriffswahrscheinlichkeit. Für das Beispiel wurden 152 synthetische Sitzungen mit 20 Ereignistypen verwendet. Die 32 Fälle in `eval.txt` dienten zur Wahl der Trainingsdauer. Im anschließend zusammengestellten [Kontrollsatz](../../examples/transformer/check.txt) wurde pro Fall ausschließlich das letzte Ereignis bewertet.

| Modell | Auffällige Folgen erkannt | Normale Folgen fälschlich markiert |
| --- | ---: | ---: |
| Smart PSA Event Transformer | 18 von 20 | 2 von 20 |
| Häufigkeitsmodell mit drei Vorgängern | 20 von 20 | 0 von 20 |
| Hybridentscheidung | 18 von 20 | 0 von 20 |

Im Kontrollsatz widersprachen sich die Modelle in vier Fällen. Die gemeinsame Entscheidung vermied die zwei Fehlmarkierungen des Transformers und übersah zwei Auffälligkeiten, die das Häufigkeitsmodell allein erkannt hatte. Alle ungewöhnlichen Schlussaktionen in diesem Satz sind Exporte. Beim zusätzlichen [Test mit MQTT und Kubernetes](../../examples/transformer/extra-check.txt) mit 12 Epochen erkannten alle drei Verfahren 6 von 6 ungewöhnlichen Aktionen. Das Häufigkeitsmodell markierte zusätzlich einen der sechs normalen Abläufe. Der Transformer und die Hybridentscheidung markierten keinen davon.

Das Beispieltraining enthält höchstens neun Vorgänger je Vorhersage. Die Ergebnisse erlauben keine Aussage zur Erkennungsrate im Feuerwehrnetz. Vor dem Messenger-Versand eigene Abläufe mit gesonderten Prüfdaten und im Vorschaumodus bewerten.

## Ein Modell vor Ort erweitern

Das [Demomodell im JSON-Format](../../examples/transformer/model.json) zeigt die Architektur, den vollständigen Wortschatz, alle 18 benannten Gewichtstensoren mit Dimensionen sowie Seed, Epochenzahl und Prüfsumme der Trainingsdaten. Der [Rechenkern](../../internal/transformer/network.go), das [Training](../../internal/transformer/train.go) und die [Bewertung](../../internal/transformer/model.go) sind in Go implementiert. Die Prüfung beim Laden erkennt fehlerhafte Dateien. Wer Modell und Prüfsumme ersetzen kann, kann auch die Prüfung umgehen. Sie belegt keine Herkunft.

Die Feuerwehr-IT kann die Ereignistypen in einer eigenen Textdatei erweitern. `-extra` kombiniert die geprüften lokalen Sitzungen mit der Basis und trainiert ein neues Modell von Grund auf. Der Wortschatz wächst automatisch. Die Gewichte müssen nicht von Hand bearbeitet werden. Neue Datenquellen benötigen zusätzlich einen Sammler, der solche Ereignisse liefert.

```sh
mkdir -p -m 700 local
cp -n examples/transformer/extra.txt local/normal.txt
cp -n examples/transformer/extra-check.txt local/pruefung.txt
./bin/monitor train -data examples/transformer/train.txt -extra local/normal.txt \
  -eval local/pruefung.txt -epochs 12 -out state/standort-v1.json
```

Die [Erweiterung](../../examples/transformer/extra.txt) zeigt MQTT und Kubernetes. Die 12 Epochen wurden an den beiliegenden Übungsfällen erprobt. Für den Betrieb die Kopien mit eigenen, anonymisierten Sitzungen und unabhängigen Prüffällen befüllen. Beispiele für Normalabläufe und Tests getrennt halten. Testzeilen beginnen mit `normal` oder `unusual`. Nach Prüfung kann die Zentrale mit `-model state/standort-v1.json` starten. Für den Hybridbetrieb zusätzlich mit `-training` eine Datei aus denselben geprüften Normalfolgen beider Trainingsdateien angeben. Neue Versionen unter neuem Namen ablegen, damit ein Neustart mit der vorherigen Datei möglich bleibt.

**Freigaben und Training sind getrennt.** Ein neuer erlaubter Zugriff wird über die Serververwaltung eingerichtet. Ein normales Trainingsbeispiel erteilt keine Berechtigung und hebt keinen Regelverstoß auf.

## Veröffentlichung und lokale Daten

Das öffentliche MIT-Projekt enthält Quellcode, synthetische Beispiele, das daraus trainierte Demomodell und bereinigte Flow-Vorlagen. Ein öffentliches Modell zeigt, welche Ereignisse und Muster bewertet werden. Auch ein Binärformat bietet dafür keinen Geheimschutz. Standortmodelle können Rückschlüsse auf lokale Abläufe zulassen.

Betriebsmodelle, Lernprofile, Kontoverzeichnisse, echte Trainingsdaten, Freigaben, Serverzugänge, Trigger-URLs und Logs bleiben privat. Für lokale Ergänzungen `local/`, für Modellversionen und Betriebszustand `state/` und für Zertifikate `private/` nutzen. Diese Verzeichnisse und die lokale `policy.json` sind von Git ausgenommen. Unter `examples/` ausschließlich synthetische Dateien pflegen. Für die Demo sind Beispielrichtlinie, Demomodell und synthetische Normalfolgen in die Programmdatei eingebettet.

Git-Ausschlüsse sind kein Zugriffsschutz. Dateirechte auf das Dienstkonto begrenzen und Sicherungen geschützt ablegen. Die Webverwaltung stellt keine Modelle oder Trainingsdateien zum Download bereit. Der Monitor übermittelt sie auch nicht an Smart PSA. Eine Akkreditierung gewährt keinen automatischen Zugriff auf Standortdaten. Hinweise zum Umgang mit Modellartefakten bietet [OWASP](https://cheatsheetseries.owasp.org/cheatsheets/Secure_AI_Model_Ops_Cheat_Sheet.html#3-model-storage-artifacts).
