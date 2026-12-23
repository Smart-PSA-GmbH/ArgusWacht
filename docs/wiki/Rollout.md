<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Rollout und Release-Kandidaten

Ein Release-Kandidat (RC) dient der Abnahme auf den vorgesehenen Geräten. Zunächst eine isolierte Zentrale mit Testdaten einrichten. Für den ersten Test keine produktiven Trigger-URLs, Konten oder Client-Zertifikate verwenden. Die Freigabe für den Betrieb erfolgt erst nach der Prüfung vor Ort.

## Passendes Paket wählen

Die Dateinamen beginnen mit `arguswacht-<Version>-`. Jede neue Kandidatenversion erhält eine eigene Nummer in `VERSION`.

| Ziel | Paket | Rollen |
| --- | --- | --- |
| Linux auf Intel oder AMD mit 64 Bit | `linux-amd64.tar.gz` | Zentrale oder Client |
| Linux auf ARM64, auch Raspberry Pi mit vorhandenem 64-Bit-Linux | `linux-arm64.tar.gz` | Zentrale oder Client |
| Windows x64 | `windows-amd64.zip` | Zentrale oder Client |
| Mac mit Apple Silicon oder Intel | `darwin-arm64.tar.gz` oder `darwin-amd64.tar.gz` | Zentrale |
| Docker auf Linux | `compose.zip` und genau eines von `docker-amd64.tar` oder `docker-arm64.tar` | Zentrale oder Client für freigegebene Protokolldateien |
| Android und iPhone | [Mobile Testpakete](../../mobile/README.md#mobile-release-kandidaten) | Empfang kritischer Alarme im WLAN |

Die nativen Programme enthalten die Weboberfläche und benötigen keine Go-Installation. Ein separates Betriebssystem-Image für den Raspberry Pi ist nicht enthalten. Die [Mindestanforderungen und Ports](Anforderungen.md) je Ziel vorher prüfen.

## Herkunft und Vollständigkeit

Die Versionsnummer und den Git-Stand in `manifest.json` mit der vorgesehenen Freigabe abgleichen. Prüfsummen über einen vertrauenswürdigen Weg beziehen. Ein gemeinsam mit der Datei ausgetauschter Hash allein belegt keine Herkunft. Die Programme des lokalen Kandidaten haben keine verifizierte Herausgebersignatur. Plattformschutz aktiv lassen.

Im entpackten Paketverzeichnis die vorhandenen Dateien prüfen. Für mobile Testpakete die eigene `SHA256SUMS` im Unterordner verwenden.

```sh
# Linux
sha256sum --check SHA256SUMS
# macOS
shasum -a 256 -c SHA256SUMS
```

Für ein einzelnes Windows-Archiv in PowerShell den Wert mit dem Eintrag für genau diese Datei vergleichen.

```powershell
Get-FileHash -Algorithm SHA256 -Path .\arguswacht-*-windows-amd64.zip
```

## Erster Start

1. **Zentrale.** Bei [Docker](../docker.md) die private Host-IP setzen und im Assistenten **Zentrale** wählen. Nativ die ZIP- oder TAR-Datei in einen geschützten Ordner entpacken und `./monitor` bzw. `.\monitor.exe` starten. Die [Webeinrichtung](Installation.md#einrichtung-im-browser) speichert die Rolle dauerhaft. Für einen Systemdienst von Beginn an [die Dienstinstallation](Installation.md#zuerst-den-server-einrichten) verwenden.
2. **Erstes Ziel.** Für einen nativen Testclient unter [Server](Server.md) **Neue Clientanfragen zulassen** einschalten. Alternativ für genau einen Testrechner den SSH-Zugang oder einen lokalen Sammler manuell einrichten. Beim Sammler die [Kopplung](Installation.md#client-per-nummer-koppeln) starten oder das persönliche Zertifikat-ZIP geschützt auf den Client übertragen. Systemjournal und Windows-Anmeldeereignisse benötigen den nativen Client oder SSH. Der Docker-Client liest nur ausdrücklich eingebundene Protokolldateien.
3. **Client.** Bei einer neuen Clientanfrage im Terminal den ZIP-Pfad leer lassen, die acht Ziffern vergleichen und in der Zentrale sowie am Client bestätigen. Bei der Ersteinrichtung im Browser **Client** wählen. DNS-Name oder IP der Zentrale mit dem Port des Sammlereingangs (üblicherweise 9443), das unveränderte ZIP und die erlaubten Quellen angeben. Nach dem Speichern endet die Webeinrichtung des Clients. Das ZIP enthält einen privaten Schlüssel. Die Downloadkopie nach erfolgreicher Kopplung geschützt entfernen.
4. **Prüfung.** In der Zentrale die Überwachung einschalten. Kontakt und jede ausgewählte Quelle einzeln prüfen. Eine erkannte Anwendung allein belegt noch keine Überwachung. Die [Ausfallzeiten](Alarmregeln.md#serverausfälle-und-gestoppte-dienste) und beide [GroupAlarm-Flows](GroupAlarm.md) getrennt prüfen.

## Abnahme vor Ort

| Prüfung | Erwartetes Ergebnis |
| --- | --- |
| Frische Installation und erneuter Start | Rollenwahl einmalig. Nach dem Neustart bleiben Identität, Einstellungen und Quellen erhalten. |
| Client-Zugriff | Nur ausdrücklich erlaubte Quellen aktiv. Ein neues, widerrufenes oder falsches Zertifikat erhält ohne passende Zuordnung keinen Zugriff. |
| Ereignis mit synthetischen Testdaten | Die korrekte Quelle erscheint unter **Ereignisse**. Im Vorschaumodus verlässt kein Alarm die Zentrale. |
| [Anbieterstatus](Anbieterstatus.md) mit abgeschaltetem Versand | Anfänglich sind alle Quellen aus. Nur ausgewählte Quellen fragen öffentliche Seiten ab. Bei einem fehlgeschlagenen Abruf steht dort „Unbekannt“. |
| Getrennte Testempfänger | Warnung und kritischer Alarm folgen der gewählten Regel. Die HTTP-Annahme und die tatsächliche Zustellung separat kontrollieren. |
| Geplanter Ausfall eines Testdienstes | Nach erster erfolgreicher Erkennung werden die eingestellten Fristen und die Rückkehr des Dienstes berücksichtigt. |
| [App-Test](../../mobile/README.md#mitteilungen-testen) | WLAN, gesperrtes Gerät, Benachrichtigungston und Widerruf auf jedem Zielgerät prüfen. Die iOS-Standardversion benötigt die geöffnete App. |
| Wiederherstellung | Isolierte Kopie mit eigenen Testidentitäten erfolgreich gestartet. Datenbank, Belege und Zugänge geprüft. |

Vor der schrittweisen Erweiterung [Datenwege, Leserechte und Löschfristen](../datenschutz.md) festlegen. Keine echten Zugangsdaten, Standortmodelle, Trigger oder Betriebsprotokolle in das Release aufnehmen. Für einen Ausfall der Zentrale selbst ist eine unabhängige Überwachung erforderlich.

## Update und Rückkehr zur vorherigen Version

- Wartungsfenster abstimmen. Vorherigen Programmstand, Startparameter, Versionsnummer und vollständige Konfiguration sichern. Zentrale und betroffene Clients vor der Sicherung kontrolliert stoppen. Den gesamten Datenordner inklusive `private/`, `state/`, Rolleninformation und SQLite-Begleitdateien geschützt und konsistent kopieren. Für [Docker das gesamte Volume sichern](../docker.md#daten-sicherung-und-updates).
- Die neue Zentrale zuerst mit einem einzelnen Testclient prüfen. Nativ im bisherigen Installationsordner nur das Programm ersetzen und Dateirechte sowie Dienstkonto kontrollieren. Bei Docker dasselbe Compose-Projekt und dasselbe Volume mit dem neuen Image verwenden. Keine parallele Zentrale mit den gleichen produktiven Benachrichtigungen starten.
- Bei Fehlern den neuen Dienst stoppen. Das bisherige Programm bzw. Image mit genau der dazugehörigen Sicherung und den ursprünglichen Startparametern wiederherstellen. Eingang, Fristen, letzte Vorfälle und Versandbelege abgleichen. Für das Wartungsfenster mögliche Protokolllücken und offene Sendungen nachprüfen.
- Nach abgebrochener Ersteinrichtung mit unvollständiger Identität den Datenordner aufbewahren. Bei einer **neuen Testinstallation** mit einem eigenen leeren Ordner bzw. Volume erneut beginnen. Bei einem bereits genutzten Standort die vollständige Sicherung wiederherstellen. Bei falscher Zieladresse oder Schlüsselverlust den betroffenen Client stoppen, in der Zentrale ein neues ZIP für seinen Alias ausstellen und den Client in einem neuen Ordner einrichten. Die Neuausstellung deaktiviert die Überwachung dieses Ziels. Anschließend wieder aktivieren und auf Lücken prüfen.

## Kandidat aus dem Quellcode

Im sauberen Git-Arbeitsverzeichnis mit Go, Bash, Docker Buildx und Unterstützung für beide Linux-Architekturen ausführen. Für native und Docker-Pakete genügt der erste Befehl. Die zweite Variante baut auf einem Mac mit Flutter, Android SDK und Xcode zusätzlich die mobilen Testpakete. Nur eine Variante pro Ausgabeverzeichnis wählen.

```sh
./tools/release/build.sh
# alternativ inklusive Apps
./tools/release/build.sh --mobile
```

Die Ausgabe liegt unter `bin/releases/<Version>/`. Ein vorhandenes Paket bleibt erhalten. Für Wiederholungen einen anderen Ordner über `ARGUSWACHT_RELEASE_OUT` außerhalb des Git-Bestands wählen. Der Build prüft Module, Go-Code, Tests und Prüfsummen. Er veröffentlicht keine Images, Git-Tags oder Releases. Das manuell startbare GitHub-Actions-Verfahren **Build release candidate** erzeugt die nativen Pakete und Docker-Artefakte für eine getrennte Prüfung. Die Apps werden lokal gebaut.
