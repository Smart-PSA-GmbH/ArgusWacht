<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Lokaler Sammler mit Zertifikat

Ein neuer nativer Client kann [seine Aufnahme direkt anfragen](Installation.md#client-per-nummer-koppeln). Dafür in der Zentrale unter **Server** für fünf Minuten **Neue Clientanfragen zulassen** einschalten und im Terminal die Aufnahme per Nummer bestätigen. Die folgenden Schritte beschreiben die manuelle Einrichtung.

Beim [Hinzufügen des Servers](Server.md) die Option **Lokaler Sammler mit Zertifikat** und die gewünschten Quellen auswählen. Nach dem Speichern unter **Einrichten** die [Kopplung per Nummernvergleich](Installation.md#client-per-nummer-koppeln) starten. Alternativ das Zertifikat-ZIP einmalig abrufen. Es enthält den privaten Sammlerschlüssel. Geschützt zum Ziel übertragen. Der [Installationsassistent](Installation.md) liest das ZIP direkt. Nur für die manuellen Sammlerbefehle den Ordner `identity` neben dem Programm entpacken. Die Downloadkopie sicher entfernen. Die Zentrale speichert das öffentliche Zertifikat für diesen Alias. Eine Neuausstellung ersetzt ausschließlich diesen Zugang und schaltet die Überwachung für ihn aus. Die [Sammlerbefehle](#sammler-starten) gelten je Quelle.

## Sammler starten

**Bereits als Dienst eingerichtet?** Bei der Installation als Linux-Dienst startet `arguswacht-client.service` automatisch. Den Status mit `systemctl status arguswacht-client.service --no-pager` prüfen. Bei bestehenden Installationen den registrierten Dienst mit seinen Zertifikaten und Lesepositionen weiterverwenden. Ältere [Linux-Dienste könnt ihr auf ArgusWacht umstellen](Linux-Migration.md). Die folgenden Beispiele sind für die manuelle Einrichtung eines neuen Sammlers gedacht.

### Ein Prozess pro Server

Auf jedem Server läuft ein lokaler Sammler mit einem eigenen Zertifikat. Die Zentrale überwacht die Lebenszeichen, wertet Ereignisse über mehrere Rechner hinweg aus und steuert die [Benachrichtigung](GroupAlarm.md) per App und optional über GroupAlarm. Jeder Sammler verbindet sich ausschließlich ausgehend zur Zentrale. Er benötigt keine SSH-Anmeldedaten anderer Rechner. Es gibt eine zentrale Auswertung ohne automatischen Wechsel auf eine Ersatz-Zentrale.

1. In der Zentrale pro Rechner **Lokaler Sammler mit Zertifikat** auswählen, Systemanmeldungen und die gewünschten Quellen ankreuzen. Den Client unter **Einrichten** koppeln. Für die folgenden manuellen Befehle das Zertifikat-ZIP verwenden und nur das zu diesem Rechner gehörende Verzeichnis `identity` übertragen.
2. Auf dem jeweiligen Rechner unter einem Lesekonto starten. Die Option `-sources` begrenzt die lokal zulässigen Quellen. Für Dateiquellen gelten die [festen Lesepfade](Dienste.md#feste-lesepfade). Eine Datenquelle pro Server nur einmal betreiben.
3. In der Zentrale den Server einschalten und die einzelnen Quellen prüfen. Später erkannte Dienste lassen sich direkt im Web hinzufügen. Bereits lokal zugelassene Quellen starten dann beim nächsten Abruf.

Linux und Raspberry Pi mit 64-Bit-Linux können beispielsweise folgendes Programm ausführen.

```sh
./monitor collect -server 10.40.0.10:9443 -sources native,docker,mqtt,fail2ban
```

Für den manuellen Hintergrundbetrieb liegt die systemd-Vorlage `arguswacht-collector.service` im [Beispielordner](../../examples/). Kontoname, Installationspfad, Adressangabe und Quellen anpassen. Die Vorlage liest die Zertifikate aus `/etc/arguswacht/identity` und verwendet `/var/lib/arguswacht` als Arbeitsverzeichnis. Für eine eigene Linux-ARM64-Binärdatei im Projektverzeichnis `GOOS=linux GOARCH=arm64 go build -trimpath -o bin/linux-arm64/monitor .` ausführen. Für einen Raspberry Pi mit einem [64-Bit-Betriebssystem](https://www.raspberrypi.com/software/operating-systems/) diese Datei als `monitor` auf das Gerät übertragen.

Unter Windows kann der gemeinsame Sammler als Konsolenprozess laufen.

```powershell
.\monitor.exe collect -server 10.40.0.10:9443 -sources native,ipban,docker
```

Für den Windows-Dienst `ArgusWachtCollector` verwendet die IT die [Installationsvorlage](../../examples/install-collector.ps1) unter Windows PowerShell 5.1. Die Vorlage registriert den Dienst für den automatischen Start und eine Ereignisquelle im Anwendungsprotokoll. Die [Windows-Dienstverwaltung](https://learn.microsoft.com/en-us/powershell/module/microsoft.powershell.management/new-service?view=powershell-5.1) übernimmt den Start und das Beenden. Vorab folgende Verzeichnisse mit passenden NTFS-Rechten vorbereiten.

- `%ProgramFiles%\ArgusWacht\monitor.exe` nur durch die Administration änderbar.
- `%ProgramData%\ArgusWacht\identity` mit dem persönlichen Sammlerzertifikat dieses Rechners. Nur das Dienstkonto und die zuständige Administration dürfen den privaten Schlüssel lesen.
- `%ProgramData%\ArgusWacht\state\group` mit Schreibzugriff für das Dienstkonto. Für die verwendeten Protokolle benötigt das Konto Leserechte und für den Dienst die Berechtigung **Anmelden als Dienst**.

Beispiel für die administrative Windows PowerShell nach Prüfung der Vorlage. Die erste Ausführung mit `-WhatIf` zeigt die geplante Änderung. Für die Registrierung dieselbe Zeile ohne `-WhatIf` ausführen und danach `Start-Service -Name ArgusWachtCollector` verwenden.

```powershell
$account = Get-Credential -UserName 'WACHE\svc_monitor' -Message 'Dienstkonto des lokalen Sammlers'
.\install-collector.ps1 -Server '10.40.0.10:9443' -Sources native,ipban,docker -Credential $account -WhatIf
```

Die Zentrale stellt über den mTLS-Eingang die eingeschalteten Quellennamen und für Webprotokolle die aktuelle Freigabeversion für das jeweilige Clientzertifikat bereit. Alle zehn Sekunden gleicht der Sammler diese mit seiner lokalen Auswahl ab. Kann er die Auswahl nicht abrufen, pausiert er die Webleser. Die übrigen laufenden Leser bleiben aktiv. Ohne erste erfolgreiche Abfrage startet kein Leser. Die Zentrale kann über diesen Weg keine Befehle oder Dateipfade vorgeben.

Die Leser melden sich unabhängig. Bei einem Fehler erhält die Zentrale eine Fehlermeldung ohne Protokollinhalt. Der Sammler startet den betroffenen Leser nach 30 Sekunden erneut. Die Positionen stehen in `state/group/<Quelle>.cursor`. Nach einer Pause können frühere Einträge nachgeliefert werden. Bei `nginx` und `apache` beginnt eine neue Freigabe am aktuellen Dateiende. Bei einer Verbindungsunterbrechung mit unveränderter Freigabe gilt die letzte bestätigte Position. Die Gruppenoption unterstützt `native`, `nginx`, `apache`, `docker` über einen Dateiexport, `mqtt` mit Mosquitto, `kubernetes`, `keycloak` und je nach System `fail2ban` oder `ipban`. Für eigene Anwendungsschnittstellen liest die Gruppenquelle `json` die Datei `/var/log/arguswacht/applications.jsonl` oder `C:\ProgramData\ArgusWacht\applications.jsonl`. Die Dienstnamen müssen den eingetragenen Anwendungen entsprechen. Für abweichende Dateipfade und Datenströme über die Standardeingabe bleibt der Einzelbetrieb verfügbar.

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
