# ArgusWacht

**[Zentrale mit Docker Compose starten](docs/docker.md) · [Android oder iPhone per QR-Code koppeln](mobile/README.md)**

Die Zentrale überwacht Linux- und Windows-Server im Feuerwehrnetz über SSH oder lokale Sammler. Sie lernt lokale Zugriffsmuster, erkennt auffällige Abläufe über mehrere Dienste und kann zusätzlich einen eigenen Ereignis-Transformer nutzen. GroupAlarm erhält Warnungen per Messenger und kritische Ereignisse über den Alarm-Flow. Bestehende Installationen behalten ihre manuellen Freigaben.

**Pilotbetrieb.** Ein Regelverstoß ist ein Anlass zur Prüfung. Aus den Protokollen allein lässt sich weder ein Einbruch noch der Einsatz eines KI-Agenten beweisen. Der Monitor sperrt keine Konten oder Adressen.

**Webserver und Datenschutz.** [Nginx und Apache einrichten](docs/web-monitoring.md) und vor der Inbetriebnahme [Datenwege und Löschfristen für alle Quellen prüfen](docs/datenschutz.md). Beide Webquellen sind einzeln zuschaltbar und bei der automatischen Clientauswahl ausgenommen.

## Mindestanforderungen

Die Zentrale verarbeitet Ereignisse und trainiert das Modell auf der CPU. Sie braucht weder GPU noch Python, Ollama, externe Modellgewichte oder eine Cloud-API. Mit fertiger Binärdatei entfällt die Go-Installation. Für den Build aus dem Quellcode gilt **Go 1.26.0 oder neuer**. Beim ersten Build werden die Go-Module aus `go.mod` benötigt.

| Komponente | Technische Voraussetzungen |
| --- | --- |
| Zentrale | Passendes 64-Bit-Programm für Linux, Windows oder macOS, schreibbares privates Datenverzeichnis, synchronisierte Uhr und ein aktueller Browser mit JavaScript für die Verwaltung |
| Docker-Variante | Linux-Container auf AMD64 oder ARM64, Docker mit BuildKit und Compose, eigenes persistentes Volume, feste private IPv4-Adresse des Hosts. TCP 8788 für HTTPS, 9443 für Sammler und 9643 für die optionale App |
| ArgusWacht App | Android ab API 24 oder iOS ab 15, Kamera, WLAN mit Zugriff auf die Zentrale und erlaubte Mitteilungen. Die iOS-Standardversion benötigt die geöffnete App. [Freigaben für den Hintergrundbetrieb](mobile/README.md#plattformen) beachten. |
| Linux als Ziel | OpenSSH mit Anmeldeereignissen im systemd-Systemjournal, `journalctl` mit JSON-Ausgabe, `--output-fields` und Cursor-Unterstützung, Leserechte für das Systemjournal |
| Windows als Ziel | Windows Server 2016 oder neuer für den lokalen Sammler, `wevtutil.exe`, aktive Anmeldeüberwachung für Erfolg und Fehler sowie Leserechte auf das Sicherheitsprotokoll mit Ereignissen 4624 und 4625 |
| Direktzugriff ohne Sammler | Zusätzlich SSH-Server mit Ed25519-Hostschlüssel und privater Adresse oder einzeln freigegebenem öffentlichem Ziel. Linux unterstützt Schlüssel- oder Passwortanmeldung und benötigt `/usr/bin/journalctl`. Windows verwendet Schlüsselanmeldung. Für Windows Server ab 2019 ist die integrierte [OpenSSH-Serverfunktion](https://learn.microsoft.com/en-us/windows-server/administration/openssh/openssh_install_firstuse) mit Standard-Shell `cmd.exe` vorgesehen. |
| Nginx und Apache | Für jede ausgewählte Quelle lesbare `access.log` und `error.log` an den [festen Lesepfaden](#feste-lesepfade). Common oder Combined mit numerischer Quelladresse. Für Ausfallmeldungen über den Dienststatus die Systemdienste abfragen lassen. |
| Weitere Quellen | Für Fail2Ban und IPBan die jeweilige lesbare Logdatei. Für Keycloak, Docker Events, Kubernetes-Audit und Anwendungen einen vertrauenswürdigen JSON-Zeilenstrom. Für MQTT ein lesbares Mosquitto-Protokoll oder Broker-Auditdaten. Die [festen Lesepfade](#feste-lesepfade) lassen sich über SSH oder einen lokalen Sammler auswerten. Eigene JSON-Anwendungen und alternative Broker-Auditströme benötigen einen lokalen Sammler. |
| GroupAlarm (optional) | Berechtigung zum Einrichten von Flows, separater HTTP-Trigger je Versandweg und die passenden Empfänger bzw. ein Chatraum. Ohne Versand läuft die Auswertung vollständig lokal. |

Bei einem Build mit Go 1.26 gelten für die Go-Laufzeit mindestens macOS 12, Windows Server 2016 beziehungsweise Linux-Kernel 3.2. Diese [Plattformgrenzen von Go](https://go.dev/wiki/MinimumRequirements) sagen nichts über die vorhandenen Logquellen oder die Sicherheitswartung des Betriebssystems aus. Für den Betrieb eine vom Hersteller gepflegte Version einsetzen.

### Hardware und Speicherbedarf

Als **Startgröße für einen kleinen Pilotbetrieb** sind zusätzlich zum Betriebssystem folgende freie Ressourcen vorgesehen. Eine belastbare Untergrenze bei vielen Servern oder hoher Ereignisrate wurde noch nicht gemessen.

| Rolle | CPU | Freier Arbeitsspeicher | Freier Speicherplatz |
| --- | --- | --- | --- |
| Zentrale mit Beispielmodell | 1 vCPU | 512 MiB | 1 GiB für Programm und ersten Zustand, zusätzlich Platz für die Ereignishistorie |
| Lokaler Sammler | 1 geteilter CPU-Kern | 128 MiB je laufender Quelle | 50 MiB für Programm, Zertifikate und Lesepositionen, zuzüglich Quellprotokolle |
| Ziel mit Direktzugriff | Bereits vorhandener SSH-Dienst und Systemwerkzeuge | Kein zusätzlicher Monitor-Prozess auf dem Ziel | Platz für den öffentlichen Schlüssel und die Systemprotokolle |

Der macOS-Build für Apple Silicon belegt mit eingebettetem SQLite rund 19 MiB, das [Beispielmodell](examples/transformer/model.json) rund 181 KiB. Für den Dauerbetrieb zusätzlichen Platz für die Ereignisdatenbank, Logrotation, Sicherungen und Versandbelege einplanen. Den tatsächlichen Zuwachs im Pilotbetrieb messen und die [Aufbewahrungsfristen](#aufbewahrung-der-sicherheitsvorfälle) darauf abstimmen.

### Erforderliche Verbindungen

| Richtung | Standardport | Verwendung |
| --- | --- | --- |
| Browser → Zentrale | TCP 8787 | Lokal auf 127.0.0.1, im LAN nur mit `-web-ip` und HTTPS |
| Sammler → Zentrale | TCP 9443 | Gegenseitige Zertifikatsprüfung mit TLS 1.3, nur bei lokaler Sammlung |
| Zentrale → Zielserver | TCP 22, konfigurierbar | Nur für per SSH abgefragte Rechner |
| Zentrale → Kontoverzeichnis | TCP 636 oder 443 | Optional für LDAPS oder Keycloak über HTTPS |
| Zentrale → app.groupalarm.com | TCP 443 | HTTPS-POST bei aktivem Alarm- oder Messenger-Versand, alternativ das explizit freigegebene Relay |

Nur die für den gewählten Betrieb benötigten Verbindungen freigeben. DNS-Namen müssen von der Zentrale aus auflösbar sein. Jeder Zielserver wird einzeln eingerichtet.

## Installation als Server oder Client

Für eine neue Installation auf jedem Rechner das passende Programm starten. Für den Systemdienst auf Linux und macOS `sudo ./monitor install` verwenden. Unter Windows eine administrative PowerShell öffnen und `.\monitor.exe install` aufrufen. Ohne Dienst reicht `./monitor install` oder `.\monitor.exe install` aus einem normalen Benutzerkonto. Wer aus dem Quellcode baut, erstellt das Programm vorab mit `go build -trimpath -o monitor .` bzw. `go build -trimpath -o monitor.exe .`.

| Rolle | Aufgabe | Plattformen |
| --- | --- | --- |
| **1 Server** | Webverwaltung, Freigaben, Verhaltensanalyse, Alarmregeln, GroupAlarm-Alarm und Messenger | Linux einschließlich Raspberry Pi mit 64-Bit-Linux, Windows, macOS |
| **2 Client** | Ein Dienst liest die freigegebenen Quellen dieses Rechners und meldet sie an die Zentrale | Linux einschließlich Raspberry Pi mit 64-Bit-Linux, Windows |

### Zuerst den Server einrichten

1. **Server** wählen. Die eigene feste LAN-IP oder einen DNS-Namen eingeben, zum Beispiel `10.40.0.10` oder `zentrale.wache.example:9443`. Der Name muss am Server auf eine eigene Netzwerkadresse zeigen. Clients müssen diese Adresse erreichen können. Genau dieser Name oder diese IP steht im neuen Zertifikat. Ohne Portangabe gilt TCP 9443.
2. **Dienstkonto** und einen neuen Installationsordner wählen. Anschließend den ausgegebenen Startbefehl verwenden. Ohne Dienst im **neuen Ordner** `./monitor start` oder `.\monitor.exe start` ausführen. Die Konfiguration liegt neben dem installierten Programm in `installation.json`. Die Installation kontaktiert keine Clients und startet keine Überwachung.
3. Am Server die [Webverwaltung](http://127.0.0.1:8787/) öffnen. Benutzername ist `admin`. Das zufällig erzeugte Passwort steht im Installationsordner unter `private/admin-password.txt`. Bei einem bereits belegten Port vor der Installation beispielsweise `monitor install -web 8789` aufrufen. Die Webverwaltung ist beim Assistenten nur lokal erreichbar.
4. Unter **Server → Server hinzufügen** den Zielrechner mit passendem Betriebssystem anlegen. **Lokaler Sammler mit Zertifikat (Client)** wählen und die gewünschten Quellen markieren. Unter **Einrichten** die Serveradresse ablesen und **Zertifikat erstellen und herunterladen** wählen. Das ZIP enthält den privaten Schlüssel für genau diesen Rechner.
5. [Alarmregeln](#alarmregeln) und [GroupAlarm](#groupalarm-einrichten) auf dem Server konfigurieren. Die beiden HTTPS-Trigger für Alarm und Messenger bleiben bei der Erstinstallation ausgeschaltet. Auf dem Server läuft die adaptive Analyse. Für den [Hybridbetrieb](#hybridbetrieb) vor dem Start die geprüften Dateien `private/model.json` und `private/training.txt` für das Dienstkonto lesbar bereitstellen. Jede Datei funktioniert auch einzeln.

### Dann die Clients verbinden

1. Programm und das persönliche ZIP geschützt zum Client übertragen. **Client** wählen, die Serveradresse aus Schritt 4 und den Pfad zur ungeöffneten ZIP-Datei eingeben. Keine Webadresse, kein Admin-Passwort und keine GroupAlarm-Daten eingeben. Die Zentrale prüft die tatsächliche Zuordnung beim Verbindungsaufbau.
2. **auto** lässt die bisher unterstützten Quellen ohne Webprotokolle zu. Nginx und Apache erfordern eine ausdrückliche Auswahl, etwa `native,nginx` oder `native,docker,apache`. Für die Diensteliste und Systemanmeldungen `native` einschließen. Der Client fragt alle zehn Sekunden ab, welche dieser Quellen die Zentrale freigeschaltet hat. Die Zentrale kann über diesen Weg keine beliebigen Pfade oder Befehle vorgeben.
3. Dienstkonto wählen und den ausgegebenen Startbefehl verwenden. Anschließend die Überwachung in der Zentrale einschalten. Unter **Server → Einrichten** den Kontakt und den Zustand jeder Quelle prüfen. Erkannte Dienste bleiben einzeln schaltbar. Die ZIP-Kopie nach der Einrichtung geschützt entfernen.
4. Für Nginx, Apache, Docker, MQTT, Kubernetes, Keycloak, Anwendungsereignisse und Fail2Ban bzw. IPBan die [festen Lesepfade](#feste-lesepfade) beachten. Ein laufender Dienst allein liefert noch keine Auditereignisse. Fehlt ein Export, muss ihn der jeweilige Betreiber einrichten. Nach einer Dateirotation die Leserechte kontrollieren.

### Dienstkonto und Start

Die interaktive Installation mit Administratorrechten schlägt **1 Eigenes Dienstkonto** vor. **2 Bestehendes Dienstkonto** ist für vorbereitete Lesekonten gedacht. **0 Ohne Dienst** legt nur Programm, Konfiguration und Schlüssel in einem neuen Ordner ab. Das Betriebssystemkonto ist unabhängig vom Webbenutzer `admin`. Ein vorhandenes Konto wird bei der Neuanlage unter Linux oder macOS nicht übernommen.

- **Linux mit systemd** verwendet `/opt/smart-psa-server` oder `/opt/smart-psa-client`. Die Neuanlage über [useradd](https://man7.org/linux/man-pages/man8/useradd.8.html) ergibt ein Systemkonto mit demselben Namen wie der Dienst, ohne Homeverzeichnis und mit `nologin`. Nur der Client mit `native` erhält über seine systemd-Unit Zugriff auf das Systemjournal. Für unterstützte vorhandene Logdateien versucht das Skript beim neuen Konto gezielt [Leserechte per ACL](https://man7.org/linux/man-pages/man1/setfacl.1.html) zu setzen. Für eigene ACLs und nicht von root kontrollierte Verzeichnisse gibt es einen Prüfhinweis. Nach Sichtung der Meldungen `sudo systemctl daemon-reload` und je nach Rolle `sudo systemctl enable --now smart-psa-server.service` oder `sudo systemctl enable --now smart-psa-client.service` ausführen.
- **Docker Engine unter Linux** benötigt für die automatische Vorbereitung `/usr/bin/docker`, den lokalen Socket, systemd, GNU coreutils, util-linux, `acl` und `logrotate`. Bei zugelassener Docker-Quelle und fehlendem Export bereitet die Dienstinstallation einen separaten privilegierten Exportdienst und die Rotation vor. Falls vorbereitet, zusätzlich `sudo systemctl enable --now smart-psa-docker-events.service` ausführen. Das Clientkonto liest nur die Exportdatei. Es erhält keine Docker-Gruppenmitgliedschaft. Bei späterer Docker-Installation im systemweiten Clientordner `sudo /bin/sh ./setup-docker-export.sh smart-psa-client` verwenden und die ausgegebenen Schritte beachten. Vorhandene Exporte bleiben bestehen.
- **Windows mit Windows PowerShell 5.1** verwendet unter `%ProgramFiles%` den Ordner `SmartPSA-server` oder `SmartPSA-client`. Die Windows-Skriptrichtlinie muss das lokale Registrierungsskript erlauben. Die Standardwahl verwendet ein [virtuelles Windows-Dienstkonto](https://learn.microsoft.com/en-us/windows-server/identity/ad-ds/manage/understand-service-accounts) namens `NT SERVICE\SmartPSAServer` bzw. `NT SERVICE\SmartPSACollector`. Nur beim neuen Clientkonto mit `native` richtet der Assistent die Mitgliedschaft in der lokalen Gruppe [Event Log Readers](https://learn.microsoft.com/en-us/windows-server/identity/ad-ds/manage/understand-security-groups#event-log-readers) ein. Auf Domänencontrollern die Rechte manuell vergeben. Für vorhandene Exportdateien erhält das neue Clientkonto Leserechte. Docker erfordert hier einen laufenden Export nach `C:\ProgramData\SmartPSA\docker.jsonl`. Für bestehende Konten `DOMÄNE\Benutzer` im Anmeldedialog wählen und **Anmelden als Dienst** sowie Leserechte vorbereiten. Nach der Registrierung `Start-Service -Name SmartPSAServer` bzw. `Start-Service -Name SmartPSACollector` verwenden. Beim nächsten Systemstart startet der Dienst automatisch.
- **macOS** unterstützt die Serverrolle. Die Dienstinstallation unter `/Library/SmartPSA` verwendet ein lokales Standardkonto. Bei Neuanlage fragt macOS nach dem Passwort für `smartpsaserver` und nach der Freigabe. Die Registrierung erfolgt als LaunchDaemon `de.smart-psa.server`. Zum Start `sudo /bin/launchctl bootstrap system /Library/LaunchDaemons/de.smart-psa.server.plist` ausführen oder den nächsten Systemstart abwarten.

Bei einem Abbruch nach der Kontoanlage können Konto, Dienst oder einzelne Rechte bereits bestehen. Die ausgegebene Meldung prüfen. Der Installer löscht keine vorhandenen Benutzer oder Dienste. Nur ein vertrauenswürdiges Programm in einem administrativ geschützten Verzeichnis für die systemweite Installation verwenden.

### Vorgaben für die Installation

Mit `-role` entfallen die Fragen nach Rolle, Adresse und Ordner. Dann ist `-account none` voreingestellt. Für die Dienstregistrierung `-account new` oder `-account existing` angeben. Betriebssystemdialoge können weiterhin erforderlich sein. Beispiele für Linux mit zwei getrennten Rechnern und einer bereits ausgestellten ZIP-Datei auf dem Client folgen.

```sh
sudo ./monitor install -role server -server 10.40.0.10 -account new
sudo ./monitor install -role client -server 10.40.0.10 -zip ./identity-wache-1.zip -sources auto -account new
```

Der Assistent richtet eine **neue** Installation ein. Vorhandene Ordner bleiben unverändert. Bestehende Zentralen weiter mit ihren bisherigen Zertifikaten und Daten starten. Ein bisher nur auf `127.0.0.1:9443` gebundener Server ist für andere Rechner unerreichbar. Für externe Clients müssen Empfangsadresse und Serverzertifikat passen. Vor Änderungen an einer bestehenden Zentrale Zertifikate, Einstellungen und Lernprofile sichern.

## Demo auf dem eigenen Rechner

Im Projektverzeichnis ausführen und die [lokale Weboberfläche](http://127.0.0.1:8787/) öffnen.

```sh
go run . demo -web 8787
```

In der Demo meldet sich `wartung` erfolgreich per SSH von außerhalb des erlaubten Netzes an. Im Ereignisprotokoll stehen die Alarmvorschau und die unterdrückte Wiederholung. In der Webdemo zeigt `wache-demo` unter [Lernen](http://127.0.0.1:8787/#learning) drei Profile. Unter **Ereignisse** lassen sich eine MQTT-Warnung, eine Serie von Fehlanmeldungen und eine kritische Folge aus Fehlanmeldungen, Erfolg und Rollenzuweisung prüfen.

Die Demo benötigt kein Passwort. Sie baut keine SSH-Verbindungen auf und versendet weder Alarme noch Messenger-Nachrichten. Nur Beispiel-URLs eintragen. Änderungen bleiben im Arbeitsspeicher der Demo. Ohne `-web` endet sie nach der Konsolenausgabe. Für echte Verbindungstests die Zentrale mit `serve` starten. Bei Verwendung desselben Webports vorher die Demo mit Strg+C beenden.

## Server über die Weboberfläche einrichten

Für die manuelle Einrichtung einer neuen Zentrale ohne Installationsassistent und ohne statische Serverliste die folgenden Befehle in Bash oder Zsh verwenden. Im Beispiel ist `10.40.0.10` die **LAN-Adresse der Zentrale**. Diese Adresse durch die eigene ersetzen. Das leere Argument bei `-config` wählt ausschließlich die Serververwaltung im Web. `init` nur einmal ausführen.

```sh
go build -trimpath -o bin/monitor .
./bin/monitor init -config "" -server 10.40.0.10
read -rs MONITOR_ADMIN_PASSWORD
export MONITOR_ADMIN_PASSWORD
./bin/monitor serve -config "" -listen 10.40.0.10:9443 -web 8787
```

Ein zufälliges Passwort mit mindestens 16 Zeichen eingeben. Als `admin` auf der [Serverseite](http://127.0.0.1:8787/#network) anmelden. Wer ausschließlich SSH-Ziele nutzt, kann `-listen` weglassen. Für die zusätzliche Modellbewertung die [Startoptionen für den Hybridbetrieb](#hybridbetrieb) wählen. Der erste Start ist im Vorschaumodus.

1. **Server → Server hinzufügen** öffnen. Alias und Betriebssystem wählen. Den Alias dauerhaft eindeutig halten, weil er auch zur Zuordnung von Ereignissen und Belegen dient.
2. **Direktzugriff über SSH** oder **Lokaler Sammler mit Zertifikat** auswählen. Pro Alias ist eine Methode aktiv. Ein Wechsel erfolgt unter **Einrichten → Server bearbeiten**. Für Linux steht auch [Benutzername und Passwort](#linux-mit-benutzername-und-passwort) zur Wahl.
3. Unter **Zugriffe bewerten** ist bei neuen Servern **Lokale Verhaltensanalyse** ausgewählt. Die Liste der Freigaben darf leer bleiben. Bei Bedarf Empfindlichkeit und Kennzeichnung als kritisches System einstellen. Für bestehende Server lässt sich das Prüfverfahren einzeln ändern.
4. Speichern und den Zugang wie unten beschrieben einrichten. Neue oder geänderte Server starten ausgeschaltet. Erst danach die Überwachung einschalten und in **Übersicht** die einzelnen Dienste auswählen. Erreichbarkeit und erste Ereignisse kontrollieren, bevor ein Versandweg aktiviert wird.

Die Webeinträge stehen in `state/settings.json`. Ein vorhandenes `policy.json` kann parallel über `-config policy.json` geladen werden. Diese Rechner werden im Web als dateiverwaltet angezeigt und in der Datei bearbeitet. Die Zugänge der beiden Varianten bleiben getrennt.

## Lokale Verhaltensanalyse

**Im Normalfall genügen Server und Datenquellen.** Für SSH braucht die Zentrale ein Lesekonto, für einen Sammler ein Zertifikat. Die Beschäftigten der Feuerwehr müssen nicht einzeln erfasst werden. Unter [Lernen](http://127.0.0.1:8787/#learning) stehen der Fortschritt je Server, die geladenen Analysequellen und die lokalen Profile. Die Gründe für eine konkrete Bewertung stehen unter **Ereignisse** und im Verlauf unter **Sicherheitsvorfälle**.

### Was die Zentrale lernt

Die 30 Tage beginnen mit dem ersten gültigen Ereignis eines eingeschalteten Servers. Maßgeblich ist die Uhr der Zentrale. Auch während der Lernphase gelten die Regeln für kritische Ereignisfolgen und Hinweise. Eine Pause der Überwachung stoppt die Datenerfassung. Die Kalendertage laufen weiter.

- Erfolgreiche Vorgänge mit geringem Risiko bilden Vorschläge. Jeder Vorschlag beschreibt einen Server, einen Dienst, Konto, Aktion, Bereich, Quellnetz, ein sechsstündiges UTC-Zeitfenster und gegebenenfalls Gerät oder MQTT-Client. Die Zentrale gruppiert IPv4-Adressen nach /24 und IPv6-Adressen nach /64. Ein Netz ist ein Vergleichsmerkmal. Für eine ausdrückliche Freigabe gilt immer das dort eingetragene Netz.
- Fehlversuche, Sperren, unbestätigte MQTT-Publishes, Warnungen und Alarme fließen nicht in die Profile ein. Dasselbe gilt für Ereignisse, die beim Eingang mehr als 24 Stunden alt oder über fünf Minuten in der Zukunft sind. Ereignisfolgen und Freigaben werden weiterhin geprüft.
- Nach 30 Tagen dienen wiederkehrende Muster mit Beobachtungen an mindestens drei verschiedenen UTC-Tagen automatisch als Vergleich. Der Monitor gewichtet die Zahl der Beobachtungstage je Muster bis maximal 30. Er vergleicht Quellnetz, Zeitfenster, Gerät oder Client sowie Aktion mit Bereich. Ein Merkmal unter fünf Prozent des Vergleichsgewichts gilt als ungewohnt. Die [Bewertung im Go-Code](internal/behavior/risk.go) zeigt die einzelnen Schwellen.
- Unter **Lernen** lassen sich Vorschläge nach Server und Suchbegriff filtern und gesammelt bestätigen oder verwerfen. Bestätigte Profile haben für das jeweilige Konto und den Dienst sofort Vorrang. Die Bestätigung erteilt keine Berechtigung. Verworfene Muster können erneut erscheinen. Die Gewichte des optionalen [Transformers](#eigener-ereignis-transformer) bleiben unverändert.

### Alarmregeln

Unter [Alarmregeln](http://127.0.0.1:8787/#rules) sind die vordefinierten Regeln nach Themen gruppiert. Für jede Regel einen Versandweg auswählen und **Regeln speichern**. Die Änderungen gelten für künftige Ereignisse auf allen Servern. **Vorgabe** stellt die ursprüngliche Auswahl und gegebenenfalls die Schwelle der jeweiligen Regel wieder her. Auch diese Änderung speichern.

- **Nur lokal** hält das Ereignis im Protokoll fest.
- **Messenger** und **Alarm** wählen den jeweiligen HTTP-Flow.
- **Alarm + Messenger** führt beide Wege mit derselben Vorgangs-ID und getrennten Belegen aus. Für jeden ausgeschalteten Kanal zeigt die Zentrale nur eine Vorschau.
- Die Risikobewertung bleibt vom Versandweg unabhängig. Bei mehreren Befunden zu einem Ereignis bestimmt die Hauptregel den Versand. Die Details zeigen die Regel, weitere Gründe und den gewählten Weg.

Die folgenden Beispiele gelten bei unveränderten Vorgaben.

| Risiko | Beispiel | Versand bei aktiviertem Flow |
| --- | --- | --- |
| Gering | Einzelner Wechsel des Quellnetzes ohne weitere Auffälligkeit | Nur lokales Protokoll |
| Mittel | Drei fehlgeschlagene Anmeldungen innerhalb von zehn Minuten, auch ohne anschließenden Erfolg | Messenger |
| Mittel oder hoch | Neues Gerät zu ungewohnter Zeit, unbekanntes MQTT-Abo mit Platzhalter, deaktiviert gemeldetes Konto oder Erfolg nach drei Fehlanmeldungen | Messenger |
| Kritisch | Zehn Fehlanmeldungen innerhalb von zehn Minuten auf demselben Konto von derselben IP | IT-Alarm wegen Brute-Force-Verdachts |
| Kritisch | Erfolgreiche Anmeldung innerhalb von zehn Minuten nach dem Brute-Force-Verdacht | Zweiter IT-Alarm wegen möglicher Kontoübernahme |
| Hoch | Drei fehlgeschlagene sudo-Passworteingaben nach einer SSH-Anmeldung unter Linux | Messenger |
| Kritisch | Drei Fehlanmeldungen, erfolgreiche Anmeldung und anschließend eine privilegierte Aktion wie eine Rollenzuweisung | IT-Alarm |
| Kritisch | Dieselbe verknüpfte Identität greift erfolgreich auf zwei weitere Server und anschließend auf Kubernetes-Secrets zu | IT-Alarm |

Bei Fehlanmeldungen zählt die Zentrale getrennt nach Server, Dienst, Bereich, Konto, Quell-IP und gegebenenfalls Client-ID. Die Schwellen für den ersten Hinweis und den Brute-Force-Verdacht lassen sich ändern. Die erste muss unter der zweiten liegen. Für einen Brute-Force-Alarm müssen Konto und IP vorliegen. Jede Stufe wird pro Serie für zehn Minuten zusammengefasst. Ein Erfolg beendet die Serie. Die anschließende Erfolgsmeldung wird auch dann ausgelöst, wenn die ersten Fehlversuche gerade aus dem Zeitfenster gefallen sind. Beide Stufen laufen unabhängig von der allgemeinen Versandsperrzeit, auch in der Lernphase und bei manuellen Freigaben. Der Zähler umfasst bis zu 4.096 Ereignisse pro Server im Arbeitsspeicher. Nach einem Neustart stellt die Zentrale die jüngsten Versuche für weiterhin aktive Quellen desselben Servers wieder her.

Für die Erkennung einer Rechteerweiterung nach einem Login und den Zugriff auf Kubernetes-Secrets gilt ein Zeitfenster von zehn Minuten. Die erste Folge verlangt dieselbe Identität und übereinstimmende Quelladresse, fehlende Adressen passen nur zu ebenfalls fehlenden. Für die zweite reichen gleiche Kontonamen oder eine gemeinsame IP nicht aus. Eine gemeinsame IP kann eine Messenger-Prüfung auslösen. Die Zentrale hält bis zu 8.192 Vorgänge für diese Korrelation im Arbeitsspeicher. Beim Neustart rekonstruiert sie die letzten zehn Minuten aus dem Archiv. Geänderte Kontozuordnungen schließen die betroffenen alten Verknüpfungen von der weiteren Auswertung aus.

Die **Empfindlichkeit** beeinflusst, welche Kombinationen ungewohnter Merkmale eine Warnung auslösen. Bei **Kritisches System** genügt eine geringere Abweichung. Weitere Auffälligkeiten werden auch bei bekannten Konten und bestätigten Profilen geprüft. Ein einzelner Modellwert löst keinen kritischen Alarm aus.

### Serverausfälle und gestoppte Dienste

Unter **Alarmregeln** gibt es drei Gruppen für Ausfälle. Jede Gruppe hat eigene Zeiten und Versandwege. Diese Einstellungen gelten für alle überwachten Server. Für den echten Versand unter **GroupAlarm** beide HTTP-Flows einrichten und einschalten.

| Gruppe | Erste Meldung im Messenger | Alarm in GroupAlarm |
| --- | --- | --- |
| Ausfälle · Server | 90 Sekunden ohne bestätigten Kontakt | Nach weiteren 5 Minuten ohne Kontakt |
| Ausfälle · Dienste | Sobald ein zuvor laufender Dienst in der Diensteliste fehlt | Nach weiteren 5 Minuten, sobald eine aktuelle Abfrage den Ausfall bestätigt |
| Ausfälle · Webserver | Wie bei Diensten, für die aktivierten Quellen Nginx und Apache | Nach weiteren 5 Minuten mit Bestätigung |

Die erste Frist ist für Server von 60 bis 3.600 Sekunden einstellbar, für Dienste von 0 bis 3.600 Sekunden. Die zweite Frist läuft ab der ersten Meldestufe und beträgt 1 bis 1.440 Minuten. Für jede Stufe und für die Rückkehr stehen **Nur lokal**, **Messenger**, **Alarm** und beide Wege zur Wahl. Die Rückkehr wird standardmäßig nur lokal vermerkt. Eine bestätigte Rückkehr vor der zweiten Stufe beendet die Eskalation. Jede Stufe wird pro durchgehendem Ausfall einmal erfasst. Bereits gespeicherte Einstellungen für Webserver bleiben erhalten.

**Serverkontakt.** Die Zentrale wertet bestätigte Antworten über SSH oder Meldungen des angemeldeten Clients aus. Beim Einschalten und nach einem Neustart hat der Server zunächst die eingestellte Kontaktfrist. Ein Verbindungsabbruch kann auch am Netzwerk oder an einem gestoppten Client liegen. Solange der Kontakt fehlt, erzeugt die Zentrale keine zusätzlichen Alarme für einzelne Dienste. Ein Lesefehler allein bedeutet keinen Serverausfall.

**Dienststatus.** Die Zentrale prüft die [laufenden Systemdienste](#laufende-systemdienste) etwa einmal pro Minute. Erst eine erfolgreiche Abfrage mit laufendem Dienst aktiviert die Ausfallerkennung für diesen Dienst. Die Bestätigung für die zweite Stufe muss aus einer erfolgreichen Abfrage ab dem Fristende stammen. Der Alarm kann sich daher bis zur nächsten Abfrage verzögern. Fehlerhafte oder veraltete Listen belegen weder Ausfall noch Rückkehr.

Unter **Übersicht** den Server aufklappen, um die laufenden Ausfälle und den frühesten Zeitpunkt der nächsten Meldung zu sehen. Den tatsächlichen Versandstatus zeigt **Sicherheitsvorfälle**. Die Zentrale speichert den Zustand und die erreichte Stufe im lokalen Vorfallsarchiv. Ein Neustart wiederholt bereits erfasste Stufen nicht. Das Abschalten der Überwachung beendet die zugehörigen Fristen ohne Rückkehrmeldung.

### Ausfall und Rückkehr einer Quelle

Unter **Alarmregeln → Selbstüberwachung** lassen sich „Überwachungsquelle ausgefallen“ und „Überwachungsquelle wieder erreichbar“ getrennt einstellen. Beide Regeln sind anfangs nur lokal aktiv. Für eine Benachrichtigung den gewünschten Meldeweg wählen und unter **GroupAlarm** den zugehörigen Versand einschalten.

Die Zentrale prüft jede eingeschaltete Quelle einzeln. Meldet ein Sammler einen Lesefehler, erkennt die Zentrale den Ausfall beim Statuswechsel zu `error`. Nach 90 Sekunden ohne Kontakt gilt eine Quelle als `missing`, wenn sie seit der Aktivierung noch nie erreichbar war, sonst als `offline`. Der reguläre Prüftakt beträgt 15 Sekunden. Bei SSH zählt eine erfolgreiche Protokollabfrage als Kontakt.

Je durchgehendem Ausfall entsteht eine Meldung. Wechselt der Status beispielsweise von `error` zu `offline`, bleibt es bei der ersten Meldung. Erst der nächste erfolgreiche Kontakt nach einem Ausfall löst die Rückkehrregel aus. Ausschalten und der erste reguläre Kontakt nach dem Einschalten bleiben ohne Benachrichtigung.

Die Selbstüberwachung der einzelnen Protokollquellen beginnt nach einem Neustart erneut. Bei einem andauernden Lesefehler kann daher eine neue Quellenmeldung entstehen. Ein erfolgreicher Kontakt belegt die Erreichbarkeit des Lesers. Ob ein vorgeschalteter Export weiterhin alle Ereignisse liefert, muss der Betreiber gesondert prüfen. Den Ausfall der Zentrale selbst kann nur eine unabhängige Überwachung melden.

### Sicherheitsvorfälle und Versandstatus

**Ereignisse** zeigt bis zu 300 Protokollmeldungen aus der letzten Stunde. Unter **Sicherheitsvorfälle** findest du die gespeicherten Entscheidungen der Zentrale. Die erste Ansicht enthält Warnungen und kritische Vorfälle. Wähle **Alle Ereignisse** für einzelne Fehlversuche, normale Anmeldungen und die Rückkehr einer ausgefallenen Quelle. Server und Konto müssen genau zum gespeicherten Eintrag passen. Zeiten werden im Browser in Ortszeit angezeigt. Die Liste ist nach Eingang sortiert und zeigt 50 Einträge je Seite.

Öffne einen Eintrag, um Regel, Begründung, Versand und die zehn Minuten davor und danach zu prüfen. Bei einer bestätigten gemeinsamen Kennung umfasst der Verlauf auch andere Server und Konten. Maßgeblich ist die Zuordnung zum Zeitpunkt des Ereignisses. Ohne Verknüpfung gilt die Auswahl für denselben Server und, soweit vorhanden, denselben Kontonamen. Über **Zeitraum in der Liste öffnen** erreichst du alle Treffer.

| Anzeige je Meldeweg | Bedeutung |
| --- | --- |
| Vorschau | Die Regel hat diesen Kanal ausgewählt. Der Versand war ausgeschaltet. |
| Angenommen | Der HTTP-Endpunkt hat mit 2xx geantwortet. Ausführung des Flows und Zustellung in GroupAlarm separat prüfen. |
| Ungeklärt | Der Versand ist noch offen oder die Bestätigung fehlt. Mit der Vorgangs-ID den Flow-Verlauf und den lokalen Beleg prüfen. |

Der Zähler für offene Vorgänge zählt jeden Eintrag einmal, auch wenn beide Kanäle offen sind. Bei einem Fehler im Verbindungsaufbau versucht die Zentrale den Aufbau einmal nach 250 Millisekunden erneut, innerhalb des gemeinsamen Zeitlimits von sechs Sekunden. Bei unklarer Übertragung, ausbleibender Antwort oder einem HTTP-Fehler erfolgt keine automatische Wiederholung.

Die Zentrale gleicht Belege in `state/alerts` beim Start und täglich ab. Sie übernimmt auch offene Belege früherer Versionen. Bei bestätigter HTTP-Annahme kann die Administration den zugehörigen Beleg von `.pending.json` in `.accepted.json` umbenennen. Zuerst den Kanal und die Vorgangs-ID abgleichen. Einen Beleg niemals als angenommen markieren, solange die Annahme ungeklärt ist. Allein durch den Neustart wird kein alter Versand ausgelöst.

### Risikowert und manuelle Bewertung

Unter **Sicherheitsvorfälle** stehen Quell-IP, Risikostufe und Punkte direkt beim Eintrag. Der Wert von 0 bis 100 hilft beim Sortieren nach Dringlichkeit. Er sagt nichts darüber aus, mit welcher Wahrscheinlichkeit ein Angriff vorliegt. Für die Benachrichtigung zählt weiterhin die auslösende [Alarmregel](#alarmregeln).

- Die Regelentscheidung setzt den Grundwert auf 0, 30, 60 oder 80 Punkte für geringes, mittleres, hohes oder kritisches Risiko.
- Fehlanmeldungen und fehlgeschlagene sudo-Versuche im jeweiligen Regelkontext zählen je einen weiteren Punkt, bis zu zehn je Serie. Ein Erfolg nach Brute-Force-Verdacht zählt fünf weitere Punkte.
- Jedes Modell, das die aktuelle Aktion als selten einstuft, trägt fünf Punkte bei. Die Summe bleibt innerhalb der von den Regeln festgelegten Stufe. Die Obergrenzen liegen bei 29, 59, 79 und 100 Punkten. Die Detailansicht zeigt die angerechneten Beiträge.
- Frühere Einträge behalten ihre ursprüngliche Bewertung. Die Zentrale berechnet für sie keine nachträglichen Modellwerte.

Öffne einen Vorgang, wähle unter **Manuelle Bewertung** ein Urteil und klicke auf **Bewertung speichern**. Zur Auswahl stehen **Berechtigter Zugriff**, **Bestätigter Sicherheitsvorfall**, **Fehlalarm**, **Geplante Wartung** und **Ungeklärt**. **Unbewertet** bezeichnet einen Eintrag ohne Rückmeldung. Für eine Prüfung aller Einträge nach ihrem Urteil die Auswahl auf **Alle Ereignisse** stellen und nach **Bewertung** filtern.

Die Zentrale speichert das letzte Urteil mit Zeit und Versionsnummer in derselben lokalen Datenbank. Wenn zwei Personen gleichzeitig entscheiden, muss die zweite Person den neueren Stand prüfen und die Änderung bestätigen. Das Urteil erteilt keine Freigabe und ändert weder Lernprofile noch Modellgewichte, bestehende Alarme oder den künftigen Versand. Es wird zusammen mit dem Ereignis gelöscht. Die Zähler beziehen sich auf alle gespeicherten Einträge, einschließlich Wiederholungen.

**Modellvergleich** zeigt, wie häufig jedes Modell die letzte Aktion eines bewerteten Vorgangs ungewöhnlich fand. Berücksichtigt werden die bis zu 1.000 zuletzt bearbeiteten Bewertungen und daraus nur die beim Eingang im Hybridmodus analysierten Ereignisse. Einzelmodelle ohne ausreichenden Kontext werden für die jeweilige Auswertung ausgelassen. Die gespeicherten Urteile können aus verschiedenen Modellversionen stammen. Die Stichprobe ist von der Auswahl durch die Administration abhängig. Sie erlaubt keine Aussage zur allgemeinen Erkennungsrate. Die Detailansicht hilft, Beispiele für eine getrennte lokale Prüfung auszuwählen.

### Aufbewahrung der Sicherheitsvorfälle

Bei `serve` und auf einem installierten Server entsteht im lokalen Datenverzeichnis `state/incidents.sqlite`. Sammler und Demo benötigen keine Ereignisdatenbank. Der Verlauf beginnt mit der aktualisierten Version. Ereignisse aus einem früheren Arbeitsspeicher lassen sich nachträglich nicht einlesen.

Die Datenbank enthält unter anderem Zeitstempel, Quelladressen, Konten, Dienste, Aktionen, Bereiche, Regelentscheidungen, Folgen von Ereignistypen, Modellwerte und manuelle Bewertungen im Klartext. Zur Verknüpfung der Historie speichert sie einen Vergleichswert der bestätigten Kennung. Rohprotokolle, Passwörter und Trigger-URLs gehören nicht ins Archiv. Das Datenverzeichnis auf das Dienstkonto beschränken, unter Unix mit `0700` für das Verzeichnis und `0600` für die Datenbank. Unter Windows die NTFS-Berechtigungen entsprechend setzen. Für eine Dateisicherung die Zentrale geordnet beenden und den gesamten Zustand sichern. Die Dateien `-wal` und `-shm` gehören zur laufenden Datenbank.

Webanfragen werden in kurzen Zeitfenstern gezählt. Nur Meldungen ab einer Regelschwelle und Statusmeldungen gelangen ins Archiv. Nginx- und Apache-Einträge enthalten weder Besucher-IP noch Kontoname oder URL. Ein separat erfasstes Anmeldeereignis, etwa aus Keycloak, kann weiterhin eine Quelladresse enthalten. [Datenwege je Quelle](docs/datenschutz.md)

Optional lassen sich die Fristen in `state/retention.json` ändern. Die folgenden Werte sind die Voreinstellungen in Tagen. Alle vier Felder sind erforderlich. Erlaubt sind ganze Zahlen von 1 bis 3650. Änderungen gelten ab dem nächsten Start.

```json
{"normal": 30, "warning": 90, "incident": 365, "receipts": 365}
```

- `normal` gilt für geringes Risiko, `warning` für mittleres und hohes Risiko, `incident` für kritische Ereignisse. Die Zentrale bereinigt nach lokaler Eingangszeit beim Start und alle 15 Minuten. Der Versandweg ändert die Frist nicht.
- `receipts` gilt für angenommene Versandbelege nach Dateialter, auch für Belege älterer Versionen. Offene Belege und Einträge mit offenem Versand bleiben bis zur Klärung erhalten. Fristen vor dem ersten Start prüfen und ausreichend Speicherplatz einplanen.
- Für den Wiederanlauf liest die Zentrale höchstens die letzte Stunde des zusätzlichen Kontexts, etwa Sitzungsmerkmale und Kontozuordnungen. Älterer Kontext wird bei der nächsten Bereinigung entfernt. Die jeweiligen Regelzeitfenster bleiben unverändert. Wiederhergestellte Daten trainieren keine Profile und lösen selbst keinen Versand aus.
- Ist die Datenbank nicht beschreibbar, bestätigt die Zentrale dem Sammler die Verarbeitung eines neuen Ereignisses nicht. Die Leseposition bleibt stehen. Freien Speicher, Dateirechte und Protokoll der Zentrale prüfen.

### Konten und Ausnahmen

Für einen automatischen Abgleich mit Active Directory, LDAP oder Keycloak beim Start von `serve` zusätzlich `-directory private/directory.json` angeben. Ein mit `monitor start` gestarteter Server lädt diese Datei automatisch, wenn sie im Installationsordner vorhanden ist. [Einrichtung und lokale Exporte](docs/directory.md) beschreiben auch Linux- und Windows-Lokalkonten sowie Kubernetes-Servicekonten. Bei einem Ausfall bleibt der Status unbekannt. Die Auswertung der übrigen Signale läuft weiter. Ein aktives Konto und ein bekanntes Muster belegen keine Berechtigung für eine konkrete Aktion.

Im adaptiven Modus sind **Freigaben** optional. Eine passende Freigabe kann eine erwartete sensible Einzelaktion wie ein bestimmtes MQTT-Abo kennzeichnen. Ein erfolgreicher Zugriff außerhalb der für diese Aktion ausdrücklich festgelegten Quellnetze bleibt ein kritischer Verstoß. Weitere Konten und Aktionen bewertet der Monitor anhand ihres Verhaltens. Wer ausschließlich aufgelistete Zugriffe zulassen möchte, wählt **Manuelle Freigaben**. Beide Verfahren überwachen passiv.

### Konten über mehrere Dienste verknüpfen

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
- Eine Kennung in einer bestehenden Freigabe bleibt wirksam. Widersprüchliche Angaben zum selben Konto werden abgewiesen. Ohne explizite Kennung kann die Zentrale eine eindeutige aktive [Verzeichniszuordnung](docs/directory.md) nutzen. Dort vergebene Kennungen sind von den manuell vergebenen getrennt.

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

### Speicherung und Grenzen

Die lokale Datei `state/behavior.json` enthält Konten, Netzpräfixe, Geräte, Zeiten und gegebenenfalls Topics oder Ressourcennamen im Klartext. Sie gehört ausschließlich auf die Zentrale und in geschützte Sicherungen. Auf Unix gilt Modus `0600`. Unter Windows die Ordnerrechte auf das Dienstkonto begrenzen. Die Zentrale schreibt Beobachtungen alle 15 Sekunden und beim regulären Beenden. Prüfentscheidungen werden sofort gespeichert. Ein Absturz kann die letzten Beobachtungen verlieren.

Vorschläge verfallen nach 30 Tagen ohne weitere passende Beobachtung, bestätigte Profile nach 90 Tagen. Die Obergrenze liegt bei 2.048 Mustern pro Server und 8.192 insgesamt. Bei voller Ablage werden keine neuen Muster aufgenommen. Die Ereignisprüfung läuft weiter. Entfernen eines verwalteten Servers, Wechsel des Ziels oder Umschalten auf manuelle Freigaben entfernt seine Profile. Für ein anderes System in einer statischen Konfiguration einen neuen Alias verwenden.

## Direktzugriff mit Dienstkonto

Die Zentrale fragt die Systemanmeldungen über eine wiederverwendete SSH-Verbindung ab. Beim ersten Abruf setzt sie die Leseposition an das aktuelle Protokollende. Sie prüft anschließend ungefähr alle fünf Sekunden auf neue Einträge. Gespeicherte Positionen liegen in `state/remote` und sind an Alias und SSH-Hostschlüssel gebunden. Bei geändertem Hostschlüssel zunächst dessen Herkunft klären. Nach dem Wechsel beginnt die Abfrage am aktuellen Ende.

- **Windows** verwendet ein eigenes Active-Directory-Konto wie `wache\svc_monitor` oder `svc_monitor@wache.intern`. Das Konto braucht SSH-Zugang und Leserechte auf das Sicherheitsprotokoll. Die [Microsoft-Dokumentation zur Schlüsselanmeldung](https://learn.microsoft.com/en-us/windows-server/administration/openssh/openssh_keymanagement) beschreibt die Einrichtung für Domänenkonten. Der Dienst verwendet weder WinRM noch ein gespeichertes Domänenpasswort.
- **Linux** verwendet ein eigenes Konto wie `svc_monitor` ohne Root-Zugang. Den Lesezugriff auf das Journal gezielt prüfen. Eine Mitgliedschaft in `systemd-journal` gibt Zugriff auf das gesamte Systemjournal, wie im [Handbuch von journalctl](https://man7.org/linux/man-pages/man1/journalctl.1.html) beschrieben.

Unter **Server → Server hinzufügen** eine private IP oder einen internen DNS-Namen, SSH-Port und Lesekonto eintragen. Für externe Server und Cloud-VMs **Öffentliches SSH-Ziel** aktivieren. Dann sind ein vollständiger DNS-Name oder eine öffentliche IPv4- oder IPv6-Adresse zulässig. Adresse und Port in getrennte Felder eintragen. Bei einem vorhandenen Eintrag unter **Einrichten → Server bearbeiten** ändern.

Die Einstellung gilt je Server. Im LAN verbindet sich die Zentrale ausschließlich mit privaten IP-Adressen. Liefert der Router für einen lokalen Namen neben einer privaten IPv4-Adresse auch eine reguläre globale IPv6-Adresse, nutzt die Zentrale ausschließlich die private IPv4-Adresse. Auch bei einem Verbindungsfehler wechselt sie nicht auf die globale IPv6-Adresse. Andere Mischungen aus privaten und öffentlichen Adressen sowie unzulässige Sonderadressen blockieren den Zugriff. Bei einem öffentlichen SSH-Ziel müssen alle DNS-Antworten reguläre öffentliche Adressen sein.

Die Zentrale prüft den Ed25519-Hostschlüssel in beiden Modi. Ein Web- oder Proxy-Endpunkt kann auf einen anderen Rechner als der SSH-Dienst zeigen.

Bei ausgeschalteter Überwachung nach der Einrichtung unter **Server → Einrichten → SSH-Zugang testen** einmalig die Anmeldung und den Lesezugriff auf das Systemprotokoll prüfen. Der Test verwendet den gespeicherten Zugang und den bestätigten Hostschlüssel. Er verändert die Leseposition nicht und löst selbst keinen Versand aus. **Übersicht** und **Server** zeigen das Ergebnis mit Uhrzeit und gegebenenfalls Fehlergrund.

Das Lesekonto erhält durch die Einrichtung keine automatische Freigabe. Die eigene SSH-Anmeldung kann im überwachten Protokoll auftauchen. Im Vorschaumodus prüfen und nur für den passenden Dienst und die tatsächliche Quelladresse der Zentrale freigeben.

### Laufende Systemdienste

Unter **Übersicht → Server aufklappen** oder **Server → Einrichten** erscheinen die Quellen, ihr Status und die zugeordneten Dienste. SSH fragt einmal pro Minute den Dienstmanager ab, solange mindestens eine Quelle eingeschaltet ist. Lokale Sammler melden die Liste über die Quelle `native`. Linux benötigt systemd und `/usr/bin/systemctl`, Windows PowerShell mit `Get-Service`. Nach 150 Sekunden ohne Aktualisierung gilt die Liste als veraltet.

Bei eingeschalteten Quellen mit zugeordnetem Systemdienst ist die Ausfallerkennung automatisch aktiv. Unter **Zusätzliche Dienste überwachen** lassen sich pro Server bis zu 64 weitere laufende Dienste auswählen. Für jeden einen kurzen technischen Alias ohne Personenbezug vergeben, etwa `datenbank`. Die Zentrale verwendet den Alias für die Meldungen und braucht dafür keinen zusätzlichen Zugriff auf Protokolldateien. Falls später auch die passende Quelle eingeschaltet wird, hat sie Vorrang. Beim lokalen Client müssen `native` und mindestens eine Quelle für Systemanmeldungen aktiv sein. Die Demo unterstützt keine zusätzlichen Dienste.

1. Den Server einschalten und die erste Diensteliste abwarten. **Erkannt · aus** bedeutet, dass ein passender Dienst läuft. Die Erkennung allein aktiviert keine Ereignisquelle.
2. Bei SSH **Leserechte prüfen** wählen. Die Zentrale prüft die ausgeschaltete Zusatzquelle über die bestehende Verbindung. Sie speichert dabei keine Leseposition und sendet keine Ereignisse an die Alarmregeln. **Aus · Lesbar** bestätigt den Zugriff.
3. Den Schalter neben der gewünschten Quelle aktivieren. Der erste Abruf setzt die Position ans aktuelle Ende. Erst nach erfolgreichem Abruf steht dort **Überwacht**. Das Lesekonto benötigt weder `sudo` noch die Erlaubnis zum Starten oder Stoppen eines Dienstes.
4. Bei **Fehler** den angezeigten Pfad, das Dateiformat und die Leserechte prüfen. Andere Quellen bleiben eingeschaltet. Für eine eingeschaltete fehlerhafte SSH-Quelle folgt nach rund 25 Sekunden ein weiterer Versuch. **Teilweise** weist auf unvollständige Überwachung hin.

Ein lesbares Protokoll kann leer oder sein Export gestoppt sein. Bei SSH-Dateiquellen zeigt die Zentrale deshalb auch den Zeitpunkt des letzten gelesenen Ereignisses seit dem Verbindungsaufbau. Bei lokalen Sammlern zeigt sie den Kontakt je Quelle. Ein Schalter beeinflusst nur die Auswertung und Erfassung im Monitor. Die Zentrale ändert keine Berechtigungen und steuert keine Betriebssystemdienste. Unbekannte Dienste erscheinen separat ohne Ereignisquelle. Insbesondere belegt `containerd.service` allein keinen laufenden Docker-Export.

#### Nginx und Apache

Unter **Übersicht → Server aufklappen** die gewünschte Quelle einzeln aktivieren. Vorher die [Webprotokolle datensparsam einrichten](docs/web-monitoring.md). Der lokale Client wertet sie vor Ort aus. Über SSH liest die Zentrale Protokollabschnitte einschließlich eventuell enthaltener personenbezogener Daten. Bei einer ausdrücklichen Pause beginnt der Webleser anschließend am neuen Dateiende.

**Alarmregeln → Webserver** enthält die Schwellwerte und Versandwege für HTTP-Ereignisse. Ein einzelner HTTP-Fehler zählt nicht als gescheiterte Kontoanmeldung. Unter **Alarmregeln → Ausfälle · Webserver** stehen die Fristen und Versandwege für den Dienststatus. Die Erreichbarkeit von außen wird dabei nicht getestet.

#### Feste Lesepfade

Die Tabelle gilt für SSH und den [gemeinsamen lokalen Sammler](#ein-prozess-pro-server). Die IT richtet die angegebenen Exporte bei Bedarf vor Ort ein. Für Linux-Dateien über SSH werden eine POSIX-Shell, `/proc`, GNU `/usr/bin/stat` und `/usr/bin/dd` benötigt. Auf Windows erfolgt die Dateiabfrage über PowerShell in der Standard-Shell `cmd.exe`. Die Zentrale akzeptiert keine frei eingegebenen Shellbefehle oder Protokollpfade.

| Quelle | Linux | Windows |
| --- | --- | --- |
| Nginx | `/var/log/nginx/access.log` und `error.log` im selben Ordner | `C:\ProgramData\SmartPSA\nginx\access.log` und `error.log` im selben Ordner |
| Apache | `/var/log/apache2/access.log` und `error.log` im selben Ordner | `C:\ProgramData\SmartPSA\apache\access.log` und `error.log` im selben Ordner |
| Docker Events | `/var/log/smart-psa/docker.jsonl` oder unter den unten genannten Bedingungen die Docker-CLI | `C:\ProgramData\SmartPSA\docker.jsonl` |
| MQTT mit Mosquitto | `/var/log/mosquitto/mosquitto.log` | `C:\ProgramData\SmartPSA\mosquitto.log` |
| Kubernetes-Audit | `/var/log/smart-psa/kubernetes.jsonl` | `C:\ProgramData\SmartPSA\kubernetes.jsonl` |
| Keycloak-Ereignisse | `/var/log/smart-psa/keycloak.jsonl` | `C:\ProgramData\SmartPSA\keycloak.jsonl` |
| Fail2Ban | `/var/log/fail2ban.log` | – |
| IPBan | – | `C:\IPBan\logfile.txt` |

Für JSONL je Zeile ein UTF-8-Objekt mit abschließendem Zeilenumbruch verwenden. Die Formate sind unten je Quelle beschrieben. Ein Kubernetes-Dienst auf einem Knoten belegt keinen Zugriff auf die Auditprotokolle der Steuerungsebene. Die MQTT-Datei erwartet Mosquitto mit Unix-Zeitstempeln. Für andere Broker den separaten MQTT-Auditstrom verwenden. Fail2Ban und IPBan ohne Zeitzonenangabe werden bei SSH in der Lokalzeit der Zentrale interpretiert.

Die SSH-Zusatzquellen haben eigene Lesepositionen. Nach einem Verbindungsabbruch oder Neustart lesen sie an der letzten gesicherten Position weiter. Nach bewusstem Aus- und Einschalten beginnen sie am aktuellen Ende. Der Linux-Leser kann eine unkomprimierte Vorgängerdatei mit der Endung `.1` nachlesen. Nach anderen Rotationen oder einer Kürzung kann eine gemeldete Lücke eine Prüfung der archivierten Protokolle erfordern.

#### Docker mit einem Lesekonto

Für den Dauerbetrieb empfiehlt sich der Export auf dem Docker-Host. Die [systemd-Vorlage](internal/console/smart-psa-docker-events.service) ist auch unter **Docker → Docker ohne zusätzliche Kontorechte einrichten** verfügbar. Sie verwendet einen separaten privilegierten Prozess mit Zugriff auf den lokalen Docker-Socket. Die Datei enthält Ereignistyp, Aktion, Container-ID, Name und Zeitstempel. Befehlsargumente und zusätzliche Labels bleiben aus der Datei heraus.

Die folgenden Schritte sind für die Serveradministration auf einem Linux-Host mit systemd, Docker und einem vorhandenen Lesekonto `svc_monitor` gedacht. Den Kontonamen anpassen. Die Vorlage vor der Installation prüfen. Verzeichnis und Datei müssen unter Kontrolle der Administration stehen. Das Beispiel geht von einer neuen Einrichtung aus.

```sh
sudo groupadd --system smart-psa-logs
sudo usermod -aG smart-psa-logs svc_monitor
sudo install -d -o root -g smart-psa-logs -m 0750 /var/log/smart-psa
sudo touch /var/log/smart-psa/docker.jsonl
sudo chown root:smart-psa-logs /var/log/smart-psa/docker.jsonl
sudo chmod 0640 /var/log/smart-psa/docker.jsonl
sudo install -o root -g root -m 0644 smart-psa-docker-events.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now smart-psa-docker-events.service
```

Danach das Dienstkonto neu verbinden und die Leserechte prüfen. Den Exportdienst mit `systemctl status smart-psa-docker-events.service` kontrollieren. Die [Beispielkonfiguration für logrotate](examples/smart-psa-docker-logrotate) begrenzt die Aufbewahrung und öffnet die Datei nach Rotation durch einen Neustart des Exports neu. Bei Unterbrechungen des Exports können Ereignisse fehlen. Die IT muss Speicherplatz, Rotation und laufenden Export überwachen.

Nur bei Linux-SSH und fehlender Exportdatei prüft die Zentrale, ob `/usr/bin/docker` bereits über den lokalen Socket `/var/run/docker.sock` Ereignisse lesen kann. Der Monitor fordert keine höheren Rechte an. Die [Docker-Gruppe gewährt Rechte auf Root-Niveau](https://docs.docker.com/engine/install/linux-postinstall/). Dem Lesekonto dafür keine Docker-Gruppenmitgliedschaft geben. Die CLI-Abfrage nutzt die Serverzeit mit GNU `date` und prüft etwa alle fünf Sekunden ein Zeitfenster. Docker hält [nur die letzten 256 Ereignisse](https://docs.docker.com/reference/cli/docker/system/events/) bereit. Bei hoher Last und Ausfällen sind Lücken möglich, auch wenn durch Filter weniger Einträge zurückkommen. Um von der CLI auf einen neuen Dateiexport zu wechseln, die Docker-Quelle nach Einrichtung aus- und wieder einschalten.

### SSH-Schlüssel und sudo unter Linux

Bei einer Anmeldung mit öffentlichem Schlüssel liest die Zentrale den SHA256-Fingerabdruck des Benutzerschlüssels aus der OpenSSH-Meldung, sofern er vorhanden ist. Die Regel **SSH-Anmeldung mit Schlüssel** protokolliert diesen Vorgang standardmäßig lokal. Der Fingerabdruck zeigt, welcher Schlüssel benutzt wurde. Wer den Schlüssel tatsächlich verwendet hat, lässt sich daraus allein nicht ableiten.

Die Regel **Fehlgeschlagene sudo-Versuche** zählt die von sudo gemeldeten Fehleingaben innerhalb von zehn Minuten nach einer SSH-Anmeldung. Die Zentrale vergleicht Server, Konto und, sofern verfügbar, die Sitzungskennung des Journals. Fehlt diese, wird ein rein zeitlicher Zusammenhang ausdrücklich als unbestätigt gekennzeichnet. Bei abweichenden Sitzungskennungen werden keine Versuche zusammengezählt. Unter **Alarmregeln** lässt sich bereits bei einer gemeldeten Fehleingabe ein Alarm wählen.

Der Leser verarbeitet englische Zusammenfassungen von `/usr/bin/sudo` oder `/bin/sudo` im systemd-Journal. Einträge können mehrere Versuche enthalten. Einzeln protokollierte PAM-Fehler werden nicht zusätzlich gezählt. Bei anderen Meldungsformaten oder ohne Passwortabfrage kann der Hinweis ausbleiben. Die Zentrale speichert keine Befehlsargumente aus diesen Meldungen. Benutzerschlüssel, Konten und Sitzungskennungen werden nicht an GroupAlarm gesendet.

### Linux mit Benutzername und Passwort

1. Unter **Server → Server hinzufügen** die Optionen **Linux**, **Direktzugriff über SSH** und **Benutzername und Passwort** wählen. Das Lesekonto muss sich bereits über die SSH-Methode `password` anmelden können. Interaktive Rückfragen und Einmalcodes kann der Dienst nicht beantworten.
2. Benutzername und Passwort eingeben und speichern. Das Formular benötigt keinen SHA-Wert. Für diese Anmeldemethode entfällt die Einrichtung eines öffentlichen Schlüssels beim Dienstkonto.
3. Im regulären Betrieb unter **Einrichten → Serveridentität prüfen** den Fingerabdruck abrufen. Der Abruf erfolgt ohne Anmeldung. Den angezeigten Wert über einen unabhängigen Zugang mit `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub` auf dem Zielserver vergleichen. Nur bei Übereinstimmung bestätigen. Dieser [Vergleich des Hostschlüssels](https://man.openbsd.org/ssh.1#VERIFYING_HOST_KEYS) schützt die Zuordnung zum Zielserver.
4. **SSH-Zugang testen**, dann die Überwachung einschalten. Die Zentrale prüft bei jedem Verbindungsaufbau den bestätigten Hostschlüssel vor der Passwortübermittlung. Bei einem abweichenden Schlüssel bleibt das Passwort lokal. Scheitert die Passwortanmeldung des Dienstkontos im laufenden Betrieb, zeigt die Zentrale den Fehler an und pausiert den Zugriff auf diesen Server bereits beim ersten Fehlschlag. Zugang prüfen, bei Bedarf korrigieren und die Überwachung erneut einschalten.

Bei unverändertem Ziel und Dienstkonto behält ein leeres Passwortfeld beim Bearbeiten das gespeicherte Passwort. Bei einem Wechsel von Adresse, Port oder Benutzername ist es erneut einzugeben. Das gilt auch beim Wechsel zwischen privatem und öffentlichem Ziel, wenn der Hostschlüssel bereits bestätigt wurde. Wer von Schlüssel- zu Passwortanmeldung wechselt, sollte den bisherigen öffentlichen Monitor-Schlüssel aus `.ssh/authorized_keys` des Lesekontos entfernen. Die Demo überträgt und speichert kein Passwort und ruft keine Serveridentität ab.

### SSH-Schlüssel für Linux und Windows

Den Ed25519-Hostschlüssel direkt am Ziel über einen vertrauenswürdigen Zugang prüfen. Das Formular zeigt den passenden `ssh-keygen`-Befehl. Nur den Teil `SHA256:…` eintragen.

Der Fingerabdruck identifiziert den Zielserver. Die Anmeldung der Zentrale erfolgt mit einem eigenen Schlüsselpaar pro Eintrag. Nach dem Speichern unter **Einrichten → Anmeldeschlüssel kopieren** die vollständige öffentliche Schlüsselzeile in `.ssh/authorized_keys` des Lesekontos hinterlegen. Die Zentrale erzeugt je Server ein eigenes Schlüsselpaar. Lehnt der Server die Schlüsselanmeldung ab, pausiert die Zentrale die Überwachung dieses Ziels, damit sie keine Serie abgelehnter Anmeldungen verursacht. Nach Korrektur den Einzeltest verwenden und die Überwachung wieder einschalten. Bei Wechsel von Konto oder Hostschlüssel den neuen öffentlichen Schlüssel einrichten und den alten Eintrag am Ziel entfernen. Auch beim Löschen des Zugangs oder Wechsel zum Sammler den bisherigen Schlüssel am Ziel entfernen.

## Lokaler Sammler mit Zertifikat

Im Formular die gewünschten Quellen auswählen. Nach dem Speichern unter **Einrichten → Zertifikat erstellen und herunterladen** das ZIP einmalig abrufen. Es enthält den privaten Sammlerschlüssel. Geschützt zum Ziel übertragen. Der [Installationsassistent](#installation-als-server-oder-client) liest das ZIP direkt. Nur für die manuellen Sammlerbefehle den Ordner `identity` neben dem Programm entpacken. Die Downloadkopie sicher entfernen. Die Zentrale speichert das öffentliche Zertifikat für diesen Alias. Eine Neuausstellung ersetzt ausschließlich diesen Zugang und schaltet die Überwachung für ihn aus. Die [Sammlerbefehle](#sammler-starten) gelten je Quelle.

## Alternative mit statischer Serverliste

Die folgenden Befehle bauen die Zentrale für den aktuellen Rechner und Sammler für x86-64. Bei anderen Zielprozessoren `GOARCH` anpassen. Die Beispielkonfiguration einmalig kopieren.

```sh
go build -o monitor .
GOOS=linux GOARCH=amd64 go build -o bin/linux/monitor .
GOOS=windows GOARCH=amd64 go build -o bin/windows/monitor.exe .
cp -n examples/policy.json policy.json
```

Vor dem ersten Start die `policy.json` anpassen. Für die lokale Verhaltensanalyse kann [examples/adaptive.json](examples/adaptive.json) als Vorlage dienen. Mit `"detection": "adaptive"` ist `allow` optional. Für `sensitivity` gelten `low`, `normal` und `high`, für `critical` ein Wahrheitswert. Ohne `detection` oder mit `"detection": "manual"` gelten die [manuellen Freigaben](examples/policy.json) und die Liste `allow` ist erforderlich. Jeder Rechner braucht einen eindeutigen Alias und `linux` oder `windows` als Plattform. Nur tatsächlich betriebene Quellen in `collectors` eintragen. Ohne diese Angabe gilt `native`.

- Bei SSH, RDP und Windows-Netzwerkanmeldungen Konto und erlaubte Quellnetze in CIDR-Schreibweise angeben. Für lokale Windows-Anmeldungen gilt `interactive` ohne Quellnetz. Den Domänennamen wie im Sicherheitsprotokoll übernehmen, etwa `WACHE\\leitstelle` in JSON.
- Bei Anwendungen müssen Dienst, Konto, Aktion und Bereich (`scope`) zusammenpassen. Ohne `sources` gilt die Freigabe für alle Quellnetze. Im manuellen Modus gilt bei leerem `allow` jeder erfolgreiche, eindeutig zuordenbare Zugriff als Verstoß.
- Änderungen an der Datei werden beim Neustart wirksam. Die Schalter in der Weboberfläche steuern die Auswertung sofort. Die Sammler senden weiter, die Zentrale verwirft Ereignisse deaktivierter Dienste.

Im Beispiel hat die Zentrale die LAN-Adresse `10.40.0.10`. Diese Adresse überall ersetzen. Nur den Sammlern TCP-Port 9443 freigeben. Ohne `-listen` lauscht auch der Sammlereingang nur auf dem lokalen Rechner.

```sh
./monitor init -server 10.40.0.10
```

`init` erzeugt das neue Verzeichnis `private`. Die Zentrale verwendet `private/server`. Auf jeden Zielrechner die passende Binärdatei und **nur dessen** Verzeichnis `private/clients/<Alias>` über einen geschützten Weg kopieren. Dort muss es als `identity` im Arbeitsverzeichnis des Sammlers liegen. Die Verbindung nutzt gegenseitige Zertifikatsprüfung mit TLS 1.3. Der private CA-Schlüssel wird verworfen. Vor Ablauf eines Jahres oder bei Schlüsselverlust den statischen Satz mit `-out` in einem neuen Verzeichnis erzeugen und koordiniert austauschen. Bei einem Wechsel der Server-CA müssen auch die über das Web eingerichteten Sammler die neue `ca.pem` erhalten. Zusätzliche Sammler lassen sich unabhängig davon im Web hinzufügen.

Für den Zugang als `admin` ein zufälliges Passwort mit mindestens 16 Zeichen setzen. In Bash oder Zsh kann es verdeckt eingelesen werden.

```sh
read -rs MONITOR_ADMIN_PASSWORD
export MONITOR_ADMIN_PASSWORD
./monitor serve -listen 10.40.0.10:9443 -web 8787
```

Die Verwaltung ist standardmäßig an `127.0.0.1` gebunden. Die [Übersicht](http://127.0.0.1:8787/) direkt auf der Zentrale öffnen. Die erste Inbetriebnahme beginnt im Vorschaumodus.

Die lokale API liefert mit `GET /api/state` die Einstellungen, den Verbindungsstatus und bis zu 300 Meldungen aus der letzten Stunde. Die vollständigen Trigger-URLs lädt nur die GroupAlarm-Seite über `GET /api/groupalarm` mit dem Header `X-Monitor: 1` vom selben Ursprung. Die Liste `config.rules` enthält alle wirksamen Alarmregeln. Änderungen unter `rules` werden je Regelcode zusammengeführt. Für `POST /api/settings` und `POST /api/servers` sind JSON, der Header `X-Monitor: 1` und die aktuelle `revision` aus `config` erforderlich. Bei HTTP 409 den aktuellen Stand neu laden.

## Verwaltung im LAN für die manuelle Einrichtung

Für die Verwaltung im LAN zusätzlich `-web-ip 10.40.0.10` angeben. Dann gilt ausschließlich `https://10.40.0.10:8787/`. Die private IP muss im Serverzertifikat stehen. Den Fingerabdruck der lokalen CA vorab über einen unabhängigen Kanal prüfen und die CA aus `private/server/ca.pem` im Verwaltungsbrowser gezielt als vertrauenswürdig einrichten. Den Zugriff auf den Freigabekreis der Administration beschränken.

## Sammler starten

### Ein Prozess pro Server

Auf jedem Server läuft ein lokaler Sammler mit einem eigenen Zertifikat. Die Zentrale überwacht die Lebenszeichen, wertet Ereignisse über mehrere Rechner hinweg aus und übernimmt die GroupAlarm-Flows. Jeder Sammler verbindet sich ausschließlich ausgehend zur Zentrale. Er benötigt keine SSH-Anmeldedaten anderer Rechner. Es gibt eine zentrale Auswertung ohne automatischen Wechsel auf eine Ersatz-Zentrale.

1. In der Zentrale pro Rechner **Lokaler Sammler mit Zertifikat** auswählen, Systemanmeldungen und die gewünschten Quellen ankreuzen. Unter **Einrichten** das Zertifikat erzeugen und nur das zu diesem Rechner gehörende Verzeichnis `identity` übertragen.
2. Auf dem jeweiligen Rechner unter einem Lesekonto starten. Die Option `-sources` begrenzt die lokal zulässigen Quellen. Für Dateiquellen gelten die [festen Lesepfade](#feste-lesepfade). Eine Datenquelle pro Server nur einmal betreiben.
3. In der Zentrale den Server einschalten und die einzelnen Quellen prüfen. Später erkannte Dienste lassen sich direkt im Web hinzufügen. Bereits lokal zugelassene Quellen starten dann beim nächsten Abruf.

Linux und Raspberry Pi mit 64-Bit-Linux können beispielsweise folgendes Programm ausführen.

```sh
./monitor collect -server 10.40.0.10:9443 -sources native,docker,mqtt,fail2ban
```

Für den Hintergrundbetrieb steht eine [systemd-Vorlage](examples/smart-psa-collector.service) bereit. Kontoname, Installationspfad, Adressangabe und Quellen anpassen. Das Beispiel verwendet `/etc/smart-psa/identity` und `/var/lib/smart-psa` als Arbeitsverzeichnis. Für eine eigene Linux-ARM64-Binärdatei im Projektverzeichnis `GOOS=linux GOARCH=arm64 go build -trimpath -o bin/linux-arm64/monitor .` ausführen. Für einen Raspberry Pi mit einem [64-Bit-Betriebssystem](https://www.raspberrypi.com/software/operating-systems/) diese Datei als `monitor` auf das Gerät übertragen.

Unter Windows kann der gemeinsame Sammler als Konsolenprozess laufen.

```powershell
.\monitor.exe collect -server 10.40.0.10:9443 -sources native,ipban,docker
```

Für den Windows-Dienst `SmartPSACollector` verwendet die IT die [Installationsvorlage](examples/install-collector.ps1) unter Windows PowerShell 5.1. Die Vorlage registriert den Dienst für den automatischen Start und eine Ereignisquelle im Anwendungsprotokoll. Die [Windows-Dienstverwaltung](https://learn.microsoft.com/en-us/powershell/module/microsoft.powershell.management/new-service?view=powershell-5.1) übernimmt den Start und das Beenden. Vorab folgende Verzeichnisse mit passenden NTFS-Rechten vorbereiten.

- `%ProgramFiles%\SmartPSA\monitor.exe` nur durch die Administration änderbar.
- `%ProgramData%\SmartPSA\identity` mit dem persönlichen Sammlerzertifikat dieses Rechners. Nur das Dienstkonto und die zuständige Administration dürfen den privaten Schlüssel lesen.
- `%ProgramData%\SmartPSA\state\group` mit Schreibzugriff für das Dienstkonto. Für die verwendeten Protokolle benötigt das Konto Leserechte und für den Dienst die Berechtigung **Anmelden als Dienst**.

Beispiel für die administrative Windows PowerShell nach Prüfung der Vorlage. Die erste Ausführung mit `-WhatIf` zeigt die geplante Änderung. Für die Registrierung dieselbe Zeile ohne `-WhatIf` ausführen und danach `Start-Service -Name SmartPSACollector` verwenden.

```powershell
$account = Get-Credential -UserName 'WACHE\svc_monitor' -Message 'Dienstkonto des lokalen Sammlers'
.\install-collector.ps1 -Server '10.40.0.10:9443' -Sources native,ipban,docker -Credential $account -WhatIf
```

Die Zentrale stellt über den mTLS-Eingang die eingeschalteten Quellennamen und für Webprotokolle die aktuelle Freigabeversion für das jeweilige Clientzertifikat bereit. Alle zehn Sekunden gleicht der Sammler diese mit seiner lokalen Auswahl ab. Kann er die Auswahl nicht abrufen, pausiert er die Webleser. Die übrigen laufenden Leser bleiben aktiv. Ohne erste erfolgreiche Abfrage startet kein Leser. Die Zentrale kann über diesen Weg keine Befehle oder Dateipfade vorgeben.

Die Leser melden sich unabhängig. Bei einem Fehler erhält die Zentrale eine Fehlermeldung ohne Protokollinhalt. Der Sammler startet den betroffenen Leser nach 30 Sekunden erneut. Die Positionen stehen in `state/group/<Quelle>.cursor`. Nach einer Pause können frühere Einträge nachgeliefert werden. Bei `nginx` und `apache` beginnt eine neue Freigabe am aktuellen Dateiende. Bei einer Verbindungsunterbrechung mit unveränderter Freigabe gilt die letzte bestätigte Position. Die Gruppenoption unterstützt `native`, `nginx`, `apache`, `docker` über einen Dateiexport, `mqtt` mit Mosquitto, `kubernetes`, `keycloak` und je nach System `fail2ban` oder `ipban`. Für eigene Anwendungsschnittstellen liest die Gruppenquelle `json` die Datei `/var/log/smart-psa/applications.jsonl` oder `C:\ProgramData\SmartPSA\applications.jsonl`. Die Dienstnamen müssen den eingetragenen Anwendungen entsprechen. Für abweichende Dateipfade und Datenströme über die Standardeingabe bleibt der Einzelbetrieb verfügbar.

### Einzelne Sammler

Mit der Option `-source` läuft ein Prozess pro Quelle. Die Befehle in getrennten Terminals aus dem Verzeichnis mit `identity` starten. Das Dienstkonto benötigt Leserechte auf die verwendeten Protokolle und Schreibrechte auf sein Verzeichnis `state`.

**Linux** liest OpenSSH-Ereignisse über `journalctl` aus dem Systemjournal. Für Fail2Ban die lokale Logdatei mit den Meldungen `Ban` und `Unban` angeben.

```sh
./monitor collect -server 10.40.0.10:9443 -source native
./monitor collect -server 10.40.0.10:9443 -source fail2ban -log /var/log/fail2ban.log
```

**Windows** liest über `wevtutil` die Ereignisse 4624 und 4625 für RDP, Netzwerk und interaktive Anmeldungen. Die Überwachung erfolgreicher und fehlgeschlagener Anmeldungen muss aktiv sein. Den Beispielpfad an die IPBan-Installation anpassen.

```powershell
.\monitor.exe collect -server 10.40.0.10:9443 -source native
.\monitor.exe collect -server 10.40.0.10:9443 -source ipban -log 'C:\IPBan\logfile.txt'
```

Beim ersten Start beginnen diese Sammler am aktuellen Protokollende. Danach verwenden sie `state/<Quelle>.cursor`. Bei gemeldeten Lücken die Rotation und archivierte Protokolle prüfen, bevor eine Leseposition zurückgesetzt wird. Rechneruhren synchronisieren. Abweichende Logformate können unbemerkt bleiben.

## Anwendungen und Keycloak

Auf `portal-01` und `sso-01` jeweils die passende Quelle zusätzlich zu `native` starten. Die Beispiele lesen je eine Datei bis zum Ende. Für den Dauerbetrieb pro Quelle einen kontinuierlichen, vertrauenswürdigen Datenstrom an die Standardeingabe anschließen.

```sh
./monitor collect -server 10.40.0.10:9443 -source json < portal.jsonl
./monitor collect -server 10.40.0.10:9443 -source keycloak < keycloak.jsonl
```

**Anwendungen** liefern serverseitig bestätigte Aktionen als UTF-8-JSON, ein Objekt pro Zeile. PHP, Java, JavaScript und HTML sind im Beispiel konfigurierbare Dienstnamen. Für statische Seiten kann etwa das Deployment eine Dateiprüfung melden. Der Monitor prüft keine Webseiten selbst. Browserangaben allein sind keine verlässliche Grundlage.

```json
{"id":"portal-4711","time":"2026-01-02T03:04:05Z","service":"php","action":"roster_read","user":"portal-41","ip":"10.40.0.3","success":true}
```

`id`, `time` im RFC-3339-Format, `service`, `action`, `user` und der Wahrheitswert `success` sind Pflicht. Optional sind `ip`, `scope` und `device`. Ein Beispiel für eine Gerätekennung ist `platz-01`. Der erste Buchstabe oder die erste Ziffer darf von bis zu 127 ASCII-Buchstaben, Ziffern, Punkten, Doppelpunkten, Unterstrichen oder Bindestrichen gefolgt werden. Bei nativen Windows-Ereignissen verwendet der Sammler, sofern vorhanden, `WorkstationName`. Eine Gerätekennung ist ein Hinweis und kein Identitätsnachweis. Unbekannte oder doppelte Felder führen zum Abbruch. Keine Passwörter, Sitzungsschlüssel oder Freitexte übertragen.

**Keycloak** erwartet einzelne [Benutzer- und Adminereignisse](https://www.keycloak.org/docs-api/latest/rest-api/index.html) aus einer vertrauenswürdigen Weiterleitung. Den Export separat einrichten und Antwortlisten in einzelne Objekte zerlegen. Die Zeit steht in Unix-Millisekunden.

```json
{"id":"kc-17","time":1767323040000,"type":"LOGIN","realmId":"wache","userId":"u-41","ipAddress":"10.40.0.3"}
```

`LOGIN` und `LOGIN_ERROR` ergeben `login`. Bei Adminaktionen kommt der Akteur aus `authDetails.userId`, der Bereich aus `realmId`. Der Sammler erkennt Zuweisung und Entzug von Realm- und Clientrollen, Erstellen, Ändern und Löschen von Benutzern und Clients sowie Änderungen am Realm. Andere Ereignistypen überspringt er.

Für beide Quellen gibt es keine gespeicherte Leseposition. Bei ungültigen Zeilen oder Übertragungsabbrüchen muss der Absender die Daten mit stabilen Ereignis-IDs erneut liefern können.

## MQTT, Docker und Kubernetes

Unter **Server → Server hinzufügen → Lokaler Sammler mit Zertifikat** die gewünschten Quellen auswählen. Alle drei lassen sich in der **Übersicht** getrennt schalten. Der [Beispielserver portal-01](examples/policy.json) zeigt passende Freigaben. Die entsprechenden SSH-Quellen lassen sich bei [erkannten Diensten](#laufende-systemdienste) einzeln einschalten. Alle folgenden Befehle laufen dort, wo die vertrauenswürdige Ereignisquelle verfügbar ist. Der Monitor benötigt keine offene Docker-, Kubernetes- oder MQTT-Schnittstelle im LAN.

### MQTT mit Mosquitto

Der Sammler liest die Protokolldatei des Brokers ab dem aktuellen Ende. Er meldet keine MQTT-Sitzung an und abonniert keine Topics. Geprüft wurde Mosquitto 2.0.22 mit Unix-Zeitstempeln. Das folgende Beispiel setzt die [Protokolloptionen von Mosquitto](https://mosquitto.org/man/mosquitto-conf-5.html) voraus. Bestehende Ziele und Einstellungen vor der Übernahme abgleichen.

```conf
log_dest file /var/log/mosquitto/mosquitto.log
log_timestamp true
connection_messages true
log_type error
log_type warning
log_type notice
log_type information
log_type subscribe
log_type debug
```

`log_timestamp_format` ungesetzt lassen. Für die verwendete Textauswertung `unsubscribe` und `all` vermeiden, da sich einzelne Abmeldungen und Abonnements im Textformat ähneln können. `debug` wird für PUBLISH-Meldungen benötigt und kann viele Protokollzeilen erzeugen. Vorher Rotation, Speicherplatz und Leserechte prüfen.

```sh
./monitor collect -server 10.40.0.10:9443 -source mqtt -log /var/log/mosquitto/mosquitto.log
```

- **connect** erfasst Verbindungen und protokollierte Ablehnungen. Die Zuordnung von Client-ID zu Benutzer und IP ist auf 4.096 Verbindungen beschränkt und geht bei einem Sammlerneustart verloren. Sie wird beim nächsten Verbindungsaufbau erneuert.
- **subscribe** erfasst protokollierte Abonnements. Ein Abo allein belegt keinen Empfang der Nachrichten.
- **publish** unterscheidet `Denied PUBLISH` und `Received PUBLISH`. Letzteres belegt den Eingang beim Broker. Plugins können die Nachricht anschließend noch zurückweisen. Ein beobachteter Publish ohne passende Freigabe erzeugt standardmäßig eine Messenger-Warnung. Er wird beim Modell weder als Erfolg noch als Fehlschlag gezählt.

Für jede Freigabe Benutzer und Aktion angeben. Client-ID und Quellnetze können zusätzlich einschränken. Bei `connect` bleibt der Bereich leer. Bei `publish` das exakte Topic und bei `subscribe` den angeforderten Filter eintragen. Groß- und Kleinschreibung zählen. `wache/status/#` gibt nur genau diesen Abo-Filter frei. Der Monitor übernimmt keine Nachrichteninhalte. Nicht jede Broker-Version protokolliert jede Ablehnung. Unbekannte oder mehrdeutige Logformate können übersprungen werden, etwa Client-IDs mit Leerzeichen.

Für andere Broker ohne `-log` die geprüften Audit-Daten über die Standardeingabe einspeisen. Je Zeile ein JSON-Objekt mit stabiler ID, Zeit, Dienst, Aktion und bestätigtem Ergebnis. Die folgende Zeile steht für eine bestätigte Veröffentlichung aus dem Broker-Audit.

```json
{"id":"mqtt-42","time":"2026-01-02T03:04:05Z","service":"mqtt","action":"publish","scope":"wache/status/1","user":"sensor","client_id":"sensor-01","ip":"10.40.0.8","success":true}
```

```sh
./monitor collect -server 10.40.0.10:9443 -source mqtt < mqtt-audit.jsonl
```

Das Topic darf bis zu 512 Byte und die Client-ID bis zu 256 Byte umfassen. Zusätzliche Felder wie `password` oder `payload` werden abgewiesen.

### Docker Events

Die Quelle verarbeitet den JSON-Zeilenstrom aus [Docker Events](https://docs.docker.com/reference/cli/docker/system/events/). Auf dem Docker-Host kann ein bereits berechtigter Prozess die Ereignisse an den Sammler weiterleiten. Den [privilegierten Docker-Daemon](https://docs.docker.com/engine/security/) nicht für die Zentrale im Netzwerk freigeben.

```sh
docker events --filter type=container --format '{{json .}}' | ./monitor collect -server 10.40.0.10:9443 -source docker
```

Erfasst werden Erstellen, Start, Stopp, Neustart, Löschen, Umbenennen, Änderungen, Pausen, Prozessende, Speichermangel und `exec_create`, `exec_start`, `exec_die`. Der Monitor verwirft Befehlsargumente, Labels und Imageangaben. Freigaben gelten für **Containername und Aktion**. Fehlt der Name, gilt die Container-ID. Ein Docker-Ereignis identifiziert den ausführenden Benutzer nicht zuverlässig. Im manuellen Modus gehen Aktionen ohne Freigabe zur Prüfung an den Messenger. Im adaptiven Modus können normale Starts als Muster dienen. Sensible Aktionen wie `exec_start` ohne Freigabe führen zur Warnung. Eine personenbezogene Modellfolge lässt sich daraus nicht ableiten.

### Kubernetes-Audit

Eine vorhandene [Audit-Richtlinie des API-Servers](https://kubernetes.io/docs/tasks/debug/debug-cluster/audit/) mit Stufe `Metadata` für die relevanten Ressourcen nutzen. Im Cluster bereits eingerichtete Audit-Regeln erhalten. Häufige Routinezugriffe wie Lease-Updates vor der Übergabe gezielt filtern. Der Sammler braucht nur den autorisierten Audit-Datenstrom. Das folgende Beispiel liest eine bereitgestellte Datei einmalig.

```sh
./monitor collect -server 10.40.0.10:9443 -source kubernetes < audit.jsonl
```

Der Sammler erwartet [audit.k8s.io/v1](https://kubernetes.io/docs/reference/config-api/apiserver-audit.v1/) mit einem `Event` je Zeile. Er berücksichtigt `ResponseStarted` und `ResponseComplete` mit derselben Audit-ID. Erfasst werden Schreibzugriffe, `connect`, sensible Lesezugriffe auf Secrets und Unterressourcen wie `exec`, `attach`, `portforward`, `proxy` und `log` sowie 401/403 bei den unterstützten Verben. Ohne `objectRef.resource` oder verwertbaren Status wird der Eintrag übersprungen. Eine akzeptierte API-Anfrage bestätigt keine erfolgreiche Ausführung im Container.

Freigaben vergleichen den Benutzer, das API-Verb und den exakten Bereich `Namespace/Ressource/Name/Unterressource`. Fehlende Segmente werden durch `-` ersetzt. Beispiel für ein Deployment ist `wache/deployments/portal/-` mit `patch`, für eine Pod-Sitzung etwa `wache/pods/portal-01/exec` mit `create`. Bei mehreren weitergereichten Quelladressen bleibt die IP unbestimmt. Der Monitor übernimmt keine Abfrageparameter, Secret-Werte, Befehle oder Objektinhalte.

Für die drei Eingaben über stdin einen kontinuierlichen Ereignisstrom bereitstellen und die Wiederaufnahme bei Verbindungsabbrüchen am Absender organisieren. Mosquitto mit `-log` sichert seine Leseposition unter `state/mqtt.cursor`. Topics, Client-IDs, Containernamen und Ressourcennamen sind lokal sichtbar. Die ausgehenden Flows erhalten diese Felder nicht.

## Eigener Ereignis-Transformer

Der Smart PSA Event Transformer ist ein kleines, selbst trainiertes neuronales Modell für Ereignisfolgen. Er schätzt ohne Prompts die Wahrscheinlichkeit der nächsten Aktion. Sein Wortschatz besteht aus Ereignistypen. Er erzeugt keine freien Texte und bewertet keine Quellcodes. Der Go-Code für Training, Rückwärtsrechnung und Inferenz steht unter [internal/transformer](internal/transformer).

Das Beispiel hat 6.188 trainierbare Parameter, vier Attention-Köpfe und ein Kontextfenster von bis zu 16 Vorgängern. Die Gewichte starten mit einer zufälligen Initialisierung. Die Demo enthält die lokal mit 20 Epochen und Seed 42 trainierten [Beispielgewichte](examples/transformer/model.json). Ein Trainingslauf lässt sich so wiederholen.

```sh
./bin/monitor train -data examples/transformer/train.txt -epochs 20 -seed 42 \
  -eval examples/transformer/check.txt -out state/transformer.json
./bin/monitor demo -model state/transformer.json
```

Der Befehl überschreibt keine vorhandenen Modelle. Mit `-eval` vergleicht er den neu trainierten Transformer, das aus denselben Sitzungen berechnete Häufigkeitsmodell und die gemeinsame Entscheidung.

### Hybridbetrieb

Unter **Lernen** siehst du, welche Modelle die Zentrale geladen hat. Die [synthetische Demo](#demo-auf-dem-eigenen-rechner) lädt standardmäßig beide Modelle. Für den regulären Betrieb wählt die Administration die Eingaben selbst. Fehlende oder fehlerhafte ausdrücklich angegebene Dateien verhindern den Start.

| Auswertung | Zusätzliche Argumente für `serve` | Dateien beim installierten Server mit `start` |
| --- | --- | --- |
| Regeln und konfigurierte Verhaltensanalyse | Keine | Keine Modelldatei |
| Zusätzlich Transformer | `-model private/model.json` | `private/model.json` |
| Zusätzlich Häufigkeitsmodell | `-training private/training.txt` | `private/training.txt` |
| Beide Modelle gemeinsam | `-model private/model.json -training private/training.txt` | Beide Dateien |

Der folgende Aufruf nutzt nur die mitgelieferten Beispiele. Die Demo sendet keine Benachrichtigungen.

```sh
./bin/monitor demo -model examples/transformer/model.json -training examples/transformer/train.txt
```

Der Transformer verwendet bis zu 16 Vorgänger. Das Häufigkeitsmodell sucht die längste passende Folge aus bis zu drei Vorgängern, zu der mindestens fünf Beobachtungen vorliegen. Es weicht bei Bedarf auf kürzere bekannte Folgen aus. Bei einem unbekannten Ereignistyp im betrachteten Fenster enthält es sich. Die Statistik entsteht bei jedem Start aus der angegebenen Datei. Diese darf höchstens 32 MiB, 100.000 Sitzungen, 1.024 Ereignistypen und 262.144 unterschiedliche Übergänge über alle Kontextlängen enthalten.

Jedes Modell schätzt, wie wahrscheinlich die beobachtete nächste Aktion im bisherigen Ablauf war. Unter 10 % gilt sie für dieses Modell als ungewöhnlich. Die Zentrale wertet beide Einschätzungen für dasselbe Ereignis gemeinsam aus.

- Beide Modelle sehen eine ungewöhnliche Aktion. Es entsteht ein Modellhinweis nach der Regel für ungewöhnliche Ereignisfolgen.
- Die Modelle widersprechen sich. Die Zentrale dokumentiert beide Werte unter **Sicherheitsvorfälle → Alle Ereignisse**, lernt den Vorgang nicht als Normalverhalten und verschickt allein wegen des Widerspruchs keine Warnung.
- Nur ein Modell kann die Aktion einordnen. Dessen Ergebnis gilt für den Modellhinweis. Fehlen beide Werte, entscheiden die übrigen Prüfungen.

Fehlanmeldungen werden weiterhin nach den eingestellten Schwellen bewertet. Unabhängige Regeln etwa für Kontoübernahme, sudo oder eine Rechteerweiterung bleiben wirksam. Die Modellergebnisse ändern keine Berechtigungen. Modellwerte oder Feedback werden nicht an GroupAlarm übertragen.

Für das eigene Training nur geprüfte Normalabläufe verwenden. Eine Sitzung pro Zeile mit 2 bis 17 durch Leerzeichen getrennten Ereignissen, zum Beispiel `keycloak.login.ok javascript.dashboard_open.ok`. Keine Namen, IP-Adressen oder Rohprotokolle eingeben. Die Zentrale verknüpft Konten über Dienste hinweg über dieselbe ausdrücklich vergebene Kennung (`principal`) oder im adaptiven Modus über eine eindeutige Verzeichniszuordnung. Nach mehr als zehn Minuten Pause beginnt eine neue Folge. Ein unbekannter Ereignistyp unterbricht die auswertbare Folge. Der laufende Betrieb trainiert die Gewichte nicht nach.

Ein Modellwert unter 10 % ist ein Prüfhinweis. Der Wert beschreibt die geschätzte Wahrscheinlichkeit der beobachteten Aktion im Kontext, keine Angriffswahrscheinlichkeit. Für das Beispiel wurden 152 synthetische Sitzungen mit 20 Ereignistypen verwendet. Die 32 Fälle in `eval.txt` dienten zur Wahl der Trainingsdauer. Im anschließend zusammengestellten [Kontrollsatz](examples/transformer/check.txt) wurde pro Fall ausschließlich das letzte Ereignis bewertet.

| Modell | Auffällige Folgen erkannt | Normale Folgen fälschlich markiert |
| --- | ---: | ---: |
| Smart PSA Event Transformer | 18 von 20 | 2 von 20 |
| Häufigkeitsmodell mit drei Vorgängern | 20 von 20 | 0 von 20 |
| Hybridentscheidung | 18 von 20 | 0 von 20 |

Im Kontrollsatz widersprachen sich die Modelle in vier Fällen. Die gemeinsame Entscheidung vermied die zwei Fehlmarkierungen des Transformers und übersah zwei Auffälligkeiten, die das Häufigkeitsmodell allein erkannt hatte. Alle ungewöhnlichen Schlussaktionen in diesem Satz sind Exporte. Beim zusätzlichen [Test mit MQTT und Kubernetes](examples/transformer/extra-check.txt) mit 12 Epochen erkannten alle drei Verfahren 6 von 6 ungewöhnlichen Aktionen. Das Häufigkeitsmodell markierte zusätzlich einen der sechs normalen Abläufe. Der Transformer und die Hybridentscheidung markierten keinen davon.

Das Beispieltraining enthält höchstens neun Vorgänger je Vorhersage. Die Ergebnisse erlauben keine Aussage zur Erkennungsrate im Feuerwehrnetz. Vor dem Messenger-Versand eigene Abläufe mit gesonderten Prüfdaten und im Vorschaumodus bewerten.

### Ein Modell vor Ort erweitern

Das [Demomodell im JSON-Format](examples/transformer/model.json) zeigt die Architektur, den vollständigen Wortschatz, alle 18 benannten Gewichtstensoren mit Dimensionen sowie Seed, Epochenzahl und Prüfsumme der Trainingsdaten. Der [Rechenkern](internal/transformer/network.go), das [Training](internal/transformer/train.go) und die [Bewertung](internal/transformer/model.go) sind in Go implementiert. Die Prüfung beim Laden erkennt fehlerhafte Dateien. Wer Modell und Prüfsumme ersetzen kann, kann auch die Prüfung umgehen. Sie belegt keine Herkunft.

Die Feuerwehr-IT kann die Ereignistypen in einer eigenen Textdatei erweitern. `-extra` kombiniert die geprüften lokalen Sitzungen mit der Basis und trainiert ein neues Modell von Grund auf. Der Wortschatz wächst automatisch. Die Gewichte müssen nicht von Hand bearbeitet werden. Neue Datenquellen benötigen zusätzlich einen Sammler, der solche Ereignisse liefert.

```sh
mkdir -p -m 700 local
cp -n examples/transformer/extra.txt local/normal.txt
cp -n examples/transformer/extra-check.txt local/pruefung.txt
./bin/monitor train -data examples/transformer/train.txt -extra local/normal.txt \
  -eval local/pruefung.txt -epochs 12 -out state/standort-v1.json
```

Die [Erweiterung](examples/transformer/extra.txt) zeigt MQTT und Kubernetes. Die 12 Epochen wurden an den beiliegenden Übungsfällen erprobt. Für den Betrieb die Kopien mit eigenen, anonymisierten Sitzungen und unabhängigen Prüffällen befüllen. Beispiele für Normalabläufe und Tests getrennt halten. Testzeilen beginnen mit `normal` oder `unusual`. Nach Prüfung kann die Zentrale mit `-model state/standort-v1.json` starten. Für den Hybridbetrieb zusätzlich mit `-training` eine Datei aus denselben geprüften Normalfolgen beider Trainingsdateien angeben. Neue Versionen unter neuem Namen ablegen, damit ein Neustart mit der vorherigen Datei möglich bleibt.

**Freigaben und Training sind getrennt.** Ein neuer erlaubter Zugriff wird über die Serververwaltung eingerichtet. Ein normales Trainingsbeispiel erteilt keine Berechtigung und hebt keinen Regelverstoß auf.

### Veröffentlichung und lokale Daten

Das öffentliche MIT-Projekt enthält Quellcode, synthetische Beispiele, das daraus trainierte Demomodell und bereinigte Flow-Vorlagen. Ein öffentliches Modell zeigt, welche Ereignisse und Muster bewertet werden. Auch ein Binärformat bietet dafür keinen Geheimschutz. Standortmodelle können Rückschlüsse auf lokale Abläufe zulassen.

Betriebsmodelle, Lernprofile, Kontoverzeichnisse, echte Trainingsdaten, Freigaben, Serverzugänge, Trigger-URLs und Logs bleiben privat. Für lokale Ergänzungen `local/`, für Modellversionen und Betriebszustand `state/` und für Zertifikate `private/` nutzen. Diese Verzeichnisse und die lokale `policy.json` sind von Git ausgenommen. Unter `examples/` ausschließlich synthetische Dateien pflegen. Für die Demo sind Beispielrichtlinie, Demomodell und synthetische Normalfolgen in die Programmdatei eingebettet.

Git-Ausschlüsse sind kein Zugriffsschutz. Dateirechte auf das Dienstkonto begrenzen und Sicherungen geschützt ablegen. Die Webverwaltung stellt keine Modelle oder Trainingsdateien zum Download bereit. Der Monitor übermittelt sie auch nicht an Smart PSA. Eine Akkreditierung gewährt keinen automatischen Zugriff auf Standortdaten. Hinweise zum Umgang mit Modellartefakten bietet [OWASP](https://cheatsheetseries.owasp.org/cheatsheets/Secure_AI_Model_Ops_Cheat_Sheet.html#3-model-storage-artifacts).

## GroupAlarm einrichten

Unter [GroupAlarm](http://127.0.0.1:8787/#groupalarm) gibt es zwei unabhängige Versandwege. Beide sind bei der Erstinstallation ausgeschaltet.

| Versandweg und Vorlage | Anlass | Einrichtung in GroupAlarm |
| --- | --- | --- |
| [Alarm-Flow](internal/console/groupalarm-flow.json) | Kritische Ereignisfolge, Verstoß gegen ein vorgegebenes Quellnetz oder eindeutiger Verstoß gegen manuelle Freigaben. | Im Schritt **Alarm auslösen** ausschließlich die IT-Bereitschaft festlegen. |
| [Messenger-Flow](internal/console/groupalarm-messenger-flow.json) | Mittleres oder hohes Risiko, ungewöhnliche Folge, Zugriff nach IP-Sperre, unklare Docker- oder MQTT-Aktion, fehlendes Konto, fehlende Client-ID oder fehlende erforderliche Quell-IP. | Unter **Messenger-Nachricht senden** den Chatraum festlegen. Die Vorlage enthält ausschließlich HTTP-Trigger, JSON-Parser, Messenger-Nachricht und Flow-Ende. |

Die Tabelle zeigt die Vorgaben. Unter **Alarmregeln** lässt sich pro Regel ein anderer Weg oder der Versand über beide Kanäle auswählen. Ein ausgeschalteter oder fehlgeschlagener Kanal leitet nichts an den anderen weiter. Einzelne Fehlversuche, Sperrungen und Entsperrungen bleiben standardmäßig lokal.

1. Gewünschte Vorlagen im Web herunterladen und einzeln als [eigene Flows importieren](https://docs.groupalarm.com/de/article/flows-cpcy18/). Die Vorlagen enthalten weder eine fremde Trigger-UUID noch vorgegebene Empfänger oder Chaträume.
2. Je Flow eine neue [HTTP-Trigger-URL](https://docs.groupalarm.com/de/article/elemente-des-flows-http-trigger-1gjx7io/) erzeugen und beim passenden Ziel hinterlegen. Beide URLs müssen verschieden sein. Die angemeldete Administration sieht auf der GroupAlarm-Seite die vollständigen URLs einschließlich aller Parameter. Die URLs vertraulich behandeln und bei Bildschirmfreigaben ausblenden.
3. Für eine Vorschau die Versandschalter ausgeschaltet lassen und die JSON-Daten unter **Ereignisse** prüfen. Im regulären Betrieb lassen sich Alarmversand und Messenger-Versand unabhängig einschalten. Auch beim ersten Speichern oder bei einer URL-Änderung ist das möglich. Jede Aktivierung beim Speichern einzeln bestätigen. Das Speichern selbst verschickt keine Testnachricht. Die gemeinsame Sperrzeit für Wiederholungen beträgt standardmäßig 300 Sekunden und ist von 1 bis 3600 Sekunden einstellbar.

Die Zentrale sendet einen JSON-POST mit `type`, `message`, `incident_id`, `host`, `platform`, `timestamp`, `service`, `action` und `reason`. Der Messenger verwendet `IT-Sicherheitswarnung` und übernimmt `message` als Chattext. Der Alarm verwendet `IT-Sicherheitsalarm` und zusätzlich die FloriaX-Buttonfelder. Kontoname, Quell-IP, Rohprotokolle und der Modellverlauf bleiben lokal.

Für ein eigenes Relay zusätzlich beim Start von `serve` beispielsweise `-relay-origin https://relay.intern:8443` angeben. Die Freigabe umfasst Schema, Host und Port. Im Web für Alarm und Messenger getrennte Pfade verwenden. Die URL-Pfade und ihre Parameter bleiben in der Statusansicht verborgen.

## Betrieb und Grenzen

- Lokale Sammler melden sich alle 30 Sekunden. Im Direktbetrieb gilt eine erfolgreiche Protokollabfrage als Kontakt. In `state/status.json` und der Übersicht erscheinen nach 90 Sekunden ohne Kontakt `missing` für bislang fehlende und `offline` für zuvor erreichbare Quellen. `partial` bedeutet, dass nur ein Teil der Quellen verbunden ist. Eine aktive Verbindung belegt keine vollständige Protokollierung. Ausgeschaltete SSH-Ziele werden nicht abgefragt. Beim Wiedereinschalten kann die Abfrage ältere Einträge ab der gespeicherten Position nachholen.
- Unterhalb der konfigurierten Schwelle bleiben Fehlanmeldungen lokal. Fehlende Angaben zum Konto oder zur erforderlichen Quell-IP lösen standardmäßig einen Prüfhinweis aus. Ein erfolgreicher Zugriff binnen 15 Minuten nach einer gemeldeten IP-Sperre ergibt einen Prüfhinweis.
- Unter `state/alerts` kennzeichnet der Dateinamenanfang `messenger-` eine Warnung. Die Endung `.accepted.json` bedeutet eine HTTP-Antwort mit 2xx. Ob die Bereitschaft erreicht wurde, in GroupAlarm prüfen. Bei `.pending.json` den Flow-Verlauf anhand der Vorgangs-ID abgleichen. Der Monitor wiederholt einen unklaren Versand nicht automatisch.
- Linux-Dienstpasswörter werden mit AES-GCM verschlüsselt in `state/settings.json` gespeichert. Der Schlüssel liegt in `state/ssh-password.key`. Wer beide Dateien lesen kann, kann die Passwörter wiederherstellen. Beide Dateien geschützt sichern. Bei Verlust des Schlüssels müssen die zusammengehörigen Dateien aus einer Sicherung wiederhergestellt werden. Die Weboberfläche liefert keine gespeicherten Passwörter zurück.
- `state/settings.json` enthält geheime Trigger-URLs und bei Schlüsselanmeldung privates SSH-Schlüsselmaterial in wiederherstellbarer Form. Die Datei ist nicht verschlüsselt. Unter Unix wird die Datei mit Modus `0600` geschrieben. Schlüssel, Konfiguration, Zustandsdateien und Protokolle auf das Dienstkonto beschränken. Unter Windows dafür die NTFS-ACLs setzen. Lokale Protokolle können Konten und IP-Adressen enthalten.
- Die Prüfung umfasst synthetische Ereignisse und lokale Tests. Die Anbindung realer Dienste, der Flow-Import und die Alarmzustellung vor Ort sind noch zu prüfen.

Copyright (c) 2026 Smart PSA GmbH · [MIT](LICENSE)
