<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Sicherheitsvorfälle und Versandstatus

**Ereignisse** zeigt bis zu 300 Protokollmeldungen aus der letzten Stunde. Unter **Sicherheitsvorfälle** findest du die gespeicherten Entscheidungen der Zentrale. Die erste Ansicht enthält Warnungen und kritische Vorfälle. Wähle **Alle Ereignisse** für einzelne Fehlversuche, normale Anmeldungen und die Rückkehr einer ausgefallenen Quelle. Server und Konto müssen genau zum gespeicherten Eintrag passen. Zeiten werden im Browser in Ortszeit angezeigt. Die Liste ist nach Eingang sortiert und zeigt 50 Einträge je Seite.

Öffne einen Eintrag, um Regel, Begründung, Versand und die zehn Minuten davor und danach zu prüfen. Bei einer bestätigten gemeinsamen Kennung umfasst der Verlauf auch andere Server und Konten. Maßgeblich ist die Zuordnung zum Zeitpunkt des Ereignisses. Ohne Verknüpfung gilt die Auswahl für denselben Server und, soweit vorhanden, denselben Kontonamen. Über **Zeitraum in der Liste öffnen** erreichst du alle Treffer.

Die Zentrale zeigt das Ergebnis für die App getrennt von den beiden GroupAlarm-Flows. Prüfe zuerst, welcher [Versandweg](GroupAlarm.md#versandweg-wählen) für den Vorfall galt. Im Backup-Betrieb bleibt die App bei bestätigter Annahme aller benötigten Flows still. Bei **App + GroupAlarm** ist eine zusätzliche App-Meldung beabsichtigt.

| App | Bedeutung |
| --- | --- |
| Für App bereitgestellt | Die Zentrale hat die Meldung für die gekoppelten Geräte zum Abruf gespeichert. Der Status allein belegt weder den Empfang am Gerät noch die Kenntnisnahme durch eine Person. |
| Kein Gerät | Für die lokale Meldung stand kein gekoppeltes Gerät zur Verfügung. Unter **Benachrichtigung → Lokale Alarmierung per App** die Empfängerliste prüfen. |
| Fehlgeschlagen | Die Zentrale konnte die Meldung nicht für die App bereitstellen. Unter **Ereignisse** nach dem zugehörigen Fehler suchen und die lokale Alarmierung prüfen. |

| GroupAlarm je Flow | Bedeutung |
| --- | --- |
| Vorschau | Die Regel hat diesen Kanal ausgewählt. Der Versand war ausgeschaltet. |
| Angenommen | Der HTTP-Endpunkt hat mit 2xx geantwortet. Ausführung des Flows und Zustellung in GroupAlarm separat prüfen. |
| Ungeklärt | Der Versand ist noch offen oder die Bestätigung fehlt. Mit der Vorgangs-ID den Flow-Verlauf und den lokalen Beleg prüfen. |

Der Zähler für offene Vorgänge zählt jeden Eintrag einmal, auch wenn beide GroupAlarm-Flows offen sind. Bei einem Fehler im Verbindungsaufbau versucht die Zentrale den Aufbau einmal nach 250 Millisekunden erneut, innerhalb des gemeinsamen Zeitlimits von sechs Sekunden. Bei unklarer Übertragung, ausbleibender Antwort oder einem HTTP-Fehler erfolgt keine automatische Wiederholung.

Die Zentrale gleicht Belege in `state/alerts` beim Start und täglich ab. Sie übernimmt auch offene Belege früherer Versionen. Bei bestätigter HTTP-Annahme kann die Administration den zugehörigen Beleg von `.pending.json` in `.accepted.json` umbenennen. Zuerst den Kanal und die Vorgangs-ID abgleichen. Einen Beleg niemals als angenommen markieren, solange die Annahme ungeklärt ist. Allein durch den Neustart wird kein alter Versand ausgelöst.

## Herkunft der Quell-IP

Bei öffentlichen Quelladressen zeigt die Liste das geschätzte Land. Öffne den Eintrag für die **IP-Herkunft**, den Datenstand und, soweit bekannt, den Netzbetreiber, die Nummer des autonomen Systems (AS) und den Netzblock. Mehrere geroutete Netze können im selben Datenbankblock liegen. VPN, Mobilfunk und vorgeschaltete Server können dazu führen, dass der angezeigte Anschluss in einem anderen Land liegt als die Person.

Die Zentrale schlägt IPv4- und IPv6-Adressen in zwei mitgelieferten Tabellen nach. Sie sendet dafür keine IP-Adressen an Dritte und nimmt keinen Kontakt mit der Gegenstelle auf. Die Tabellen stammen aus `user-country` und `origin-asn` von sapics/ip-location-db. Sie werden mit dem Programm ausgeliefert. Der angezeigte Stand gilt bis zu einem Update mit neueren Daten.

- Bei neuen Ereignissen bleibt das für die Bewertung verwendete Land einschließlich Datenstand gespeichert. Bei älteren Vorfällen mit gespeicherter IP kennzeichnet ArgusWacht die nachträgliche Zuordnung. Punktzahl und Versand bleiben unverändert.
- Der Netzbetreiber und der Netzblock werden beim Öffnen des Archivs nachgeschlagen. Für Nginx und Apache bleibt die Quelladresse aus dem Archiv. Bei auffälligen Anfragen mit Quelladresse ergänzt die Zentrale das Land erst beim Erreichen der Webregel.
- Bei privaten, reservierten oder unbekannten Adressen entfällt der Zuschlag. Für Meldungen über eine IP-Sperre oder deren Aufhebung zeigt die Zentrale die Zuordnung an, ohne einen neuen Zugriff zu zählen.

Unter **Alarmregeln → Anmeldungen → Quell-IP außerhalb Deutschlands** kannst du den Versandweg für eigenständige Auslandsverdachtsfälle ändern. Die [Alarmregeln](Alarmregeln.md) für Fehlanmeldungen und Brute Force gelten weiter.

## Risikowert und manuelle Bewertung

Unter **Sicherheitsvorfälle** stehen Quell-IP, Risikostufe und Punkte direkt beim Eintrag. Der Wert von 0 bis 100 hilft beim Sortieren nach Dringlichkeit. Er sagt nichts darüber aus, mit welcher Wahrscheinlichkeit ein Angriff vorliegt. Für die Benachrichtigung zählt weiterhin die auslösende [Alarmregel](Alarmregeln.md).

- Die Regelentscheidung setzt den Grundwert auf 0, 30, 60 oder 80 Punkte für geringes, mittleres, hohes oder kritisches Risiko.
- Ein Zugriff mit einer Quell-IP außerhalb Deutschlands erreicht mindestens **Mittel** und erhält zehn zusätzliche Punkte bis zur Obergrenze der Stufe. Ein sonst unauffälliger Zugriff erhält so 40 Punkte. Bei zehn fehlgeschlagenen Anmeldungen mit Brute-Force-Verdacht ergeben sich 80 Grundpunkte, zehn Punkte für die Herkunft und zehn für die Fehlversuche, zusammen 100. Für eine erfolgreiche Anmeldung gibt es gesonderte Befunde.
- Fehlanmeldungen und fehlgeschlagene sudo-Versuche im jeweiligen Regelkontext zählen je einen weiteren Punkt, bis zu zehn je Serie. Ein Erfolg nach Brute-Force-Verdacht zählt fünf weitere Punkte.
- Jedes für Hinweise aktive Modell, das die aktuelle Aktion als selten einstuft, trägt fünf Punkte bei. Im Beobachtungsmodus bleibt die Modellbewertung ohne Einfluss auf die Punkte. Die Summe bleibt innerhalb der von den Regeln festgelegten Stufe. Die Obergrenzen liegen bei 29, 59, 79 und 100 Punkten. Die Detailansicht zeigt die angerechneten Beiträge.
- Frühere Einträge behalten ihre ursprüngliche Bewertung. Die Zentrale berechnet für sie keine nachträglichen Modellwerte.

Öffne einen Vorgang, wähle unter **Manuelle Bewertung** ein Urteil und klicke auf **Bewertung speichern**. Zur Auswahl stehen **Berechtigter Zugriff**, **Bestätigter Sicherheitsvorfall**, **Fehlalarm**, **Geplante Wartung** und **Ungeklärt**. **Unbewertet** bezeichnet einen Eintrag ohne Rückmeldung. Für eine Prüfung aller Einträge nach ihrem Urteil die Auswahl auf **Alle Ereignisse** stellen und nach **Bewertung** filtern.

Die Zentrale speichert das letzte Urteil mit Zeit und Versionsnummer in derselben lokalen Datenbank. Wenn zwei Personen gleichzeitig entscheiden, muss die zweite Person den neueren Stand prüfen und die Änderung bestätigen. Das Urteil ändert weder Zugriffsrechte noch laufende Modellgewichte oder bereits getroffene Alarmentscheidungen. Beim [nächsten lokalen Training](Ereignis-Transformer.md) scheiden bewertete Ereignisse aus, sofern sie nicht als legitim eingestuft wurden. Alle übrigen Eignungskriterien gelten auch für legitime Ereignisse. Beim Löschen des Ereignisses entfernt die Zentrale auch das Urteil. Die Zähler beziehen sich auf alle gespeicherten Einträge, einschließlich Wiederholungen.

## Wiederkehrende Warnungen

In der Übersicht **Hinweise und kritische Vorfälle** zählt die Zentrale passende unterdrückte Messenger-Wiederholungen beim ursprünglichen Hinweis mit. So bleiben 50 Plätze pro Seite für eigenständige Meldungen frei. Die Zeile bleibt beim Eingang des Originals stehen. Neben dem Bereich oder Container siehst du die Zahl der Wiederholungen, die Zeit der letzten Wiederholung und wie viele davon als Fehlalarm bewertet wurden. Ein neuer Versand beginnt eine eigene Gruppe. Versandbelege, kritische Ereignisse und als Sicherheitsvorfall bewertete Einträge bleiben einzeln sichtbar.

Öffne **Original und Wiederholungen anzeigen**, um die Einträge einer Gruppe einzeln zu prüfen. **Zurück zur Übersicht** führt zur vorherigen Seite. Mit **Einzelereignisse anzeigen** schaltest du für die ganze Liste um. Die Filter für Bewertung und Zeitraum sowie **Alle Ereignisse** zeigen immer die Einzeleinträge. Eine gespeicherte Bewertung bleibt beim ausgewählten Eintrag. Die Zentrale übernimmt sie nicht automatisch für andere Einträge.

Die Übersicht verwendet den beim Eingang gespeicherten Mustervergleich. Einträge ohne diese Zuordnung bleiben einzeln sichtbar. Das Archiv bewahrt die Einzelereignisse gemäß den Aufbewahrungsfristen auf. Im laufenden **Ereignisprotokoll** und im Dienstprotokoll entfallen zusätzliche Meldungen für bereits archivierte und beim Versand gebündelte Messenger-Hinweise. Bei Docker erscheint die unauffällige Lernmeldung für `exec_die` im laufenden Betrieb pro Server und Container in der Regel nur einmal in 15 Minuten. Ein Neustart oder das Verdrängen älterer Einträge aus dem Kurzzeitspeicher kann die Anzeige früher erneuern.

Die lokale statistische Auswertung vergleicht mittlere Warnungen unter anderem nach Server, Dienst, Regel, Aktion, Bereich und, wenn vorhanden, Konto und Quelladresse. Sie funktioniert mit Linux- und Windows-Ereignissen auch ohne persönliches Profil. Ab vier passenden Durchläufen erkennt sie einen regelmäßigen Abstand zwischen fünf Sekunden und 30 Minuten. Zugelassen sind fünf Prozent Abweichung vom ursprünglichen Takt, höchstens zwei Sekunden. In den Details stehen Beginn, Anzahl und Abstand zum Zeitpunkt der Entscheidung.

Bei Docker kann auf `exec_create` innerhalb von zwei Sekunden `exec_start` folgen. Für denselben Container und denselben Kontext zählt dieses Paar als ein Durchlauf. Beide Einträge bleiben im Archiv. Die Zusammenfassung belegt weder denselben Befehl noch die Harmlosigkeit des Vorgangs. `exec_die` meldet das Ende des gestarteten Prozesses.

### Wann bleibt der Messenger still?

Bei einfachen adaptiven Hinweisen mit 30 Punkten und dem Versandweg **Messenger** kann die Zentrale weitere Meldungen bündeln. Dafür muss GroupAlarm den Versand angenommen haben oder bei ausgeschaltetem Messenger eine lokale Mitteilung für die App bereitstehen. Ein offener Versandbeleg reicht dafür nicht aus. Die normale Versandsperre gilt weiterhin.

- Bei einem passenden Docker-Paar kann bereits die zweite Nachricht entfallen. Bei einer erkannten regelmäßigen Serie erinnert die Zentrale frühestens 15 Minuten nach der letzten bestätigten Meldung erneut.
- Prüfe den Auslöser. Ist die Serie harmlos, markiere einen Eintrag der laufenden Serie als **Fehlalarm**. Die zusätzlichen Erinnerungen pausieren dann bis zum Ende dieser Serie, längstens 24 Stunden ab ihrem Beginn. Ändert sich der Takt oder der Kontext, wird neu geprüft. Auch ein Wechsel der Konfigurationsversion beginnt eine neue Auswertung.
- Du kannst dein Urteil korrigieren. Ein **Bestätigter Sicherheitsvorfall** in der Serie hat Vorrang. Alte Bewertungen aus der Zeit vor Einführung der Mustererkennung bleiben im Archiv. Für neue Serien ist eine neue Bewertung erforderlich.
- Kritische Ereignisse, Alarmwege und eigenständige Eskalationsregeln behalten ihre Versandlogik. Bei Web-Warnungen zeigt die Zentrale regelmäßige Schwellenüberschreitungen einer Website an. Der Versand folgt weiterhin den Web-Regeln.

## Modellvergleich und Qualität der lokalen KI

Wähle unter **Sicherheitsvorfälle** den Punkt **Modellvergleich und Qualität der lokalen KI**. Beide Auswertungen verwenden die am Eingang gespeicherten Modellurteile und jeweils die letzte manuelle Bewertung. Die Filter der Ereignisliste ändern die Auswahl nicht. Ein Modellhinweis kann auch ohne Versand entstehen. Die Auswertung selbst löst kein Training aus.

### Lokale KI

Die Zentrale betrachtet die jüngsten 1.000 noch gespeicherten Ereignisse nach Eingang. Jede Zeile enthält die Anfragen an ein [Standortmodell](Ereignis-Transformer.md) im jeweiligen Betriebsmodus sowie den ersten und letzten Eingang in dieser Auswahl. Ein erfolgreich neu trainiertes Modell erhält eine neue Kennung. Sie bleibt über Neustarts, Pausen und Freigaben erhalten. Du findest sie unter **Lernen** und in den Details der einzelnen Ereignisse. Ältere Archivdaten ohne Modellkennung bleiben außen vor.

| Spalte | Was wird gezählt? |
| --- | --- |
| Mit Urteil | Anfragen mit auswertbarer Folgeaktion unter allen Anfragen an das Modell |
| Ohne Urteil | Anfragen ohne auswertbaren Kontext oder mit unbekannter Aktion. Bestätigte Vorfälle darunter sind separat ausgewiesen. |
| Auffällig | Vom Modell markierte Aktionen unter allen Anfragen mit Urteil |
| Manuell geprüft | Einträge mit Rückmeldung unter allen Anfragen, einschließlich Wartungen und ungeklärter Fälle |
| Bestätigte Treffer | Als auffällig markierte Aktionen unter allen bestätigten Sicherheitsvorfällen mit Modellurteil |
| Fehlhinweise | Als auffällig markierte Aktionen unter allen als berechtigt oder als Fehlalarm bewerteten Ereignissen mit Modellurteil |

„–“ steht für einen fehlenden Vergleichswert. Unbewertete Ereignisse, Wartungen und ungeklärte Fälle zählen bei Treffern und Fehlhinweisen nicht mit. Prüfe auch unauffällige Aktionen und bestätigte Vorfälle ohne Modellurteil. Die Auswahl der manuell bewerteten Einträge und die unterschiedlichen Löschfristen können das Bild verzerren. Eine allgemeine Erkennungsrate lässt sich daraus nicht ableiten.

### Hybridbetrieb

Hier zählen die bis zu 1.000 zuletzt bearbeiteten Bewertungen und daraus nur die beim Eingang im Hybridmodus analysierten Ereignisse. Die Tabelle zeigt, wie häufig Transformer, Statistik und beide Modelle gemeinsam die letzte Aktion ungewöhnlich fanden. Die jeweilige Spalte umfasst nur auswertbare Fälle. Die gespeicherten Urteile können aus verschiedenen Modellversionen stammen.

## Aufbewahrung der Sicherheitsvorfälle

Bei `serve` und auf einem installierten Server entsteht im lokalen Datenverzeichnis `state/incidents.sqlite`. Sammler und Demo benötigen keine Ereignisdatenbank. Der Verlauf beginnt mit der aktualisierten Version. Ereignisse aus einem früheren Arbeitsspeicher lassen sich nachträglich nicht einlesen.

Die Datenbank enthält unter anderem Zeitstempel, Quelladressen, Konten, Dienste, Aktionen, Bereiche, Regelentscheidungen, Folgen von Ereignistypen, Modellwerte und manuelle Bewertungen im Klartext. Zur Verknüpfung der Historie speichert sie einen Vergleichswert der bestätigten Kennung. Für das lokale Training speichert sie zusätzlich einen pseudonymen Gruppierungsschlüssel und die Eignung als erfolgreiche Aktion. Der Gruppierungsschlüssel bleibt im lokalen Archiv. Rohprotokolle, Passwörter und Trigger-URLs gehören nicht ins Archiv. Das Datenverzeichnis auf das Dienstkonto beschränken, unter Unix mit `0700` für das Verzeichnis und `0600` für die Datenbank. Unter Windows die NTFS-Berechtigungen entsprechend setzen. Für eine Dateisicherung die Zentrale geordnet beenden und den gesamten Zustand sichern. Die Dateien `-wal` und `-shm` gehören zur laufenden Datenbank.

Webanfragen werden in kurzen Zeitfenstern gezählt. Nur Meldungen ab einer Regelschwelle und Statusmeldungen gelangen ins Archiv. Nginx- und Apache-Einträge enthalten weder Besucher-IP noch Kontoname oder URL. Ein separat erfasstes Anmeldeereignis, etwa aus Keycloak, kann weiterhin eine Quelladresse enthalten. [Datenwege je Quelle](../datenschutz.md)

Optional lassen sich die Fristen in `state/retention.json` ändern. Die folgenden Werte sind die Voreinstellungen in Tagen. Alle vier Felder sind erforderlich. Erlaubt sind ganze Zahlen von 1 bis 3650. Änderungen gelten ab dem nächsten Start.

```json
{"normal": 30, "warning": 90, "incident": 365, "receipts": 365}
```

- `normal` gilt für geringes Risiko, `warning` für mittleres und hohes Risiko, `incident` für kritische Ereignisse. Die Zentrale bereinigt nach lokaler Eingangszeit beim Start und alle 15 Minuten. Der Versandweg ändert die Frist nicht.
- `receipts` gilt für angenommene Versandbelege nach Dateialter, auch für Belege älterer Versionen. Offene Belege und Einträge mit offenem Versand bleiben bis zur Klärung erhalten. Fristen vor dem ersten Start prüfen und ausreichend Speicherplatz einplanen.
- Für den Wiederanlauf liest die Zentrale höchstens die letzte Stunde des zusätzlichen Kontexts, etwa Sitzungsmerkmale und Kontozuordnungen. Älterer Kontext wird bei der nächsten Bereinigung entfernt. Die jeweiligen Regelzeitfenster bleiben unverändert. Wiederhergestellte Daten trainieren keine Profile und lösen selbst keinen Versand aus.
- Ist die Datenbank nicht beschreibbar, bestätigt die Zentrale dem Sammler die Verarbeitung eines neuen Ereignisses nicht. Die Leseposition bleibt stehen. Freien Speicher, Dateirechte und Protokoll der Zentrale prüfen.
