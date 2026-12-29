<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Betrieb und Fehlersuche

| Beobachtung | Nächster Schritt |
| --- | --- |
| Nach `./install.sh` fehlt `./monitor` im Projektordner | [Die installierte Zentrale öffnen](Installation.md#linux-zentrale-öffnen). Der Linux-Dienst startet bereits automatisch. |
| Webverwaltung antwortet nicht | [Dienst und lokalen Zugang prüfen](#linux-zentrale-startet-immer-wieder). Ist der Dienst lokal erreichbar, den [Browserzugriff im LAN](Installation.md#browserzugriff-im-lan) prüfen. |
| Die Anmeldung mit dem Inhalt von `private/admin-password.txt` scheitert | Die Datei enthält ab `v0.1.0-rc.5` den einmaligen [Einrichtungscode](Benutzer.md#erste-anmeldung). Bei abgeschlossener Einrichtung das selbst gewählte Passwort verwenden. |
| Anmeldung an der Webverwaltung scheitert | Den bei der Einrichtung gewählten Namen und den Kontostatus prüfen. Falls nötig das [Passwort an der Zentrale zurücksetzen](Benutzer.md#passwort-zurücksetzen). |
| SSH-Hostschlüssel nicht abrufbar | Adresse, Port, DNS-Auflösung und [Zieltyp](SSH.md) prüfen. Den Fingerabdruck über einen unabhängigen Zugang am Ziel vergleichen. |
| SSH-Anmeldung erfolgreich, Systemprotokoll nicht lesbar | Auf dem Zielserver [das Systemjournal ohne sudo prüfen](SSH.md#systemjournal-unter-ubuntu) oder die Leserechte für das Windows-Sicherheitsprotokoll kontrollieren. Nach einer Gruppenänderung bei ausgeschalteter Überwachung **SSH-Zugang testen** verwenden. |
| Docker läuft, aber Ereignisse fehlen | Bei SSH den [Docker-Export und die Dateirechte](Dienste.md#docker-mit-einem-lesekonto) auf dem Docker-Host prüfen. Bei einem gekoppelten Linux-Client die [lokale Freigabe](Installation.md#docker-sammler-über-die-zentrale-einschalten) prüfen. |
| SSH überwacht, Nginx zeigt **Aus · Fehler** | Die ausgeschaltete Quelle hat die letzte Prüfung nicht bestanden. [Beide Protokolldateien prüfen](Dienste.md#nginx-leserechte-unter-ubuntu) und bei Nginx erneut **Leserechte prüfen** wählen. |
| Nur ein Teil der Quellen ist erreichbar | Unter **Server → Einrichten** den Status jeder Quelle mit den [lokal erlaubten Quellen](Sammler.md) und [Lesepfaden](Dienste.md#feste-lesepfade) abgleichen. |
| GroupAlarm zeigt nur eine Vorschau | [Regel](Alarmregeln.md) und Schalter des zugehörigen Flows unter [Benachrichtigung → + GroupAlarm](GroupAlarm.md) prüfen. Die App kann trotzdem eine Meldung erhalten. Für einen stillen Test die betreffenden Regeln auf **Nur protokollieren** stellen. |
| Keine Mitteilung auf dem Handy | [App-Status und GroupAlarm-Belege](Sicherheitsvorfaelle.md) prüfen. Bei **Nur GroupAlarm**, bei vollständig bestätigtem Versand im Backup-Betrieb und bei **Nur protokollieren** bleibt die App still. Sonst App-Version, Kopplung, WLAN, TCP 9643 und Mitteilungsrechte mit einer [Testnachricht aus der Zentrale](../../mobile/README.md#mitteilungen-testen) prüfen. |
| App-Meldung trotz angenommenem GroupAlarm-Alarm | Bei **App + GroupAlarm** ist das vorgesehen. Im Backup-Betrieb kann bei **Alarm + Messenger** ein ausgeschalteter oder fehlgeschlagener Messenger-Flow die App-Meldung auslösen. Beide Belege prüfen. |
| Nur normale Mitteilung trotz Regel **Alarm** | Die App unterscheidet nach der Risikostufe. Bei einem tatsächlich kritischen Vorfall die Geräteberechtigungen und die [Voraussetzungen der Plattform](../../mobile/README.md#plattformen) prüfen. |

## Linux-Zentrale startet immer wieder

Eine Meldung wie `activating (auto-restart)` bedeutet, dass systemd den Dienst bereits erneut zu starten versucht. Zuerst auf der **Linux-Zentrale** den installierten Dienst bestimmen.

```sh
systemctl list-unit-files '*-server.service'
```

In der ersten Zeile bei einer älteren Installation den [registrierten Dienstnamen](Linux-Migration.md#bisherige-namen) einsetzen. Einen abweichenden Webport anpassen. Die Prüfung verändert den Dienstzustand nicht.

```sh
dienst=arguswacht-server.service
systemctl status "$dienst" --no-pager
systemctl show "$dienst" -p ActiveState -p SubState -p NRestarts -p ExecMainStatus
sudo journalctl -u "$dienst" -b -n 60 --no-pager -o cat
curl --noproxy '*' -sS -o /dev/null -w 'HTTP %{http_code}\n' http://127.0.0.1:8787/api/state
```

- **`HTTP 401`** ist bei diesem Aufruf ohne Zugangsdaten die erwartete Antwort. Die lokale Webverwaltung nimmt Verbindungen an und verlangt eine Anmeldung. Bei stabilem Dienst die [Zentrale im Browser öffnen](Installation.md#linux-zentrale-öffnen).
- **`HTTP 000`** zeigt an, dass curl keine HTTP-Antwort erhalten hat. Die Fehlermeldung von curl und den Anfang des letzten Dienstfehlers im Protokoll prüfen. Steigt `NRestarts` weiter an, beendet sich das Programm immer wieder.

### Client-Adresse oder Zertifikat passt nicht

Eine fehlerhafte Adresse für den Sammlereingang auf TCP 9443 kann auch den Start der Webverwaltung verhindern. Im Beispiel den bei der Installation angegebenen DNS-Namen ohne Port einsetzen. Den Pfad zum Zertifikat an den tatsächlichen Installationsordner anpassen.

```sh
name=zentrale.wache.example
getent ahosts "$name"
ip -br addr show scope global
grep -F -- "$name" /etc/hosts
sudo openssl x509 -in /opt/arguswacht-server/private/server/cert.pem -noout -ext subjectAltName
```

Der Name muss im Zertifikat stehen und auf eine eigene LAN-Adresse der Zentrale zeigen. `127.0.1.1` ist eine lokale Loopback-Adresse. Falls `/etc/hosts` den Namen darauf abbildet, die feste LAN-Adresse im Netz reservieren, die Datei sichern und nur die betroffene Zuordnung korrigieren. Andere Namen und den Eintrag für `localhost` beibehalten. Auch die DNS-Auflösung am Arbeitsplatz prüfen. Bei einer als Serveradresse eingetragenen IP muss diese im Zertifikat stehen und einer lokalen Netzwerkschnittstelle zugewiesen sein.

Die Auflösung mit `getent ahosts "$name"` erneut prüfen. Bei `auto-restart` den nächsten Startversuch abwarten und dann das aktuelle Protokoll lesen. Nach einer Korrektur kann dort ein anderer Fehler erscheinen.

### Abbruch in net/http beim Start

Ältere Versionen konnten bei der Registrierung der HTTP-Pfade für Client-Updates und Funkspektrum abbrechen. Im Protokoll erscheinen `panic:`, ein Konflikt der Pfade `/v1/updates/` und `/v1/{platform}/spectrum` sowie `net/http.(*ServeMux).Handle`. Die korrigierte Version trennt die Pfade. Das [Update der Linux-Zentrale](Updates.md#linux-zentrale-aktualisieren) aus dem aktualisierten Projektordner durchführen. Bei aktivem automatischem Neustart nutzt systemd beim nächsten Versuch die neue Programmdatei. Anschließend den lokalen HTTP-Test wiederholen.

## Kontakt und Versand

- Lokale Sammler melden sich alle 30 Sekunden. Im Direktbetrieb gilt eine erfolgreiche Protokollabfrage als Kontakt. In `state/status.json` und der Übersicht erscheinen nach 90 Sekunden ohne Kontakt `missing` für bislang fehlende und `offline` für zuvor erreichbare Quellen. `partial` bedeutet, dass nur ein Teil der Quellen verbunden ist. Eine aktive Verbindung belegt keine vollständige Protokollierung. Ausgeschaltete SSH-Ziele werden nicht abgefragt. Beim Wiedereinschalten kann die Abfrage ältere Einträge ab der gespeicherten Position nachholen.
- Unterhalb der konfigurierten Schwelle bleiben Fehlanmeldungen lokal. Fehlende Angaben zum Konto oder zur erforderlichen Quell-IP lösen standardmäßig einen Prüfhinweis aus. Ein erfolgreicher Zugriff binnen 15 Minuten nach einer gemeldeten IP-Sperre ergibt einen Prüfhinweis.
- Unter `state/alerts` kennzeichnet der Dateinamenanfang `messenger-` eine Warnung. Die Endung `.accepted.json` bedeutet eine HTTP-Antwort mit 2xx. Ob die Bereitschaft erreicht wurde, in GroupAlarm prüfen. Bei `.pending.json` den Flow-Verlauf anhand der Vorgangs-ID abgleichen. Der Monitor wiederholt einen unklaren Versand nicht automatisch.

## Konfiguration und Sicherungen

Bei einer installierten Zentrale `installation.json`, `private/` und `state/` zusammen sichern. Vor dem Kopieren der Ereignisdatenbank und der [Benutzerkonten](Benutzer.md) unter `state/users/` den Dienst geplant beenden. Für Container die Hinweise zur [Sicherung des Volumes](../docker.md#daten-sicherung-und-updates) beachten. Die [Aufbewahrungsfristen](Sicherheitsvorfaelle.md#aufbewahrung-der-sicherheitsvorfälle) gelten für das Ereignisarchiv und Belege. Kopien in Sicherungen separat berücksichtigen.

- Linux-Dienstpasswörter werden mit AES-GCM verschlüsselt in `state/settings.json` gespeichert. Der Schlüssel liegt in `state/ssh-password.key`. Wer beide Dateien lesen kann, kann die Passwörter wiederherstellen. Beide Dateien geschützt sichern. Bei Verlust des Schlüssels müssen die zusammengehörigen Dateien aus einer Sicherung wiederhergestellt werden. Die Weboberfläche liefert keine gespeicherten Passwörter zurück.
- `state/settings.json` enthält geheime Trigger-URLs und bei Schlüsselanmeldung privates SSH-Schlüsselmaterial in wiederherstellbarer Form. Die Datei ist nicht verschlüsselt. Unter Unix wird die Datei mit Modus `0600` geschrieben. Schlüssel, Konfiguration, Zustandsdateien und Protokolle auf das Dienstkonto beschränken. Unter Windows dafür die NTFS-ACLs setzen. Lokale Protokolle können Konten und IP-Adressen enthalten.

## Abnahme vor Ort

Die Prüfung umfasst synthetische Ereignisse und lokale Tests. Vor dem Einsatz die [Datenschutz-Checkliste](../datenschutz.md#abnahme-vor-dem-betrieb) durchgehen und die Anbindung realer Dienste, den Flow-Import und die Alarmzustellung vor Ort prüfen.
