<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# ArgusWacht für den Pilotbetrieb

Die Datei `VERSION` im Archiv nennt die genaue Programmversion. Bei einem offiziellen Release entspricht sie dem Git-Tag. Vor der Installation den Hash des Originalarchivs anhand der separat bezogenen `SHA256SUMS` prüfen. Unter Windows hilft `Get-FileHash -Algorithm SHA256`, unter Linux `sha256sum`, auf dem Mac `shasum -a 256`. Ein Prüfsummenvergleich ersetzt keine Prüfung der Herkunft.

## Erste Einrichtung

1. Das Archiv in einen neuen, geschützten Ordner entpacken. Unter Linux und macOS ein Terminal in diesem Ordner öffnen, unter Windows eine PowerShell. Mit `./monitor version` bzw. `.\monitor.exe version` Version und Plattform prüfen. Eine Demo mit synthetischen Daten startet über `./monitor demo -web 8787`. Sie endet mit Strg+C.
2. Für den interaktiven Betrieb ohne Systemdienst im entpackten Ordner `./monitor setup` bzw. `.\monitor.exe setup` aufrufen. Die lokale Webadresse öffnen und im Anmeldedialog des Browsers (HTTP Basic) vor der Rollenwahl `admin` und den Einrichtungscode aus `arguswacht-data/private/admin-password.txt` eingeben. Für die Einrichtung von einem anderen Rechner aus die [Webverwaltung weiterleiten](#webverwaltung-vom-arbeitsplatz-aus).
3. Für die **Zentrale** den Namen des Inhabers (Owner) wählen und ab `v0.1.0-rc.5` zweimal ein eigenes Passwort eintragen. Es muss sich vom Code unterscheiden, mindestens 16 Zeichen lang sein und darf höchstens 1024 Byte umfassen. Nach dem Start mit diesem Namen und dem selbst gewählten Passwort anmelden. Unter **Benutzer** persönliche Konten anlegen. Für einen **Client** über die Webeinrichtung unter Linux oder Windows zuerst einen Rechner in der Zentrale anlegen und dessen persönliches Zertifikat-ZIP geschützt übertragen. Die Adresse der Zentrale und das ZIP im Client-Assistenten angeben. Nur benötigte Quellen auswählen. Auf macOS ist die Rolle Zentrale verfügbar.
4. Überwachung in der Zentrale einschalten. Den Kontakt und den ersten tatsächlichen Protokollabruf prüfen. Alarmregeln, Empfänger und Datenschutz vor der Freigabe mit Testdaten abnehmen. Die ZIP-Datei mit den privaten Zugangsdaten anschließend sicher entfernen.

## Als Systemdienst installieren

Für einen neuen Dienst von Anfang an die Terminalinstallation wählen. Unter Linux und macOS aus einem administrativ geschützten Ordner `sudo ./monitor install` aufrufen. Unter Windows in einer administrativen PowerShell `.\monitor.exe install` ausführen.

Für eine Zentrale den Inhabernamen bei Bedarf mit `-owner leitung` vorgeben. Standard ist `admin`. Ab `v0.1.0-rc.5` steht der einmalige Einrichtungscode im Installationsordner unter `private/admin-password.txt`. Beim ersten Öffnen der Webverwaltung unter **Owner-Passwort festlegen** den Code und zweimal ein eigenes Passwort eingeben. Es muss sich vom Code unterscheiden, mindestens 16 Zeichen lang sein und darf höchstens 1024 Byte umfassen. Der Code allein gewährt keinen Zugriff. Nach erfolgreicher Vergabe seid ihr direkt angemeldet.

Für einen neuen Client **2 Client** wählen und die Adresse der Zentrale eingeben. In der Zentrale unter **Server → Neue Clientanfragen zulassen** die Freigabe für fünf Minuten öffnen. Im Terminal den ZIP-Pfad leer lassen, Quellen, Dienstkonto und Ordner wählen. Alle acht Ziffern vergleichen und nur bei Übereinstimmung in der Zentrale annehmen und im Terminal mit `j` bestätigen. Anschließend die Überwachung in der Zentrale einschalten, sobald der Client läuft.

Für einen bereits angelegten Client kann der Administrator in der Zentrale unter **Server → Einrichten → Kopplung starten** eine Kopplungsadresse erstellen. Im Terminal **Client** wählen, die Adresse einfügen, Quellen, Dienstkonto und Ordner auswählen. Nur bei gleicher achtstelliger Nummer auf beiden Geräten in der Zentrale bestätigen. Die Überwachung anschließend in der Zentrale freigeben.

Die folgenden Namen und Standardordner gelten für Neuinstallationen. Bestehende Installationen behalten beim Update ihre bisherigen Dienstnamen und Ordner.

| System | Dienst | Standardordner |
| --- | --- | --- |
| Linux, Zentrale | `arguswacht-server.service` | `/opt/arguswacht-server` |
| Linux, Client | `arguswacht-client.service` | `/opt/arguswacht-client` |
| Windows, Zentrale | `ArgusWachtServer` | `%ProgramFiles%\ArgusWacht-server` |
| Windows, Client | `ArgusWachtCollector` | `%ProgramFiles%\ArgusWacht-client` |
| macOS, Zentrale | `de.arguswacht.server` | `/Library/ArgusWacht` |

Unter Linux startet der Installer den Dienst, richtet den automatischen Start ein und prüft seinen Status. Das gilt auch für die Dienstinstallation aus dem Quellcode mit `./install.sh`. Nach erfolgreicher Einrichtung direkt die Webverwaltung öffnen. Ein weiterer Start mit `./monitor` entfällt. Bei einer Zentrale mit Standardpfad lässt sich der Einrichtungscode auf dem Server mit `sudo cat /opt/arguswacht-server/private/admin-password.txt` anzeigen.

Bei laufender Docker Engine bereitet der Linux-Installer `arguswacht-docker-events.service` vor und installiert fehlende Hilfspakete über APT oder DNF. Bei ausgewählter Docker-Quelle startet der Export sofort. Andernfalls könnt ihr Docker später unter **Server → Einrichten** einschalten. Meldungen zum Export getrennt vom Clientstatus prüfen. Unter Windows und macOS den angezeigten Startbefehl verwenden.

## Webverwaltung vom Arbeitsplatz aus

Die lokale Adresse `http://127.0.0.1:8787/` gilt auf dem Rechner mit der Zentrale. Bei vorhandenem SSH-Zugang zum Server die folgende Verbindung im Terminal des Arbeitsplatzes öffnen. `benutzer@server` durch den eigenen SSH-Zugang ersetzen.

```sh
ssh -N -o ExitOnForwardFailure=yes -L 127.0.0.1:18787:127.0.0.1:8787 benutzer@server
```

Das Terminal geöffnet lassen und am Arbeitsplatz [http://127.0.0.1:18787/](http://127.0.0.1:18787/) im Browser aufrufen. Strg+C im Terminal beendet die Weiterleitung.

## Aktualisieren und zurückkehren

Für eine Zentrale als Linux-Systemdienst die [Anleitung zur Aktualisierung des Dienstes](https://github.com/Smart-PSA-GmbH/ArgusWacht/wiki/Updates) verwenden. Nach dem Update der Zentrale und der Clients auf mindestens `v0.1.0-rc.7` könnt ihr ältere [Linux-Dienstnamen und Installationsordner auf ArgusWacht umstellen](https://github.com/Smart-PSA-GmbH/ArgusWacht/wiki/Linux-Migration). Die freiwillige Umstellung erfolgt im Wartungsfenster auf jedem betroffenen Rechner einzeln.

Bei Updates bleiben selbst gewählte Passwörter erhalten. Gibt es nur das Inhaberkonto mit dem unveränderten automatisch erzeugten Erstpasswort, dient dieses als einmaliger Einrichtungscode. Die Konten liegen unter `state/users/`.

Bei verlorenem Zugang den [Inhaberzugang lokal zurücksetzen](https://github.com/Smart-PSA-GmbH/ArgusWacht/wiki/Benutzer#passwort-zurücksetzen). Unter Linux beim Standarddienst `sudo -u arguswacht-server /opt/arguswacht-server/monitor reset-password` verwenden. Im eigenen Benutzerkonto im Installationsordner der Zentrale `./monitor reset-password` oder `.\monitor.exe reset-password` ausführen. Das neue Passwort zweimal verdeckt eingeben. Mit dem Reset für den Inhaber lässt sich auch die erste Passwortvergabe abschließen. Mit `-user NAME` ein anderes Konto auswählen.

Native Linux- und Windows-Clients mit Updatefunktion lassen sich unter **Server → Client-Updates** einzeln aktualisieren. Dazu benötigt die Zentrale die signierten Pakete aus dem [Rollout-Handbuch](https://github.com/Smart-PSA-GmbH/ArgusWacht/wiki/Rollout). Die Installation eines älteren Clients erfordert einmalig eine lokale Aktualisierung des Dienstprogramms.

Den Dienst geplant stoppen. Programm, Einstellungen, private Schlüssel und Zustandsverzeichnis einschließlich Datenbank zusammen geschützt sichern. Das neue Programm erst in einer getrennten Testumgebung prüfen. Bei Problemen die vollständige zusammengehörige Sicherung und den vorherigen Programmstand wiederherstellen. Keine zweite Zentrale mit denselben produktiven Alarmwegen starten.

[Handbuch](https://github.com/Smart-PSA-GmbH/ArgusWacht/wiki) · [Dienstinstallation](https://github.com/Smart-PSA-GmbH/ArgusWacht/wiki/Installation) · [Datenschutz](https://github.com/Smart-PSA-GmbH/ArgusWacht/wiki/Datenschutz)
