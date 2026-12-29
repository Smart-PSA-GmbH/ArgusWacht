<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Laufende Systemdienste

Unter **Übersicht → Server aufklappen** oder **Server → Einrichten** erscheinen die Quellen, ihr Status und die zugeordneten Dienste. SSH fragt einmal pro Minute den Dienstmanager ab, solange mindestens eine Quelle eingeschaltet ist. Lokale Sammler melden die Liste über die Quelle `native`. Linux benötigt systemd und `/usr/bin/systemctl`, Windows PowerShell mit `Get-Service`. Nach 150 Sekunden ohne Aktualisierung gilt die Liste als veraltet.

Bei eingeschalteten Quellen mit zugeordnetem Systemdienst ist die Ausfallerkennung automatisch aktiv. Unter **Zusätzliche Dienste überwachen** lassen sich pro Server bis zu 64 weitere laufende Dienste auswählen. Für jeden einen kurzen technischen Alias ohne Personenbezug vergeben, etwa `datenbank`. Die Zentrale verwendet den Alias für die Meldungen und braucht dafür keinen zusätzlichen Zugriff auf Protokolldateien. Falls später auch die passende Quelle eingeschaltet wird, hat sie Vorrang. Beim lokalen Client müssen `native` und mindestens eine Quelle für Systemanmeldungen aktiv sein. Die Demo unterstützt keine zusätzlichen Dienste.

1. Den Server einschalten und die erste Diensteliste abwarten. **Erkannt · aus** bedeutet, dass ein passender Dienst läuft. Die Erkennung allein aktiviert keine Ereignisquelle.
2. Bei SSH **Leserechte prüfen** wählen. Die Zentrale prüft die ausgeschaltete Zusatzquelle einmal über die bestehende Verbindung. Sie speichert dabei keine Leseposition und sendet keine Ereignisse an die Alarmregeln. **Aus · Lesbar** bestätigt den Zugriff. **Aus · Fehler** zeigt die fehlgeschlagene Prüfung zur angegebenen Uhrzeit. Die Quelle bleibt ausgeschaltet. Nach der Korrektur die Prüfung erneut starten.
3. Den Schalter neben der gewünschten Quelle aktivieren. Der erste Abruf setzt die Position ans aktuelle Ende. Erst nach erfolgreichem Abruf steht dort **Überwacht**. Das Lesekonto benötigt weder `sudo` noch die Erlaubnis zum Starten oder Stoppen eines Dienstes.
4. Bei **Fehler** den angezeigten Pfad, das Dateiformat und die Leserechte prüfen. Andere Quellen bleiben eingeschaltet. Für eine eingeschaltete fehlerhafte SSH-Quelle folgt nach rund 25 Sekunden ein weiterer Versuch. **Teilweise** weist auf unvollständige Überwachung hin.

Ein lesbares Protokoll kann leer oder sein Export gestoppt sein. Bei SSH-Dateiquellen zeigt die Zentrale deshalb auch den Zeitpunkt des letzten gelesenen Ereignisses seit dem Verbindungsaufbau. Bei lokalen Sammlern zeigt sie den Kontakt je Quelle. Bei gekoppelten Linux-Clients kann der Docker-Schalter zusätzlich den [lokal vorbereiteten Export starten](Installation.md#docker-sammler-über-die-zentrale-einschalten). Ohne die lokale Freigabe zeigt die Zentrale den erforderlichen Einrichtungsschritt an. Unbekannte Dienste erscheinen separat ohne Ereignisquelle. Insbesondere belegt `containerd.service` allein keinen laufenden Docker-Export.

Bei eingeschalteter Docker-Quelle kann ArgusWacht auch [MQTT-Broker in Docker erkennen](MQTT-Docker-Kubernetes.md#mqtt-broker-in-docker). Für die eigentliche MQTT-Überwachung braucht das Lesekonto zusätzlich Zugriff auf das Brokerprotokoll.

## Nginx und Apache

Unter **Übersicht → Server aufklappen** die gewünschte Quelle einzeln aktivieren. Vorher die [Webprotokolle datensparsam einrichten](../web-monitoring.md). Der lokale Client wertet sie vor Ort aus. Über SSH liest die Zentrale Protokollabschnitte einschließlich eventuell enthaltener personenbezogener Daten. Bei einer ausdrücklichen Pause beginnt der Webleser anschließend am neuen Dateiende.

**Alarmregeln → Webserver** enthält die Schwellwerte und Versandwege für HTTP-Ereignisse. Ein einzelner HTTP-Fehler zählt nicht als gescheiterte Kontoanmeldung. Unter **Alarmregeln → Ausfälle · Webserver** stehen die Fristen und Versandwege für den Dienststatus. Die Erreichbarkeit von außen wird dabei nicht getestet.

### Nginx-Leserechte unter Ubuntu

Für SSH müssen **beide** Dateien auf dem Zielserver vorliegen, auch wenn Nginx in einem Container läuft. Die Mitgliedschaft in `systemd-journal` gibt darauf keinen Zugriff. In den Beispielen `svc_monitor` durch das SSH-Konto ersetzen.

```sh
sudo namei -l /var/log/nginx/access.log /var/log/nginx/error.log
```

Das folgende Beispiel gilt für bereits zugängliche Verzeichnisse und zwei reguläre Dateien mit Modus `0640` wie `www-data:adm`. Es setzt das Paket `acl` voraus. Nur für diese Dateien Leserechte erteilen. Die Option `-n` erhält die bestehende Rechte-Maske.

```sh
for log in /var/log/nginx/access.log /var/log/nginx/error.log; do
  if [ -f "$log" ] && [ ! -L "$log" ] && [ "$(stat -c %a "$log")" = 640 ]; then
    sudo setfacl -n -m u:svc_monitor:r-- "$log" || break
    sudo -u svc_monitor sh -c ': < "$1"' sh "$log" && echo "$log lesbar"
  else
    echo "$log prüfen, Rechte unverändert"
  fi
done
```

Unter **Server → Einrichten → Nginx** die **Leserechte prüfen**. Bei der Rotation können neue Dateien ohne die Freigabe entstehen. In der bestehenden Nginx-Logrotation nach dem Neuanlegen dieselbe gezielte Freigabe für beide Dateien wiederholen. Den vorhandenen Befehl zum Wiederöffnen der Protokolle beibehalten und nach der nächsten Rotation erneut prüfen.

## Feste Lesepfade

Die Tabelle gilt für SSH und den [gemeinsamen lokalen Sammler](Sammler.md#ein-prozess-pro-server). Die IT richtet die angegebenen Exporte bei Bedarf vor Ort ein. Für Linux-Dateien über SSH werden eine POSIX-Shell, `/proc`, GNU `/usr/bin/stat` und `/usr/bin/dd` benötigt. Auf Windows erfolgt die Dateiabfrage über PowerShell in der Standard-Shell `cmd.exe`. Die Zentrale akzeptiert keine frei eingegebenen Shellbefehle oder Protokollpfade.

| Quelle | Linux | Windows |
| --- | --- | --- |
| Nginx | `/var/log/nginx/access.log` und `error.log` im selben Ordner | `C:\ProgramData\ArgusWacht\nginx\access.log` und `error.log` im selben Ordner |
| Apache | `/var/log/apache2/access.log` und `error.log` im selben Ordner | `C:\ProgramData\ArgusWacht\apache\access.log` und `error.log` im selben Ordner |
| Docker Events | `/var/log/arguswacht/docker.jsonl` oder die [Docker-CLI unter bestimmten Bedingungen](#docker-mit-einem-lesekonto) | `C:\ProgramData\ArgusWacht\docker.jsonl` |
| MQTT mit Mosquitto | `/var/log/mosquitto/mosquitto.log` | `C:\ProgramData\ArgusWacht\mosquitto.log` |
| Kubernetes-Audit | `/var/log/arguswacht/kubernetes.jsonl` | `C:\ProgramData\ArgusWacht\kubernetes.jsonl` |
| Keycloak-Ereignisse | `/var/log/arguswacht/keycloak.jsonl` | `C:\ProgramData\ArgusWacht\keycloak.jsonl` |
| Fail2Ban | `/var/log/fail2ban.log` | – |
| IPBan | – | `C:\IPBan\logfile.txt` |

Fehlt die jeweilige Datei unter dem neuen Namen, prüfen die Sammler den [bisherigen Lesepfad](Linux-Migration.md#bestehende-protokollexporte). Existiert die neue Datei, hat sie Vorrang. Bei fehlenden Leserechten den Zugriff auf diese Datei und ihre übergeordneten Ordner prüfen.

Für JSONL je Zeile ein UTF-8-Objekt mit abschließendem Zeilenumbruch verwenden. Die Formate stehen bei [Anwendungen und Keycloak](Anwendungen-und-Keycloak.md) sowie [MQTT, Docker und Kubernetes](MQTT-Docker-Kubernetes.md). Ein Kubernetes-Dienst auf einem Knoten belegt keinen Zugriff auf die Auditprotokolle der Steuerungsebene. Die MQTT-Datei erwartet Mosquitto mit Unix-Zeitstempeln. Für andere Broker den separaten MQTT-Auditstrom verwenden. Fail2Ban und IPBan ohne Zeitzonenangabe werden bei SSH in der Lokalzeit der Zentrale interpretiert.

Die SSH-Zusatzquellen haben eigene Lesepositionen. Nach einem Verbindungsabbruch oder Neustart lesen sie an der letzten gesicherten Position weiter. Nach bewusstem Aus- und Einschalten beginnen sie am aktuellen Ende. Der Linux-Leser kann eine unkomprimierte Vorgängerdatei mit der Endung `.1` nachlesen. Nach anderen Rotationen oder einer Kürzung kann eine gemeldete Lücke eine Prüfung der archivierten Protokolle erfordern.

## Docker mit einem Lesekonto

Für den Dauerbetrieb empfiehlt sich der Export auf dem Docker-Host. Die systemd-Vorlage [arguswacht-docker-events.service](../../internal/console/arguswacht-docker-events.service) ist auch unter **Docker → Docker ohne zusätzliche Kontorechte einrichten** verfügbar. Sie verwendet einen separaten privilegierten Prozess mit Zugriff auf den lokalen Docker-Socket. Die Datei enthält Ereignistyp, Aktion, Container-ID, Name und Zeitstempel. Befehlsargumente und zusätzliche Labels bleiben aus der Datei heraus.

**Mit Linux-Client** bereitet der [Installer](Installation.md#dienstkonto-und-start) den Export bei laufender Docker Engine automatisch vor. Bei gewählter Docker-Quelle startet der Export sofort. Andernfalls könnt ihr [Docker in der Zentrale einschalten](Installation.md#docker-sammler-über-die-zentrale-einschalten). Für einen bereits registrierten Client lässt sich die Vorbereitung mit `./install.sh --enable-docker` nachholen.

**Über SSH ohne Client** richtet die Administration den Export einmal auf dem überwachten Docker-Host ein. Die Zentrale liest mit dem SSH-Konto nur die Datei. Läuft bereits ein Export, den bestehenden Dienst und seine Rotation prüfen. Bei einer [Umstellung auf ArgusWacht](Linux-Migration.md) kann das Skript den Standardexport übernehmen. Für dieselbe Quelle nur einen Exportdienst betreiben.

Für eine **neue Einrichtung** mit systemd, `/usr/bin/docker`, lokalem Docker-Socket und `logrotate` die [Dienstdatei](../../internal/console/arguswacht-docker-events.service) und die [Logrotation](../../examples/arguswacht-docker-logrotate) auf den Docker-Host kopieren. Beide Vorlagen prüfen und im Ordner mit diesen Dateien arbeiten. `svc_monitor` durch das SSH-Konto ersetzen. Die Gruppe und der Exportordner werden hier neu angelegt.

```sh
sudo groupadd --system arguswacht-logs &&
sudo mkdir -m 0750 /var/log/arguswacht &&
sudo chgrp arguswacht-logs /var/log/arguswacht &&
sudo install -o root -g arguswacht-logs -m 0640 /dev/null /var/log/arguswacht/docker.jsonl &&
sudo usermod -aG arguswacht-logs svc_monitor &&
sudo install -o root -g root -m 0644 arguswacht-docker-events.service /etc/systemd/system/ &&
sudo install -o root -g root -m 0644 arguswacht-docker-logrotate /etc/logrotate.d/arguswacht-docker &&
sudo systemctl daemon-reload &&
sudo systemctl enable --now arguswacht-docker-events.service
```

Den Dienst und die Leserechte prüfen, ohne Ereignisse auszugeben.

```sh
systemctl is-active arguswacht-docker-events.service
sudo -u svc_monitor sh -c ': < /var/log/arguswacht/docker.jsonl' && echo 'Export lesbar'
```

Nach der Gruppenänderung die [SSH-Verbindung der Zentrale erneuern](SSH.md#systemjournal-unter-ubuntu). Bei ausgeschalteter Docker-Quelle **Leserechte prüfen** wählen. Bei **Aus · Lesbar** die Quelle einschalten. Eine leere Datei kann bereits lesbar sein. Beim nächsten regulären Containerereignis den Eingang kontrollieren.

Die regelmäßige Ausführung von `logrotate` sicherstellen. Die Vorlage begrenzt die Aufbewahrung, legt die Datei mit den gleichen Gruppenrechten neu an und startet den Exportdienst nach der Rotation neu. Bei Unterbrechungen des Exports können Ereignisse fehlen. Die IT muss Speicherplatz, Rotation und laufenden Export überwachen.

Nur bei Linux-SSH und fehlender Exportdatei prüft die Zentrale, ob `/usr/bin/docker` bereits über den lokalen Socket `/var/run/docker.sock` Ereignisse lesen kann. Der Monitor fordert keine höheren Rechte an. Die [Docker-Gruppe gewährt Rechte auf Root-Niveau](https://docs.docker.com/engine/install/linux-postinstall/). Dem Lesekonto dafür keine Docker-Gruppenmitgliedschaft geben. Die CLI-Abfrage nutzt die Serverzeit mit GNU `date` und prüft etwa alle fünf Sekunden ein Zeitfenster. Docker hält [nur die letzten 256 Ereignisse](https://docs.docker.com/reference/cli/docker/system/events/) bereit. Bei hoher Last und Ausfällen sind Lücken möglich, auch wenn durch Filter weniger Einträge zurückkommen. Um von der CLI auf einen neuen Dateiexport zu wechseln, die Docker-Quelle nach Einrichtung aus- und wieder einschalten.
