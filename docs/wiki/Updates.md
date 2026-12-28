<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# ArgusWacht aktualisieren

**Bei App-Empfang zuerst alle Handys aktualisieren.** Ältere App-Versionen können das neue Meldungsformat der Zentrale nicht verarbeiten. Vor der Umstellung prüfen, welche Geräte unter [Benachrichtigung → Lokale Alarmierung per App](GroupAlarm.md) gekoppelt sind. Nach dem Server-Update auf jedem Gerät eine [normale und eine kritische Testmeldung](../../mobile/README.md#mitteilungen-testen) prüfen.

**Ältere Linux-Dienste** behalten beim Update ihre bisherigen Namen und Ordner. Wenn ihr diese ebenfalls ändern möchtet, aktualisiert zuerst die Zentrale und anschließend die betroffenen Clients auf mindestens `v0.1.0-rc.7`. Danach könnt ihr die [Linux-Dienste im Wartungsfenster auf ArgusWacht umstellen](Linux-Migration.md).

## Zentrale über die Weboberfläche aktualisieren

Unter **Server → Server-Updates** sehen Inhaber und Administratoren die laufende Version, ein verfügbares Update und den Zeitpunkt der letzten erfolgreichen Prüfung. Die Zentrale prüft beim Start und alle sechs Stunden die [GitHub-Releases von ArgusWacht](https://github.com/Smart-PSA-GmbH/ArgusWacht/releases). Eine neue Version wird erst nach Freigabe installiert.

1. **Auf Updates prüfen** startet bei Bedarf eine zusätzliche Prüfung. Die Versionsnummer mit den Release-Hinweisen vergleichen. Eine stabile Version erhält nur stabile Nachfolger. Ein Release-Kandidat (RC) berücksichtigt auch neuere RCs.
2. [Daten sichern](Betrieb.md#konfiguration-und-sicherungen) und ein Wartungsfenster wählen. Während des Wechsels sind Überwachung und Alarmversand kurz unterbrochen. Offene Freigaben für Client-Updates verfallen beim Neustart.
3. **Update freigeben** wählen und die genannte Version bestätigen. Die Zentrale lädt jetzt das passende Programm und prüft Signatur, Betriebssystem, Architektur, Größe und SHA-256-Prüfsumme. Schlägt die Prüfung fehl, bleibt die bisherige Version aktiv.
4. Nach dem Wechsel erneut anmelden. Unter **Server → Server-Updates** die laufende Version und das Ergebnis prüfen. Anschließend die Client-Kontakte, Überwachung und Versandwege kontrollieren.

**Erste Anmeldung ab `v0.1.0-rc.5`.** Ein selbst gewähltes Passwort bleibt gültig. Gibt es nur das Inhaberkonto mit dem unveränderten automatisch erzeugten Erstpasswort, dient dieses als [Einrichtungscode für das eigene Passwort](Benutzer.md#bestehende-zentrale-aktualisieren).

Das Dienstkonto braucht Schreib- und Ausführungsrechte in `state/server-updates/`. Das installierte Basisprogramm startet die signierte Version aus diesem Ordner. Beim Startfehler versucht es die vorherige geprüfte Version und anschließend das Basisprogramm. Dabei werden keine Datenbanken zurückgesetzt. Für eine vollständige Wiederherstellung ist die [eigene Sicherung](Rollout.md#update-und-rückkehr-zur-vorherigen-version) erforderlich.

Die Prüfung benötigt [ausgehendes HTTPS zu GitHub](Anforderungen.md#erforderliche-verbindungen). Bei fehlendem Internetzugang läuft die Überwachung weiter. Nach einem Versionswechsel kann die Zentrale passende Programme für [Client-Updates](#client-aktualisieren) abrufen. Für jeden Client ist eine eigene Freigabe erforderlich.

## Wenn der Bereich Server-Updates fehlt

Die Funktion steht ab `v0.1.0-rc.4` für nativ installierte Zentralen unter Linux und macOS (AMD64 oder ARM64) sowie Windows (AMD64) zur Verfügung. ArgusWacht muss mit einem eigenen Benutzerkonto ohne Administratorrechte laufen. Die Demo, die Rolle **Nur lesen**, ein manueller `serve`-Aufruf und Container bieten diese Freigabe nicht an.

| Was läuft bei euch? | Anleitung für den ersten Wechsel oder die manuelle Wartung |
| --- | --- |
| Ältere Linux-Zentrale als systemd-Dienst, auch Raspberry Pi | [Linux-Zentrale aktualisieren](#linux-zentrale-aktualisieren) |
| Zentrale im eigenen Benutzerkonto ohne Dienst | [Programmordner und Client-Pakete aktualisieren](Rollout.md#schritt-1--zentrale-und-pakete-vorbereiten) |
| Bereits verbundener Client | [Client aktualisieren](#client-aktualisieren) |
| Container mit Docker Compose | [Image wechseln und Volume behalten](../docker.md#daten-sicherung-und-updates) |
| Entpacktes Paket, macOS- oder Windows-Dienst | [Native Pakete und Rückkehr zur vorherigen Version](Rollout.md#update-und-rückkehr-zur-vorherigen-version) |

Die Befehle mit `./install.sh` laufen im geklonten Projektordner auf dem jeweiligen Rechner. Ein `git pull` aktualisiert dort den Quellcode. Die installierte Programmdatei wird erst im nächsten Schritt ersetzt.

## Linux-Zentrale aktualisieren

### 1. Dienst und Datenordner feststellen

```sh
systemctl list-unit-files '*-server.service'
```

Die Beispiele verwenden `arguswacht-server.service` und `/opt/arguswacht-server`. Bei einem älteren Dienst in allen Befehlen den [bisherigen Dienstnamen und Ordner](Linux-Migration.md#bisherige-namen) einsetzen. Sind beide Zentralendienste registriert oder weichen Dienstdatei, systemd-Erweiterungen oder Installationspfad vom Standard ab, bricht das automatische Update ab. In diesem Fall die [manuelle Aktualisierung](Rollout.md#update-und-rückkehr-zur-vorherigen-version) verwenden.

Vor einem geplanten Update eine [vollständige Sicherung](Betrieb.md#konfiguration-und-sicherungen) anlegen. Dazu gehören `installation.json`, `private/` und `state/` einschließlich der Benutzerdatenbank. Das Update selbst sichert nur die bisherige Programmdatei.

### 2. Quellcode holen und Programm ersetzen

Im Beispiel liegt das Projekt unter `~/ArgusWacht`. Im eigenen Benutzerkonto auf dem Server ausführen. Für die Installation unter `/opt` fragt das Skript bei Bedarf nach `sudo`.

```sh
cd ~/ArgusWacht
git switch main
git pull --ff-only --tags
git tag --points-at HEAD
```

Für die [automatisch vergebene RC-Nummer](Rollout.md#veröffentlichung-über-github) braucht `install.sh` den passenden Release-Tag direkt am aktuellen Commit. Fehlt er, verwendet das Skript die Nummer aus `VERSION`. Läuft die Veröffentlichung noch, wartet ihren Abschluss ab, holt die Tags mit `git fetch --tags origin` und prüft erneut mit `git tag --points-at HEAD`.

Wenn der gewünschte Tag angezeigt wird, das Programm aktualisieren.

```sh
./install.sh --update-server
```

Soll die Zentrale zusätzlich direkt per HTTPS im LAN erreichbar sein, im letzten Schritt **stattdessen** die eigene feste private Server-IP angeben. Bei weiteren Updates bleibt die Einstellung erhalten.

```sh
./install.sh --update-server -web-ip 10.40.0.10
```

Das Skript prüft den Dienst, baut das Programm und nennt den Sicherungspfad. Es ersetzt die Programmdatei im bestehenden Installationsordner. Benutzer, Passwörter, Zertifikate, Einstellungen, Lernprofile und Kopplungen bleiben erhalten. Bei `-web-ip` kommt die Datei `private/web-ip.txt` hinzu. [Zertifikatsnamen und HTTPS-Zugang prüfen](Installation.md#browserzugriff-im-lan).

### 3. Neue Version übernehmen

Das Update löst keinen Neustart aus. Prüft den Zustand des Dienstes.

```sh
systemctl status arguswacht-server.service --no-pager
```

- **`active (running)` schon vor dem Update** – Die bisherige Version läuft weiter. Im Wartungsfenster einmal `sudo systemctl restart arguswacht-server.service` ausführen. Dabei werden bestehende Browsersitzungen beendet.
- **`activating (auto-restart)`** – systemd versucht den Start bereits erneut. Der nächste Versuch verwendet das neue Programm. Bei weiteren Fehlern das Protokoll unten prüfen.
- **`inactive` oder `failed`** – Ursache im Protokoll prüfen. Nach der Behebung den Dienst mit `sudo systemctl start arguswacht-server.service` starten.

### 4. Ergebnis prüfen

```sh
systemctl is-active arguswacht-server.service
curl --noproxy '*' -sS -o /dev/null -w 'HTTP %{http_code}\n' http://127.0.0.1:8787/api/state
sudo journalctl -u arguswacht-server.service -b -n 40 --no-pager
```

Bei abweichendem Webport `8787` anpassen. Erwartet werden `active` und ohne Anmeldung `HTTP 401`. Bei `HTTP 000` die [Startfehler](Betrieb.md#linux-zentrale-startet-immer-wieder) prüfen. Anschließend anmelden und die letzten Kontakte der Clients, die Überwachung und die Versandwege kontrollieren. Für ein Update weder den Installationsdialog erneut ausführen noch eine zweite Zentrale mit `./monitor` starten.

### Rückkehr zur vorherigen Version

Bei einem Fehler im Wartungsfenster den Dienst stoppen. Den vom Update ausgegebenen Pfad zur gesicherten Datei `backup-…/monitor` verwenden. Das Beispiel gilt für den aktuellen Installationsordner. Vorher prüfen, ob der alte Programmstand die aktuellen Daten lesen kann. Andernfalls die dazugehörige [vollständige Sicherung wiederherstellen](Rollout.md#update-und-rückkehr-zur-vorherigen-version).

```sh
sudo systemctl stop arguswacht-server.service
sudo install -o root -g root -m 0755 /opt/arguswacht-server/backup-XXX/monitor /opt/arguswacht-server/monitor
sudo systemctl start arguswacht-server.service
```

`backup-XXX` durch den tatsächlichen Sicherungsordner ersetzen. Wurde HTTPS erstmals beim Update aktiviert, vor dem Start der alten Version auch den früheren Stand von `private/web-ip.txt` wiederherstellen. Danach die Prüfungen aus Schritt 4 wiederholen.

## Client aktualisieren

Ab `v0.1.0-rc.6` lädt die Zentrale die signierten Programme für gekoppelte Linux- und Windows-Clients automatisch von GitHub, sofern ihr keine [eigene Paketquelle](Rollout.md#eigene-client-pakete) verwendet. Die Installation gebt ihr als Inhaber oder Administrator für jeden Rechner einzeln frei.

1. **Server → Client-Updates** öffnen. Beim Client die Plattform, die Architektur und unter **Installiert** die gemeldete Version prüfen. Sobald die Zentrale die erste Versionsmeldung für diese Plattform erhält, prüft sie ihren lokalen Speicher und lädt bei Bedarf das Programm zur **laufenden Version der Zentrale**.
2. **Stand prüfen** wählen. Bei **Update verfügbar** den Zielrechner, die neue Version und den Build kontrollieren. Zuerst für einen Testrechner **Update freigeben** wählen und bestätigen. Der Client fragt etwa alle 30 Sekunden bei der Zentrale nach. Er benötigt keinen eigenen Internetzugang.
3. Der Programmwechsel unterbricht die Überwachung dieses Rechners kurz. Danach **Stand prüfen** wählen und unter **Server → Einrichten** den erneuten Kontakt und die erwarteten Quellen kontrollieren. Dann die weiteren Rechner [einzeln freigeben](Rollout.md#schritt-3--update-freigeben).

**Beispiel für `v0.1.0-rc.3`.** Meldet der Client diese Version bereits, ist seine Updatefunktion aktiv. Läuft die Zentrale beispielsweise mit `v0.1.0-rc.7`, könnt ihr das geprüfte Paket für `v0.1.0-rc.7` direkt freigeben. Die Zwischenversionen entfallen. Läuft auch die Zentrale noch mit `rc.3`, zuerst [die Zentrale aktualisieren](#wenn-der-bereich-server-updates-fehlt).

### Wenn kein Update angeboten wird

| Beobachtung | Nächster Schritt |
| --- | --- |
| **Version fehlt** | Kopplung, Dienst und Verbindung prüfen. Nur bei einem Client ohne Updatefunktion diese [einmalig vor Ort nachrüsten](Rollout.md#schritt-2--ältere-clients-einmalig-nachrüsten). |
| **Aktuell** | Die Zentrale bietet offiziell nur eine höhere Versionsnummer mit neuerem Build an. Für eine neuere Zielversion zuerst die Zentrale aktualisieren. |
| **Paket nicht verfügbar** | [HTTPS-Zugang zu GitHub](Anforderungen.md#erforderliche-verbindungen) und das [Release](https://github.com/Smart-PSA-GmbH/ArgusWacht/releases) zur laufenden Version prüfen. Mit **Stand prüfen** den Abruf erneut anstoßen. Die Zentrale wiederholt fehlgeschlagene Abrufe alle 15 Minuten. |
| **Lokales Paket fehlt** | Im [lokalen Paketordner](Rollout.md#eigene-client-pakete) die Dateien für diese Plattform und ihre Signatur prüfen. |
| **Paketquelle ungültig** | Version der Zentrale und Signaturschlüssel prüfen. Existiert `state/updates` auf der Zentrale, verhindert auch ein leerer oder fehlerhafter Ordner den automatischen Abruf. |
| **Fehlgeschlagen** oder **Zurückgesetzt** | Dienstprotokoll des Clients prüfen. Ein erneuter Installationsversuch erfordert einen neueren Build. |
