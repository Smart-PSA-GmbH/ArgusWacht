# ArgusWacht mit Docker Compose

Das Image für AMD64 und ARM64 läuft auf einem Linux-Host, einer VM oder einem Raspberry Pi mit 64-Bit-Linux. Eine neue Instanz fragt im Browser nach **Zentrale** oder **Client**. Der Compose-Dienst heißt in beiden Rollen `server`, damit bestehende Installationen ihr bisheriges Volume weiterverwenden. Für Systemanmeldungen und die Diensteliste den [nativen Client](wiki/Installation.md) oder [SSH](wiki/SSH.md) einsetzen.

## Erster Start

Vorausgesetzt sind Docker Engine mit BuildKit und das Compose-Plugin, eine feste private IPv4-Adresse des Hosts, eine korrekte Systemzeit und freie TCP-Ports 8788, 9443 und 9643. Für den ersten Build werden die Basis-Images, Debian-Pakete und Go-Module benötigt.

Für ein [fertiges Release-Paket](wiki/Rollout.md) die mitgelieferte `START.md` verwenden. Die folgenden Befehle bauen das Image direkt im Projektverzeichnis. `192.168.10.20` durch die Adresse des Docker-Hosts im Verwaltungsnetz ersetzen. Für spätere Compose-Aufrufe kann der Wert als `ARGUSWACHT_LAN_IP=192.168.10.20` in einer lokalen `.env` stehen. Keine Kennwörter oder Trigger-URLs dort ablegen.

```sh
export ARGUSWACHT_LAN_IP=192.168.10.20
docker compose config --quiet
docker compose up -d --build
docker compose ps
docker compose exec -T server arguswacht healthcheck
```

Die Webverwaltung ist im Beispiel unter `https://192.168.10.20:8788` erreichbar. Der Container erstellt bei der ersten Inbetriebnahme eine eigene Zertifizierungsstelle und einen zufälligen Einrichtungscode. Das Zertifikat über einen vertrauenswürdigen Weg prüfen, bevor der Code im Browser eingegeben wird. Den SHA-256-Fingerabdruck des Serverzertifikats kann man am Docker-Host mit dem im Browser vergleichen.

```sh
docker compose exec -T server cat private/server/cert.pem | openssl x509 -noout -fingerprint -sha256
```

Den einmaligen Einrichtungscode in einem geschützten Terminal abrufen. Im Anmeldedialog des Browsers (HTTP Basic) vor der Rollenwahl den Benutzernamen `admin` und als Passwort diesen Code eingeben. Damit öffnet sich der Einrichtungsassistent.

```sh
docker compose exec -T server cat private/admin-password.txt
```

Im Assistenten **Zentrale** wählen und den Benutzernamen des Inhabers (Owner) festlegen. Ab `v0.1.0-rc.5` zweimal ein eigenes Passwort eintragen. Es muss sich vom Code unterscheiden, mindestens 16 Zeichen lang sein und darf höchstens 1024 Byte umfassen. Den Assistenten abschließen und mit dem gewählten Namen und diesem Passwort anmelden. Der Code allein gewährt keinen Zugriff auf die Webverwaltung. Unter **Benutzer** [persönliche Konten einrichten](wiki/Benutzer.md#rechte-vergeben).

**Docker ohne Assistent.** Mit `ARGUSWACHT_ROLE=server` startet ein leeres Volume direkt als Zentrale. Unter **Owner-Passwort festlegen** für `admin` den Einrichtungscode einmal und das eigene Passwort zweimal eingeben. Mit **Passwort speichern und anmelden** öffnet sich die Webverwaltung.

Bei einer bestehenden Docker-Zentrale entfällt die Rollenwahl. Für einen neuen Client begrenzt `ARGUSWACHT_ROLE=client` die Auswahl auf den Client und erfordert weiterhin die Kopplung im Browser. Ein nachträglicher Rollenwechsel über die Umgebungsvariable ist ausgeschlossen.

Als Zentrale unter **Server** die Zielsysteme anlegen. Unter [Benachrichtigung](wiki/GroupAlarm.md) die **Lokale Alarmierung per App** für das WLAN einschalten. Bei Bedarf unter **+ GroupAlarm** die externen Flows ergänzen. Der [persönliche QR-Code](wiki/Benutzer.md#app-verbinden) verbindet die App und richtet den Alarmempfang für berechtigte Geräte ein. Das neue Volume enthält zunächst keine bestehenden Ziele oder Trigger. Der Start übernimmt keine Daten einer anderen Installation auf dem Host.

## Passwort zurücksetzen

Bei verlorenem Zugang im Compose-Projektordner ein interaktives Terminal öffnen. Der folgende Befehl setzt das Passwort des Inhabers zurück. Für ein anderes Konto `-user NAME` anhängen. Das neue Passwort zweimal verdeckt eingeben.

```sh
docker compose exec server arguswacht reset-password -dir /var/lib/arguswacht
```

Mit dem Terminal-Reset für den Inhaber lässt sich nach abgeschlossener Rollenwahl auch die erste Passwortvergabe abschließen. Dazu muss die Benutzerdatenbank bereits angelegt sein.

Beim [Update einer älteren Zentrale](wiki/Benutzer.md#bestehende-zentrale-aktualisieren) bleiben selbst gesetzte Passwörter gültig. Gibt es nur das Inhaberkonto mit dem unveränderten automatisch erzeugten Erstpasswort, dient dieses als einmaliger Einrichtungscode. Nach erfolgreicher Passwortvergabe ist der Code ungültig. Die Datei wird entfernt, sofern das Dienstkonto sie löschen darf.

## Docker als Client

Für einen Client ein eigenes Projekt auf dem Zielhost verwenden. Für die Beispiele das Verzeichnis mit genau den vorgesehenen Exporten vorab anlegen. Es muss für UID 10001 zugänglich sein. Die Volumes unterschiedlicher Instanzen dürfen sich nicht überschneiden.

```sh
export ARGUSWACHT_LAN_IP=192.168.10.21
export ARGUSWACHT_EXPORT_DIR=/var/log/arguswacht
export ARGUSWACHT_ROLE=client
docker compose -f compose.yaml -f compose.client.yaml config --quiet
docker compose -f compose.yaml -f compose.client.yaml up -d --build
```

Der [Zusatz für Compose](../compose.client.yaml) bindet das Exportverzeichnis schreibgeschützt ein. Darin können `docker.jsonl`, `keycloak.jsonl`, `kubernetes.jsonl` und `applications.jsonl` liegen. Für Mosquitto oder Webserver weitere dedizierte Verzeichnisse schreibgeschützt an den [festen Lesepfaden](wiki/Dienste.md#feste-lesepfade) bereitstellen. Für Nginx oder Apache müssen Zugriffs- und Fehlerprotokoll lesbar sein. Bei Einzeldateibindungen nach einer Rotation den Container neu erstellen. Das gesamte Logverzeichnis des Hosts und der Docker-Socket werden nicht benötigt.

Auf der Zentrale als Zielplattform Linux und die tatsächlich bereitgestellten Quellen auswählen. Im Client-Assistenten Adresse und persönliches Zertifikat-ZIP der Zentrale eintragen. Nur lesbare, schreibgeschützte Quellen sind auswählbar. Nach der Einrichtung endet der Webzugang des Clients und dessen vorübergehende Zugangsdaten werden entfernt. Nur die ausgehende Verbindung zur Zentrale ist dann erforderlich. Bei der Aktualisierung wieder beide Compose-Dateien verwenden, damit die Freigaben erhalten bleiben.

## Netzwerk

| TCP | Verwendung | Empfänger |
| --- | --- | --- |
| 8788 | Administration per HTTPS | Nur berechtigte Administrationsgeräte |
| 9443 | Client-Verbindungen mit gegenseitiger TLS-Authentifizierung | Linux- und Windows-Clients |
| 9643 | Lokaler Alarmempfang über HTTPS mit Zertifikatsprüfung und Gerätezugang | Gekoppelte Mobilgeräte im internen Netz |

Compose veröffentlicht diese Ports an der angegebenen Host-IP. Der App-Dienst lauscht erst nach dem Einschalten. Die Zentrale verwendet für das Browserzertifikat, die Clientadresse und die QR-Kopplung dieselbe Host-IP. Dadurch bleibt die Adresse auch beim Wechsel der internen Container-IP gültig. Die App akzeptiert private IPv4-Adressen aus den Bereichen 10/8, 172.16/12 und 192.168/16. Bei einer Änderung der Host-IP stoppt der Start mit dem bisherigen Zertifikat. Die Host-IP deshalb fest vergeben oder per DHCP reservieren.

Die Erreichbarkeit mit den tatsächlichen Geräten prüfen. Client-Isolation im WLAN kann den Empfang unterbinden. Auf dem Host die [Portfreigaben von Docker](https://docs.docker.com/engine/network/port-publishing/) und die Firewall für die vorgesehenen Netze kontrollieren. Keine Portweiterleitung aus dem Internet einrichten. Der Container benötigt weder den Docker-Socket noch Zugriff auf das Dateisystem der Zielrechner.

## Daten, Sicherung und Updates

Der Server läuft mit UID/GID 10001, schreibgeschütztem Root-Dateisystem und ohne zusätzliche Linux-Capabilities. Das benannte [Docker-Volume](https://docs.docker.com/engine/storage/volumes/) `data` wird unter `/var/lib/arguswacht` eingehängt.

| Pfad im Volume | Inhalt |
| --- | --- |
| `installation.json` | Rolle und Verbindungsdaten, bei neuer Webeinrichtung der Zentrale auch der Name des Inhabers |
| `private/` | Zertifikate und Schlüssel, während der Einrichtung der einmalige Code sowie optionale lokale Konfiguration |
| `state/` | Server, Regeln, Versandziele, SQLite-Archiv, Profile, Versandbelege und App-Kopplungen |
| `state/users/` | Lokale Benutzerkonten der Zentrale mit Rollen und Passwort-Hashes |

Die Regeln und lokalen Verhaltensprofile sind auch ohne Modell-Dateien nutzbar. Eigene Modelle und Trainingsdaten können als `private/model.json` und `private/training.txt` ergänzt werden. Für den Verzeichnisabgleich gibt es `private/directory.json`. Die Dateien müssen für UID 10001 lesbar sein. Nach Änderungen den Dienst neu starten. Die synthetischen Beispieldaten im Programm sind für die Demo vorgesehen.

Vor dem Update die Überwachung geplant unterbrechen, den Server mit `docker compose stop server` anhalten und das gesamte Volume konsistent und verschlüsselt sichern. Eine Wiederherstellung in einer isolierten Testumgebung prüfen. Das Archiv und die private Identität gehören zusammen. `docker compose down -v` löscht das Volume.

```sh
docker compose up -d --build --force-recreate
docker compose ps
docker compose exec -T server arguswacht healthcheck
```

Während der Einrichtung und bei der Zentrale prüft der Healthcheck die HTTPS-Anmeldeaufforderung mit Zertifikatsprüfung. Beim Client prüft er lokal, ob der Sammler weiterläuft. Kontakt zur Zentrale und Vollständigkeit der Daten gesondert prüfen. Sie prüft keine externen Versandwege. Nach dem Update zusätzlich den Empfang von den angeschlossenen Clients und die App-Verbindungen kontrollieren.

## Image für beide Architekturen

Für den Offline-Betrieb das mit `docker image save` erzeugte Archiv zusammen mit `compose.yaml` auf den Zielrechner übertragen. Im Ordner mit der Compose-Datei die LAN-IP wie oben setzen und das lokale Image verwenden.

```sh
docker image load -i arguswacht.tar
docker compose up -d --no-build --pull never
```

Compose baut normalerweise für die lokale Plattform. Mit einem Buildx-Builder für beide Zielplattformen lässt sich ein gemeinsames [Multi-Plattform-Image](https://docs.docker.com/build/building/multi-platform/) als OCI-Archiv für eine spätere Verteilung erzeugen.

```sh
docker buildx build --platform linux/amd64,linux/arm64 \
  --output type=oci,dest=arguswacht.oci.tar -t arguswacht:local .
```

Für lokale Tests mit einem kompatiblen Multi-Plattform-Image-Speicher kann statt der OCI-Ausgabe `--load` verwendet werden. Es erfolgt kein automatischer Registry-Upload.

## GPU-Zugriff

Die Zentrale läuft standardmäßig auf der CPU. Das Image enthält den OpenCL-Lader. Die Compose-Datei gibt keine GPU frei. Für GPU-Betrieb müssen Container-Laufzeit, Herstellertreiber und Gerätefreigabe zusammenpassen. Der Dienst läuft als UID und GID 10001 und benötigt Zugriff auf das freigegebene Gerät. Die Zentrale braucht weder einen privilegierten Container noch den Docker-Socket.

Nach der Einrichtung mit `docker compose exec -T server /usr/local/bin/arguswacht gpu-check` im Container prüfen. Der Test ändert keine Einstellung. In der Webverwaltung unter **Lernen → GPU verwenden** einschalten. Bei fehlendem Treiber oder ungeeignetem Gerät übernimmt die CPU. [Details zur Prüfung](wiki/Ereignis-Transformer.md#gpu-der-zentrale)
