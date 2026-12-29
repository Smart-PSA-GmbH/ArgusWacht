<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Lokale Verhaltensanalyse

**Im Normalfall genügen Server und Datenquellen.** Für SSH braucht die Zentrale ein Lesekonto, für einen Sammler ein Zertifikat. Die Beschäftigten der Feuerwehr müssen nicht einzeln erfasst werden. Unter **Lernen** stehen der Fortschritt je Server, die geladenen Analysequellen und die lokalen Profile. Die Gründe für eine konkrete Bewertung stehen unter **Ereignisse** und im Verlauf unter [Sicherheitsvorfälle](Sicherheitsvorfaelle.md).

## Was die Zentrale lernt

Die 30-tägige Lernphase beginnt mit dem ersten gültigen Ereignis eines eingeschalteten Servers. Maßgeblich ist die Uhr der Zentrale. Auch während der Lernphase gelten die Regeln für kritische Ereignisfolgen und Hinweise. Eine Pause der Überwachung stoppt die Datenerfassung. Die Kalendertage laufen weiter.

**Lernphase, keine weiteren Auffälligkeiten** bedeutet, dass die Zentrale für diesen Eintrag keinen zusätzlichen Hinweis gefunden hat. Die [Erkennung regelmäßiger Warnungen](Sicherheitsvorfaelle.md#wiederkehrende-warnungen) beginnt bereits während der Lernphase und funktioniert auch bei Ereignissen ohne Konto.

- Erfolgreiche Vorgänge mit geringem Risiko bilden Vorschläge. Jeder Vorschlag beschreibt einen Server, einen Dienst, Konto, Aktion, Bereich, Quellnetz, ein sechsstündiges UTC-Zeitfenster und gegebenenfalls Gerät oder MQTT-Client. Die Zentrale gruppiert IPv4-Adressen nach /24 und IPv6-Adressen nach /64. Ein Netz ist ein Vergleichsmerkmal. Für eine ausdrückliche Freigabe gilt immer das dort eingetragene Netz.
- Fehlversuche, Sperren, unbestätigte MQTT-Publishes, Warnungen und Alarme fließen nicht in die Profile ein. Dasselbe gilt für Ereignisse, die beim Eingang mehr als 24 Stunden alt oder über fünf Minuten in der Zukunft sind. Ereignisfolgen und Freigaben werden weiterhin geprüft.
- Nach 30 Tagen dienen wiederkehrende Muster mit Beobachtungen an mindestens drei verschiedenen UTC-Tagen automatisch als Vergleich. Der Monitor gewichtet die Zahl der Beobachtungstage je Muster bis maximal 30. Er vergleicht Quellnetz, Zeitfenster, Gerät oder Client sowie Aktion mit Bereich. Ein Merkmal unter fünf Prozent des Vergleichsgewichts gilt als ungewohnt. Die [Bewertung im Go-Code](../../internal/behavior/risk.go) zeigt die einzelnen Schwellen.
- Unter **Lernen** lassen sich Vorschläge nach Server und Suchbegriff filtern und gesammelt bestätigen oder verwerfen. Bestätigte Profile haben für das jeweilige Konto und den Dienst sofort Vorrang. Die Bestätigung erteilt keine Berechtigung. Verworfene Muster können erneut erscheinen. Die Gewichte des optionalen [Transformers](Ereignis-Transformer.md) bleiben unverändert.

## Konten und Ausnahmen

Für einen automatischen Abgleich mit Active Directory, LDAP oder Keycloak beim Start von `serve` zusätzlich `-directory private/directory.json` angeben. Ein mit `monitor start` gestarteter Server lädt diese Datei automatisch, wenn sie im Installationsordner vorhanden ist. [Einrichtung und lokale Exporte](../directory.md) beschreiben auch Linux- und Windows-Lokalkonten sowie Kubernetes-Servicekonten. Bei einem Ausfall bleibt der Status unbekannt. Die Auswertung der übrigen Signale läuft weiter. Ein aktives Konto und ein bekanntes Muster belegen keine Berechtigung für eine konkrete Aktion.

Im adaptiven Modus sind **Freigaben** optional. Eine passende Freigabe kann eine erwartete sensible Einzelaktion wie ein bestimmtes MQTT-Abo kennzeichnen. Ein erfolgreicher Zugriff außerhalb der für diese Aktion ausdrücklich festgelegten Quellnetze bleibt ein kritischer Verstoß. Weitere Konten und Aktionen bewertet der Monitor anhand ihres Verhaltens. Wer ausschließlich aufgelistete Zugriffe zulassen möchte, wählt **Manuelle Freigaben**. Beide Verfahren überwachen passiv.

## Konten über mehrere Dienste verknüpfen

Wähle beim Bearbeiten eines Servers **Lokale Verhaltensanalyse → Konten verknüpfen → + Zuordnung**. Trage den Dienst, das Konto aus dem Protokoll und eine gemeinsame Kennung ein. Mit **Server speichern** bestätigst du die Zuordnung. Schalte die Überwachung anschließend wieder ein. Wiederhole das für jeden beteiligten Dienst auf dem jeweiligen Server.

Wenn die Administration geprüft hat, dass die folgenden Konten derselben Person gehören, kann sie zum Beispiel überall `person-41` verwenden.

| Server | Dienst | Konto im Protokoll | Bereich | Gemeinsame Kennung |
| --- | --- | --- | --- | --- |
| Leitstelle | RDP | `WACHE\Anna` | – | `person-41` |
| Wartungsserver | SSH | `wartung-41` | – | `person-41` |
| Anmeldeportal | Keycloak | `u-41` | `wache` | `person-41` |

Die Kennung gilt in der gesamten Zentrale. Sie darf 1 bis 63 Kleinbuchstaben, Ziffern oder Bindestriche enthalten und muss mit einem Buchstaben oder einer Ziffer beginnen. Verwende eine eigene Kennung für jedes gemeinsam genutzte Dienstkonto. Gleiche Benutzernamen allein verknüpfen keine Dienste.

- Die Zuordnung dient der gemeinsamen Auswertung. Sie erteilt keine Freigabe und ändert den Kontostatus im Verzeichnis nicht.
- Windows-Systemanmeldungen berücksichtigen die Domäne und ignorieren Groß- und Kleinschreibung. RDP, Netzwerkanmeldung und interaktive Anmeldung sind getrennte Dienste. Bei SSH und Anwendungen zählt die genaue Schreibweise.
- Für Keycloak sind `userId` und `realmId` aus dem Ereignis erforderlich. Bei Anwendungen gilt ein leerer Bereich nur für Ereignisse ohne `scope`. Bei MQTT gehört die exakte Client-ID zur Zuordnung. Topics und Kubernetes-Objektpfade gehören zur Aktion.
- Eine Kennung in einer bestehenden Freigabe bleibt wirksam. Widersprüchliche Angaben zum selben Konto werden abgewiesen. Ohne explizite Kennung kann die Zentrale eine eindeutige aktive [Verzeichniszuordnung](../directory.md) nutzen. Dort vergebene Kennungen sind von den manuell vergebenen getrennt.

In der Startkonfiguration steht die Zuordnung direkt am adaptiven Host im Feld `identities`, getrennt von `allow`.

```json
{
  "name": "wartungsserver",
  "platform": "linux",
  "detection": "adaptive",
  "identities": [{"service": "ssh", "user": "wartung-41", "principal": "person-41"}],
  "allow": []
}
```

## Speicherung und Grenzen

Die lokale Datei `state/behavior.json` enthält Konten, Netzpräfixe, Geräte, Zeiten und gegebenenfalls Topics oder Ressourcennamen im Klartext. Sie gehört ausschließlich auf die Zentrale und in geschützte Sicherungen. Auf Unix gilt Modus `0600`. Unter Windows die Ordnerrechte auf das Dienstkonto begrenzen. Die Zentrale schreibt Beobachtungen alle 15 Sekunden und beim regulären Beenden. Prüfentscheidungen werden sofort gespeichert. Ein Absturz kann die letzten Beobachtungen verlieren.

Vorschläge verfallen nach 30 Tagen ohne weitere passende Beobachtung, bestätigte Profile nach 90 Tagen. Die Obergrenze liegt bei 2.048 Mustern pro Server und 8.192 insgesamt. Bei voller Ablage werden keine neuen Muster aufgenommen. Die Ereignisprüfung läuft weiter. Entfernen eines verwalteten Servers, Wechsel des Ziels oder Umschalten auf manuelle Freigaben entfernt seine Profile. Für ein anderes System in einer statischen Konfiguration einen neuen Alias verwenden.
