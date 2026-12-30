<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Alarmregeln

Unter **Alarmregeln** legt ihr für jede Regel fest, ob ArgusWacht einen Vorfall melden soll. Mit **Regeln speichern** gelten die Änderungen für künftige Ereignisse auf allen Servern. **Vorgabe** stellt die ursprüngliche Auswahl und gegebenenfalls die Schwelle der jeweiligen Regel wieder her. Auch diese Änderung speichern.

- **Nur protokollieren** hält das Ereignis ohne App-Mitteilung oder externen Versand fest.
- **Messenger** sieht eine Meldung an den Messenger-Flow vor.
- **Alarm** sieht einen Aufruf des Alarm-Flows vor.
- **Alarm + Messenger** wählt beide Flows mit derselben Vorgangs-ID und getrennten Versandbelegen.

Unter [Benachrichtigung](GroupAlarm.md#versandweg-wählen) bestimmt ihr, wohin die Meldungen gehen. Mit **Nur App** erhalten gekoppelte Geräte bei allen drei meldepflichtigen Einstellungen eine lokale Mitteilung. Im Backup-Betrieb genügt ein fehlender oder fehlgeschlagener gewählter Flow, damit die Zentrale die Meldung einmal lokal bereitstellt. Alternativ könnt ihr parallel über die App und GroupAlarm oder ausschließlich über GroupAlarm benachrichtigen.

Für wiederkehrende mittlere Messenger-Hinweise kann die Zentrale den Versand bündeln. Unter [Wiederkehrende Warnungen](Sicherheitsvorfaelle.md#wiederkehrende-warnungen) erfahrt ihr, wann eine Erinnerung kommt und wie sich eine Bewertung als Fehlalarm auswirkt.

**Anmeldungen → Quell-IP außerhalb Deutschlands** steht zunächst auf **Nur protokollieren**. Die Regel `foreign_ip` erzeugt bei einem ansonsten unauffälligen Zugriff aus dem Ausland einen Verdachtsfall. Das gilt auch in der Lernphase und bei manuellen Freigaben. Die Zentrale übernimmt diesen Zugriff nicht als normales Verhalten. Die [Herkunft der Quell-IP](Sicherheitsvorfaelle.md#herkunft-der-quell-ip) fließt mit bis zu zehn Punkten in den Risikowert ein.

Wenn ihr den Versand aktiviert, meldet die Zentrale die erste passende Fehlanmeldung einer Serie. Weitere Auslandshinweise derselben Serie werden für zehn Minuten zusammengefasst. Eine erfolgreiche Anmeldung beendet die Serie. Eine bereits greifende Regel, etwa **Wiederholte Fehlanmeldungen** oder **Brute-Force-Verdacht**, behält ihren eigenen Versandweg. Die Herkunft löst dann keine zusätzliche Nachricht aus.

Die Risikobewertung bleibt von der Auswahl unabhängig. Die App behandelt nur als **Kritisch** eingestufte Ereignisse als kritische Alarme. Bei mehreren Befunden bestimmt die Hauptregel den Versand. Ein freigegebener Modellhinweis kann im adaptiven Modus einen weiteren Versandweg ergänzen. Das gilt auch im manuellen Modus für eine sonst erlaubte SSH-Anmeldung mit Benutzerschlüssel.

## Wenn das Modell zusätzlich eine ungewöhnliche Ereignisfolge erkennt

Eine ungeprüfte Änderung von Berechtigungen soll zum Beispiel einen Alarm auslösen. Erkennt das Modell zugleich eine ungewöhnliche Ereignisfolge, bleibt die Berechtigungsänderung die Hauptregel. Der Alarm nennt diesen Grund auch dann, wenn für **Ungewöhnliche Ereignisfolge** nur eine lokale Aufzeichnung eingestellt ist. Ist für den Modellhinweis der Messenger ausgewählt, kommt dieser Weg unter derselben Vorgangs-ID hinzu. Wählen beide Regeln denselben Kanal, verschickt die Zentrale dort nur die Meldung der Hauptregel. Die App erhält pro Vorfall höchstens eine Mitteilung.

Das gilt im adaptiven Modus auch für ungeprüfte administrative Aktionen in Keycloak, sensible Kubernetes-Ressourcen, MQTT-Abonnements mit Platzhaltern, SSH-Anmeldungen mit Benutzerschlüssel und Abweichungen, die bereits ohne Modell die eingestellte Empfindlichkeitsschwelle erreichen. Ein einzelnes neues Quellnetz bleibt unter dieser Schwelle. Kritische Befunde, Fehlanmeldungen und vorrangige Regeln wie der Zugriff mit deaktiviertem Konto behalten ihren eigenen Meldeweg.

Die Versandsperrzeit der Hauptregel gilt unabhängig vom zusätzlichen Modellhinweis. Unter **Sicherheitsvorfälle** zeigt die Begründung, welche Kanäle allein die Modellregel ausgewählt hat. Den Versandstatus seht ihr für jeden Kanal getrennt. Im Modus **Nur Beobachtung** beeinflusst das Modell weder Risiko noch Versand.

## Voreinstellungen

Die Beispiele zeigen die voreingestellten Regeln. Unter [Sicherheitsvorfälle](Sicherheitsvorfaelle.md) lässt sich das Ergebnis für App und GroupAlarm getrennt prüfen.

| Risiko | Beispiel | Voreinstellung |
| --- | --- | --- |
| Gering | Einzelner Wechsel des Quellnetzes ohne weitere Auffälligkeit | Nur protokollieren |
| Mittel | Drei fehlgeschlagene Anmeldungen innerhalb von zehn Minuten, auch ohne anschließenden Erfolg | Messenger |
| Mittel oder hoch | Neues Gerät zu ungewohnter Zeit, unbekanntes MQTT-Abo mit Platzhalter, deaktiviert gemeldetes Konto oder Erfolg nach drei Fehlanmeldungen | Messenger |
| Kritisch | Zehn Fehlanmeldungen innerhalb von zehn Minuten auf demselben Konto von derselben IP | Alarm wegen Brute-Force-Verdachts |
| Kritisch | Erfolgreiche Anmeldung innerhalb von zehn Minuten nach dem Brute-Force-Verdacht | Zweiter Alarm wegen möglicher Kontoübernahme |
| Hoch | Drei fehlgeschlagene sudo-Passworteingaben nach einer SSH-Anmeldung unter Linux | Messenger |
| Kritisch | Drei Fehlanmeldungen, erfolgreiche Anmeldung und anschließend eine privilegierte Aktion wie eine Rollenzuweisung | Alarm |
| Kritisch | Dieselbe verknüpfte Identität greift erfolgreich auf zwei weitere Server und anschließend auf Kubernetes-Secrets zu | Alarm |

## Funkspektrum

Für jedes [Funkband](Funkspektrum.md) sind die Zeiten für Warnung und Alarm einzeln einstellbar. Bei anhaltender Auffälligkeit folgt in der Voreinstellung nach einer Minute eine Warnung (Regel **Messenger**) und nach insgesamt fünf Minuten ein Alarm. Fehlen über 45 Sekunden lang vollständige Messungen, meldet die Zentrale den Messausfall separat über die Regel **Messenger**. Entwarnung und Rückkehr der Messung werden standardmäßig nur protokolliert.

## Öffentliche Statusseiten

Für jede aktivierte Quelle unter [Anbieterstatus](Anbieterstatus.md) meldet die Zentrale die erste Störung über die Regel **Messenger**. Bestätigt die Statusseite nach mindestens fünf Minuten die Störung, folgt ein kritischer Alarm. Wartung oder eine nicht auswertbare Antwort unterbrechen die Wartezeit. Die Entwarnung wird standardmäßig nur protokolliert. Ihr könnt die drei Regeln und die Wartezeit anpassen. Über **Regeln je Anbieter festlegen** lässt sich eine einzelne Quelle abweichend konfigurieren, etwa [Alamos nur bei einem Ausfall](Anbieterstatus.md#beispiel-für-alamos).

## Fehlanmeldungen und dienstübergreifende Folgen

Bei Fehlanmeldungen zählt die Zentrale getrennt nach Server, Dienst, Bereich, Konto, Quell-IP und gegebenenfalls Client-ID. Die Schwellen für den ersten Hinweis und den Brute-Force-Verdacht lassen sich ändern. Die erste muss unter der zweiten liegen. Für einen Brute-Force-Alarm müssen Konto und IP vorliegen. Jede Stufe wird pro Serie für zehn Minuten zusammengefasst. Ein Erfolg beendet die Serie. Die anschließende Erfolgsmeldung wird auch dann ausgelöst, wenn die ersten Fehlversuche gerade aus dem Zeitfenster gefallen sind. Beide Stufen laufen unabhängig von der allgemeinen Versandsperrzeit, auch in der Lernphase und bei manuellen Freigaben. Der Zähler umfasst bis zu 4.096 Ereignisse pro Server im Arbeitsspeicher. Nach einem Neustart stellt die Zentrale die jüngsten Versuche für weiterhin aktive Quellen desselben Servers wieder her.

Für die Erkennung einer Rechteerweiterung nach einem Login und den Zugriff auf Kubernetes-Secrets gilt ein Zeitfenster von zehn Minuten. Die erste Folge verlangt dieselbe Identität und übereinstimmende Quelladresse, fehlende Adressen passen nur zu ebenfalls fehlenden. Für die zweite reichen gleiche Kontonamen oder eine gemeinsame IP nicht aus. Eine gemeinsame IP kann eine Messenger-Prüfung auslösen. Die Zentrale hält bis zu 8.192 Vorgänge für diese Korrelation im Arbeitsspeicher. Beim Neustart rekonstruiert sie die letzten zehn Minuten aus dem Archiv. Geänderte Kontozuordnungen schließen die betroffenen alten Verknüpfungen von der weiteren Auswertung aus.

Die **Empfindlichkeit** beeinflusst, welche Kombinationen ungewohnter Merkmale eine Warnung auslösen. Bei **Kritisches System** genügt eine geringere Abweichung. Weitere Auffälligkeiten werden auch bei bekannten Konten und bestätigten Profilen geprüft. Ein einzelner Modellwert löst keinen kritischen Alarm aus.

## Serverausfälle und gestoppte Dienste

Unter **Alarmregeln** gibt es drei Gruppen für Ausfälle. Jede Gruppe hat eigene Zeiten und Versandwege. Diese Einstellungen gelten für alle überwachten Server. Bei unveränderten Regeln und **Nur App** erhält das gekoppelte Gerät zunächst eine normale Mitteilung und bei bestätigter Eskalation einen kritischen Alarm.

| Gruppe | Erste Meldung (Messenger) | Kritische Eskalation (Alarm) |
| --- | --- | --- |
| Ausfälle · Server | 90 Sekunden ohne bestätigten Kontakt | Nach weiteren 5 Minuten ohne Kontakt |
| Ausfälle · Dienste | Sobald ein zuvor laufender Dienst in der Diensteliste fehlt | Nach weiteren 5 Minuten, sobald eine aktuelle Abfrage den Ausfall bestätigt |
| Ausfälle · Webserver | Wie bei Diensten, für die aktivierten Quellen Nginx und Apache | Nach weiteren 5 Minuten mit Bestätigung |

Die erste Frist ist für Server von 60 bis 3.600 Sekunden einstellbar, für Dienste von 0 bis 3.600 Sekunden. Die zweite Frist läuft ab der ersten Meldestufe und beträgt 1 bis 1.440 Minuten. Für jede Stufe und für die Rückkehr stehen **Nur protokollieren**, **Messenger**, **Alarm** und **Alarm + Messenger** zur Wahl. Die Rückkehr wird standardmäßig nur protokolliert. Eine bestätigte Rückkehr vor der zweiten Stufe beendet die Eskalation. Jede Stufe wird pro durchgehendem Ausfall einmal erfasst. Bereits gespeicherte Einstellungen für Webserver bleiben erhalten.

**Serverkontakt.** Die Zentrale wertet bestätigte Antworten über SSH oder Meldungen des angemeldeten Clients aus. Beim Einschalten und nach einem Neustart hat der Server zunächst die eingestellte Kontaktfrist. Ein Verbindungsabbruch kann auch am Netzwerk oder an einem gestoppten Client liegen. Solange der Kontakt fehlt, erzeugt die Zentrale keine zusätzlichen Alarme für einzelne Dienste. Ein Lesefehler allein bedeutet keinen Serverausfall.

**Dienststatus.** Die Zentrale prüft die [laufenden Systemdienste](Dienste.md) etwa einmal pro Minute. Erst eine erfolgreiche Abfrage mit laufendem Dienst aktiviert die Ausfallerkennung für diesen Dienst. Die Bestätigung für die zweite Stufe muss aus einer erfolgreichen Abfrage ab dem Fristende stammen. Der Alarm kann sich daher bis zur nächsten Abfrage verzögern. Fehlerhafte oder veraltete Listen belegen weder Ausfall noch Rückkehr.

Unter **Übersicht** den Server aufklappen, um die laufenden Ausfälle und den frühesten Zeitpunkt der nächsten Meldung zu sehen. Den tatsächlichen Versandstatus zeigt **Sicherheitsvorfälle**. Die Zentrale speichert den Zustand und die erreichte Stufe im lokalen Vorfallsarchiv. Ein Neustart wiederholt bereits erfasste Stufen nicht. Das Abschalten der Überwachung beendet die zugehörigen Fristen ohne Rückkehrmeldung.

## Ausfall und Rückkehr einer Quelle

Unter **Alarmregeln → Selbstüberwachung** lassen sich „Überwachungsquelle ausgefallen“ und „Überwachungsquelle wieder erreichbar“ getrennt einstellen. Beide Regeln stehen anfangs auf **Nur protokollieren**. Für eine Meldung die gewünschte Regel ändern und den [Versandweg](GroupAlarm.md#versandweg-wählen) prüfen.

Die Zentrale prüft jede eingeschaltete Quelle einzeln. Meldet ein Sammler einen Lesefehler, erkennt die Zentrale den Ausfall beim Statuswechsel zu `error`. Nach 90 Sekunden ohne Kontakt gilt eine Quelle als `missing`, wenn sie seit der Aktivierung noch nie erreichbar war, sonst als `offline`. Der reguläre Prüftakt beträgt 15 Sekunden. Bei SSH zählt eine erfolgreiche Protokollabfrage als Kontakt.

Je durchgehendem Ausfall entsteht eine Meldung. Wechselt der Status beispielsweise von `error` zu `offline`, bleibt es bei der ersten Meldung. Erst der nächste erfolgreiche Kontakt nach einem Ausfall löst die Rückkehrregel aus. Ausschalten und der erste reguläre Kontakt nach dem Einschalten bleiben ohne Benachrichtigung.

Die Selbstüberwachung der einzelnen Protokollquellen beginnt nach einem Neustart erneut. Bei einem andauernden Lesefehler kann daher eine neue Quellenmeldung entstehen. Ein erfolgreicher Kontakt belegt die Erreichbarkeit des Lesers. Ob ein vorgeschalteter Export weiterhin alle Ereignisse liefert, muss der Betreiber gesondert prüfen. Den Ausfall der Zentrale selbst kann nur eine unabhängige Überwachung melden.
