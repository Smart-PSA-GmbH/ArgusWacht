<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Laufende Systemdienste

Unter **Übersicht → Server aufklappen** oder **Server → Einrichten** erscheinen die Quellen, ihr Status und die zugeordneten Dienste. SSH fragt einmal pro Minute den Dienstmanager ab, solange mindestens eine Quelle eingeschaltet ist. Lokale Sammler melden die Liste über die Quelle `native`. Linux benötigt systemd und `/usr/bin/systemctl`, Windows PowerShell mit `Get-Service`. Nach 150 Sekunden ohne Aktualisierung gilt die Liste als veraltet.

Bei eingeschalteten Quellen mit zugeordnetem Systemdienst ist die Ausfallerkennung automatisch aktiv. Unter **Zusätzliche Dienste überwachen** lassen sich pro Server bis zu 64 weitere laufende Dienste auswählen. Für jeden einen kurzen technischen Alias ohne Personenbezug vergeben, etwa `datenbank`. Die Zentrale verwendet den Alias für die Meldungen und braucht dafür keinen zusätzlichen Zugriff auf Protokolldateien. Falls später auch die passende Quelle eingeschaltet wird, hat sie Vorrang. Beim lokalen Client müssen `native` und mindestens eine Quelle für Systemanmeldungen aktiv sein. Die Demo unterstützt keine zusätzlichen Dienste.

1. Den Server einschalten und die erste Diensteliste abwarten. **Erkannt · aus** bedeutet, dass ein passender Dienst läuft. Die Erkennung allein aktiviert keine Ereignisquelle.
2. Bei SSH **Leserechte prüfen** wählen. Die Zentrale prüft die ausgeschaltete Zusatzquelle über die bestehende Verbindung. Sie speichert dabei keine Leseposition und sendet keine Ereignisse an die Alarmregeln. **Aus · Lesbar** bestätigt den Zugriff.
3. Den Schalter neben der gewünschten Quelle aktivieren. Der erste Abruf setzt die Position ans aktuelle Ende. Erst nach erfolgreichem Abruf steht dort **Überwacht**. Das Lesekonto benötigt weder `sudo` noch die Erlaubnis zum Starten oder Stoppen eines Dienstes.
4. Bei **Fehler** den angezeigten Pfad, das Dateiformat und die Leserechte prüfen. Andere Quellen bleiben eingeschaltet. Für eine eingeschaltete fehlerhafte SSH-Quelle folgt nach rund 25 Sekunden ein weiterer Versuch. **Teilweise** weist auf unvollständige Überwachung hin.

Ein lesbares Protokoll kann leer oder sein Export gestoppt sein. Bei SSH-Dateiquellen zeigt die Zentrale deshalb auch den Zeitpunkt des letzten gelesenen Ereignisses seit dem Verbindungsaufbau. Bei lokalen Sammlern zeigt sie den Kontakt je Quelle. Ein Schalter beeinflusst nur die Auswertung und Erfassung im Monitor. Die Zentrale ändert keine Berechtigungen und steuert keine Betriebssystemdienste. Unbekannte Dienste erscheinen separat ohne Ereignisquelle. Insbesondere belegt `containerd.service` allein keinen laufenden Docker-Export.

## Nginx und Apache

Unter **Übersicht → Server aufklappen** die gewünschte Quelle einzeln aktivieren. Vorher die [Webprotokolle datensparsam einrichten](../web-monitoring.md). Der lokale Client wertet sie vor Ort aus. Über SSH liest die Zentrale Protokollabschnitte einschließlich eventuell enthaltener personenbezogener Daten. Bei einer ausdrücklichen Pause beginnt der Webleser anschließend am neuen Dateiende.

**Alarmregeln → Webserver** enthält die Schwellwerte und Versandwege für HTTP-Ereignisse. Ein einzelner HTTP-Fehler zählt nicht als gescheiterte Kontoanmeldung. Unter **Alarmregeln → Ausfälle · Webserver** stehen die Fristen und Versandwege für den Dienststatus. Die Erreichbarkeit von außen wird dabei nicht getestet.

## Feste Lesepfade

Die Tabelle gilt für SSH und den [gemeinsamen lokalen Sammler](Sammler.md#ein-prozess-pro-server). Die IT richtet die angegebenen Exporte bei Bedarf vor Ort ein. Für Linux-Dateien über SSH werden eine POSIX-Shell, `/proc`, GNU `/usr/bin/stat` und `/usr/bin/dd` benötigt. Auf Windows erfolgt die Dateiabfrage über PowerShell in der Standard-Shell `cmd.exe`. Die Zentrale akzeptiert keine frei eingegebenen Shellbefehle oder Protokollpfade.

| Quelle | Linux | Windows |
| --- | --- | --- |
| Nginx | `/var/log/nginx/access.log` und `error.log` im selben Ordner | `C:\ProgramData\SmartPSA\nginx\access.log` und `error.log` im selben Ordner |
| Apache | `/var/log/apache2/access.log` und `error.log` im selben Ordner | `C:\ProgramData\SmartPSA\apache\access.log` und `error.log` im selben Ordner |
| Docker Events | `/var/log/smart-psa/docker.jsonl` oder die [Docker-CLI unter bestimmten Bedingungen](#docker-mit-einem-lesekonto) | `C:\ProgramData\SmartPSA\docker.jsonl` |
| MQTT mit Mosquitto | `/var/log/mosquitto/mosquitto.log` | `C:\ProgramData\SmartPSA\mosquitto.log` |
| Kubernetes-Audit | `/var/log/smart-psa/kubernetes.jsonl` | `C:\ProgramData\SmartPSA\kubernetes.jsonl` |
| Keycloak-Ereignisse | `/var/log/smart-psa/keycloak.jsonl` | `C:\ProgramData\SmartPSA\keycloak.jsonl` |
| Fail2Ban | `/var/log/fail2ban.log` | – |
| IPBan | – | `C:\IPBan\logfile.txt` |

Für JSONL je Zeile ein UTF-8-Objekt mit abschließendem Zeilenumbruch verwenden. Die Formate stehen bei [Anwendungen und Keycloak](Anwendungen-und-Keycloak.md) sowie [MQTT, Docker und Kubernetes](MQTT-Docker-Kubernetes.md). Ein Kubernetes-Dienst auf einem Knoten belegt keinen Zugriff auf die Auditprotokolle der Steuerungsebene. Die MQTT-Datei erwartet Mosquitto mit Unix-Zeitstempeln. Für andere Broker den separaten MQTT-Auditstrom verwenden. Fail2Ban und IPBan ohne Zeitzonenangabe werden bei SSH in der Lokalzeit der Zentrale interpretiert.

Die SSH-Zusatzquellen haben eigene Lesepositionen. Nach einem Verbindungsabbruch oder Neustart lesen sie an der letzten gesicherten Position weiter. Nach bewusstem Aus- und Einschalten beginnen sie am aktuellen Ende. Der Linux-Leser kann eine unkomprimierte Vorgängerdatei mit der Endung `.1` nachlesen. Nach anderen Rotationen oder einer Kürzung kann eine gemeldete Lücke eine Prüfung der archivierten Protokolle erfordern.

## Docker mit einem Lesekonto

Für den Dauerbetrieb empfiehlt sich der Export auf dem Docker-Host. Die [systemd-Vorlage](../../internal/console/smart-psa-docker-events.service) ist auch unter **Docker → Docker ohne zusätzliche Kontorechte einrichten** verfügbar. Sie verwendet einen separaten privilegierten Prozess mit Zugriff auf den lokalen Docker-Socket. Die Datei enthält Ereignistyp, Aktion, Container-ID, Name und Zeitstempel. Befehlsargumente und zusätzliche Labels bleiben aus der Datei heraus.

Der [Linux-Installer](Installation.md#dienstkonto-und-start) richtet den Export bei gewählter Docker-Quelle und laufender Docker Engine automatisch ein. Für einen bereits registrierten Client im Standardverzeichnis lässt sich die [Einrichtung nachholen](Installation.md#linux-clientdienst-reparieren).

Die folgenden Schritte beschreiben die manuelle Einrichtung auf einem Linux-Host mit systemd, Docker und einem vorhandenen Lesekonto `svc_monitor`. Den Kontonamen anpassen. Die Vorlage vor der Installation prüfen. Verzeichnis und Datei müssen unter Kontrolle der Administration stehen. Das Beispiel geht von einer neuen Einrichtung aus.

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

Danach das Dienstkonto neu verbinden und die Leserechte prüfen. Den Exportdienst mit `systemctl status smart-psa-docker-events.service` kontrollieren. Die [Beispielkonfiguration für logrotate](../../examples/smart-psa-docker-logrotate) begrenzt die Aufbewahrung und öffnet die Datei nach Rotation durch einen Neustart des Exports neu. Bei Unterbrechungen des Exports können Ereignisse fehlen. Die IT muss Speicherplatz, Rotation und laufenden Export überwachen.

Nur bei Linux-SSH und fehlender Exportdatei prüft die Zentrale, ob `/usr/bin/docker` bereits über den lokalen Socket `/var/run/docker.sock` Ereignisse lesen kann. Der Monitor fordert keine höheren Rechte an. Die [Docker-Gruppe gewährt Rechte auf Root-Niveau](https://docs.docker.com/engine/install/linux-postinstall/). Dem Lesekonto dafür keine Docker-Gruppenmitgliedschaft geben. Die CLI-Abfrage nutzt die Serverzeit mit GNU `date` und prüft etwa alle fünf Sekunden ein Zeitfenster. Docker hält [nur die letzten 256 Ereignisse](https://docs.docker.com/reference/cli/docker/system/events/) bereit. Bei hoher Last und Ausfällen sind Lücken möglich, auch wenn durch Filter weniger Einträge zurückkommen. Um von der CLI auf einen neuen Dateiexport zu wechseln, die Docker-Quelle nach Einrichtung aus- und wieder einschalten.
