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
| [Lokale KI](Ereignis-Transformer.md) im Beobachtungsmodus | Modellkennung festhalten. Auffällige, unauffällige und unbewertete Schritte aus mehreren Schichten einschließlich Wartung prüfen. Das Modell löst im Beobachtungsmodus keinen Versand aus. |
| Gleichzeitiger Regelbefund und KI-Hinweis auf der Testzentrale | Dieselbe Zugriffsfolge vor und nach Freigabe mit Testempfängern prüfen. Der Alarm der Hauptregel bleibt erhalten. Der zusätzliche Kanal erhält höchstens eine Nachricht zur selben Vorgangs-ID. |
| Ungeklärter Versand | In einer isolierten Testkopie einen offenen Vorgang ohne Beleg prüfen. Nach dem Neustart erscheint eine Warnung zum betroffenen Kanal. Der Vorgang bleibt offen und es erfolgt kein erneuter Versand. |
| Geplanter Ausfall eines Testdienstes | Nach erster erfolgreicher Erkennung werden die eingestellten Fristen und die Rückkehr des Dienstes berücksichtigt. |
| [App-Test](../../mobile/README.md#mitteilungen-testen) | WLAN, gesperrtes Gerät, Benachrichtigungston und Widerruf auf jedem Zielgerät prüfen. Die iOS-Standardversion benötigt die geöffnete App. |
| Wiederherstellung | Isolierte Kopie mit eigenen Testidentitäten erfolgreich gestartet. Datenbank, Belege und Zugänge geprüft. |

Vor der Freigabe der lokalen KI für Hinweise die vertretbare Zahl von Fehlhinweisen pro Schicht und die zu prüfenden Vorfallsarten am Standort festlegen. Pro Modellkennung Zeitraum, Quellen, Anzahl der Schichten und [manuelle Bewertungen](Sicherheitsvorfaelle.md#lokale-ki) dokumentieren. Auch frühere Schritte einer Sitzung prüfen. Die Archivübersicht umfasst höchstens die letzten 1.000 Eingänge. Überlappende Auswertungen nicht addieren. Sind Fälle ungeklärt oder fehlen repräsentative Abläufe, die Beobachtung fortsetzen. Bei zu vielen Hinweisen mit **Nur beobachten** die Modellfreigabe zurücknehmen und den Versand der übrigen Regeln prüfen.

Vor der schrittweisen Erweiterung [Datenwege, Leserechte und Löschfristen](../datenschutz.md) festlegen. Keine echten Zugangsdaten, Standortmodelle, Trigger oder Betriebsprotokolle in das Release aufnehmen. Für einen Ausfall der Zentrale selbst ist eine unabhängige Überwachung erforderlich.

## Update und Rückkehr zur vorherigen Version

- Wartungsfenster abstimmen. Vorherigen Programmstand, Startparameter, Versionsnummer und vollständige Konfiguration sichern. Zentrale und betroffene Clients vor der Sicherung kontrolliert stoppen. Den gesamten Datenordner inklusive `private/`, `state/`, Rolleninformation und SQLite-Begleitdateien geschützt und konsistent kopieren. Für [Docker das gesamte Volume sichern](../docker.md#daten-sicherung-und-updates).
- Die neue Zentrale zuerst mit einem einzelnen Testclient prüfen. Nativ im bisherigen Installationsordner nur das Programm ersetzen und Dateirechte sowie Dienstkonto kontrollieren. Bei Docker dasselbe Compose-Projekt und dasselbe Volume mit dem neuen Image verwenden. Keine parallele Zentrale mit den gleichen produktiven Benachrichtigungen starten.
- Die aktualisierte Zentrale liest bisherige Standortmodelle. Nach dem Speichern einer neuen Modellkennung oder einem neuen Training können ältere Programmversionen den geänderten KI-Stand nicht mehr laden. Für eine Rückkehr die zugehörige Sicherung vorhalten.
- Bei Fehlern den neuen Dienst stoppen. Das bisherige Programm bzw. Image mit genau der dazugehörigen Sicherung und den ursprünglichen Startparametern wiederherstellen. Eingang, Fristen, letzte Vorfälle und Versandbelege abgleichen. Für das Wartungsfenster mögliche Protokolllücken und offene Sendungen nachprüfen.
- Nach abgebrochener Ersteinrichtung mit unvollständiger Identität den Datenordner aufbewahren. Bei einer **neuen Testinstallation** mit einem eigenen leeren Ordner bzw. Volume erneut beginnen. Bei einem bereits genutzten Standort die vollständige Sicherung wiederherstellen. Bei falscher Zieladresse oder Schlüsselverlust den betroffenen Client stoppen, in der Zentrale ein neues ZIP für seinen Alias ausstellen und den Client in einem neuen Ordner einrichten. Die Neuausstellung deaktiviert die Überwachung dieses Ziels. Anschließend wieder aktivieren und auf Lücken prüfen.

## Client-Updates über die Zentrale

Unter **Server → Client-Updates** zeigt die Zentrale für jeden gekoppelten nativen Client die gemeldete Version, das Betriebssystem, die Architektur, den letzten Kontakt und das passende Paket. Die Build-Nummer unterscheidet auch zwei Builds derselben Versionsnummer. Die Zentrale kann Pakete für Linux AMD64, Linux ARM64 und Windows AMD64 bereitstellen. SSH-Ziele und Container werden separat aktualisiert.

### Schritt 1 · Zentrale und Pakete vorbereiten

Den gewünschten Quellstand auf dem Build-Rechner prüfen. Das Skript baut genau diesen ausgecheckten Stand. Es führt keinen automatischen Branchwechsel oder Git-Pull aus. Für eine im eigenen Benutzerkonto installierte Zentrale zuerst den bisherigen Datenordner identifizieren und [eine vollständige Sicherung anlegen](#update-und-rückkehr-zur-vorherigen-version).

Für eine Mac-Zentrale aus dem Projektordner beispielsweise ausführen.

```sh
./install.sh --update-central "$HOME/Applications/ArgusWacht"
```

Der angegebene Ordner enthält die verwendete Programmdatei `monitor` und je nach Installationsweg `installation.json` oder `arguswacht-data/installation.json`. Läuft die Zentrale aus dem Verzeichnis `bin` mit eigenen Daten, lautet der Befehl stattdessen `./install.sh --update-central ./bin`. Die Verzeichnisse können unterschiedliche Zertifikate und Kopplungen enthalten.

Das Skript sichert die bisherige Programmdatei unter dem ausgegebenen Pfad, ersetzt sie und bereitet drei signierte Client-Pakete unter `state/updates` im Datenverzeichnis vor. Die neue Zentrale anschließend aus demselben Programmordner starten. Laufende Programme werden durch den Build allein nicht neu gestartet.

Für eine Zentrale als Systemdienst oder in Docker lassen sich die Pakete auf einem getrennten Build-Rechner vorbereiten.

```sh
go run ./tools/clientupdates -out ./bin/client-updates
```

Den vollständigen Paketordner samt `publisher.pub` und den drei JSON-Dateien geschützt als `state/updates` im Datenverzeichnis bereitstellen. Leserechte für das Konto der Zentrale prüfen. Das passende Programm bzw. Image der Zentrale getrennt aktualisieren. Beim Start liest die Zentrale den Paketbestand ein.

**Signaturschlüssel sichern.** Beim erstmaligen Paketbau erstellt das Werkzeug einen privaten Ed25519-Schlüssel im Konfigurationsordner des Benutzers. Unter macOS liegt er standardmäßig in `~/Library/Application Support/ArgusWacht/update-signing.key`, unter Linux in `$XDG_CONFIG_HOME/ArgusWacht/update-signing.key` bzw. `~/.config/ArgusWacht/update-signing.key`. Diesen Schlüssel getrennt vom Paketbestand geschützt sichern und beim Wechsel des Build-Rechners übernehmen. Er gehört weder ins Repository noch in die Verteilung. Jeder Client übernimmt den öffentlichen Schlüssel beim ersten Kontakt mit einer dafür eingerichteten, per TLS authentifizierten Zentrale und speichert ihn lokal. Spätere Änderungen werden abgelehnt. Eine automatische Schlüsselrotation ist nicht vorgesehen.

### Schritt 2 · Ältere Clients einmalig nachrüsten

Bei einer neuen Installation mit der Updatefunktion entfällt dieser Schritt. Steht bei einem älteren Client **Version fehlt**, zuerst Dienst und Verbindung prüfen. Auf einem bisherigen Linux-Client im Standardordner `/opt/smart-psa-client` den Quellstand aktualisieren und im Projektordner ausführen.

```sh
./install.sh --update-client
```

Das Skript prüft die registrierte systemd-Unit, sichert die alte Programmdatei, ersetzt das Programm und startet den Clientdienst neu. Schlägt die unmittelbare Startprüfung fehl, versucht das Skript die vorherige Version wieder zu starten. Konfiguration, Zertifikate und Lesepositionen bleiben bestehen. Die Schritte für den [Docker-Export](Installation.md#linux-clientdienst-reparieren) sind enthalten. Bei bisherigen Windows-Clients den Dienst stoppen, das geprüfte Programm im Installationsordner ersetzen und den Dienst wieder starten.

### Schritt 3 · Update freigeben

1. **Server → Client-Updates** öffnen. Zuerst einen Testclient auswählen, Zielversion und Build prüfen und **Update freigeben** bestätigen. Die Freigabe gilt für das registrierte Zertifikat und genau einen Build. Bis zum Beginn der Installation lässt sie sich zurückziehen. Bei einem Neustart der Zentrale verfallen offene Freigaben.
2. Der Client fragt etwa alle 30 Sekunden über den bestehenden TLS-Port der Zentrale nach. Er benötigt keinen eingehenden Port und keinen eigenen Internetzugang. Beim Download läuft die Überwachung weiter. Der Wechsel des Sammlers unterbricht sie kurz.
3. Der Client prüft Plattform, Architektur, Signatur, Größe und SHA-256-Prüfsumme und holt vor dem Wechsel die Freigabe erneut ein. Die zuvor installierte Dienstdatei startet den aktualisierten Sammler aus `state/client-updates` mit den Rechten des Dienstkontos. Dafür muss das Konto dort schreiben und Programme ausführen dürfen. Bei einem Startfehler versucht der Client den vorherigen geprüften Stand und danach das Basisprogramm. Ein fehlgeschlagener Build wird nicht automatisch erneut installiert.
4. Unter **Stand prüfen** die Rückmeldung des Clients kontrollieren und unter **Server → Einrichten** den Eingang der gewünschten Quellen prüfen. Danach weitere Clients einzeln freigeben.

Die Verteilung aktualisiert den Sammler. Für Änderungen am lokalen Startprogramm, an Betriebssystempaketen oder Dienstrechten bleibt eine lokale Wartung erforderlich. Ein Client mit Administratorrechten nimmt an der Verteilung nicht teil.

## Kandidat aus dem Quellcode

Im sauberen Git-Arbeitsverzeichnis mit Go, Bash, Docker Buildx und Unterstützung für beide Linux-Architekturen ausführen. Für native und Docker-Pakete genügt der erste Befehl. Die zweite Variante baut auf einem Mac mit Flutter, Android SDK und Xcode zusätzlich die mobilen Testpakete. Nur eine Variante pro Ausgabeverzeichnis wählen.

```sh
./tools/release/build.sh
# alternativ inklusive Apps
./tools/release/build.sh --mobile
```

Die Ausgabe liegt unter `bin/releases/<Version>/`. Ein vorhandenes Paket bleibt erhalten. Für Wiederholungen einen anderen Ordner über `ARGUSWACHT_RELEASE_OUT` außerhalb des Git-Bestands wählen. Der Build prüft Module, Go-Code, Tests und Prüfsummen. Er veröffentlicht keine Images, Git-Tags oder Releases. Das manuell startbare GitHub-Actions-Verfahren **Build release candidate** erzeugt die nativen Pakete und Docker-Artefakte für eine getrennte Prüfung. Die Apps werden lokal gebaut.
