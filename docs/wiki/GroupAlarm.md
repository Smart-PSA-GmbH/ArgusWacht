<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Benachrichtigung

Unter **Benachrichtigung** legt ihr fest, ob ArgusWacht die gekoppelten Geräte im WLAN, die Empfänger in GroupAlarm oder beide benachrichtigt. Für den Empfang im eigenen Netz genügt die App. Nach der Installation sind die lokale Alarmierung und beide externen Flows ausgeschaltet. Bestehende Lesezeichen mit `#groupalarm` öffnen weiterhin diesen Reiter.

**Vor einer Umstellung der Zentrale zuerst die [App aktualisieren](Updates.md).** Ältere App-Versionen können das neue Meldungsformat nicht verarbeiten.

## Versandweg wählen

| Versandweg | Verhalten bei einer meldepflichtigen Regel |
| --- | --- |
| **Nur App** | Beide GroupAlarm-Flows sind aus. Bei eingeschalteter lokaler Alarmierung stellt die Zentrale die Meldung direkt im WLAN bereit. |
| **GroupAlarm mit App als Backup** | Standard beim Einschalten eines Flows. Die Zentrale versucht den externen Versand. Fehlt ein von der Regel gewählter Flow oder bleibt dessen Annahme aus, stellt sie die Meldung einmal lokal bereit. |
| **App + GroupAlarm** | Die App erhält die Meldung parallel zu den gewählten und aktivierten GroupAlarm-Flows. |
| **Nur GroupAlarm** | Die Zentrale verwendet ausschließlich die gewählten und aktivierten Flows. Bei fehlendem Flow oder Versandfehler bleibt die App still. |

Die [Alarmregel](Alarmregeln.md) bestimmt, ob ein Ereignis eine Meldung auslöst und welche Flows dafür vorgesehen sind. **Nur protokollieren** bleibt in allen vier Fällen still. Die App erhält pro Vorfall höchstens eine Meldung. Nur Ereignisse mit der Risikostufe **Kritisch** lösen eine kritische App-Meldung aus. Bei allen anderen meldepflichtigen Ereignissen erscheint eine normale Mitteilung. Ob ein Ton zu hören ist, hängt von den Berechtigungen und Einstellungen des Geräts ab.

### Beispiel mit Alarm und Messenger

Die Regel für einen längeren Serverausfall steht auf **Alarm + Messenger**. Ihr nutzt **GroupAlarm mit App als Backup**.

| Alarm-Flow | Messenger-Flow | Meldungen pro gekoppeltem Gerät |
| --- | --- | --- |
| Angenommen | Angenommen | Keine |
| Angenommen | Ausgeschaltet | Eine |
| Zeitüberschreitung | Angenommen | Eine |
| Abgelehnt | Zeitüberschreitung | Eine |

Ein fehlender oder fehlgeschlagener Flow genügt für das Backup. Bei einer Zeitüberschreitung kann eine bereits extern angenommene Meldung trotz fehlender Bestätigung zusätzlich ankommen.

## Lokale Alarmierung per App

1. Unter **Benachrichtigung → Lokale Alarmierung per App** eine feste private IPv4-Adresse der Zentrale auswählen, die aus dem WLAN erreichbar ist. **Einschalten** wählen. Das Mobilgerät braucht Zugriff auf die [HTTPS-Webverwaltung und TCP 9643](Anforderungen.md#erforderliche-verbindungen).
2. Als Owner oder Administrator die [App mit dem persönlichen QR-Code verbinden](Benutzer.md#app-verbinden). Seid ihr bereits angemeldet, genügt in der App **Empfang → Alarmempfang einrichten**. Erlaubt Mitteilungen auf dem Gerät.
3. In der Zentrale beim gekoppelten Gerät **Normal testen** wählen. Prüft den Empfang am Gerät und die Bestätigung in der Zentrale. Für einen [kritischen Test](../../mobile/README.md#mitteilungen-testen) vorab einen möglichen lauten Ton ankündigen. Beide Tests erreichen nur das gewählte Gerät.
4. Die gewünschten [Alarmregeln](Alarmregeln.md) prüfen und speichern. Für einen reinen WLAN-Betrieb **Nur App** verwenden. Bei einem Internetausfall muss das Gerät die laufende Zentrale weiterhin im lokalen Netz erreichen können.

Mit **Alarmempfang entfernen** trennt ihr die Alarmkopplung eines Geräts. Seine Anmeldung bleibt bestehen. Um beides zu beenden, wählt im Benutzerkonto beim Gerät **Widerrufen**.

## Optionaler Versand über GroupAlarm

Unter **Benachrichtigung → + GroupAlarm** könnt ihr jeden der beiden Flows einzeln einrichten und einschalten.

| Versandweg und Vorlage | Anlass | Einrichtung in GroupAlarm |
| --- | --- | --- |
| [Alarm-Flow](../../internal/console/groupalarm-flow.json) | Kritische Ereignisfolge, Verstoß gegen ein vorgegebenes Quellnetz oder eindeutiger Verstoß gegen manuelle Freigaben. | Im Schritt **Alarm auslösen** ausschließlich die IT-Bereitschaft festlegen. |
| [Messenger-Flow](../../internal/console/groupalarm-messenger-flow.json) | Mittleres oder hohes Risiko, ungewöhnliche Folge, Zugriff nach IP-Sperre, unklare Docker- oder MQTT-Aktion, fehlendes Konto, fehlende Client-ID oder fehlende erforderliche Quell-IP. | Unter **Messenger-Nachricht senden** den Chatraum festlegen. Die Vorlage enthält ausschließlich HTTP-Trigger, JSON-Parser, Messenger-Nachricht und Flow-Ende. |

Die Tabelle zeigt die Vorgaben. Unter [Alarmregeln](Alarmregeln.md) lässt sich pro Regel ein anderer Weg oder der Versand über beide Kanäle auswählen. Die beiden Flows arbeiten unabhängig voneinander. Einzelne Fehlversuche, Sperrungen und Entsperrungen werden standardmäßig nur protokolliert.

## Flows einrichten

1. Gewünschte Vorlagen im Web herunterladen und einzeln als [eigene Flows importieren](https://docs.groupalarm.com/de/article/flows-cpcy18/). Die Vorlagen enthalten weder eine fremde Trigger-UUID noch vorgegebene Empfänger oder Chaträume.
2. Je Flow eine neue [HTTP-Trigger-URL](https://docs.groupalarm.com/de/article/elemente-des-flows-http-trigger-1gjx7io/) erzeugen und beim passenden Ziel hinterlegen. Beide URLs müssen verschieden sein. Die angemeldete Administration sieht unter **+ GroupAlarm** die vollständigen URLs einschließlich aller Parameter. Die URLs vertraulich behandeln und bei Bildschirmfreigaben ausblenden.
3. Für eine Vorschau der Flows die beiden Versandschalter ausgeschaltet lassen und die JSON-Daten unter **Ereignisse** prüfen. Bei **Nur App** erhalten gekoppelte Geräte weiterhin Meldungen, falls die lokale Alarmierung aktiv ist. Für einen stillen Test die betreffenden Regeln auf **Nur protokollieren** stellen.
4. Die gewünschten Flows einschalten. Jede Aktivierung beim Speichern einzeln bestätigen. Das Speichern selbst verschickt keine Testnachricht. Prüft anschließend, ob der gewählte Versandweg zu eurem Betrieb passt.

Die gemeinsame Sperrzeit für Wiederholungen beträgt standardmäßig 300 Sekunden und ist von 1 bis 3.600 Sekunden einstellbar.

## Übertragene Daten und eigenes Relay

Die Zentrale sendet einen JSON-POST mit `type`, `message`, `incident_id`, `host`, `platform`, `timestamp`, `service`, `action` und `reason`. Der Messenger verwendet `IT-Sicherheitswarnung` und übernimmt `message` als Chattext. Der Alarm verwendet `IT-Sicherheitsalarm` und zusätzlich die FloriaX-Buttonfelder. Kontoname, Quell-IP, Rohprotokolle und der Modellverlauf bleiben lokal.

Für ein eigenes Relay zusätzlich beim Start von `serve` beispielsweise `-relay-origin https://relay.intern:8443` angeben. Die Freigabe umfasst Schema, Host und Port. Im Web für Alarm und Messenger getrennte Pfade verwenden. Die URL-Pfade und ihre Parameter bleiben in der Statusansicht verborgen.

## Versand prüfen

Unter [Sicherheitsvorfälle](Sicherheitsvorfaelle.md) seht ihr die Ergebnisse für App und GroupAlarm getrennt. **Für App bereitgestellt** bedeutet, dass die Meldung in der Zentrale zum Abruf bereitliegt. Prüft den Empfang zusätzlich auf dem Mobilgerät. **Angenommen** bestätigt eine HTTP-Antwort mit 2xx. Ob die Nachricht den vorgesehenen Chat oder die Bereitschaft erreicht hat, im Flow-Verlauf von GroupAlarm prüfen.

Die Zentrale speichert den Vorgang vor dem Versand. Ein Abbruch oder Schreibfehler kann dazu führen, dass für einen offenen Kanal kein Versandbeleg vorliegt. Beim Start prüft die Zentrale alle offenen Kanäle. Der tägliche Abgleich lässt die jüngste Minute aus, damit laufende Schreibvorgänge Zeit zum Abschluss haben. Fehlt ein regulärer Beleg, erscheint unter **Ereignisse** eine Warnung mit Vorgangs-ID und Kanal. Bei einem Fehler beim Anlegen des Belegs meldet die Zentrale den Abbruch sofort.

Prüft die Vorgangs-ID für den genannten Kanal im GroupAlarm-Flow-Verlauf und vergleicht sie mit den Belegen in `state/alerts/`. Ein fehlender Beleg lässt offen, ob GroupAlarm den Vorgang erhalten hat. Der Status bleibt **Ungeklärt**. Die Zentrale sendet den Vorgang beim Abgleich oder Neustart nicht erneut.
