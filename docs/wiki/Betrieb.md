<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Betrieb und Fehlersuche

| Beobachtung | Nächster Schritt |
| --- | --- |
| SSH-Hostschlüssel nicht abrufbar | Adresse, Port, DNS-Auflösung und [Zieltyp](SSH.md) prüfen. Den Fingerabdruck über einen unabhängigen Zugang am Ziel vergleichen. |
| SSH-Anmeldung erfolgreich, Systemprotokoll nicht lesbar | Leserechte des Dienstkontos für das Systemjournal oder das Windows-Sicherheitsprotokoll prüfen. Bei ausgeschalteter Überwachung **SSH-Zugang testen** verwenden. |
| Docker läuft, aber Ereignisse fehlen | In der Übersicht den Schalter, die [Exportdatei und den Exportdienst](Dienste.md#docker-mit-einem-lesekonto) prüfen. Die Diensteliste allein bestätigt keinen laufenden Export. |
| Nur ein Teil der Quellen ist erreichbar | Unter **Server → Einrichten** den Status jeder Quelle mit den [lokal erlaubten Quellen](Sammler.md) und [Lesepfaden](Dienste.md#feste-lesepfade) abgleichen. |
| Alarm erscheint nur als Vorschau | [Regel](Alarmregeln.md) und [Versandschalter](GroupAlarm.md) des betroffenen Kanals kontrollieren. Für den Test keine produktiven Empfänger verwenden. |
| Kein lokaler Alarm auf dem Handy | Zuerst [Versandstatus](Sicherheitsvorfaelle.md) und Risikostufe prüfen. Dann Kopplung, WLAN und TCP 9643 mit einer [Testnachricht aus der Zentrale](../../mobile/README.md#mitteilungen-testen) prüfen. |

## Kontakt und Versand

- Lokale Sammler melden sich alle 30 Sekunden. Im Direktbetrieb gilt eine erfolgreiche Protokollabfrage als Kontakt. In `state/status.json` und der Übersicht erscheinen nach 90 Sekunden ohne Kontakt `missing` für bislang fehlende und `offline` für zuvor erreichbare Quellen. `partial` bedeutet, dass nur ein Teil der Quellen verbunden ist. Eine aktive Verbindung belegt keine vollständige Protokollierung. Ausgeschaltete SSH-Ziele werden nicht abgefragt. Beim Wiedereinschalten kann die Abfrage ältere Einträge ab der gespeicherten Position nachholen.
- Unterhalb der konfigurierten Schwelle bleiben Fehlanmeldungen lokal. Fehlende Angaben zum Konto oder zur erforderlichen Quell-IP lösen standardmäßig einen Prüfhinweis aus. Ein erfolgreicher Zugriff binnen 15 Minuten nach einer gemeldeten IP-Sperre ergibt einen Prüfhinweis.
- Unter `state/alerts` kennzeichnet der Dateinamenanfang `messenger-` eine Warnung. Die Endung `.accepted.json` bedeutet eine HTTP-Antwort mit 2xx. Ob die Bereitschaft erreicht wurde, in GroupAlarm prüfen. Bei `.pending.json` den Flow-Verlauf anhand der Vorgangs-ID abgleichen. Der Monitor wiederholt einen unklaren Versand nicht automatisch.

## Konfiguration und Sicherungen

Bei einer Sicherung die Daten in `private/` und `state/` zusammenhalten. Vor dem Kopieren der Ereignisdatenbank den Dienst geplant beenden. Für Container die Hinweise zur [Sicherung des Volumes](../docker.md#daten-sicherung-und-updates) beachten. Die [Aufbewahrungsfristen](Sicherheitsvorfaelle.md#aufbewahrung-der-sicherheitsvorfälle) gelten für die lokale Datenbank und Belege. Kopien in Sicherungen separat berücksichtigen.

- Linux-Dienstpasswörter werden mit AES-GCM verschlüsselt in `state/settings.json` gespeichert. Der Schlüssel liegt in `state/ssh-password.key`. Wer beide Dateien lesen kann, kann die Passwörter wiederherstellen. Beide Dateien geschützt sichern. Bei Verlust des Schlüssels müssen die zusammengehörigen Dateien aus einer Sicherung wiederhergestellt werden. Die Weboberfläche liefert keine gespeicherten Passwörter zurück.
- `state/settings.json` enthält geheime Trigger-URLs und bei Schlüsselanmeldung privates SSH-Schlüsselmaterial in wiederherstellbarer Form. Die Datei ist nicht verschlüsselt. Unter Unix wird die Datei mit Modus `0600` geschrieben. Schlüssel, Konfiguration, Zustandsdateien und Protokolle auf das Dienstkonto beschränken. Unter Windows dafür die NTFS-ACLs setzen. Lokale Protokolle können Konten und IP-Adressen enthalten.

## Abnahme vor Ort

Die Prüfung umfasst synthetische Ereignisse und lokale Tests. Vor dem Einsatz die [Datenschutz-Checkliste](../datenschutz.md#abnahme-vor-dem-betrieb) durchgehen und die Anbindung realer Dienste, den Flow-Import und die Alarmzustellung vor Ort prüfen.
