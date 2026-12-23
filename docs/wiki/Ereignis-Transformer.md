<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Eigener Ereignis-Transformer

Der Smart PSA Event Transformer ist ein kleines, selbst trainiertes neuronales Modell für Ereignisfolgen. Er schätzt ohne Prompts die Wahrscheinlichkeit der nächsten Aktion. Sein Wortschatz besteht aus Ereignistypen. Er erzeugt keine freien Texte und bewertet keine Quellcodes. Der Go-Code für Training, Rückwärtsrechnung und Inferenz steht unter [internal/transformer](../../internal/transformer).

## KI im eigenen Netz

Eine Zentrale ohne vorgegebene Modell- oder Trainingsdatei beginnt mit der **Lernphase**. Die Erkennung von Fehlanmeldungen, gesperrten Konten oder Ausfällen funktioniert unabhängig davon. Die Zentrale übernimmt keine Beispielgewichte ins Betriebsmodell.

1. Unter **Lernen → Lokale KI für Ereignisfolgen** die Anzahl geeigneter Sitzungen prüfen. Die Zentrale prüft beim Start und in der Lernphase alle 15 Minuten, ob sie trainieren kann. **Jetzt prüfen und trainieren** stößt einen Durchlauf direkt an.
2. Nach bestandener Prüfung bewertet die KI neue Ereignisse in **Nur Beobachtung**. Unter **Alle Ereignisse öffnen** seht ihr die vorherigen Aktionen, die geschätzte Wahrscheinlichkeit der beobachteten Aktion und bis zu drei erwartete Fortsetzungen. Ein unbekannter Ereignistyp oder fehlender Kontext bleibt ohne Bewertung. Im Beobachtungsmodus beeinflusst die Modellbewertung weder Risikopunkte noch Versand.
3. Vor der Freigabe typische Schichten, Wartungen und seltene legitime Abläufe prüfen. **Für Hinweise freigeben** verbindet das Modell mit der Regel **Ungewöhnliche Ereignisfolge**. Deren Voreinstellung ist Messenger. Ein Hinweis erfordert die Prüfung durch die IT. Der Zahlenwert sagt aus, wie gut die Aktion in den bisherigen Ablauf passt.
4. Über **Nur beobachten** kann die Administration die Freigabe zurücknehmen. **Neu trainieren** ersetzt das bisherige Modell erst nach bestandener Prüfung und startet erneut im Beobachtungsmodus. Eine freigegebene Version trainiert sich nicht selbst weiter.
5. **KI pausieren** stoppt diese Analyse auch nach einem Neustart. **KI fortsetzen** setzt ein vorhandenes Modell zunächst auf Beobachtung. **Modell löschen** entfernt das pausierte Modell aus dem lokalen KI-Stand. Archiv und Sicherungen haben eigene Löschfristen.

### Welche Daten zählen

Die Zentrale betrachtet höchstens die jüngsten 8.192 Archivpositionen innerhalb der normalen Aufbewahrungsfrist. Nur neu erfasste, erfolgreiche Aktionen mit Konto, geringem Risiko und ohne Regelbefund oder auffällige Modellbewertung kommen infrage. Als Vorfall, Fehlalarm, Wartung oder unklar markierte Ereignisse unterbrechen die Folge. Ein ungeprüftes Ereignis mit geringem Risiko kann trotzdem unerwünscht sein. Darum muss die IT das Ergebnis bewerten, bevor daraus Benachrichtigungen entstehen.

Eine Sitzung enthält 2 bis 17 Aktionen. Mehr als zehn Minuten Pause trennen die Abläufe. Einzelne SSH-Anmeldungen reichen für diese Form der Analyse nicht aus. Für den Zusammenhang zwischen einer Windows-Anmeldung, Keycloak und einer Fachanwendung müssen die [Konten verknüpft](Verhaltensanalyse.md#konten-über-mehrere-dienste-verknüpfen) sein und die Dienste ihre Aktionen tatsächlich liefern. Gleichlautende Kontonamen auf verschiedenen Systemen reichen dafür nicht aus.

Der [Trainingsleser](../../internal/incidents/training.go) gibt ausschließlich Ereignistypen wie `keycloak.login.ok` weiter. Bei Kubernetes unterscheiden neue Standortmodelle Pods einschließlich Protokollzugriffen, Secrets, Rechteverwaltung, Exec, weitere Sitzungszugriffe und sonstige Ressourcen. So unterscheiden sich etwa `kubernetes.get_pods.ok` und `kubernetes.get_secrets.ok`. Namen von Objekten und Namespaces fließen nicht in diese Klassen ein. Die Auswahl der erfassten Ereignisse am Eingang bleibt unverändert.

### Wie ein neues Standortmodell entsteht

Das [Training](../../internal/transformer/site.go) verwendet die letzten 2.048 geeigneten Sitzungen mit höchstens 32 Kopien je Ablauf. Für einen Versuch braucht die Zentrale mindestens 32 Sitzungen mit zwölf unterschiedlichen Abläufen. Im Training selbst müssen mindestens 16 Sitzungen mit 2 bis 128 Ereignistypen verbleiben. Die beiden Balken unter **Lernen** zeigen die Zahl der berücksichtigten Sitzungen und die Vielfalt der Abläufe beim letzten Prüflauf.

Die Zentrale gruppiert identische Abläufe nach ihrem ersten Auftreten im betrachteten Zeitraum. Für jede der drei letzten Gruppen reserviert sie ein abgerundetes Zehntel der unterschiedlichen Abläufe, mindestens aber zwei. Alle Kopien eines Ablaufs bleiben in derselben Gruppe.

| Gruppe in zeitlicher Reihenfolge | Wofür sie verwendet wird |
| --- | --- |
| Training | Bestimmt Wortschatz, Häufigkeiten direkter Übergänge und trainierbare Gewichte. |
| Epochenwahl | Nach jedem Durchlauf zählt der mittlere Vorhersagefehler. Die beste Version bleibt erhalten. Nach fünf Durchläufen ohne Verbesserung oder beim Rechenlimit endet das Training. |
| Kalibrierung | Bestimmt die Meldeschwelle bei feststehenden Gewichten. Jeder Übergang mit derselben Vorgeschichte zählt dafür einmal. |
| Abschlussprüfung | Prüft das fertige Modell mit unveränderter Schwelle an weiteren normalen Sitzungen. |

Die Basisschätzung für eine Aktion nach ihrem direkten Vorgänger verteilt eine zusätzliche Beobachtung gleichmäßig auf alle möglichen Folgeaktionen. Der Transformer lernt, wie der weitere Kontext diese Schätzung verändert. Einer der vier Attention-Köpfe betrachtet alle Positionen ohne festen Distanzabzug. Die anderen drei gewichten näher liegende Ereignisse unterschiedlich stark. Das Modell nutzt bis zu 16 Vorgänger. Bei einem unbekannten Ereignistyp beginnt der nutzbare Kontext danach neu. Die Angabe „weniger als eine Minute“ bei aufeinanderfolgenden Ereignissen auf demselben Server dient nur der Einordnung in der Konsole.

### Wann die Prüfung bestanden ist

Für Epochenwahl, Kalibrierung und Abschlussprüfung gelten jeweils mindestens acht auswertbare Übergänge aus mindestens zwei unterschiedlichen Abläufen. Mindestens 80 % der Übergänge müssen auswertbar sein. Mindestens vier Kombinationen aus Vorgeschichte und Folgeaktion müssen sich unterscheiden. Verschiedene Sitzungen können gleich beginnen. In der Abschlussprüfung muss mindestens eine dieser Kombinationen neu gegenüber allen drei vorherigen Gruppen sein. Die Konsole zeigt die tatsächliche Zahl an.

Für die Schwelle sortiert die Zentrale die Wahrscheinlichkeiten der unterschiedlichen Kalibrierungsfälle aufsteigend. Bei weniger als 50 Fällen verwendet sie den kleinsten Wert, ab 50 den zweiten, ab 100 den dritten und so weiter. Bei `V` Ereignistypen begrenzt sie den Wert auf den Bereich von `1/(4 × V)` bis `1/V` und anschließend auf höchstens 10 %. Eine Aktion unterhalb dieser Schwelle gilt als auffällig. Diese Grenzen sind Erfahrungswerte. Sie garantieren keine bestimmte Fehlalarmquote.

Der Trainingsfehler muss sinken. In der [Abschlussprüfung](../../internal/transformer/validation.go) muss der mittlere Vorhersagefehler kleiner sein als bei einer Gleichverteilung und bei einer Vorhersage allein aus den allgemeinen Ereignishäufigkeiten. Die Konsole zeigt zusätzlich den Fehler einer Vorhersage mit genau einem Vorgänger. Kleine Werte sind besser. Markiert das Modell mehr als 10 % der auswertbaren normalen Prüfschritte, verwirft die Zentrale den Kandidaten.

Die Zentrale speichert Gewichte, Übergangshäufigkeiten in numerischer Form, Prüfkennzahlen, Modellkennung und Betriebsmodus in `state/site-model.json`. Die Datei enthält keine Sitzungsliste. Sie bleibt zusammen mit den Sicherungen im geschützten Standortverzeichnis. Beim Neustart bleibt eine Freigabe erhalten und die laufenden Zähler beginnen neu. Bei einem beschädigten Stand bleiben die Regeln aktiv. Eine gültige Sicherung bei gestoppter Zentrale wiederherstellen und die Freigabe prüfen.

Ältere Modelle behalten ihre bisherige Schwelle und ihre Ereignistypen. Um das neue Verfahren zu nutzen, bei einem aktiven Modell zuerst **Nur beobachten** und dann **Neu trainieren** auswählen. Ein erfolgreiches Training beginnt wieder in **Nur Beobachtung**. Vor der Freigabe unter [Sicherheitsvorfälle](Sicherheitsvorfaelle.md#lokale-ki) auch unauffällige Ereignisse und Fälle ohne Modellurteil prüfen. Jede Modellkennung und jeder Betriebsmodus haben eigene Zähler im Archiv.

## GPU der Zentrale

Unter **Lernen → GPU verwenden** kann die Administration die GPU des Servers zuschalten. Der Browser steuert den Test auf der Zentrale. Standardmäßig rechnet die CPU. Das Training bleibt auf der CPU. Bei kleinen Modellen kann die Übertragung zur GPU länger dauern als die Berechnung auf der CPU.

- Der Dienst benötigt eine für ihn sichtbare OpenCL-GPU mit Treiber und Compiler für OpenCL C 1.2. In einer VM oder einem Container muss der Betreiber den Gerätezugriff separat bereitstellen. Die [Mindestanforderungen](Anforderungen.md) enthalten die Plattformen und die Variante für reine CPU-Systeme.
- Der lokale Unterprozess sucht ein GPU-Gerät, übersetzt den [mitgelieferten Rechenkern](../../internal/gpu/kernel/event_forward.cl) und vergleicht seine Ergebnisse für 1, 5 und 16 Vorgänger mit der CPU. Auch die erste Berechnung mit neuen Gewichten wird gegengeprüft. Der Test verwendet keine Anbieter-API.
- **GPU bereit** zeigt das Gerät an. Die Zahl der GPU-Berechnungen steigt bei auswertbaren Vorhersagen. Die GPU übernimmt den Vorwärtsdurchlauf bis zu den Ausgabewerten. Die Zentrale normalisiert sie auf der CPU und prüft Grenzfälle nochmals mit voller CPU-Genauigkeit.
- **CPU übernimmt** meldet einen fehlenden Treiber, ein ungeeignetes Gerät, eine Abweichung oder einen Ausfall. Beim Warten auf die Prüfung bleibt die CPU aktiv. Die Prüfung hat ein Zeitlimit von 20 Sekunden, eine laufende Berechnung von 250 Millisekunden. Über **GPU erneut prüfen** lässt sich nach einer Korrektur neu testen. Die Einstellung in `state/gpu.json` bleibt beim Neustart erhalten. Der Server prüft das Gerät dann erneut.

Mit `go run . gpu-check` oder `./monitor gpu-check` lässt sich dieselbe Prüfung ohne Änderung der Konfiguration ausführen. Für einen aussagekräftigen Test das Dienstkonto und die spätere Betriebsumgebung verwenden.

## Training offline testen

```sh
go run . ai-check
go run . ai-check -stability
go run . ai-check -details -out local/ki-beispiel.json
```

Der Standardlauf mischt 114 erfolgreiche synthetische Sitzungen aus `train.txt` und `extra.txt` mit einem festen Startwert. 81 Sitzungen dienen dem Training und jeweils elf der Epochenwahl, Kalibrierung und Abschlussprüfung. Aus 57 bewerteten Kalibrierungsschritten ergeben sich 52 unterschiedliche Übergänge mit Vorgeschichte und eine Schwelle von 4,167 %. In der Abschlussprüfung bleibt die Markierung bei allen 47 bewerteten Schritten aus. Von 36 unterschiedlichen Übergängen mit Vorgeschichte sind 20 neu.

Nach dem Speichern und erneuten Laden im Speicher folgt ein [separater Testsatz](../../examples/transformer/site-test.txt). Seine Kennzeichnung gilt ausschließlich für die jeweils letzte Aktion. Mit `-out` werden die synthetischen Modellgewichte ohne Meldeschwelle als neue Datei exportiert. Das Betriebsmodell und seine Freigabe bleiben unberührt.

| Synthetische Fälle | Auffällig | Unauffällig | Ohne Bewertung |
| --- | ---: | ---: | ---: |
| 24 normale Schlussaktionen | 0 | 24 | 0 |
| 24 ungewöhnliche Schlussaktionen | 21 | 3 | 0 |
| 6 unbekannte Schlussaktionen | 0 | 0 | 6 |

Die drei übersehenen Fälle betrafen Datenexporte. In 17 der 24 Abläufe mit normaler Schlussaktion wurde zuvor mindestens ein Schritt markiert. Zu diesen Zwischenschritten fehlt ein fachliches Urteil. Die Tabelle sagt daher nichts über die Zahl der Fehlhinweise pro vollständiger Sitzung aus.

Mit `-stability` wiederholt das Programm das Training für 20 zusätzliche Aufteilungen derselben Beispiele. Das Häufigkeitsmodell erhält jeweils dieselben Trainingssitzungen und verwendet seine feste 10-%-Schwelle. Die Tabelle bezieht sich auf die Schlussaktionen der 24 ungewöhnlichen und 24 normalen Beispiele.

| Verfahren | Treffer im schwächsten Lauf | Median | Bester Lauf | Max. Fehlmarkierungen | Max. ohne Urteil bei bekannten Aktionen |
| --- | ---: | ---: | ---: | ---: | ---: |
| Standortmodell | 17 | 20 | 22 | 1 | 0 |
| Häufigkeitsmodell | 17 | 19 | 21 | 1 | 14 |

Bei allen sechs unbekannten Schlussaktionen enthalten sich beide Verfahren in jedem Lauf. Als Regressionstest für diesen festen Satz verlangt das Programm beim Standortmodell mindestens 16 Treffer in jedem Lauf, mindestens 18 im Median und höchstens zwei Fehlmarkierungen pro Lauf. Alle bekannten Schlussaktionen müssen bewertet werden und alle unbekannten ohne Urteil bleiben. Diese Grenzen gelten nur für den synthetischen Test. Die wiederholten Aufteilungen liefern keine unabhängigen Stichproben aus dem Betrieb.

## Fest vorgegebene Modelle und Demo

Das ursprüngliche Beispiel hat 6.188 trainierbare Parameter, vier Attention-Köpfe und ein Kontextfenster von bis zu 16 Vorgängern. Die Gewichte starten mit einer zufälligen Initialisierung. Die Demo enthält die lokal mit 20 Epochen und Seed 42 trainierten [Beispielgewichte](../../examples/transformer/model.json). Im Projektverzeichnis mit Go ab 1.26.0 das Programm bauen und den Trainingslauf wiederholen.

```sh
go build -trimpath -o bin/monitor .
./bin/monitor train -data examples/transformer/train.txt -epochs 20 -seed 42 \
  -eval examples/transformer/check.txt -out state/transformer.json
./bin/monitor demo -model state/transformer.json
```

Der Befehl überschreibt keine vorhandenen Modelle. Mit `-eval` vergleicht er den neu trainierten Transformer, das aus denselben Sitzungen berechnete Häufigkeitsmodell und die gemeinsame Entscheidung.

## Hybridbetrieb

Unter **Lernen** siehst du, welche Modelle die Zentrale geladen hat. Die [synthetische Demo](Demo.md) lädt standardmäßig beide Modelle. Explizit angegebene Dateien haben Vorrang vor dem lokalen Training. Die Echtzeitbewertung verwendet dann die fest gewählten Modelle. Fehlende oder fehlerhafte ausdrücklich angegebene Dateien verhindern den Start.

| Auswertung | Zusätzliche Argumente für `serve` | Dateien beim installierten Server mit `start` |
| --- | --- | --- |
| Eigene lokale KI mit Lernphase, Regeln und Verhaltensanalyse | Keine | Keine zusätzliche Datei in `private/` |
| Zusätzlich Transformer | `-model private/model.json` | `private/model.json` |
| Zusätzlich Häufigkeitsmodell | `-training private/training.txt` | `private/training.txt` |
| Beide Modelle gemeinsam | `-model private/model.json -training private/training.txt` | Beide Dateien |

Der folgende Aufruf nutzt nur die mitgelieferten Beispiele. Die Demo sendet keine Benachrichtigungen.

```sh
./bin/monitor demo -model examples/transformer/model.json -training examples/transformer/train.txt
```

Der Transformer verwendet bis zu 16 Vorgänger. Das Häufigkeitsmodell sucht die längste passende Folge aus bis zu drei Vorgängern, zu der mindestens fünf Beobachtungen vorliegen. Es weicht bei Bedarf auf kürzere bekannte Folgen aus. Bei einem unbekannten Ereignistyp im betrachteten Fenster enthält es sich. Die Statistik entsteht bei jedem Start aus der angegebenen Datei. Diese darf höchstens 32 MiB, 100.000 Sitzungen, 1.024 Ereignistypen und 262.144 unterschiedliche Übergänge über alle Kontextlängen enthalten.

Jedes Modell schätzt, wie wahrscheinlich die beobachtete nächste Aktion im bisherigen Ablauf war. Für fest vorgegebene Modelle und die Demo gilt eine Wahrscheinlichkeit unter 10 % als ungewöhnlich. Die Zentrale wertet beide Einschätzungen für dasselbe Ereignis gemeinsam aus.

- Beide Modelle sehen eine ungewöhnliche Aktion. Es entsteht ein Modellhinweis nach der Regel für ungewöhnliche Ereignisfolgen.
- Die Modelle widersprechen sich. Die Zentrale dokumentiert beide Werte unter **Sicherheitsvorfälle → Alle Ereignisse**, lernt den Vorgang nicht als Normalverhalten und verschickt allein wegen des Widerspruchs keine Warnung.
- Nur ein Modell kann die Aktion einordnen. Dessen Ergebnis gilt für den Modellhinweis. Fehlen beide Werte, entscheiden die übrigen Prüfungen.

Fehlanmeldungen werden weiterhin nach den eingestellten Schwellen bewertet. Unabhängige Regeln etwa für Kontoübernahme, sudo oder eine Rechteerweiterung bleiben wirksam. Die Modellergebnisse ändern keine Berechtigungen. Modellwerte oder Feedback werden nicht an GroupAlarm übertragen.

## Trainingsdaten vorbereiten

Für das eigene Training nur geprüfte Normalabläufe verwenden. Eine Sitzung pro Zeile mit 2 bis 17 durch Leerzeichen getrennten Ereignissen, zum Beispiel `keycloak.login.ok javascript.dashboard_open.ok`. Keine Namen, IP-Adressen oder Rohprotokolle eingeben. Die Zentrale verknüpft Konten über Dienste hinweg über dieselbe ausdrücklich vergebene Kennung (`principal`) oder im adaptiven Modus über eine eindeutige Verzeichniszuordnung. Nach mehr als zehn Minuten Pause beginnt eine neue Folge. Ein unbekannter Ereignistyp unterbricht die auswertbare Folge. Fest vorgegebene Gewichte bleiben im Betrieb unverändert.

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
