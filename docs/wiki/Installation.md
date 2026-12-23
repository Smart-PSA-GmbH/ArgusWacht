<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Installation als Zentrale oder Client

## Einrichtung im Browser

Für einen [Release-Kandidaten](Rollout.md) das passende Paket in einen neuen, geschützten und beschreibbaren Ordner entpacken. Das Programm mit `./monitor` oder unter Windows mit `.\monitor.exe` starten. Der Befehl `monitor setup -web 8789` ermöglicht beim ersten Start einen anderen freien Port.

1. Im Browser auf dem Gerät [http://127.0.0.1:8787/](http://127.0.0.1:8787/) öffnen. Mit `admin` und dem Passwort aus `arguswacht-data/private/admin-password.txt` anmelden. Bei einem Pi ohne Bildschirm die lokale Adresse beispielsweise mit `ssh -N -L 8787:127.0.0.1:8787 user@pi` zum Arbeitsplatz weiterleiten. Den Benutzernamen und Hostnamen entsprechend anpassen.
2. **Zentrale** wählen und die eigene Adresse für Sammler sowie den Port der Webverwaltung bestätigen. Bei **Client** die Adresse der Zentrale, das individuelle ZIP und die gewünschten Quellen angeben. Auf dem Mac steht die Zentrale zur Verfügung.
3. Nach der Bestätigung startet die gewählte Rolle im Vordergrund. Die Zentrale behält den Zugang der Einrichtung. Beim Client endet die Weboberfläche. Kontakt und erste Daten in der Zentrale kontrollieren.

Weitere Starts mit demselben Programm verwenden die gespeicherte Rolle. Die Webeinrichtung speichert das gesamte Verzeichnis `arguswacht-data/` neben der Programmdatei. Dieses Verzeichnis beim Update behalten. Für [Docker](../docker.md) gelten die HTTPS-Adresse und der Datenpfad im Volume.

## Aus dem Quellcode installieren

Auf Linux mit systemd oder macOS (jeweils AMD64 oder ARM64) im eigenen Benutzerkonto beginnen. Bei einem vorhandenen Klon reicht der letzte Befehl im Projektordner. Für einen **Client** den Rechner zuerst [in der Zentrale anlegen](#zuerst-den-server-einrichten).

```sh
git clone https://github.com/Smart-PSA-GmbH/ArgusWacht.git
cd ArgusWacht
./install.sh
```

Das [Skript](../../install.sh) liest die Mindestversion aus `go.mod`. Fehlt ein passendes Go, lädt es die zur Plattform passende Version von [go.dev](https://go.dev/dl/), prüft vor dem Entpacken die hinterlegte SHA-256-Prüfsumme und installiert Go unter `~/.local/share/arguswacht/` oder `$XDG_DATA_HOME/arguswacht/`. Weitere Aufrufe verwenden diese Kopie wieder. Die systemweite Go-Installation und der Suchpfad bleiben unverändert.

Für den ersten Build braucht ihr Internetzugriff auf die Go-Module. Bei fehlenden Download-Werkzeugen bietet das Skript unter Linux im Terminal die Installation über APT oder DNF an. Startet das Skript ohne vorangestelltes `sudo`. Nach dem Build ruft es den Dienstassistenten selbst mit `sudo` auf. Für eine Installation im eigenen Benutzerkonto ohne Dienst `./install.sh --no-service` verwenden.

## Client per Nummer koppeln

Der Terminal-Installer unter Linux und Windows kann einen neuen Client ohne Dateitransfer einrichten. Zentrale und Installer müssen die Kopplung unterstützen. Vor dem ersten Build auf langsameren Rechnern zunächst `./install.sh` starten und **2 Client** wählen. Dann läuft die Wartezeit für den Download und den Build außerhalb der fünf Minuten.

1. In der Zentrale unter **Server → Einrichten** am vorgesehenen Rechner **Kopplung starten** wählen. Pro Zentrale kann jeweils eine Kopplung für fünf Minuten offen sein.
2. Im bereits geöffneten Installer die vollständige **Kopplungsadresse** aus der Zentrale einfügen. Alternativ den angezeigten Befehl für `./install.sh` oder Windows PowerShell kopieren. Der Befehl enthält die Adresse der Zentrale, ihren CA-Fingerabdruck, den Alias, eine zeitlich begrenzte Kennung und die ausgewählten Quellen. Bei einer fertigen Linux-Programmdatei `sudo ./monitor install` starten, **Client** wählen und die Kopplungsadresse einfügen.
3. Dienstkonto und Installationsordner wählen. Der Client erzeugt seinen privaten Schlüssel lokal und verbindet sich über den Client-Port der Zentrale (standardmäßig TCP 9443). Die Zentrale zeigt die ankommende IP-Adresse und dieselbe achtstellige Nummer wie der Client.
4. **Alle acht Ziffern vergleichen.** Nur bei Übereinstimmung auf dem vorgesehenen Rechner **Nummer stimmt überein · Koppeln** in der Zentrale anklicken. Bei abweichenden Nummern oder unbekannten Anfragen abbrechen. Für einen neuen Versuch eine neue Kopplungsadresse holen.
5. Den vom Installer ausgegebenen Startbefehl ausführen, in der Zentrale die Überwachung einschalten und den ersten Kontakt prüfen.

Die Zentrale speichert das öffentliche Clientzertifikat. Bei **Client neu koppeln** bleibt der bisherige Zugang bis zur Bestätigung gültig. Eine Bestätigung ersetzt ihn und pausiert die Überwachung für diesen Rechner. Bereits funktionierende ZIP-Installationen können unverändert weiterlaufen. Die Browser-Ersteinrichtung auf dem Client und der Docker-Client verwenden weiterhin das ZIP.

### Linux-Client für SSH, sudo und die Diensteliste

Im Projektordner `./install.sh -sources native` aufrufen. **2 Client** wählen und die Kopplungsadresse einfügen. Für den ZIP-Weg die Serveradresse mit Port und danach den vollständigen Pfad zur ungeöffneten ZIP-Datei eingeben, etwa `/home/benutzer/identity-wache-1.zip`. Die Quellenauswahl ist damit erledigt. **1 Eigenes Dienstkonto** wählen und den vorgeschlagenen Ordner bestätigen. Nach erfolgreicher Registrierung den Dienst starten und prüfen.

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now smart-psa-client.service
sudo systemctl status smart-psa-client.service --no-pager
```

In der Zentrale **Systemanmeldungen** aktivieren und unter **Server → Einrichten** den Kontakt kontrollieren. Weitere Hinweise zu [Quellen und Leserechten](#dann-die-clients-verbinden) beachten.

## Installation als Systemdienst

Mit einem **fertigen Programm** für eine neue Installation auf Linux und macOS `sudo ./monitor install` verwenden. Das Skript `./install.sh` übernimmt diesen Schritt bereits. Unter Windows eine administrative PowerShell öffnen und `.\monitor.exe install` aufrufen. Ohne Dienst reicht `./monitor install` oder `.\monitor.exe install` aus einem normalen Benutzerkonto. Für den manuellen Build mit vorhandenem Go vorab `go build -trimpath -o monitor .` bzw. `go build -trimpath -o monitor.exe .` ausführen.

| Rolle | Aufgabe | Plattformen |
| --- | --- | --- |
| **1 Server** | Webverwaltung, Freigaben, Verhaltensanalyse, Alarmregeln, GroupAlarm-Alarm und Messenger | Linux einschließlich Raspberry Pi mit 64-Bit-Linux, Windows, macOS |
| **2 Client** | Ein Dienst liest die freigegebenen Quellen dieses Rechners und meldet sie an die Zentrale | Linux einschließlich Raspberry Pi mit 64-Bit-Linux, Windows |

Wer ohne Client überwachen möchte, richtet nach Schritt 3 den [Direktzugriff per SSH](SSH.md) ein und fährt mit Schritt 5 fort.

## Zuerst den Server einrichten

1. **Server** wählen. Die eigene feste LAN-IP oder einen DNS-Namen eingeben, zum Beispiel `10.40.0.10` oder `zentrale.wache.example:9443`. Der Name muss am Server auf eine eigene Netzwerkadresse zeigen. Clients müssen diese Adresse erreichen können. Genau dieser Name oder diese IP steht im neuen Zertifikat. Ohne Portangabe gilt TCP 9443.
2. **Dienstkonto** und einen neuen Installationsordner wählen. Anschließend den ausgegebenen Startbefehl verwenden. Ohne Dienst im **neuen Ordner** `./monitor start` oder `.\monitor.exe start` ausführen. Die Konfiguration liegt neben dem installierten Programm in `installation.json`. Die Installation kontaktiert keine Clients und startet keine Überwachung.
3. Am Server die [Webverwaltung](http://127.0.0.1:8787/) öffnen. Benutzername ist `admin`. Das zufällig erzeugte Passwort steht im Installationsordner unter `private/admin-password.txt`. Bei einem bereits belegten Port vor der Installation beispielsweise `monitor install -web 8789` aufrufen. Die Webverwaltung ist beim Assistenten nur lokal erreichbar.
4. Unter **Server → Server hinzufügen** den Zielrechner mit passendem Betriebssystem anlegen. **Lokaler Sammler mit Zertifikat (Client)** wählen und die gewünschten Quellen markieren. Unter **Einrichten** die [Kopplung starten](#client-per-nummer-koppeln). Als Alternative unter **Alternativ mit Zertifikat-ZIP einrichten** die Serveradresse ablesen und **Zertifikat erstellen und herunterladen** wählen.
5. [Alarmregeln](Alarmregeln.md) und [GroupAlarm](GroupAlarm.md) auf dem Server konfigurieren. Die beiden HTTPS-Trigger für Alarm und Messenger bleiben bei der Erstinstallation ausgeschaltet. Auf dem Server läuft die adaptive Analyse. Für den [Hybridbetrieb](Ereignis-Transformer.md#hybridbetrieb) vor dem Start die geprüften Dateien `private/model.json` und `private/training.txt` für das Dienstkonto lesbar bereitstellen. Jede Datei funktioniert auch einzeln.

## Dann die Clients verbinden

1. Den Client [per Nummer koppeln](#client-per-nummer-koppeln) oder das persönliche ZIP mit dem privaten Schlüssel geschützt zum Client übertragen. Für die ZIP-Installation **Client** wählen, die Serveradresse aus Schritt 4 und den Pfad zur ungeöffneten ZIP-Datei eingeben. Keine Webadresse, kein Admin-Passwort und keine GroupAlarm-Daten eingeben. Die Zentrale prüft die tatsächliche Zuordnung beim Verbindungsaufbau.
2. **auto** lässt die bisher unterstützten Quellen ohne Webprotokolle zu. Nginx und Apache erfordern eine ausdrückliche Auswahl, etwa `native,nginx` oder `native,docker,apache`. Für die Diensteliste und Systemanmeldungen `native` einschließen. Der Client fragt alle zehn Sekunden ab, welche dieser Quellen die Zentrale freigeschaltet hat. Die Zentrale kann über diesen Weg keine beliebigen Pfade oder Befehle vorgeben.
3. Dienstkonto wählen und den ausgegebenen Startbefehl verwenden. Anschließend die Überwachung in der Zentrale einschalten. Unter **Server → Einrichten** den Kontakt und den Zustand jeder Quelle prüfen. Erkannte Dienste bleiben einzeln schaltbar. Die ZIP-Kopie nach der Einrichtung geschützt entfernen.
4. Für Nginx, Apache, Docker, MQTT, Kubernetes, Keycloak, Anwendungsereignisse und Fail2Ban bzw. IPBan die [festen Lesepfade](Dienste.md#feste-lesepfade) beachten. Ein laufender Dienst allein liefert noch keine Auditereignisse. Fehlt ein Export, muss ihn der jeweilige Betreiber einrichten. Nach einer Dateirotation die Leserechte kontrollieren.

## Dienstkonto und Start

Die interaktive Installation mit Administratorrechten schlägt **1 Eigenes Dienstkonto** vor. **2 Bestehendes Dienstkonto** ist für vorbereitete Lesekonten gedacht. **0 Ohne Dienst** legt nur Programm, Konfiguration und Schlüssel in einem neuen Ordner ab. Das Betriebssystemkonto ist unabhängig vom Webbenutzer `admin`. Ein vorhandenes Konto wird bei der Neuanlage unter Linux oder macOS nicht übernommen.

- **Linux mit systemd** verwendet `/opt/smart-psa-server` oder `/opt/smart-psa-client`. Die Neuanlage über [useradd](https://man7.org/linux/man-pages/man8/useradd.8.html) ergibt ein Systemkonto mit demselben Namen wie der Dienst, ohne Homeverzeichnis und mit `nologin`. Nur der Client mit `native` erhält über seine systemd-Unit Zugriff auf das Systemjournal. Für unterstützte vorhandene Logdateien versucht das Skript beim neuen Konto gezielt [Leserechte per ACL](https://man7.org/linux/man-pages/man1/setfacl.1.html) zu setzen. Für eigene ACLs und nicht von root kontrollierte Verzeichnisse gibt es einen Prüfhinweis. Nach Sichtung der Meldungen `sudo systemctl daemon-reload` und je nach Rolle `sudo systemctl enable --now smart-psa-server.service` oder `sudo systemctl enable --now smart-psa-client.service` ausführen.
- **Docker Engine unter Linux** benötigt für die automatische Vorbereitung `/usr/bin/docker`, den lokalen Socket, systemd, GNU coreutils, util-linux, `acl` und `logrotate`. Bei zugelassener Docker-Quelle und fehlendem Export bereitet die Dienstinstallation einen separaten privilegierten Exportdienst und die Rotation vor. Falls vorbereitet, zusätzlich `sudo systemctl enable --now smart-psa-docker-events.service` ausführen. Das Clientkonto liest nur die Exportdatei. Es erhält keine Docker-Gruppenmitgliedschaft. Bei späterer Docker-Installation im systemweiten Clientordner `sudo /bin/sh ./setup-docker-export.sh smart-psa-client` verwenden und die ausgegebenen Schritte beachten. Vorhandene Exporte bleiben bestehen.
- **Windows mit Windows PowerShell 5.1** verwendet unter `%ProgramFiles%` den Ordner `SmartPSA-server` oder `SmartPSA-client`. Die Windows-Skriptrichtlinie muss das lokale Registrierungsskript erlauben. Die Standardwahl verwendet ein [virtuelles Windows-Dienstkonto](https://learn.microsoft.com/en-us/windows-server/identity/ad-ds/manage/understand-service-accounts) namens `NT SERVICE\SmartPSAServer` bzw. `NT SERVICE\SmartPSACollector`. Nur beim neuen Clientkonto mit `native` richtet der Assistent die Mitgliedschaft in der lokalen Gruppe [Event Log Readers](https://learn.microsoft.com/en-us/windows-server/identity/ad-ds/manage/understand-security-groups#event-log-readers) ein. Auf Domänencontrollern die Rechte manuell vergeben. Für vorhandene Exportdateien erhält das neue Clientkonto Leserechte. Docker erfordert hier einen laufenden Export nach `C:\ProgramData\SmartPSA\docker.jsonl`. Für bestehende Konten `DOMÄNE\Benutzer` im Anmeldedialog wählen und **Anmelden als Dienst** sowie Leserechte vorbereiten. Nach der Registrierung `Start-Service -Name SmartPSAServer` bzw. `Start-Service -Name SmartPSACollector` verwenden. Beim nächsten Systemstart startet der Dienst automatisch.
- **macOS** unterstützt die Serverrolle. Die Dienstinstallation unter `/Library/SmartPSA` verwendet ein lokales Standardkonto. Bei Neuanlage fragt macOS nach dem Passwort für `smartpsaserver` und nach der Freigabe. Die Registrierung erfolgt als LaunchDaemon `de.smart-psa.server`. Zum Start `sudo /bin/launchctl bootstrap system /Library/LaunchDaemons/de.smart-psa.server.plist` ausführen oder den nächsten Systemstart abwarten.

Bei einem Abbruch nach der Kontoanlage können Konto, Dienst oder einzelne Rechte bereits bestehen. Die ausgegebene Meldung prüfen. Der Installer löscht keine vorhandenen Benutzer oder Dienste. Nur ein vertrauenswürdiges Programm in einem administrativ geschützten Verzeichnis für die systemweite Installation verwenden.

## Linux-Clientdienst entfernen

Zuerst die Überwachung dieses Rechners in der Zentrale ausschalten, damit die Wartung keinen Ausfallalarm auslöst. Für den unter `/opt/smart-psa-client` eingerichteten systemd-Dienst im Projektordner ausführen.

```sh
./install.sh --uninstall
```

Nach Bestätigung stoppt und deaktiviert das Skript `smart-psa-client.service`. Die Dienstdatei und der Installationsordner einschließlich Zertifikaten und Lesepositionen werden in ein neues, nur für root zugängliches Verzeichnis unter `/opt/smart-psa-client-backup.*` verschoben. Den ausgegebenen Pfad aufbewahren. Die Sicherung enthält den privaten Schlüssel. Fehlt die Dienstdatei bereits, bleibt ein eventuell vorhandener Installationsordner unverändert. Für die Deinstallation ist kein Go erforderlich.

Das Dienstkonto und bestehende Dateirechte bleiben erhalten. Bei erneuter Einrichtung **2 Bestehendes Dienstkonto** auswählen und den bisherigen Kontonamen angeben, standardmäßig `smart-psa-client`. Ein separater Docker-Exportdienst läuft unabhängig weiter. Bei dauerhafter Außerbetriebnahme auch den Zugang in der Zentrale widerrufen und verbleibende Rechte, Sicherungen und Exporte prüfen.

## Vorgaben für die Installation

Mit `-role` entfallen die Fragen nach Rolle, Adresse und Ordner. Dann ist `-account none` voreingestellt. Für die Dienstregistrierung `-account new` oder `-account existing` angeben. Betriebssystemdialoge können weiterhin erforderlich sein. Beispiele für Linux mit zwei getrennten Rechnern und einer bereits ausgestellten ZIP-Datei auf dem Client folgen.

```sh
sudo ./monitor install -role server -server 10.40.0.10 -account new
sudo ./monitor install -role client -server 10.40.0.10 -zip ./identity-wache-1.zip -sources auto -account new
```

Der Assistent richtet eine **neue** Installation ein. Vorhandene Ordner bleiben unverändert. Bestehende Zentralen weiter mit ihren bisherigen Zertifikaten und Daten starten. Ein bisher nur auf `127.0.0.1:9443` gebundener Server ist für andere Rechner unerreichbar. Für externe Clients müssen Empfangsadresse und Serverzertifikat passen. Vor Änderungen an einer bestehenden Zentrale Zertifikate, Einstellungen und Lernprofile sichern.
