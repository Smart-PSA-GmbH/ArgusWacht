<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Anbieterstatus

Eine Leitstelle meldet Probleme mit der Datenübertragung. Im Reiter **Anbieterstatus** seht ihr, ob der Anbieter dazu bereits eine Störung veröffentlicht hat. Die Statusseiten können mehrere Produkte, Regionen und fremde Leitstellen abdecken. Prüft zusätzlich die eigene Verbindung und den lokalen Dienst. Ein grüner Gesamtstatus allein belegt keine erfolgreiche Alarmzustellung.

## Einrichten

1. Unter **Alarmregeln → Anbieterstatus** die Versandwege und die Wartezeit prüfen. Zum Ausprobieren alle drei Regeln auf **Nur lokal** stellen. Alternativ beide Versandwege unter [GroupAlarm](GroupAlarm.md) ausgeschaltet lassen.
2. Unter **Anbieterstatus** nur die benötigten Quellen einschalten. Alle Schalter sind anfangs aus. Bereits gemeldete Störungen können bei der ersten Abfrage sofort eine Warnung auslösen.
3. Den Zeitpunkt der Abfrage und gegebenenfalls betroffene Komponenten prüfen. **Anzeige aktualisieren** lädt den aktuellen Stand aus der Zentrale. Die Zentrale fragt jede aktivierte Statusseite nach dem Einschalten und anschließend alle fünf Minuten über HTTPS ab, auch bei geschlossenem Browser und ausgeschaltetem Versand.
4. Bei einer Störung die verlinkte Statusseite und die eigene Anbindung prüfen. Die Zentrale zeigt Statuswechsel unter **Ereignisse** und im [Vorfallsarchiv](Sicherheitsvorfaelle.md). Unter **GroupAlarm** lassen sich die beiden Flows getrennt freischalten.

## Wann wird gemeldet?

| Beobachtung je aktivierter Statusseite | Voreinstellung |
| --- | --- |
| Erste veröffentlichte Einschränkung oder erster Ausfall | Einmal Messenger |
| Erneute Bestätigung nach mindestens fünf Minuten | Einmal kritischer GroupAlarm-Alarm |
| Weitere Meldungen derselben Störung, auch Wechsel zwischen Einschränkung und Ausfall | Keine Wiederholung |
| Wartung oder unbekannter Status, etwa bei Netzfehler oder unerwartetem Datenformat | Kein Versand. Die noch laufende Wartezeit wird unterbrochen. |
| Normalbetrieb nach einer Störung | Lokale Entwarnung. Eine spätere Störung zählt neu. |

Beispiel mit fünf Minuten Wartezeit und aktiviertem Versand. Um 10:00 Uhr meldet der Anbieter eine Störung. ArgusWacht warnt per Messenger. Um 10:05 Uhr ist die Seite unerreichbar. Der Zustand ist unbekannt. Meldet die Seite um 10:10 Uhr erneut die Störung, beginnt die Wartezeit neu. Frühestens die nächste Bestätigung um 10:15 Uhr löst den Alarm aus. Es gibt keine zweite Messenger-Warnung während dieser Folge.

Unter [Alarmregeln](Alarmregeln.md) lassen sich alle drei Versandwege und die Eskalationsfrist von 5 bis 1.440 Minuten ändern. Entscheidend ist der erste erfolgreiche Abruf nach Fristablauf. Die Zentrale merkt sich den Stand über Neustarts. Ausschalten beendet die Überwachung dieser Quelle und löscht den aktuellen Störungsstand. Bei erneutem Einschalten kann dieselbe Störung wieder gemeldet werden.

Der Störungsstand wird vor dem Versand gespeichert, um Wiederholungen nach Neustarts zu vermeiden. Unterbricht ein Absturz den Vorgang zwischen Speicherung und Versand, kann die Meldung ausbleiben. Nach einem ungeplanten Neustart offene Störungen mit den Versandbelegen und dem Eingang beim Empfänger abgleichen.

Die Statusseite von GroupAlarm ist selbst eine optionale Quelle. Eine Meldung dort sperrt keinen Versand. Nur wenn GroupAlarm die Annahme eines tatsächlich versuchten kritischen Alarms nicht bestätigt, greift die konfigurierte [lokale App-Alarmierung](../../mobile/README.md).

## Geprüfte öffentliche Quellen

Stand der Recherche am 23. Dezember 2026. Für fünf Anbieter sind sechs Statusseiten einzeln auswählbar. Jede verlinkte JSON-Schnittstelle ließ sich bei der Prüfung ohne Anmeldung auslesen. Die Tabelle beschreibt den Umfang des jeweiligen öffentlichen Berichts. Sie ist keine laufende Betriebsanzeige.

| Öffentliche Statusseite | Was sich damit beurteilen lässt | Datenquelle |
| --- | --- | --- |
| [iSE](https://ise-online.statuspage.io/) | Zentral angebotene iSE-Dienste, darunter iSE-COBRA 4e WDX3. Eine lokale COBRA-Installation separat prüfen. | [Statuspage](https://ise-online.statuspage.io/api/v2/summary.json) |
| [GroupAlarm](https://status.groupalarm.com/) | Unter anderem Alarmierung, API, Flows, Apps und Messenger. Einzelne Trigger zusätzlich anhand ihrer Versandbelege prüfen. | [Statuspage](https://status.groupalarm.com/api/v2/summary.json) |
| [DIVERA 24/7](https://divera247-status.de/) | Gesamtstatus. Details zu Web, Apps und Schnittstellen bietet die verlinkte Seite. Die Kurzantwort fasst Störungen ohne getrennte Schweregrade zusammen. | [Instatus](https://divera247-status.de/summary.json) |
| [Alamos](https://alamos.betteruptime.com/) | Zentrale Dienste rund um FE2 und aPager PRO. Den eigenen FE2-Server als lokalen Dienst einrichten. | [Better Stack](https://alamos.betteruptime.com/index.json) |
| [Feuer Software](https://status.feuersoftware.com/) | Connect, Portal, API und MQTT-Dienste, relevant unter anderem für die [EinsatzApp](https://feuersoftware.com/einsatzapp-zusatzalarmierung/). | [Better Stack](https://status.feuersoftware.com/index.json) |
| [Feuer Software – Leitstellen](https://leitstellen-status.feuersoftware.com/) | Eigener Gesamtstatus für die veröffentlichten Leitstellenanbindungen, darunter regionale WDX-Verbindungen. Auch eine Störung in einer anderen Region kann die Regel auslösen. | [Better Stack](https://leitstellen-status.feuersoftware.com/index.json) |

Die Regeln werten den Gesamtstatus pro Seite aus. Komponentennamen erscheinen als Zusatzinformation, soweit der Anbieter sie bereitstellt. Eine einzelne Region lässt sich derzeit nicht auswählen. Zwei aktivierte Seiten können deshalb dasselbe Grundproblem getrennt melden.

## Wie die Auswahl zustande kam

Anbieter zählen unterschiedliche Einheiten wie Leitstellen, Organisationen, Installationen oder Personen. Eine belastbare Rangfolge für deutsche Feuerwehren lässt sich daraus nicht ableiten. [iSE](https://www.ise-online.com/de/) nennt mehr als die Hälfte der deutschen 112-Leitstellen als Nutzer von COBRA. [GroupAlarm](https://www.groupalarm.com/blog/landkreis-emsland-alarmiert-einsatzkr%C3%A4fte-%C3%BCber-%C3%B6ffentliches-mobilfunknetz/) beschreibt die Alarmierung im Landkreis Emsland. [DIVERA 24/7](https://www.divera247.com/startseite) und [Alamos](https://www.alamos.gmbh/) arbeiten auch für andere Branchen. Für die Auswahl war zusätzlich ein öffentlich auslesbarer Statusbericht entscheidend.

Für die folgenden Produkte ließ sich bei der Recherche keine hinreichend belegte, öffentlich nutzbare Statusschnittstelle des Betreibers bestätigen. Die verlinkten Quellen belegen Einsatz oder Verbreitung. Kundenportale und regionale Angebote können weitere Informationen liefern.

| Produkt | Beleg und Einsatzgebiet |
| --- | --- |
| [FeuerON](https://www.nlbk.niedersachsen.de/startseite/brandschutz/feueron/feueron-247887.html) | Das Land Niedersachsen stellt die Verwaltungssoftware seinen Feuerwehren zur Verfügung. |
| [ZMS Florix Hessen](https://hlfs.hessen.de/florix-hessen) | Die Hessische Landesfeuerwehrschule dokumentiert das Landesverfahren. |
| [MP-FEUER](https://www.mpbos.de/produkte/software-mp-feuer/mp-feuer-10-gute-gruende/) | Der Anbieter nennt über 6.000 ausgestattete Feuerwehren, Rettungsdienste und Kommunen im deutschsprachigen Raum. |
| [fireplan](https://www.fireplan.de/referenzen) | Referenzen für Feuerwehrverwaltung in mehreren Regionen. |
| [Fireboard](https://fireboard.net/praxisbeispiele/anwenderbericht-landkreis-leipzig/) | Anwenderbericht zur Einsatzführung im Landkreis Leipzig. |
| [Alarm Dispatcher](https://alarm-dispatcher.de/references/) | Alarmierung etwa bei der Feuerwehr Chemnitz. |
| [blaulichtSMS](https://blaulichtsms.net/) | Laut Anbieter über 4.000 Feuerwehren in Europa. |

Für eigene Installationen bieten sich die [lokale Dienstüberwachung](Dienste.md) und [Anwendungsereignisse](Anwendungen-und-Keycloak.md) an. Eine erreichbare Produktwebsite allein sagt zu wenig über den Betriebszustand einer Alarmierungsplattform aus.

## Netzwerk und Datenschutz

Die Zentrale benötigt DNS und ausgehendes HTTPS auf Port 443 nur für die gewählten Quellen. Die Ziele sind fest hinterlegt. Weiterleitungen, fremde Zieladressen und Antworten über einem MiB werden verworfen. Ein Aufruf über den Browser-Link ist eine separate Verbindung des Arbeitsplatzes. Vor dem Einschalten die [Datenschutzhinweise](../datenschutz.md#öffentliche-statusseiten) beachten.
