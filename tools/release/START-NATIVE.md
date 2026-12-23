<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# ArgusWacht für den Pilotbetrieb

Die Datei `VERSION` nennt den Release-Kandidaten. Vor der Installation den Hash des Originalarchivs anhand der separat bezogenen `SHA256SUMS` prüfen. Unter Windows hilft `Get-FileHash -Algorithm SHA256`, unter Linux `sha256sum`, auf dem Mac `shasum -a 256`. Ein Prüfsummenvergleich ersetzt keine Prüfung der Herkunft.

## Erste Einrichtung

1. Das Archiv in einen neuen, geschützten Ordner entpacken. Unter Linux und macOS ein Terminal in diesem Ordner öffnen, unter Windows eine PowerShell. Mit `./monitor version` bzw. `.\monitor.exe version` Version und Plattform prüfen. Eine Demo mit synthetischen Daten startet über `./monitor demo -web 8787`. Sie endet mit Strg+C.
2. Für den interaktiven Betrieb ohne Systemdienst im entpackten Ordner `./monitor setup` bzw. `.\monitor.exe setup` aufrufen. Die lokale Webadresse öffnen und mit `admin` und dem Passwort aus `arguswacht-data/private/admin-password.txt` anmelden. Bei einem Raspberry Pi ohne Bildschirm die lokale Verwaltung vom Arbeitsplatz aus über eine autorisierte SSH-Verbindung weiterleiten, etwa mit `ssh -N -L 8787:127.0.0.1:8787 user@pi`. Anschließend `http://127.0.0.1:8787/` öffnen.
3. **Zentrale** für Auswertung und Alarmierung wählen. Für einen **Client** über die Webeinrichtung unter Linux oder Windows zuerst einen Rechner in der Zentrale anlegen und dessen persönliches Zertifikat-ZIP geschützt übertragen. Die Adresse der Zentrale und das ZIP im Client-Assistenten angeben. Nur benötigte Quellen auswählen. Auf macOS ist die Rolle Zentrale verfügbar.
4. Überwachung in der Zentrale einschalten. Den Kontakt und den ersten tatsächlichen Protokollabruf prüfen. Alarmregeln, Empfänger und Datenschutz vor der Freigabe mit Testdaten abnehmen. Die ZIP-Datei mit den privaten Zugangsdaten anschließend sicher entfernen.

## Als Systemdienst installieren

Für einen neuen Dienst von Anfang an die Terminalinstallation wählen. Unter Linux und macOS aus einem administrativ geschützten Ordner `sudo ./monitor install` aufrufen. Unter Windows in einer administrativen PowerShell `.\monitor.exe install` ausführen. Für einen neuen Client **2 Client** wählen und die Adresse der Zentrale eingeben. In der Zentrale unter **Server → Neue Clientanfragen zulassen** die Freigabe für fünf Minuten öffnen. Im Terminal den ZIP-Pfad leer lassen, Quellen, Dienstkonto und Ordner wählen. Alle acht Ziffern vergleichen und nur bei Übereinstimmung in der Zentrale annehmen und im Terminal mit `j` bestätigen. Anschließend die Überwachung in der Zentrale einschalten, sobald der Client läuft.

Für einen bereits angelegten Client kann der Administrator in der Zentrale unter **Server → Einrichten → Kopplung starten** eine Kopplungsadresse erstellen. Im Terminal **Client** wählen, die Adresse einfügen, Quellen, Dienstkonto und Ordner auswählen. Nur bei gleicher achtstelliger Nummer auf beiden Geräten in der Zentrale bestätigen. Die Überwachung anschließend in der Zentrale freigeben.

Unter Linux lädt der Installer die systemd-Konfiguration neu, startet den Dienst, aktiviert ihn für den Systemstart und prüft seinen Status. Bei ausgewählter Docker-Quelle und laufender Docker Engine richtet er bei Bedarf den Exportdienst ein und installiert fehlende Hilfspakete über APT oder DNF. Meldungen zum Export getrennt vom Clientstatus prüfen. Unter Windows und macOS den angezeigten Startbefehl verwenden.

## Aktualisieren und zurückkehren

Native Linux- und Windows-Clients mit Updatefunktion lassen sich unter **Server → Client-Updates** einzeln aktualisieren. Dazu benötigt die Zentrale die signierten Pakete aus dem [Rollout-Handbuch](https://github.com/Smart-PSA-GmbH/ArgusWacht/wiki/Rollout). Die Installation eines älteren Clients erfordert einmalig eine lokale Aktualisierung des Dienstprogramms.

Den Dienst geplant stoppen. Programm, Einstellungen, private Schlüssel und Zustandsverzeichnis einschließlich Datenbank zusammen geschützt sichern. Das neue Programm erst in einer getrennten Testumgebung prüfen. Bei Problemen die vollständige zusammengehörige Sicherung und den vorherigen Programmstand wiederherstellen. Keine zweite Zentrale mit denselben produktiven Alarmwegen starten.

[Handbuch](https://github.com/Smart-PSA-GmbH/ArgusWacht/wiki) · [Dienstinstallation](https://github.com/Smart-PSA-GmbH/ArgusWacht/wiki/Installation) · [Datenschutz](https://github.com/Smart-PSA-GmbH/ArgusWacht/wiki/Datenschutz)
