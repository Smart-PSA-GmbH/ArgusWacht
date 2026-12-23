<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Alarmregeln

In der Webverwaltung unter **Alarmregeln** sind die vordefinierten Regeln nach Themen gruppiert. Für jede Regel einen Versandweg auswählen und **Regeln speichern**. Die Änderungen gelten für künftige Ereignisse auf allen Servern. **Vorgabe** stellt die ursprüngliche Auswahl und gegebenenfalls die Schwelle der jeweiligen Regel wieder her. Auch diese Änderung speichern.

- **Nur lokal** hält das Ereignis im Protokoll fest.
- **Messenger** und **Alarm** wählen den jeweiligen HTTP-Flow.
- **Alarm + Messenger** führt beide Wege mit derselben Vorgangs-ID und getrennten Belegen aus. Für jeden ausgeschalteten Kanal zeigt die Zentrale nur eine Vorschau.
- Die Risikobewertung bleibt vom Versandweg unabhängig. Bei mehreren Befunden zu einem Ereignis bestimmt die Hauptregel den Versand. Ein freigegebener Modellhinweis kann im adaptiven Modus einen weiteren Versandweg ergänzen. Das gilt auch im manuellen Modus für eine sonst erlaubte SSH-Anmeldung mit Benutzerschlüssel.

## Wenn das Modell zusätzlich eine ungewöhnliche Ereignisfolge erkennt

Eine ungeprüfte Änderung von Berechtigungen soll zum Beispiel einen Alarm auslösen. Erkennt das Modell zugleich eine ungewöhnliche Ereignisfolge, bleibt die Berechtigungsänderung die Hauptregel. Der Alarm nennt diesen Grund auch dann, wenn für **Ungewöhnliche Ereignisfolge** nur eine lokale Aufzeichnung eingestellt ist. Ist für den Modellhinweis der Messenger ausgewählt, meldet er die ungewöhnliche Folge unter derselben Vorgangs-ID. Wählen beide Regeln denselben Kanal, verschickt die Zentrale dort nur die Meldung der Hauptregel.

Das gilt im adaptiven Modus auch für ungeprüfte administrative Aktionen in Keycloak, sensible Kubernetes-Ressourcen, MQTT-Abonnements mit Platzhaltern, SSH-Anmeldungen mit Benutzerschlüssel und Abweichungen, die bereits ohne Modell die eingestellte Empfindlichkeitsschwelle erreichen. Ein einzelnes neues Quellnetz bleibt unter dieser Schwelle. Kritische Befunde, Fehlanmeldungen und vorrangige Regeln wie der Zugriff mit deaktiviertem Konto behalten ihren eigenen Meldeweg.

Die Versandsperrzeit der Hauptregel gilt unabhängig vom zusätzlichen Modellhinweis. Unter **Sicherheitsvorfälle** zeigt die Begründung, welche Kanäle allein die Modellregel ausgewählt hat. Den Versandstatus seht ihr für jeden Kanal getrennt. Im Modus **Nur Beobachtung** beeinflusst das Modell weder Risiko noch Versand.

## Voreinstellungen

Die folgenden Beispiele gelten bei unveränderten Vorgaben. Unter [GroupAlarm](GroupAlarm.md) muss der jeweilige Versandweg zusätzlich aktiviert sein. Die [Versandbelege](Sicherheitsvorfaelle.md) zeigen das Ergebnis je Kanal.

| Risiko | Beispiel | Versand bei aktiviertem Flow |
| --- | --- | --- |
| Gering | Einzelner Wechsel des Quellnetzes ohne weitere Auffälligkeit | Nur lokales Protokoll |
| Mittel | Drei fehlgeschlagene Anmeldungen innerhalb von zehn Minuten, auch ohne anschließenden Erfolg | Messenger |
| Mittel oder hoch | Neues Gerät zu ungewohnter Zeit, unbekanntes MQTT-Abo mit Platzhalter, deaktiviert gemeldetes Konto oder Erfolg nach drei Fehlanmeldungen | Messenger |
| Kritisch | Zehn Fehlanmeldungen innerhalb von zehn Minuten auf demselben Konto von derselben IP | IT-Alarm wegen Brute-Force-Verdachts |
| Kritisch | Erfolgreiche Anmeldung innerhalb von zehn Minuten nach dem Brute-Force-Verdacht | Zweiter IT-Alarm wegen möglicher Kontoübernahme |
| Hoch | Drei fehlgeschlagene sudo-Passworteingaben nach einer SSH-Anmeldung unter Linux | Messenger |
| Kritisch | Drei Fehlanmeldungen, erfolgreiche Anmeldung und anschließend eine privilegierte Aktion wie eine Rollenzuweisung | IT-Alarm |
| Kritisch | Dieselbe verknüpfte Identität greift erfolgreich auf zwei weitere Server und anschließend auf Kubernetes-Secrets zu | IT-Alarm |

## Öffentliche Statusseiten

Für jede aktivierte Quelle unter [Anbieterstatus](Anbieterstatus.md) warnt die Zentrale einmal per Messenger. Bestätigt die Statusseite nach mindestens fünf Minuten die Störung, folgt ein kritischer Alarm. Wartung oder eine nicht auswertbare Antwort unterbrechen die Wartezeit. Die Entwarnung bleibt standardmäßig lokal. Alle drei Versandwege sowie die Wartezeit sind einstellbar. Über **Regeln je Anbieter festlegen** lässt sich eine einzelne Quelle abweichend konfigurieren, etwa [Alamos nur bei einem Ausfall](Anbieterstatus.md#beispiel-für-alamos).

## Fehlanmeldungen und dienstübergreifende Folgen

Bei Fehlanmeldungen zählt die Zentrale getrennt nach Server, Dienst, Bereich, Konto, Quell-IP und gegebenenfalls Client-ID. Die Schwellen für den ersten Hinweis und den Brute-Force-Verdacht lassen sich ändern. Die erste muss unter der zweiten liegen. Für einen Brute-Force-Alarm müssen Konto und IP vorliegen. Jede Stufe wird pro Serie für zehn Minuten zusammengefasst. Ein Erfolg beendet die Serie. Die anschließende Erfolgsmeldung wird auch dann ausgelöst, wenn die ersten Fehlversuche gerade aus dem Zeitfenster gefallen sind. Beide Stufen laufen unabhängig von der allgemeinen Versandsperrzeit, auch in der Lernphase und bei manuellen Freigaben. Der Zähler umfasst bis zu 4.096 Ereignisse pro Server im Arbeitsspeicher. Nach einem Neustart stellt die Zentrale die jüngsten Versuche für weiterhin aktive Quellen desselben Servers wieder her.

Für die Erkennung einer Rechteerweiterung nach einem Login und den Zugriff auf Kubernetes-Secrets gilt ein Zeitfenster von zehn Minuten. Die erste Folge verlangt dieselbe Identität und übereinstimmende Quelladresse, fehlende Adressen passen nur zu ebenfalls fehlenden. Für die zweite reichen gleiche Kontonamen oder eine gemeinsame IP nicht aus. Eine gemeinsame IP kann eine Messenger-Prüfung auslösen. Die Zentrale hält bis zu 8.192 Vorgänge für diese Korrelation im Arbeitsspeicher. Beim Neustart rekonstruiert sie die letzten zehn Minuten aus dem Archiv. Geänderte Kontozuordnungen schließen die betroffenen alten Verknüpfungen von der weiteren Auswertung aus.

Die **Empfindlichkeit** beeinflusst, welche Kombinationen ungewohnter Merkmale eine Warnung auslösen. Bei **Kritisches System** genügt eine geringere Abweichung. Weitere Auffälligkeiten werden auch bei bekannten Konten und bestätigten Profilen geprüft. Ein einzelner Modellwert löst keinen kritischen Alarm aus.

## Serverausfälle und gestoppte Dienste

Unter **Alarmregeln** gibt es drei Gruppen für Ausfälle. Jede Gruppe hat eigene Zeiten und Versandwege. Diese Einstellungen gelten für alle überwachten Server. Für den echten Versand unter **GroupAlarm** beide HTTP-Flows einrichten und einschalten.

| Gruppe | Erste Meldung im Messenger | Alarm in GroupAlarm |
| --- | --- | --- |
| Ausfälle · Server | 90 Sekunden ohne bestätigten Kontakt | Nach weiteren 5 Minuten ohne Kontakt |
| Ausfälle · Dienste | Sobald ein zuvor laufender Dienst in der Diensteliste fehlt | Nach weiteren 5 Minuten, sobald eine aktuelle Abfrage den Ausfall bestätigt |
| Ausfälle · Webserver | Wie bei Diensten, für die aktivierten Quellen Nginx und Apache | Nach weiteren 5 Minuten mit Bestätigung |

Die erste Frist ist für Server von 60 bis 3.600 Sekunden einstellbar, für Dienste von 0 bis 3.600 Sekunden. Die zweite Frist läuft ab der ersten Meldestufe und beträgt 1 bis 1.440 Minuten. Für jede Stufe und für die Rückkehr stehen **Nur lokal**, **Messenger**, **Alarm** und beide Wege zur Wahl. Die Rückkehr wird standardmäßig nur lokal vermerkt. Eine bestätigte Rückkehr vor der zweiten Stufe beendet die Eskalation. Jede Stufe wird pro durchgehendem Ausfall einmal erfasst. Bereits gespeicherte Einstellungen für Webserver bleiben erhalten.

**Serverkontakt.** Die Zentrale wertet bestätigte Antworten über SSH oder Meldungen des angemeldeten Clients aus. Beim Einschalten und nach einem Neustart hat der Server zunächst die eingestellte Kontaktfrist. Ein Verbindungsabbruch kann auch am Netzwerk oder an einem gestoppten Client liegen. Solange der Kontakt fehlt, erzeugt die Zentrale keine zusätzlichen Alarme für einzelne Dienste. Ein Lesefehler allein bedeutet keinen Serverausfall.

**Dienststatus.** Die Zentrale prüft die [laufenden Systemdienste](Dienste.md) etwa einmal pro Minute. Erst eine erfolgreiche Abfrage mit laufendem Dienst aktiviert die Ausfallerkennung für diesen Dienst. Die Bestätigung für die zweite Stufe muss aus einer erfolgreichen Abfrage ab dem Fristende stammen. Der Alarm kann sich daher bis zur nächsten Abfrage verzögern. Fehlerhafte oder veraltete Listen belegen weder Ausfall noch Rückkehr.

Unter **Übersicht** den Server aufklappen, um die laufenden Ausfälle und den frühesten Zeitpunkt der nächsten Meldung zu sehen. Den tatsächlichen Versandstatus zeigt **Sicherheitsvorfälle**. Die Zentrale speichert den Zustand und die erreichte Stufe im lokalen Vorfallsarchiv. Ein Neustart wiederholt bereits erfasste Stufen nicht. Das Abschalten der Überwachung beendet die zugehörigen Fristen ohne Rückkehrmeldung.

## Ausfall und Rückkehr einer Quelle

Unter **Alarmregeln → Selbstüberwachung** lassen sich „Überwachungsquelle ausgefallen“ und „Überwachungsquelle wieder erreichbar“ getrennt einstellen. Beide Regeln sind anfangs nur lokal aktiv. Für eine Benachrichtigung den gewünschten Meldeweg wählen und unter **GroupAlarm** den zugehörigen Versand einschalten.

Die Zentrale prüft jede eingeschaltete Quelle einzeln. Meldet ein Sammler einen Lesefehler, erkennt die Zentrale den Ausfall beim Statuswechsel zu `error`. Nach 90 Sekunden ohne Kontakt gilt eine Quelle als `missing`, wenn sie seit der Aktivierung noch nie erreichbar war, sonst als `offline`. Der reguläre Prüftakt beträgt 15 Sekunden. Bei SSH zählt eine erfolgreiche Protokollabfrage als Kontakt.

Je durchgehendem Ausfall entsteht eine Meldung. Wechselt der Status beispielsweise von `error` zu `offline`, bleibt es bei der ersten Meldung. Erst der nächste erfolgreiche Kontakt nach einem Ausfall löst die Rückkehrregel aus. Ausschalten und der erste reguläre Kontakt nach dem Einschalten bleiben ohne Benachrichtigung.

Die Selbstüberwachung der einzelnen Protokollquellen beginnt nach einem Neustart erneut. Bei einem andauernden Lesefehler kann daher eine neue Quellenmeldung entstehen. Ein erfolgreicher Kontakt belegt die Erreichbarkeit des Lesers. Ob ein vorgeschalteter Export weiterhin alle Ereignisse liefert, muss der Betreiber gesondert prüfen. Den Ausfall der Zentrale selbst kann nur eine unabhängige Überwachung melden.
