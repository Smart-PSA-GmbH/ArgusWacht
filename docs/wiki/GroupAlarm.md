<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# GroupAlarm einrichten

In der Webverwaltung unter **GroupAlarm** gibt es zwei unabhängige Versandwege. Beide sind bei der Erstinstallation ausgeschaltet.

| Versandweg und Vorlage | Anlass | Einrichtung in GroupAlarm |
| --- | --- | --- |
| [Alarm-Flow](../../internal/console/groupalarm-flow.json) | Kritische Ereignisfolge, Verstoß gegen ein vorgegebenes Quellnetz oder eindeutiger Verstoß gegen manuelle Freigaben. | Im Schritt **Alarm auslösen** ausschließlich die IT-Bereitschaft festlegen. |
| [Messenger-Flow](../../internal/console/groupalarm-messenger-flow.json) | Mittleres oder hohes Risiko, ungewöhnliche Folge, Zugriff nach IP-Sperre, unklare Docker- oder MQTT-Aktion, fehlendes Konto, fehlende Client-ID oder fehlende erforderliche Quell-IP. | Unter **Messenger-Nachricht senden** den Chatraum festlegen. Die Vorlage enthält ausschließlich HTTP-Trigger, JSON-Parser, Messenger-Nachricht und Flow-Ende. |

Die Tabelle zeigt die Vorgaben. Unter [Alarmregeln](Alarmregeln.md) lässt sich pro Regel ein anderer Weg oder der Versand über beide Kanäle auswählen. Ein ausgeschalteter oder fehlgeschlagener Kanal leitet nichts an den anderen weiter. Einzelne Fehlversuche, Sperrungen und Entsperrungen bleiben standardmäßig lokal.

## Flows einrichten

1. Gewünschte Vorlagen im Web herunterladen und einzeln als [eigene Flows importieren](https://docs.groupalarm.com/de/article/flows-cpcy18/). Die Vorlagen enthalten weder eine fremde Trigger-UUID noch vorgegebene Empfänger oder Chaträume.
2. Je Flow eine neue [HTTP-Trigger-URL](https://docs.groupalarm.com/de/article/elemente-des-flows-http-trigger-1gjx7io/) erzeugen und beim passenden Ziel hinterlegen. Beide URLs müssen verschieden sein. Die angemeldete Administration sieht auf der GroupAlarm-Seite die vollständigen URLs einschließlich aller Parameter. Die URLs vertraulich behandeln und bei Bildschirmfreigaben ausblenden.
3. Für eine Vorschau die Versandschalter ausgeschaltet lassen und die JSON-Daten unter **Ereignisse** prüfen. Im regulären Betrieb lassen sich Alarmversand und Messenger-Versand unabhängig einschalten. Auch beim ersten Speichern oder bei einer URL-Änderung ist das möglich. Jede Aktivierung beim Speichern einzeln bestätigen. Das Speichern selbst verschickt keine Testnachricht. Die gemeinsame Sperrzeit für Wiederholungen beträgt standardmäßig 300 Sekunden und ist von 1 bis 3600 Sekunden einstellbar.

## Übertragene Daten und eigenes Relay

Die Zentrale sendet einen JSON-POST mit `type`, `message`, `incident_id`, `host`, `platform`, `timestamp`, `service`, `action` und `reason`. Der Messenger verwendet `IT-Sicherheitswarnung` und übernimmt `message` als Chattext. Der Alarm verwendet `IT-Sicherheitsalarm` und zusätzlich die FloriaX-Buttonfelder. Kontoname, Quell-IP, Rohprotokolle und der Modellverlauf bleiben lokal.

Für ein eigenes Relay zusätzlich beim Start von `serve` beispielsweise `-relay-origin https://relay.intern:8443` angeben. Die Freigabe umfasst Schema, Host und Port. Im Web für Alarm und Messenger getrennte Pfade verwenden. Die URL-Pfade und ihre Parameter bleiben in der Statusansicht verborgen.

## Versand prüfen

Den Status je Kanal unter [Sicherheitsvorfälle](Sicherheitsvorfaelle.md) prüfen. **Angenommen** bestätigt eine HTTP-Antwort mit 2xx. Ob die Nachricht den vorgesehenen Chat oder die Bereitschaft erreicht hat, im Flow-Verlauf von GroupAlarm prüfen.

Die Zentrale speichert den Vorgang vor dem Versand. Ein Abbruch oder Schreibfehler kann dazu führen, dass für einen offenen Kanal kein Versandbeleg vorliegt. Beim Start prüft die Zentrale alle offenen Kanäle. Der tägliche Abgleich lässt die jüngste Minute aus, damit laufende Schreibvorgänge Zeit zum Abschluss haben. Fehlt ein regulärer Beleg, erscheint unter **Ereignisse** eine Warnung mit Vorgangs-ID und Kanal. Bei einem Fehler beim Anlegen des Belegs meldet die Zentrale den Abbruch sofort.

Prüft die Vorgangs-ID für den genannten Kanal im GroupAlarm-Flow-Verlauf und vergleicht sie mit den Belegen in `state/alerts/`. Ein fehlender Beleg lässt offen, ob GroupAlarm den Vorgang erhalten hat. Der Status bleibt **Ungeklärt**. Die Zentrale sendet den Vorgang beim Abgleich oder Neustart nicht erneut.

Für einen kritischen Alarm, dessen Annahme ausbleibt, kann die [App im lokalen WLAN](../../mobile/README.md) einspringen. Ein fehlgeschlagener Messenger-Versand oder ein Internetausfall allein löst keine App-Meldung aus. Die [Testfunktion](../../mobile/README.md#mitteilungen-testen) prüft den Empfang auf einem gekoppelten Gerät ohne echten GroupAlarm-Versand.
