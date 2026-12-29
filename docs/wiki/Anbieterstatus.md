<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Anbieterstatus

Eine Leitstelle meldet Probleme mit der Datenübertragung. Im Reiter **Anbieterstatus** seht ihr, ob der Anbieter dazu bereits eine Störung veröffentlicht hat. Die Statusseiten können mehrere Produkte, Regionen und fremde Leitstellen abdecken. Prüft zusätzlich die eigene Verbindung und den lokalen Dienst. Ein grüner Gesamtstatus allein belegt keine erfolgreiche Alarmzustellung.

## Einrichten

1. Unter **Alarmregeln → Anbieterstatus** die Versandwege und die Wartezeit prüfen. Für einen stillen Test alle drei Regeln auf **Nur protokollieren** stellen. Auch bei ausgeschalteten GroupAlarm-Flows kann eine aktivierte App Meldungen erhalten.
2. Unter **Anbieterstatus** nur die benötigten Quellen einschalten. Alle Schalter sind anfangs aus. Bereits gemeldete Störungen können bei der ersten Abfrage sofort eine Warnung auslösen.
3. Den Zeitpunkt der Abfrage und gegebenenfalls betroffene Komponenten prüfen. **Anzeige aktualisieren** lädt den aktuellen Stand aus der Zentrale. Die Zentrale fragt jede aktivierte Statusseite nach dem Einschalten und anschließend alle fünf Minuten über HTTPS ab, auch bei geschlossenem Browser und ausgeschaltetem Versand.
4. Bei einer Störung die verlinkte Statusseite und die eigene Anbindung prüfen. Die Zentrale zeigt Statuswechsel unter **Ereignisse** und im [Vorfallsarchiv](Sicherheitsvorfaelle.md). Unter [Benachrichtigung](GroupAlarm.md) wählt ihr den Versandweg für App und GroupAlarm.

## Beispiel für Alamos

Im Reiter **Anbieterstatus** bei **Alamos** die Zeile **Globale Regeln** aufklappen. Die Regeln lassen sich schon vor dem Aktivieren der Abfrage speichern.

| Feld | Einstellung für die IT-Bereitschaft |
| --- | --- |
| Auslöser | Nur Ausfall |
| Erste Meldung | Messenger |
| Frist in Minuten | 5 |
| Nach Bestätigung | Alarm |
| Entwarnung | Nur protokollieren |

**Eigene Regeln speichern** wählen, die Zusammenfassung prüfen und die Abfrage einschalten. Eine Einschränkung allein löst bei dieser Auswahl keine Meldung aus. Ein gemeldeter Ausfall führt beim ersten Abruf zur Warnung. Bestätigt die nächste Abfrage den Ausfall nach mindestens fünf Minuten, folgt ein Alarm. Wechselt die Seite inzwischen auf „Eingeschränkt“, kann sie den Ausfall damit nicht bestätigen. Eine neue Frist beginnt erst beim nächsten Ausfall. Entwarnung erfolgt bei gemeldetem Normalbetrieb.

Für einen anderen Anbieter können alle drei Regeln auf **Nur protokollieren** stehen. Wer nur den ersten Hinweis erhalten möchte, stellt **Nach Bestätigung** auf **Nur protokollieren**. Bei **Nur App** meldet das Handy die erste Störung als normale Mitteilung und eine freigegebene Eskalation als kritischen Alarm.

**Globale Regeln verwenden** entfernt die eigenen Werte. Änderungen unter **Alarmregeln → Anbieterstatus** wirken dann wieder auf diese Quelle. Der Schalter **Abfrage** ist unabhängig davon. Die gespeicherten Regeln bleiben auch beim Abschalten und nach Neustarts erhalten. Die Zentrale versendet bereits verarbeitete Meldungen nach einer Regeländerung nicht erneut.

## Wann wird gemeldet?

| Beobachtung je aktivierter Statusseite | Globale Voreinstellung |
| --- | --- |
| Erste veröffentlichte Einschränkung oder erster Ausfall | Einmal Messenger |
| Erneute Bestätigung nach mindestens fünf Minuten | Einmal kritischer Alarm |
| Weitere Meldungen derselben Störung, auch Wechsel zwischen Einschränkung und Ausfall | Keine Wiederholung |
| Wartung oder unbekannter Status, etwa bei Netzfehler oder unerwartetem Datenformat | Kein Versand. Die noch laufende Wartezeit wird unterbrochen. |
| Normalbetrieb nach einer Störung | Entwarnung im Protokoll. Eine spätere Störung zählt neu. |

Beispiel mit fünf Minuten Wartezeit und aktiviertem Messenger-Flow. Um 10:00 Uhr meldet der Anbieter eine Störung. ArgusWacht warnt per Messenger. Um 10:05 Uhr ist die Seite unerreichbar. Der Zustand ist unbekannt. Meldet die Seite um 10:10 Uhr erneut die Störung, beginnt die Wartezeit neu. Frühestens die nächste Bestätigung um 10:15 Uhr löst den Alarm aus. Es gibt keine zweite Messenger-Warnung während dieser Folge.

Unter [Alarmregeln](Alarmregeln.md) lassen sich die Regeln für Erstmeldung, Bestätigung und Entwarnung sowie die Eskalationsfrist von 5 bis 1.440 Minuten ändern. Entscheidend ist der erste erfolgreiche Abruf nach Fristablauf. Die Zentrale merkt sich den Stand über Neustarts. Ausschalten beendet die Überwachung dieser Quelle und löscht den aktuellen Störungsstand. Bei erneutem Einschalten kann dieselbe Störung wieder gemeldet werden.

Der Störungsstand wird vor dem Versand gespeichert, um Wiederholungen nach Neustarts zu vermeiden. Unterbricht ein Absturz den Vorgang zwischen Speicherung und Versand, kann die Meldung ausbleiben. Nach einem ungeplanten Neustart offene Störungen mit den Versandbelegen und dem Eingang beim Empfänger abgleichen.

Die Statusseite von GroupAlarm ist selbst eine optionale Quelle. Eine Meldung dort sperrt keinen Versand. Im [Backup-Betrieb](GroupAlarm.md#versandweg-wählen) zählt das Ergebnis des jeweiligen Versandversuchs. Fehlt ein benötigter Flow oder bleibt die Annahme aus, stellt die Zentrale die Meldung einmal für die gekoppelten Geräte bereit.

## FloriaX einschalten

Legt unter **Anbieterstatus → FloriaX** die Regeln fest und aktiviert **Abfrage**. Die Abfrage ist anfangs ausgeschaltet. Die Zentrale liest den öffentlichen Status alle fünf Minuten. Eine Platzhalterseite, HTTP 404 oder ein veralteter Bericht ergeben **Unbekannt**. In diesem Fall verschickt die Zentrale keine Störungsmeldung oder Entwarnung.

FloriaX prüft Web-App, API, MQTT und den veröffentlichten Zustand der GroupAlarm-API und der Flows. Bei Alarmverarbeitung, Push, Datenbank und mobilen Apps stammen die Meldungen vom FloriaX-Team. Eine Leistungseinschränkung oder ein Teilausfall erscheint als **Eingeschränkt**, ein Ausfall als **Ausfall gemeldet**. Wenn ihr auch die separate GroupAlarm-Quelle einschaltet, können beide Statusseiten dieselbe Störung melden.

## Geprüfte öffentliche Quellen

Die FloriaX-Schnittstelle ließ sich am 29. Dezember 2026 ohne Anmeldung auslesen, die übrigen zehn Quellen am 23. Dezember 2026. Die Tabelle beschreibt den Umfang des jeweiligen öffentlichen Berichts. Sie ist keine laufende Betriebsanzeige.

| Öffentliche Statusseite | Was sich damit beurteilen lässt | Datenquelle |
| --- | --- | --- |
| [iSE](https://ise-online.statuspage.io/) | Zentral angebotene iSE-Dienste, darunter iSE-COBRA 4e WDX3. Eine lokale COBRA-Installation separat prüfen. | [Statuspage](https://ise-online.statuspage.io/api/v2/summary.json) |
| [GroupAlarm](https://status.groupalarm.com/) | Web, API, Flows, Push, SMS, Anrufe, Messenger, ERIC, FRED und GroupAlarm Box. Einzelne Trigger zusätzlich anhand ihrer Versandbelege prüfen. | [Statuspage](https://status.groupalarm.com/api/v2/summary.json) |
| [DIVERA 24/7](https://divera247-status.de/) | Gesamtstatus plus optionale Angaben etwa zu API, Websocket, Apps, WDX3, Karten und Routing. | [Instatus v3](https://api.instatus.com/status/divera247-status.de/v3/summary.json) |
| [Alamos](https://alamos.betteruptime.com/) | Backend, Connect, Chat und Kartendienste rund um FE2 und aPager PRO. Den eigenen FE2-Server als lokalen Dienst einrichten. | [Better Stack](https://alamos.betteruptime.com/index.json) |
| [Feuer Software](https://status.feuersoftware.com/) | Connect, Portal, API, Geocoding, GPS und MQTT-Dienste. [EinsatzApp](https://feuersoftware.com/einsatzapp-zusatzalarmierung/) und EinsatzMonitor sind hier keine separaten Monitore. | [Better Stack](https://status.feuersoftware.com/index.json) |
| [Feuer Software – Leitstellen](https://leitstellen-status.feuersoftware.com/) | Eigener Gesamtstatus für die veröffentlichten Leitstellenanbindungen, darunter regionale WDX-Verbindungen. Auch eine Störung in einer anderen Region kann die Regel auslösen. | [Better Stack](https://leitstellen-status.feuersoftware.com/index.json) |
| [fireplan](https://status.fireplan.de/) | Neun Monitore für Datenbanken, Storage, API, Website, Display, Terminal und Web. Der [Anbieter](https://www.fireplan.de/post/version-5-2-0-0) nennt zentrale Dienste. App und Synchronisierung sind nicht separat ausgewiesen. | [UptimeRobot](https://status.fireplan.de/api/getMonitorList/pL9jLszJxK) |
| [AlarmPunkt](https://status.alarmpunkt.de/) | Portal, Alarmannahme, Push-Relay und Chat. ArgusWacht prüft jeweils den neuesten Messwert. | [Komponenten](https://status.alarmpunkt.de/api/status-page/alarmpunkt) und [Messwerte](https://status.alarmpunkt.de/api/status-page/heartbeat/alarmpunkt) |
| [ConvoyPlan](https://web.convoyplan.de/status) | Gehostete Instanz für Marschverbandsplanung mit Anmeldung, Konvoidaten, Routen, Live-Tracking, Verkehr und Wetter. Selbst betriebene Installationen separat prüfen. | [Öffentliche API](https://web.convoyplan.de/api/status/public) |
| [collact](https://status.collact.ch/) | Schweizer Plattform für Einsatzplanung und Einsatzführung, etwa bei den [Feuerwehren Basel-Landschaft](https://epla-fw-bl.ch/). | [Instatus v3](https://api.instatus.com/status/status.collact.ch/v3/summary.json) |
| [FloriaX](https://status.floriax.de/) | Web-App, API, MQTT und GroupAlarm mit automatischen Prüfungen. Für die übrigen Komponenten werden Störungen und Wartungen redaktionell gemeldet. | [Öffentliche Zusammenfassung](https://status.floriax.de/api/summary) |

Die Regeln werten den Gesamtstatus pro Seite aus. Komponentennamen erscheinen als Zusatzinformation, soweit der Anbieter sie bereitstellt. Eine einzelne Region lässt sich derzeit nicht auswählen. Zwei aktivierte Seiten können deshalb dasselbe Grundproblem getrennt melden.

Bei fireplan und AlarmPunkt bedeutet ein ausgefallener Teil der Monitore „Eingeschränkt“. Erst wenn alle gemeldeten Monitore ausgefallen sind, gilt „Ausfall“. Wer schon bei einem einzelnen gestörten Dienst informiert werden möchte, wählt **Einschränkung oder Ausfall**. Bei DIVERA und collact unterscheidet der Gesamtstatus keine Ausfallstufen. Deshalb ist dort ausschließlich diese kombinierte Auswahl möglich. Veraltete, ungültige oder unvollständige Statusmeldungen können keine Eskalation bestätigen.

## Wie die Auswahl zustande kam

Anbieter zählen unterschiedliche Einheiten wie Leitstellen, Organisationen, Installationen oder Personen. Eine belastbare Rangfolge für deutsche Feuerwehren lässt sich daraus nicht ableiten. [iSE](https://www.ise-online.com/de/) nennt mehr als die Hälfte der deutschen 112-Leitstellen als Nutzer von COBRA. [GroupAlarm](https://www.groupalarm.com/blog/landkreis-emsland-alarmiert-einsatzkr%C3%A4fte-%C3%BCber-%C3%B6ffentliches-mobilfunknetz/) beschreibt die Alarmierung im Landkreis Emsland. [DIVERA 24/7](https://www.divera247.com/startseite) und [Alamos](https://www.alamos.gmbh/) arbeiten auch für andere Branchen. Für die Auswahl war zusätzlich ein öffentlich auslesbarer Statusbericht entscheidend.

Für die folgenden Produkte ließ sich bei der Recherche keine hinreichend belegte, öffentlich nutzbare Statusschnittstelle des Betreibers bestätigen. Die verlinkten Quellen belegen Einsatz oder Verbreitung. Kundenportale und regionale Angebote können weitere Informationen liefern.

| Produkt | Beleg und Einsatzgebiet |
| --- | --- |
| [FeuerON](https://www.nlbk.niedersachsen.de/startseite/brandschutz/feueron/feueron-247887.html) | Das Land Niedersachsen stellt die Verwaltungssoftware seinen Feuerwehren zur Verfügung. |
| [ZMS Florix Hessen](https://hlfs.hessen.de/florix-hessen) | Die Hessische Landesfeuerwehrschule dokumentiert das Landesverfahren. |
| [MP-FEUER](https://www.mpbos.de/produkte/software-mp-feuer/mp-feuer-10-gute-gruende/) | Der Anbieter nennt über 6.000 ausgestattete Feuerwehren, Rettungsdienste und Kommunen im deutschsprachigen Raum. |
| [Fireboard](https://fireboard.net/praxisbeispiele/anwenderbericht-landkreis-leipzig/) | Anwenderbericht zur Einsatzführung im Landkreis Leipzig. |
| [Alarm Dispatcher](https://alarm-dispatcher.de/references/) | Alarmierung etwa bei der Feuerwehr Chemnitz. |
| [blaulichtSMS](https://blaulichtsms.net/) | Laut Anbieter über 4.000 Feuerwehren in Europa. |

Für eigene Installationen bieten sich die [lokale Dienstüberwachung](Dienste.md) und [Anwendungsereignisse](Anwendungen-und-Keycloak.md) an. Eine erreichbare Produktwebsite allein sagt zu wenig über den Betriebszustand einer Alarmierungsplattform aus.

## Netzwerk und Datenschutz

Die Zentrale benötigt DNS und ausgehendes HTTPS auf Port 443 nur für die gewählten Quellen. Bei DIVERA und collact ist das Abfrageziel `api.instatus.com`. Bei den anderen Seiten ist es der jeweilige Host der Statusseite. Die Ziele sind fest hinterlegt. Weiterleitungen, fremde Zieladressen und Antworten über einem MiB werden verworfen. Ein Aufruf über den Browser-Link ist eine separate Verbindung des Arbeitsplatzes. Vor dem Einschalten die [Datenschutzhinweise](../datenschutz.md#öffentliche-statusseiten) beachten.
