<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Alternative mit statischer Serverliste

Die folgenden Befehle bauen die Zentrale für den aktuellen Rechner und Sammler für x86-64. Bei anderen Zielprozessoren `GOARCH` anpassen. Die Beispielkonfiguration einmalig kopieren.

```sh
go build -o monitor .
GOOS=linux GOARCH=amd64 go build -o bin/linux/monitor .
GOOS=windows GOARCH=amd64 go build -o bin/windows/monitor.exe .
cp -n examples/policy.json policy.json
```

Vor dem ersten Start die `policy.json` anpassen. Für die lokale Verhaltensanalyse kann [examples/adaptive.json](../../examples/adaptive.json) als Vorlage dienen. Mit `"detection": "adaptive"` ist `allow` optional. Für `sensitivity` gelten `low`, `normal` und `high`, für `critical` ein Wahrheitswert. Ohne `detection` oder mit `"detection": "manual"` gelten die [manuellen Freigaben](../../examples/policy.json) und die Liste `allow` ist erforderlich. Jeder Rechner braucht einen eindeutigen Alias und `linux` oder `windows` als Plattform. Nur tatsächlich betriebene Quellen in `collectors` eintragen. Ohne diese Angabe gilt `native`.

- Bei SSH, RDP und Windows-Netzwerkanmeldungen Konto und erlaubte Quellnetze in CIDR-Schreibweise angeben. Für lokale Windows-Anmeldungen gilt `interactive` ohne Quellnetz. Den Domänennamen wie im Sicherheitsprotokoll übernehmen, etwa `WACHE\\leitstelle` in JSON.
- Bei Anwendungen müssen Dienst, Konto, Aktion und Bereich (`scope`) zusammenpassen. Ohne `sources` gilt die Freigabe für alle Quellnetze. Im manuellen Modus gilt bei leerem `allow` jeder erfolgreiche, eindeutig zuordenbare Zugriff als Verstoß.
- Änderungen an der Datei werden beim Neustart wirksam. Die Schalter in der Weboberfläche steuern die Auswertung sofort. Die Sammler senden weiter, die Zentrale verwirft Ereignisse deaktivierter Dienste.

Im Beispiel hat die Zentrale die LAN-Adresse `10.40.0.10`. Diese Adresse überall ersetzen. Nur den Sammlern TCP-Port 9443 freigeben. Ohne `-listen` lauscht auch der Sammlereingang nur auf dem lokalen Rechner.

```sh
./monitor init -server 10.40.0.10
```

`init` erzeugt das neue Verzeichnis `private`. Die Zentrale verwendet `private/server`. Auf jeden Zielrechner die passende Binärdatei und **nur dessen** Verzeichnis `private/clients/<Alias>` über einen geschützten Weg kopieren. Dort muss es als `identity` im Arbeitsverzeichnis des Sammlers liegen. Die Verbindung nutzt gegenseitige Zertifikatsprüfung mit TLS 1.3. Der private CA-Schlüssel wird verworfen. Vor Ablauf eines Jahres oder bei Schlüsselverlust den statischen Satz mit `-out` in einem neuen Verzeichnis erzeugen und koordiniert austauschen. Bei einem Wechsel der Server-CA müssen auch die über das Web eingerichteten Sammler die neue `ca.pem` erhalten. Zusätzliche Sammler lassen sich unabhängig davon im Web hinzufügen.

Beim ersten Start für den Inhaber `admin` ein zufälliges Passwort mit mindestens 16 Zeichen setzen. In Bash oder Zsh kann es verdeckt eingelesen werden.

```sh
read -rs MONITOR_ADMIN_PASSWORD
export MONITOR_ADMIN_PASSWORD
./monitor serve -listen 10.40.0.10:9443 -web 8787
```

Nach dem ersten Lauf die Variable mit `unset MONITOR_ADMIN_PASSWORD` entfernen. Für weitere Starts genügt der `serve`-Befehl mit demselben Zustandsverzeichnis. Die Zentrale liest die [lokalen Konten](Benutzer.md) aus `state/users/`.

Die Verwaltung ist standardmäßig an `127.0.0.1` gebunden. Die [Übersicht](http://127.0.0.1:8787/) direkt auf der Zentrale öffnen und im Browser anmelden. Die erste Inbetriebnahme beginnt im Vorschaumodus. Skripte können weiterhin HTTP Basic mit einem Konto der passenden Rolle verwenden.

Die lokale API liefert mit `GET /api/state` die Einstellungen, den Verbindungsstatus und bis zu 300 Meldungen aus der letzten Stunde. Die Webverwaltung lädt die vollständigen Trigger-URLs unter **Benachrichtigung → + GroupAlarm** über `GET /api/groupalarm` mit dem Header `X-Monitor: 1` vom selben Ursprung. Die Liste `config.rules` enthält alle wirksamen Alarmregeln. Änderungen unter `rules` werden je Regelcode zusammengeführt. Für `POST /api/settings` und `POST /api/servers` sind JSON, der Header `X-Monitor: 1` und die aktuelle `revision` aus `config` erforderlich. Bei HTTP 409 den aktuellen Stand neu laden.

## Verwaltung im LAN für die manuelle Einrichtung

Für die Verwaltung im LAN zusätzlich `-web-ip 10.40.0.10` angeben. Dann gilt ausschließlich `https://10.40.0.10:8787/`. Die private IP muss im Serverzertifikat stehen. Den Fingerabdruck der lokalen CA vorab über einen unabhängigen Kanal prüfen und die CA aus `private/server/ca.pem` im Verwaltungsbrowser gezielt als vertrauenswürdig einrichten. Den Zugriff auf den Freigabekreis der Administration beschränken.
