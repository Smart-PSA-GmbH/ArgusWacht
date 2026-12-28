<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Benutzer und Passwörter

Jede Zentrale hat einen **Inhaber** (Owner). Er richtet die persönlichen Zugänge zur Webverwaltung ein. Die Konten gelten nur für diese Zentrale. Sammler melden sich mit ihrem eigenen Zertifikat an.

## Erste Anmeldung

Ab `v0.1.0-rc.5` legt ihr das Passwort des Inhabers bei der Einrichtung selbst fest. **Der Einrichtungscode allein gewährt keinen Zugriff auf die Webverwaltung.** Das eigene Passwort muss sich vom Code unterscheiden, mindestens 16 Zeichen lang sein und darf höchstens 1024 Byte umfassen.

### Nach der Terminalinstallation

1. Die [Webverwaltung der Zentrale öffnen](Installation.md#linux-zentrale-öffnen). Den einmaligen Einrichtungscode auf der Zentrale aus `private/admin-password.txt` im Installationsordner ablesen. Die Datei enthält den Code im Klartext. Den Code vertraulich behandeln.
2. Unter **Owner-Passwort festlegen** den bei der [Installation](Installation.md#zuerst-den-server-einrichten) gewählten Inhabernamen prüfen. Standard ist `admin`. Bei `./install.sh -owner leitung` oder `sudo ./monitor install -owner leitung` lautet der Name `leitung`. Ein zusätzlicher Zugang als `admin` entsteht dabei nicht.
3. Den Code einmal und das eigene Passwort zweimal eingeben. **Passwort speichern und anmelden** wählen. Danach seid ihr direkt angemeldet. Für spätere Anmeldungen gelten der Inhabername und das eigene Passwort.

### Mit Webassistent oder Docker

Vor der Rollenwahl öffnet der Browser einen Anmeldedialog für den Assistenten (HTTP Basic). Dort `admin` als Benutzernamen und den Einrichtungscode als Passwort eingeben. Beim [Webassistenten](Installation.md#einrichtung-im-browser) steht der Code in `arguswacht-data/private/admin-password.txt` neben dem Programm. Bei [Docker](../docker.md#erster-start) den Code im Container abrufen.

Für **Zentrale** den Inhabernamen wählen und im Assistenten das eigene Passwort zweimal eingeben. Danach mit dem gewählten Namen und diesem Passwort an der Zentrale anmelden. Die Zugangsdaten des Assistenten gelten nur für die Einrichtung.

**Docker ohne Assistent.** Bei einem leeren Volume mit `ARGUSWACHT_ROLE=server` erscheint direkt **Owner-Passwort festlegen** für `admin`. Den Einrichtungscode im Container abrufen und wie [nach der Terminalinstallation](#nach-der-terminalinstallation) einmal eingeben. Das eigene Passwort zweimal eintragen und **Passwort speichern und anmelden** wählen.

### Bei manuellem Start

Beim [manuellen Start mit `serve`](Server.md#zentrale-manuell-starten) wie bisher das Passwort für den Inhaber `admin` beim ersten Start über `MONITOR_ADMIN_PASSWORD` setzen.

### Spätere Anmeldungen

Die Anmeldung im Browser eröffnet eine lokale Sitzung für bis zu zwölf Stunden. An gemeinsam genutzten Rechnern anschließend **Abmelden** wählen. Bestehende Skripte können weiterhin HTTP Basic mit einem lokalen Konto verwenden. Im LAN die HTTPS-Adresse der [installierten Linux-Zentrale](Installation.md#browserzugriff-im-lan) oder der [manuell gestarteten Zentrale](Serverliste.md#verwaltung-im-lan-für-die-manuelle-einrichtung) nutzen.

## App verbinden

Ein persönlicher QR-Code meldet euer Gerät an und richtet bei entsprechender Berechtigung auch den [lokalen Alarmempfang](GroupAlarm.md) ein. Die App muss die HTTPS-Adresse der Zentrale im WLAN erreichen können.

1. Für den Alarmempfang zuerst unter **Benachrichtigung → Lokale Alarmierung per App** die private IPv4-Adresse auswählen und die Alarmierung einschalten. Das ist einmal pro Zentrale nötig.
2. Im eigenen Konto **Benutzer** (Owner) oder **Mein Konto** öffnen. Unter **App verbinden → QR-Code anzeigen** einen persönlichen Code erzeugen. Er gilt einmalig für zwei Minuten. Teilt ihn mit niemandem.
3. In der [App](../../mobile/README.md) **QR-Code scannen** wählen. Adresse und Zertifikatsfingerabdruck vergleichen, Gerätenamen prüfen und **Anmelden** wählen. Für lokale Alarme die Mitteilungen erlauben.

Mit **Nur lesen** könnt ihr die Übersicht aufrufen. Owner und Administratoren können zusätzlich lokale Alarme empfangen. Falls die Alarmierung später eingeschaltet wird, genügt in der angemeldeten App **Empfang → Alarmempfang einrichten**.

Der App-Zugang gilt bis zu 30 Tage. **Abmelden** in der App oder **Widerrufen** im Benutzerkonto beendet auch den damit verbundenen Alarmempfang. Eigenständig gekoppelte ältere Empfänger verwaltet ihr unter **Benachrichtigung → Lokale Alarmierung per App**.

## Rechte vergeben

Als Inhaber **Benutzer → Benutzer hinzufügen** wählen. Ein Name beginnt mit einem Buchstaben von A bis Z, a bis z oder einer Ziffer. Danach sind auch Punkt, Bindestrich und Unterstrich erlaubt. Maximal 64 Zeichen verwenden. Die Schreibweisen `Leitung` und `leitung` bezeichnen dasselbe Konto.

| Rolle | Rechte |
| --- | --- |
| Inhaber | Alle Rechte eines Administrators und zusätzlich die Benutzerverwaltung. Diese Rolle ist fest vergeben. |
| Administrator | Server, Regeln, Überwachung und Benachrichtigungen verwalten. |
| Nur lesen | Messwerte, Ereignisse und Regeln ansehen. |

Unter **Benutzer** kann der Inhaber für andere Konten die Rolle ändern, ein neues Passwort setzen, den Zugang sperren, entsperren oder löschen. Nach einem Rollenwechsel, einer Sperre oder einer Passwortänderung verlieren die bisherigen Sitzungen des betroffenen Kontos ihre Gültigkeit.

## Eigenes Passwort ändern

Alle Rollen können unter **Mein Konto → Passwort ändern** das bisherige Passwort eingeben und ein neues bestätigen. Der Inhaber findet **Mein Konto** unter **Benutzer**. Neue Passwörter benötigen mindestens 16 Zeichen und dürfen höchstens 1024 Byte umfassen.

Nach dem Festlegen oder Zurücksetzen des Inhaberpassworts ist der Einrichtungscode ungültig. Die Zentrale entfernt `private/admin-password.txt`, sofern das Dienstkonto die nötigen Rechte hat. Bleibt die Datei liegen, kann die Systemadministration sie nach erfolgreicher Einrichtung löschen.

## Passwort zurücksetzen

Bei vergessenem Passwort kann der Inhaber unter **Benutzer** beim betroffenen Konto **Passwort zurücksetzen** wählen. Für den Inhaber selbst oder bei verlorenem Webzugang das Terminal auf der Zentrale mit Schreibzugriff auf die Benutzerverwaltung verwenden.

Ohne `-user` gilt der Reset für den Inhaber. Damit lässt sich auch die erste Passwortvergabe abschließen, wenn der Einrichtungscode fehlt und die Benutzerdatenbank schon eingerichtet ist. Das neue Passwort zweimal verdeckt eingeben und anschließend im Browser damit anmelden. Mit `-user dienstplan` ein bestimmtes Konto auswählen. Ein gesperrtes Konto bleibt gesperrt.

**Linux-Systemdienst.** Auf der Zentrale den Befehl ausführen, der zum vorhandenen Dienst und dessen Installationsordner passt. Im Standardfall ist das aus jedem Ordner möglich. Das Programm läuft dabei unter dem Dienstkonto und behält die Dateirechte der Benutzerverwaltung bei.

```sh
sudo -u arguswacht-server /opt/arguswacht-server/monitor reset-password
```

Bei einem eigenen Dienstkonto oder Programmordner die Werte mit `systemctl show arguswacht-server.service -p User -p ExecStart` ermitteln und im Befehl anpassen. Bei älteren Installationen den [bisherigen Dienstnamen, das Konto und den Pfad](Linux-Migration.md#bisherige-namen) einsetzen.

**Installation im eigenen Benutzerkonto.** Im Ordner mit der Programmdatei den folgenden Befehl ausführen. Wie bei `start` findet das Programm die Installation neben der Programmdatei oder im Unterordner `arguswacht-data/`.

```sh
./monitor reset-password
```

Unter Windows in der PowerShell `.\monitor.exe reset-password` verwenden.

| Anderer Speicherort | Befehl |
| --- | --- |
| Installation mit eigenem Datenordner | `./monitor reset-password -dir /srv/arguswacht` |
| Manueller Betrieb mit `serve -state /srv/arguswacht/state` | `./monitor reset-password -state /srv/arguswacht/state` |
| Docker Compose im Projektordner | `docker compose exec server arguswacht reset-password -dir /var/lib/arguswacht` |

`-dir` bezeichnet den Ordner mit `private/` und `state/`. Bei `-state` direkt das bisherige Zustandsverzeichnis angeben. Der Befehl benötigt eine eingerichtete Benutzerdatenbank.

## Bestehende Zentrale aktualisieren

Vor dem [Update der Linux-Zentrale](Updates.md#linux-zentrale-aktualisieren) oder einem [Paketwechsel](Rollout.md#update-und-rückkehr-zur-vorherigen-version) den gesamten Datenordner einschließlich `state/users/` sichern.

**Bereits selbst gesetzte Passwörter bleiben gültig.** Gibt es auf einer älteren Zentrale ausschließlich das Inhaberkonto mit dem unveränderten automatisch erzeugten Erstpasswort, dient dieses ab `v0.1.0-rc.5` als einmaliger Einrichtungscode. Beim nächsten Aufruf der Webverwaltung wie [nach der Terminalinstallation](#nach-der-terminalinstallation) ein eigenes Passwort festlegen. Falls der Code fehlt, den [Inhaberzugang am Gerät zurücksetzen](#passwort-zurücksetzen).

Beim erstmaligen Wechsel von einer Version ohne lokale Benutzerverwaltung übernimmt die Zentrale den bisherigen Zugang `admin` als Inhaber. Bei manueller Einrichtung das bisherige Passwort dafür einmal über `MONITOR_ADMIN_PASSWORD` bereitstellen. Erst nach diesem Start ist ein lokaler Reset möglich. Die angelegten Konten liegen in `state/users/` und bleiben bei weiteren Starts erhalten.
