<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Mindestanforderungen

Die Zentrale kann Ereignisse vollständig auf der CPU verarbeiten und trainiert ihr Modell dort. Sie braucht weder GPU noch Python, Ollama, externe Modellgewichte oder eine Cloud-API. Mit fertiger Binärdatei entfällt die Go-Installation. Für den Build aus dem Quellcode gilt **Go 1.26.0 oder neuer**. Beim ersten Build werden die Go-Module aus `go.mod` benötigt.

Für die [Linux-Installation aus dem Quellcode](Installation.md#aus-dem-quellcode-installieren) mit `./install.sh` sind Bash, systemd und für die Dienstregistrierung Administratorrechte erforderlich. Das Skript kann eine passende Go-Version im eigenen Benutzerkonto einrichten. Für den [direkten Browserzugriff im LAN](Installation.md#browserzugriff-im-lan) eine feste private LAN-IP der Zentrale reservieren und bei Verwendung eines DNS-Namens dessen Auflösung auf der Zentrale und am Arbeitsplatz prüfen.

Die regulären Linux-Programme für Zentrale und Client benötigen glibc einschließlich des dynamischen Laders. Wer ein statisches Linux-Programm für ein System ohne glibc benötigt, kann mit `CGO_ENABLED=0 go build -tags cpuonly -o monitor .` bauen. Bei diesem Build entfallen der GPU-Schalter und der USB-Zugriff für das [Funkspektrum](Funkspektrum.md).

Für **Lernen → GPU verwenden** benötigt ihr auf dem Server eine geeignete GPU, eine OpenCL-Laufzeit mit Compiler für OpenCL C 1.2 und Gerätezugriff für das Dienstkonto. Windows x64, Linux AMD64 und ARM64 sowie macOS Intel und Apple Silicon enthalten die Anbindung. Die tatsächliche Eignung prüft die [Zentrale](Ereignis-Transformer.md#gpu-der-zentrale) vor der Nutzung. Der Speicher des Treibers kommt zu den CPU-Richtwerten hinzu.

| Komponente | Technische Voraussetzungen |
| --- | --- |
| Zentrale | Passendes 64-Bit-Programm für Linux, Windows oder macOS, schreibbares privates Datenverzeichnis, synchronisierte Uhr und ein aktueller Browser mit JavaScript für die Verwaltung |
| Docker-Variante | Linux-Container auf AMD64 oder ARM64, Docker mit BuildKit und Compose, eigenes persistentes Volume, feste private IPv4-Adresse des Hosts. TCP 8788 für HTTPS, 9443 für Sammler und 9643 für die optionale App |
| ArgusWacht App | Android ab API 24 oder iOS ab 15, Kamera, WLAN mit Zugriff auf die Zentrale und erlaubte Mitteilungen. Vor dem Umstieg auf das neue Meldungsformat die [App aktualisieren](Updates.md). Die iOS-Standardversion benötigt für den Empfang die geöffnete App. [Freigaben für den Hintergrundbetrieb](../../mobile/README.md#plattformen) beachten. |
| Linux als Ziel | OpenSSH mit Anmeldeereignissen im systemd-Systemjournal, `journalctl` mit JSON-Ausgabe, `--output-fields` und Cursor-Unterstützung, Leserechte für das Systemjournal |
| Windows als Ziel | Windows Server 2016 oder neuer für den lokalen Sammler, `wevtutil.exe`, aktive Anmeldeüberwachung für Erfolg und Fehler sowie Leserechte auf das Sicherheitsprotokoll mit Ereignissen 4624 und 4625 |
| Direktzugriff ohne Sammler | Zusätzlich SSH-Server mit Ed25519-Hostschlüssel und privater Adresse oder einzeln freigegebenem öffentlichem Ziel. Linux unterstützt Schlüssel- oder Passwortanmeldung und benötigt `/usr/bin/journalctl`. Windows verwendet Schlüsselanmeldung. Für Windows Server ab 2019 ist die integrierte [OpenSSH-Serverfunktion](https://learn.microsoft.com/en-us/windows-server/administration/openssh/openssh_install_firstuse) mit Standard-Shell `cmd.exe` vorgesehen. |
| Nginx und Apache | Für jede ausgewählte Quelle lesbare `access.log` und `error.log` an den [festen Lesepfaden](Dienste.md#feste-lesepfade). Common oder Combined mit numerischer Quelladresse. Für Ausfallmeldungen über den Dienststatus die Systemdienste abfragen lassen. |
| Weitere Quellen | Für Fail2Ban und IPBan die jeweilige lesbare Logdatei. Für Keycloak, Docker Events, Kubernetes-Audit und Anwendungen einen vertrauenswürdigen JSON-Zeilenstrom. Für MQTT ein lesbares Mosquitto-Protokoll oder Broker-Auditdaten. Die [festen Lesepfade](Dienste.md#feste-lesepfade) lassen sich über SSH oder einen lokalen Sammler auswerten. Eigene JSON-Anwendungen und alternative Broker-Auditströme benötigen einen lokalen Sammler. |
| GroupAlarm (optional) | Berechtigung zum Einrichten von Flows, separater HTTP-Trigger je Versandweg und die passenden Empfänger bzw. ein Chatraum. Für den lokalen Empfang per App genügt das eigene Netz. |

Bei einem Build mit Go 1.26 gelten für die Go-Laufzeit mindestens macOS 12, Windows Server 2016 beziehungsweise Linux-Kernel 3.2. Diese [Plattformgrenzen von Go](https://go.dev/wiki/MinimumRequirements) sagen nichts über die vorhandenen Logquellen oder die Sicherheitswartung des Betriebssystems aus. Für den Betrieb eine vom Hersteller gepflegte Version einsetzen.

## Hardware und Speicherbedarf

Als **Startgröße für einen kleinen Pilotbetrieb** sind zusätzlich zum Betriebssystem folgende freie Ressourcen vorgesehen. Eine belastbare Untergrenze bei vielen Servern oder hoher Ereignisrate wurde noch nicht gemessen.

| Rolle | CPU | Freier Arbeitsspeicher | Freier Speicherplatz |
| --- | --- | --- | --- |
| Zentrale mit Beispielmodell | 1 vCPU | 512 MiB | 1 GiB für Programm und ersten Zustand, zusätzlich Platz für die Ereignishistorie |
| Lokaler Sammler | 1 geteilter CPU-Kern | 128 MiB je laufender Quelle | 50 MiB für Programm, Zertifikate und Lesepositionen, zuzüglich Quellprotokolle |
| Ziel mit Direktzugriff | Bereits vorhandener SSH-Dienst und Systemwerkzeuge | Kein zusätzlicher Monitor-Prozess auf dem Ziel | Platz für den öffentlichen Schlüssel und die Systemprotokolle |

Der macOS-Build für Apple Silicon belegt mit eingebettetem SQLite rund 19 MiB, das [Beispielmodell](../../examples/transformer/model.json) rund 181 KiB. Für den Dauerbetrieb zusätzlichen Platz für die Ereignisdatenbank, Logrotation, Sicherungen und Versandbelege einplanen. Den tatsächlichen Zuwachs im Pilotbetrieb messen und die [Aufbewahrungsfristen](Sicherheitsvorfaelle.md#aufbewahrung-der-sicherheitsvorfälle) darauf abstimmen.

## Erforderliche Verbindungen

| Richtung | Standardport | Verwendung |
| --- | --- | --- |
| Browser → Zentrale | TCP 8787 | Lokal per HTTP auf `127.0.0.1`. Linux-Dienst optional mit `-web-ip` zusätzlich per HTTPS im LAN. Firewall auf das Verwaltungsnetz beschränken |
| Browser → Docker-Host | TCP 8788 | [Webverwaltung mit Docker Compose](../docker.md) per HTTPS auf der privaten Host-IP |
| Mobilgerät → Zentrale | TCP 8787, mit Docker standardmäßig 8788 | [Persönliche Anmeldung und App-Übersicht](Benutzer.md#app-verbinden) über den HTTPS-Zugang im LAN. Bei abweichender Konfiguration gilt der Port im QR-Code. |
| Mobilgerät → Zentrale | TCP 9643 | [Lokale Alarmierung per App](../../mobile/README.md) per HTTPS, optional |
| Sammler → Zentrale | TCP 9443 | TLS 1.3 für Sammler und die [Kopplung](Installation.md#client-per-nummer-koppeln). Der Nummernvergleich benötigt eine direkte TLS-Verbindung mit ALPN. Neue Clientanfragen verwenden `arguswacht-request/1`, gezielte Kopplungen `arguswacht-pair/1`. |
| Zentrale → GitHub | TCP 443 | [Server-Updates](Updates.md) prüfen und nach Freigabe beziehen. Ziele sind `api.github.com`, `github.com` und die Download-Hosts `release-assets.githubusercontent.com` und `objects.githubusercontent.com`. |
| Zentrale → Zielserver | TCP 22, konfigurierbar | Nur für per SSH abgefragte Rechner |
| Zentrale → Kontoverzeichnis | TCP 636 oder 443 | Optional für LDAPS oder Keycloak über HTTPS |
| Zentrale → öffentliche Statusseiten | TCP 443 | Optional für die gewählten [Anbieter](Anbieterstatus.md), mit DNS-Auflösung |
| Zentrale → app.groupalarm.com | TCP 443 | HTTPS-POST bei aktivem Alarm- oder Messenger-Versand, alternativ das explizit freigegebene Relay |

Nur die für den gewählten Betrieb benötigten Verbindungen freigeben. Bei ausschließlichem SSH-Zugriff kann der Sammlereingang von `serve` auf `127.0.0.1:9443` bleiben. Compose veröffentlicht die drei Ports an der angegebenen Host-IP. DNS-Namen müssen von der Zentrale aus auflösbar sein. Jeder Zielserver wird einzeln eingerichtet.
