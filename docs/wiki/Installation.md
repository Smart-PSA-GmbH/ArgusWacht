<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Installation als Zentrale oder Client

[Linux-Dienst aus dem Projektordner installieren](#aus-dem-quellcode-installieren) · [Laufende Zentrale öffnen](#linux-zentrale-öffnen) · [Fertiges Paket als Dienst installieren](#installation-als-systemdienst) · [Paket im Browser einrichten](#einrichtung-im-browser) · [Updates](Updates.md)

## Aus dem Quellcode installieren

**Linux mit systemd, auch Raspberry Pi.** Auf dem Linux-Rechner im eigenen Benutzerkonto beginnen. Wer das Projekt schon geklont hat, führt für eine **neue** Installation im Projektordner nur `./install.sh` aus. Für den direkten [Browserzugriff im LAN](#browserzugriff-im-lan) beim ersten Aufruf `./install.sh -web-ip 10.40.0.10` mit der eigenen privaten LAN-IP verwenden.

```sh
git clone https://github.com/Smart-PSA-GmbH/ArgusWacht.git
cd ArgusWacht
./install.sh
```

**1 Zentrale (Server)** wählen und [den Server einrichten](#zuerst-den-server-einrichten). Für einen neuen Client **2 Client** wählen und die [Aufnahme direkt anfragen](#client-per-nummer-koppeln). Der Installer erstellt das Programm, richtet den gewählten Linux-Dienst ein und startet ihn. Bei der Zentrale prüft er zusätzlich, ob die lokale Webverwaltung antwortet.

**Schon installiert?** Direkt die [Linux-Zentrale öffnen](#linux-zentrale-öffnen) oder die [bestehende Installation aktualisieren](Updates.md). Im Projektordner entsteht bei diesem Installationsweg keine Datei `./monitor`. Ein weiterer Start entfällt.

Das [Skript](../../install.sh) unterstützt Linux mit systemd und macOS auf AMD64 und ARM64. Es liest die Mindestversion aus `go.mod`. Fehlt ein passendes Go, lädt es die zur Plattform passende Version von [go.dev](https://go.dev/dl/), prüft vor dem Entpacken die hinterlegte SHA-256-Prüfsumme und installiert Go unter `~/.local/share/arguswacht/` oder `$XDG_DATA_HOME/arguswacht/`. Weitere Aufrufe verwenden diese Kopie wieder. Die systemweite Go-Installation und der Suchpfad bleiben unverändert.

Für den ersten Build braucht ihr Internetzugriff auf die Go-Module. Bei fehlenden Download-Werkzeugen bietet das Skript unter Linux im Terminal die Installation über APT oder DNF an. Startet das Skript ohne vorangestelltes `sudo`. Nach dem Build ruft es den Dienstassistenten selbst mit `sudo` auf. Für eine Installation im eigenen Benutzerkonto ohne Dienst `./install.sh --no-service` verwenden.

## Installation als Systemdienst

Mit einem **fertigen Paket** das Archiv in einen administrativ geschützten Ordner entpacken und das Terminal dort öffnen. Für eine neue Installation auf Linux und macOS `sudo ./monitor install` verwenden. Beim [Aufruf aus dem Quellcode](#aus-dem-quellcode-installieren) übernimmt `./install.sh` diesen Schritt bereits. Unter Windows eine administrative PowerShell öffnen und `.\monitor.exe install` aufrufen. Ohne Dienst reicht `./monitor install` oder `.\monitor.exe install` aus einem normalen Benutzerkonto. Für den manuellen Build mit vorhandenem Go vorab `go build -trimpath -o monitor .` bzw. `go build -trimpath -o monitor.exe .` ausführen.

| Rolle | Aufgabe | Plattformen |
| --- | --- | --- |
| **1 Server** | Webverwaltung, Freigaben, Verhaltensanalyse, Alarmregeln, Benachrichtigung per App und optional über GroupAlarm | Linux einschließlich Raspberry Pi mit 64-Bit-Linux, Windows, macOS |
| **2 Client** | Ein Dienst liest die freigegebenen Quellen dieses Rechners und meldet sie an die Zentrale | Linux einschließlich Raspberry Pi mit 64-Bit-Linux, Windows |

Wer ohne Client überwachen möchte, richtet nach Schritt 3 der [Servereinrichtung](#zuerst-den-server-einrichten) den [Direktzugriff per SSH](SSH.md) ein und fährt mit Schritt 5 fort.

## Zuerst den Server einrichten

Der Terminal-Installer legt den Inhaber der Webverwaltung standardmäßig als `admin` an. Für einen eigenen Namen den Assistenten mit `./install.sh -owner leitung` oder aus einem fertigen Linux-Paket mit `sudo ./monitor install -owner leitung` starten. Die Option gilt nur für die Zentrale. Bei einem bereits belegten Webport zusätzlich etwa `-web 8789` angeben.

1. **1 Zentrale (Server)** wählen. Die eigene feste LAN-IP oder einen DNS-Namen eingeben, zum Beispiel `10.40.0.10` oder `zentrale.wache.example:9443`. Der Name muss am Server auf eine eigene Netzwerkadresse zeigen. Clients müssen diese Adresse erreichen können. Genau dieser Name oder diese IP steht im neuen Zertifikat. Ohne Portangabe gilt TCP 9443.
2. **Dienstkonto** und einen neuen Installationsordner wählen. Bei Auswahl eines Dienstkontos startet der Installer unter Linux den Systemdienst automatisch. Unter macOS und Windows den ausgegebenen Startbefehl verwenden. Ohne Dienst im **neuen Ordner** `./monitor start` oder `.\monitor.exe start` ausführen. Die Konfiguration liegt neben dem installierten Programm in `installation.json`. Die Installation kontaktiert keine Clients und startet keine Überwachung.
3. Die [Linux-Zentrale öffnen](#linux-zentrale-öffnen) oder unter Windows und macOS am Server die [lokale Webverwaltung](http://127.0.0.1:8787/) aufrufen. Ab `v0.1.0-rc.5` steht in `private/admin-password.txt` im Installationsordner ein einmaliger Einrichtungscode. Für die [erste Anmeldung](Benutzer.md#nach-der-terminalinstallation) unter **Owner-Passwort festlegen** den Code und zweimal ein eigenes Passwort eingeben. Danach seid ihr direkt angemeldet.
4. Unter **Server → Neue Clientanfragen zulassen** die [direkte Aufnahme](#neuen-rechner-direkt-anmelden) ermöglichen. Alternativ unter **Server → Server hinzufügen** den Zielrechner mit passendem Betriebssystem anlegen. **Lokaler Sammler mit Zertifikat (Client)** wählen und die gewünschten Quellen markieren. Unter **Einrichten** die [Kopplung starten](#client-per-nummer-koppeln). Als Alternative unter **Alternativ mit Zertifikat-ZIP einrichten** die Serveradresse ablesen und **Zertifikat erstellen und herunterladen** wählen.
5. [Alarmregeln](Alarmregeln.md) und [Benachrichtigung](GroupAlarm.md) auf dem Server konfigurieren. Bei der Erstinstallation sind die lokale Alarmierung per App und die beiden optionalen GroupAlarm-Flows ausgeschaltet. Auf dem Server läuft die adaptive Analyse. Für den [Hybridbetrieb](Ereignis-Transformer.md#hybridbetrieb) vor dem Start die geprüften Dateien `private/model.json` und `private/training.txt` für das Dienstkonto lesbar bereitstellen. Jede Datei funktioniert auch einzeln.

## Linux-Zentrale öffnen

Nach der Erfolgsmeldung läuft die Zentrale bereits als Dienst. Direkt **auf der Zentrale** [http://127.0.0.1:8787/](http://127.0.0.1:8787/) öffnen. Auf einem anderen Rechner zeigt `127.0.0.1` auf diesen Rechner selbst. Für den Zugriff vom Arbeitsplatz aus die [HTTPS-Adresse im LAN](#browserzugriff-im-lan) verwenden.

Den einmaligen Einrichtungscode auf der Zentrale in einem geschützten Terminal anzeigen. Bei eigenem Installationsordner gilt der vom Installer angezeigte Pfad.

```sh
sudo cat /opt/arguswacht-server/private/admin-password.txt
```

Bei einer älteren Installation den [bisherigen Ordner der Zentrale](Linux-Migration.md#bisherige-namen) einsetzen.

Beim ersten Aufruf zeigt **Owner-Passwort festlegen** den Inhabernamen an (standardmäßig `admin`). Dort einmal den Code eingeben. Der Code allein gewährt keinen Zugriff. Das eigene Passwort zweimal eingeben. Es muss sich vom Code unterscheiden, mindestens 16 Zeichen lang sein und darf höchstens 1024 Byte umfassen. Mit **Passwort speichern und anmelden** öffnet sich die Webverwaltung.

Bei einer [bestehenden Zentrale](Benutzer.md#bestehende-zentrale-aktualisieren) mit dem selbst gesetzten Passwort anmelden. Bei fehlendem Code oder verlorenem Zugang hilft der [lokale Passwort-Reset](Benutzer.md#passwort-zurücksetzen).

Antwortet die Zentrale auch lokal nicht, zuerst [Dienststatus und Protokoll prüfen](Betrieb.md#linux-zentrale-startet-immer-wieder).

## Browserzugriff im LAN

Die Linux-Zentrale bietet mit `-web-ip` zusätzlich zum lokalen HTTP-Zugang eine HTTPS-Adresse im LAN an. Am Arbeitsplatz reicht ein Browser.

1. Eine feste private IP für die Zentrale vorsehen, beispielsweise per DHCP-Reservierung. Im Beispiel ist das `10.40.0.10`. Diese Adresse in den Befehlen durch die eigene Server-IP ersetzen. Die Firewall für TCP 8787 auf das Verwaltungsnetz beschränken.
2. Als Serveradresse für Clients zum Beispiel `zentrale.wache.example:9443` verwenden. Der Name muss auf der Zentrale und am Arbeitsplatz auf die reservierte IP zeigen. Der Server übernimmt ihn bei der Installation ins Zertifikat. Bei einer vorhandenen Zentrale den dort eingetragenen Namen beibehalten.
3. Im Projektordner auf der Zentrale **einen** der folgenden Befehle wählen. Bei einer bestehenden Installation vorher [Sicherung und Update vorbereiten](Updates.md#linux-zentrale-aktualisieren).

| Situation | Befehl |
| --- | --- |
| Neue Zentrale mit systemd | `./install.sh -web-ip 10.40.0.10` |
| Bestehender Linux-Dienst im Standardordner | `./install.sh --update-server -web-ip 10.40.0.10` |

Das Update ersetzt das Programm. Ein laufender Prozess übernimmt die Änderung beim nächsten Dienststart. Wenn systemd bereits automatisch neue Startversuche unternimmt, den nächsten Versuch abwarten.

Die vom Installer ausgegebene HTTPS-Adresse öffnen, im Beispiel `https://zentrale.wache.example:8787/`. Steht im Zertifikat die IP statt eines DNS-Namens, die angezeigte IP-Adresse verwenden. **Vor der ersten Anmeldung** den SHA-256-Fingerabdruck des Serverzertifikats in den Zertifikatsdetails des Browsers mit der Ausgabe auf der Zentrale vergleichen. Bei Abweichungen die Verbindung abbrechen. Name und Fingerabdruck lassen sich auf der Zentrale auch nachträglich anzeigen. Bei älteren Installationen den [bisherigen Ordner](Linux-Migration.md#bisherige-namen) einsetzen.

```sh
sudo openssl x509 -in /opt/arguswacht-server/private/server/cert.pem -noout -subject -ext subjectAltName -fingerprint -sha256
```

**Optional per SSH.** Ist ausschließlich der lokale Webzugang eingerichtet und besteht bereits ein SSH-Zugang, kann der Arbeitsplatz diesen weiterleiten. Den folgenden Befehl am Arbeitsplatz ausführen und `benutzer@server` durch das eigene SSH-Ziel ersetzen.

```sh
ssh -N -o ExitOnForwardFailure=yes -L 127.0.0.1:18787:127.0.0.1:8787 benutzer@server
```

Das Terminal offen lassen und am Arbeitsplatz [http://127.0.0.1:18787/](http://127.0.0.1:18787/) öffnen. Strg+C beendet die Weiterleitung.

## Einrichtung im Browser

Für die interaktive Einrichtung **ohne Systemdienst** aus einem [Release-Kandidaten](Rollout.md) das passende Paket in einen neuen, geschützten und beschreibbaren Ordner entpacken. Dort den Assistenten mit `./monitor setup` oder unter Windows mit `.\monitor.exe setup` starten. Der Befehl `./monitor setup -web 8789` ermöglicht beim ersten Start einen anderen freien Port.

1. Im Browser auf dem Gerät [http://127.0.0.1:8787/](http://127.0.0.1:8787/) öffnen. Vor der Rollenwahl im Anmeldedialog des Browsers (HTTP Basic) `admin` und den Einrichtungscode aus `arguswacht-data/private/admin-password.txt` eingeben. Bei Bedarf die [optionale SSH-Weiterleitung](#browserzugriff-im-lan) verwenden.
2. Für die **Zentrale** die eigene Adresse für Sammler, den Port der Webverwaltung und den Benutzernamen des Inhabers (Owner) festlegen. Der Vorschlag ist `admin`. Das eigene Passwort zweimal eingeben. Es muss sich vom Code unterscheiden, mindestens 16 Zeichen lang sein und darf höchstens 1024 Byte umfassen. Bei **Client** die Adresse der Zentrale, das individuelle ZIP und die gewünschten Quellen angeben. Auf dem Mac steht die Zentrale zur Verfügung.
3. Nach der Bestätigung startet die gewählte Rolle im Vordergrund. An der Zentrale mit dem gewählten Namen und dem selbst festgelegten Passwort anmelden. Anschließend [persönliche Benutzerkonten anlegen](Benutzer.md#rechte-vergeben). Beim Client endet die Weboberfläche. Kontakt und erste Daten in der Zentrale kontrollieren.

Weitere Starts mit demselben Programm verwenden die gespeicherte Rolle. Die Webeinrichtung speichert das gesamte Verzeichnis `arguswacht-data/` neben der Programmdatei. Dieses Verzeichnis beim Update behalten. Für [Docker](../docker.md) gelten die HTTPS-Adresse und der Datenpfad im Volume.

## Client per Nummer koppeln

### Neuen Rechner direkt anmelden

Mit dem Terminal-Installer unter Linux oder Windows kann ein neuer Rechner seine Aufnahme selbst anfragen. Beide Seiten brauchen eine Version mit dieser Funktion. Die Zentrale muss laufen und ihr Client-Port muss erreichbar sein.

1. Auf dem Zielrechner `./install.sh` starten, mit einem fertigen Paket `sudo ./monitor install` oder unter Windows in einer administrativen PowerShell `.\monitor.exe install`. **2 Client** wählen und die IP oder den DNS-Namen aus der Zentrale eingeben, z. B. `10.40.0.10`. Der Standardport ist 9443.
2. In der angemeldeten Webverwaltung **Server → Neue Clientanfragen zulassen** einschalten. Der Schalter ist normalerweise aus. Die Freigabe gilt für einen Rechner und endet spätestens nach fünf Minuten, einschließlich beider Bestätigungen.
3. Am Client den ZIP-Pfad leer lassen und Enter drücken. Quellen, Dienstkonto und Installationsordner wählen. Die Voreinstellung `native` umfasst Systemanmeldungen und die Diensteliste. Für eigene JSON-Anwendungen den Server vorher mit seinen Anwendungen einrichten und den nächsten Abschnitt verwenden.
4. Die Anfrage erscheint in der geöffneten Zentrale auch auf anderen Reitern. Rechnername, Alias, Betriebssystem, Quell-IP und Quellen prüfen. Der Client gibt die Angaben bis auf die von der Zentrale beobachtete IP selbst an. **Alle acht Ziffern mit dem Terminal vergleichen.** Unbekannte Anfragen und abweichende Nummern ablehnen. Bei Übereinstimmung **Annehmen** anklicken und im Terminal mit `j` bestätigen.
5. Die Zentrale speichert den Server und sein öffentliches Clientzertifikat. Der private Schlüssel bleibt auf dem Client. Mit `native` erscheint eine einmalige Liste der laufenden Dienste. Unter Linux startet der Installer den Systemdienst automatisch. Bei Windows oder einer Installation ohne Dienst den angezeigten Startbefehl verwenden. Anschließend die Überwachung in der Zentrale einschalten und den ersten Kontakt prüfen. Zusätzliche Quellen bleiben bis zur jeweiligen Freigabe aus.

Die Meldung erscheint in der Webverwaltung. Sie löst keine externe Alarmierung aus. Bei Abbruch vor der zweiten Bestätigung wird kein Server angelegt. Für einen neuen Versuch die Freigabe wieder öffnen. Ein bereits verwendeter Alias ist gesperrt. Bei einer Neuinstallation den bestehenden Server gezielt koppeln. Für einen anderen Rechner einen eigenen Namen wählen, etwa mit `./install.sh -request -server 10.40.0.10 -name keller`. Bei einem Hostnamen wie `localhost` schlägt der Installer automatisch einen Alias mit Zufallskennung vor.

### Bereits angelegten Rechner koppeln

Mit diesem Weg legt die Zentrale den Alias und die Quellen fest. Vor dem ersten Build auf langsameren Rechnern zunächst `./install.sh` starten und **2 Client** wählen. So bleibt die Wartezeit für Download und Build außerhalb der fünf Minuten.

1. In der Zentrale unter **Server → Einrichten** am vorgesehenen Rechner **Kopplung starten** wählen. Pro Zentrale kann jeweils eine Kopplung für fünf Minuten offen sein.
2. Im bereits geöffneten Installer die vollständige **Kopplungsadresse** aus der Zentrale einfügen. Alternativ den angezeigten Befehl für `./install.sh` oder Windows PowerShell kopieren. Der Befehl enthält die Adresse der Zentrale, ihren CA-Fingerabdruck, den Alias, eine zeitlich begrenzte Kennung und die ausgewählten Quellen. Bei einer fertigen Linux-Programmdatei `sudo ./monitor install` starten, **Client** wählen und die Kopplungsadresse einfügen.
3. Dienstkonto und Installationsordner wählen. Der Client erzeugt seinen privaten Schlüssel lokal und verbindet sich über den Client-Port der Zentrale (standardmäßig TCP 9443). Die Zentrale zeigt die ankommende IP-Adresse und dieselbe achtstellige Nummer wie der Client.
4. **Alle acht Ziffern vergleichen.** Nur bei Übereinstimmung auf dem vorgesehenen Rechner **Nummer stimmt überein · Koppeln** in der Zentrale anklicken. Bei abweichenden Nummern oder unbekannten Anfragen abbrechen. Für einen neuen Versuch eine neue Kopplungsadresse holen.
5. Den [Dienststart](#dienstkonto-und-start) prüfen, in der Zentrale die Überwachung einschalten und den ersten Kontakt kontrollieren.

Die Zentrale speichert das öffentliche Clientzertifikat. Bei **Client neu koppeln** bleibt der bisherige Zugang bis zur Bestätigung gültig. Eine Bestätigung ersetzt ihn und pausiert die Überwachung für diesen Rechner. Bereits funktionierende ZIP-Installationen können unverändert weiterlaufen. Die Browser-Ersteinrichtung auf dem Client und der Docker-Client verwenden weiterhin das ZIP.

### Linux-Client für SSH, sudo und die Diensteliste

Im Projektordner `./install.sh -sources native` aufrufen. **2 Client** wählen, die Adresse der Zentrale eingeben und bei geöffneter Freigabe den ZIP-Pfad mit Enter überspringen. Für einen bestehenden Server die Kopplungsadresse einfügen. Für den ZIP-Weg die Serveradresse mit Port und danach den vollständigen Pfad zur ungeöffneten ZIP-Datei eingeben, etwa `/home/benutzer/identity-wache-1.zip`. Die Quellenauswahl ist damit erledigt. **1 Eigenes Dienstkonto** wählen und den vorgeschlagenen Ordner bestätigen. Der Installer startet den Client und prüft den Dienststatus. Bei Bedarf zeigt `systemctl status arguswacht-client.service --no-pager` Details an.

In der Zentrale **Systemanmeldungen** aktivieren und unter **Server → Einrichten** den Kontakt kontrollieren. Weitere Hinweise zu [Quellen und Leserechten](#dann-die-clients-verbinden) beachten.

## Dann die Clients verbinden

1. Den Client [per Nummer koppeln](#client-per-nummer-koppeln) oder das persönliche ZIP mit dem privaten Schlüssel geschützt zum Client übertragen. Für die ZIP-Installation **Client** wählen, die Serveradresse aus Schritt 4 und den Pfad zur ungeöffneten ZIP-Datei eingeben. Keine Webadresse, kein Admin-Passwort und keine GroupAlarm-Daten eingeben. Die Zentrale prüft die tatsächliche Zuordnung beim Verbindungsaufbau.
2. **auto** lässt die bisher unterstützten Quellen ohne Webprotokolle zu. Nginx und Apache erfordern eine ausdrückliche Auswahl, etwa `native,nginx` oder `native,docker,apache`. Für die Diensteliste und Systemanmeldungen `native` einschließen. Der Client fragt alle zehn Sekunden ab, welche dieser Quellen die Zentrale freigeschaltet hat. Die Zentrale kann über diesen Weg keine beliebigen Pfade oder Befehle vorgeben.
3. Dienstkonto wählen und den [Dienststart](#dienstkonto-und-start) prüfen. Anschließend die Überwachung in der Zentrale einschalten. Unter **Server → Einrichten** den Kontakt und den Zustand jeder Quelle prüfen. Erkannte Dienste bleiben einzeln schaltbar. Die ZIP-Kopie nach der Einrichtung geschützt entfernen.
4. Für Nginx, Apache, Docker, MQTT, Kubernetes, Keycloak, Anwendungsereignisse und Fail2Ban bzw. IPBan die [festen Lesepfade](Dienste.md#feste-lesepfade) beachten. Ein laufender Dienst allein liefert noch keine Auditereignisse. Den [Docker-Export auf Linux-Clients](#docker-sammler-über-die-zentrale-einschalten) kann der Dienstassistent vorbereiten. Nach einer Dateirotation die Leserechte kontrollieren.

## Dienstkonto und Start

Die interaktive Installation mit Administratorrechten schlägt **1 Eigenes Dienstkonto** vor. **2 Bestehendes Dienstkonto** ist für vorbereitete Lesekonten gedacht. **0 Ohne Dienst** installiert das Programm in einem neuen Ordner. Das Betriebssystemkonto ist unabhängig von den [Benutzern der Webverwaltung](Benutzer.md). Ein vorhandenes Konto wird bei der Neuanlage unter Linux oder macOS nicht übernommen.

Für neue Dienste gelten folgende Namen und Standardordner.

- **Linux mit systemd** verwendet `/opt/arguswacht-server` oder `/opt/arguswacht-client`. Die Neuanlage über [useradd](https://man7.org/linux/man-pages/man8/useradd.8.html) ergibt ein Systemkonto mit demselben Namen wie der Dienst, ohne Homeverzeichnis und mit `nologin`. Nur der Client mit `native` erhält über seine systemd-Unit Zugriff auf das Systemjournal. Für unterstützte vorhandene Logdateien versucht das Skript beim neuen Konto gezielt [Leserechte per ACL](https://man7.org/linux/man-pages/man1/setfacl.1.html) zu setzen. Für eigene ACLs und nicht von root kontrollierte Verzeichnisse gibt es einen Prüfhinweis. Bei beiden Dienstkonto-Optionen lädt der Installer die systemd-Konfiguration neu, aktiviert `arguswacht-server.service` oder `arguswacht-client.service` für den Systemstart, startet den Dienst und prüft, ob er läuft.
- **Docker unter Linux** benötigt eine laufende lokale Docker Engine mit `/usr/bin/docker` und `/var/run/docker.sock`. Der Dienstassistent bereitet den separaten Export, Leserechte und Logrotation vor. Er installiert fehlende Hilfspakete wie `acl`, `logrotate` und `util-linux` bei Bedarf über APT oder DNF. Bei gewählter Docker-Quelle startet der Export gleich. Sonst wartet er auf die [Aktivierung in der Zentrale](#docker-sammler-über-die-zentrale-einschalten). Eigene Exporte bleiben erhalten.
- **Windows mit Windows PowerShell 5.1** verwendet unter `%ProgramFiles%` den Ordner `ArgusWacht-server` oder `ArgusWacht-client`. Die Windows-Skriptrichtlinie muss das lokale Registrierungsskript erlauben. Die Standardwahl verwendet ein [virtuelles Windows-Dienstkonto](https://learn.microsoft.com/en-us/windows-server/identity/ad-ds/manage/understand-service-accounts) namens `NT SERVICE\ArgusWachtServer` bzw. `NT SERVICE\ArgusWachtCollector`. Nur beim neuen Clientkonto mit `native` richtet der Assistent die Mitgliedschaft in der lokalen Gruppe [Event Log Readers](https://learn.microsoft.com/en-us/windows-server/identity/ad-ds/manage/understand-security-groups#event-log-readers) ein. Auf Domänencontrollern die Rechte manuell vergeben. Für vorhandene Exportdateien erhält das neue Clientkonto Leserechte. Docker erfordert hier einen laufenden Export nach `C:\ProgramData\ArgusWacht\docker.jsonl`. Für bestehende Konten `DOMÄNE\Benutzer` im Anmeldedialog wählen und **Anmelden als Dienst** sowie Leserechte vorbereiten. Nach der Registrierung `Start-Service -Name ArgusWachtServer` bzw. `Start-Service -Name ArgusWachtCollector` verwenden. Beim nächsten Systemstart startet der Dienst automatisch.
- **macOS** unterstützt die Serverrolle. Die Dienstinstallation unter `/Library/ArgusWacht` verwendet ein lokales Standardkonto. Bei Neuanlage fragt macOS nach dem Passwort für `arguswachtserver` und nach der Freigabe. Die Registrierung erfolgt als LaunchDaemon `de.arguswacht.server`. Zum Start `sudo /bin/launchctl bootstrap system /Library/LaunchDaemons/de.arguswacht.server.plist` ausführen oder den nächsten Systemstart abwarten.

**Ältere Installationen** behalten bei einem [Update](Updates.md) Dienstnamen, Konto und Ordner. Für Linux mit systemd gibt es ab `v0.1.0-rc.7` eine [freiwillige Umstellung auf ArgusWacht](Linux-Migration.md). Unter Windows und macOS weiterhin die vor Ort registrierten Namen und Pfade verwenden.

Bei einem Abbruch nach der Kontoanlage können Konto, Dienst oder einzelne Rechte bereits bestehen. Die ausgegebene Meldung prüfen. Der Installer löscht keine vorhandenen Benutzer oder Dienste. Nur ein vertrauenswürdiges Programm in einem administrativ geschützten Verzeichnis für die systemweite Installation verwenden.

## Bestehende Clients aktualisieren

Wenn die Zentrale bereits eine Version und einen aktuellen Kontakt unter **Server → Client-Updates** zeigt, genügt die [Freigabe in der Zentrale](Updates.md#client-aktualisieren). Auch ein Client mit `v0.1.0-rc.3` kann das signierte Update empfangen. Nur ältere Installationen ohne Updater brauchen die [einmalige Nachrüstung](Rollout.md#client-updates-über-die-zentrale).

## Docker-Sammler über die Zentrale einschalten

1. Zentrale und gekoppelten Linux-Client auf mindestens `v0.1.0-rc.6` [aktualisieren](Updates.md). Die Überwachung für den Rechner einschalten.
2. Unter **Server → Einrichten** den Rechner öffnen und **Docker** einschalten. Ist die Quelle schon eingeschaltet, bleibt sie aktiv. Der Client ruft den Quellenplan alle zehn Sekunden über seine bestehende Verbindung ab.
3. Meldet der Client eine fehlende lokale Freigabe, auf **diesem Linux-Client** einmalig im aktualisierten Projektordner ausführen.

```sh
./install.sh --enable-docker
```

Der Befehl benötigt einmalig Administratorrechte auf dem Client und funktioniert auch bei [älteren Standardinstallationen](Linux-Migration.md#bisherige-namen). Der Client läuft dabei weiter und bleibt gekoppelt. Ihr braucht dafür weder Go noch einen neuen Build. Bei später installierter Docker Engine lässt sich die Vorbereitung auf diesem Weg nachholen.

Der Client erkennt die Freigabe beim nächsten Abruf. Bei Bedarf löst er über eine leere Datei eine fest eingerichtete systemd-Pfadeinheit aus. Nur der separate Exportdienst spricht mit Docker. Der Sammler liest `/var/log/arguswacht/docker.jsonl`. Für [bestehende Exporte](Linux-Migration.md#bestehende-protokollexporte) gilt der bisherige Pfad, solange die neue Datei fehlt. Das Dienstkonto braucht weder die Docker-Gruppe noch `sudo`. Keine Befehle oder Dateipfade werden von der Zentrale übermittelt.

Unter **Server → Einrichten** die Rückmeldung und den Kontakt der Docker-Quelle prüfen. Bei fehlender Engine zuerst Docker auf dem Client prüfen. Wenn Docker in der Zentrale ausgeschaltet wird, endet das Einlesen. Der separate Export und die Logrotation können lokal weiterlaufen. Für SSH- und Windows-Quellen gelten die [festen Lesepfade](Dienste.md#feste-lesepfade).

## Linux-Clientdienst reparieren

Bei einem systemd-Client im aktuellen oder [bisherigen Standardordner](Linux-Migration.md#bisherige-namen) lässt sich die Einrichtung nachholen. Dazu im aktualisierten Projektordner auf dem Client ausführen.

```sh
./install.sh --repair
```

Bei gewählter Docker-Quelle holt das Skript den fehlenden Export samt Abhängigkeiten nach. Es aktiviert die Dienste und prüft ihren Status. Bereits laufende Dienste bleiben in Betrieb. Programm, Konfiguration und Zertifikate bleiben erhalten. Du musst den Client weder neu bauen noch erneut koppeln.

Unter **Server → Einrichten** den Kontakt und den Zustand der gewählten Quellen kontrollieren. Eine Meldung über fehlende Protokolle von MQTT, Kubernetes, Keycloak oder Fail2Ban betrifft die jeweilige Quelle. Die Auswahl `auto` installiert diese Anwendungen nicht.

## Linux-Clientdienst entfernen

Zuerst die Überwachung dieses Rechners in der Zentrale ausschalten, damit die Wartung keinen Ausfallalarm auslöst. Für den systemd-Dienst im aktuellen oder [bisherigen Standardordner](Linux-Migration.md#bisherige-namen) im Projektordner ausführen.

```sh
./install.sh --uninstall
```

Nach Bestätigung stoppt und deaktiviert das Skript den registrierten Clientdienst. Es verschiebt die Dienstdatei und den Installationsordner einschließlich Zertifikaten und Lesepositionen in ein neues, nur für root zugängliches Verzeichnis unter `/opt`. Bei `arguswacht-client.service` heißt es `arguswacht-client-backup.*`. Den ausgegebenen Pfad aufbewahren. Die Sicherung enthält den privaten Schlüssel. Fehlt die Dienstdatei bereits, bleibt ein eventuell vorhandener Installationsordner unverändert. Für die Deinstallation ist kein Go erforderlich.

Das Dienstkonto und bestehende Dateirechte bleiben erhalten. Bei erneuter Einrichtung **2 Bestehendes Dienstkonto** auswählen und den bisherigen Kontonamen angeben, bei aktuellen Installationen standardmäßig `arguswacht-client`. Die vom Installer angelegte Pfadeinheit wird entfernt. Ein separater Docker-Exportdienst kann unabhängig weiterlaufen. Bei dauerhafter Außerbetriebnahme auch den Zugang in der Zentrale widerrufen und verbleibende Rechte, Sicherungen und Exporte prüfen.

## Vorgaben für die Installation

Mit `-role` entfallen die Fragen nach Rolle, Adresse und Ordner. Dann ist `-account none` voreingestellt. Für die Dienstregistrierung `-account new` oder `-account existing` angeben. Betriebssystemdialoge können weiterhin erforderlich sein. Die folgenden Beispiele gelten für entpackte Linux-Pakete auf zwei getrennten Rechnern und eine bereits ausgestellte ZIP-Datei auf dem Client.

```sh
sudo ./monitor install -role server -server 10.40.0.10 -account new
sudo ./monitor install -role client -server 10.40.0.10 -zip ./identity-wache-1.zip -sources auto -account new
```

Der Assistent richtet eine **neue** Installation ein. Vorhandene Ordner bleiben unverändert. Bestehende Zentralen weiter mit ihren bisherigen Zertifikaten und Daten starten. Ein bisher nur auf `127.0.0.1:9443` gebundener Server ist für andere Rechner unerreichbar. Für externe Clients müssen Empfangsadresse und Serverzertifikat passen. Vor Änderungen an einer bestehenden Zentrale Zertifikate, Einstellungen und Lernprofile sichern.
