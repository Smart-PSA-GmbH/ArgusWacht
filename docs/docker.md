# ArgusWacht Server mit Docker Compose

Die Zentrale läuft als Linux-Container auf AMD64 und ARM64. Ein bestehender Server, eine VM oder ein Raspberry Pi mit 64-Bit-Linux können den Container betreiben. Der Windows- oder Linux-Client bleibt bei Bedarf ein Dienst auf dem zu überwachenden Rechner. Für Direktzugriff über SSH genügt die Zentrale.

## Erster Start

Vorausgesetzt sind Docker Engine mit BuildKit und das Compose-Plugin, eine feste private IPv4-Adresse des Hosts, eine korrekte Systemzeit und freie TCP-Ports 8788, 9443 und 9643. Für den ersten Build werden die Basis-Images, Alpine-Pakete und Go-Module benötigt.

Im Projektverzeichnis ausführen. `192.168.10.20` durch die Adresse des Docker-Hosts im Verwaltungsnetz ersetzen. Für spätere Compose-Aufrufe kann der Wert als `ARGUSWACHT_LAN_IP=192.168.10.20` in einer lokalen `.env` stehen. Keine Kennwörter oder Trigger-URLs dort ablegen.

```sh
export ARGUSWACHT_LAN_IP=192.168.10.20
docker compose config --quiet
docker compose up -d --build
docker compose ps
docker compose exec -T server arguswacht healthcheck
```

Die Webverwaltung ist im Beispiel unter `https://192.168.10.20:8788` erreichbar. Der Container erstellt bei der ersten Inbetriebnahme eine eigene Zertifizierungsstelle und ein zufälliges Passwort. Das Zertifikat über einen vertrauenswürdigen Weg prüfen, bevor das Passwort im Browser eingegeben wird. Den SHA-256-Fingerabdruck des Serverzertifikats kann man am Docker-Host mit dem im Browser vergleichen.

```sh
docker compose exec -T server cat private/server/cert.pem | openssl x509 -noout -fingerprint -sha256
```

Das Passwort nur in einem geschützten Terminal abrufen. Der Benutzername lautet `admin`.

```sh
docker compose exec -T server cat private/admin-password.txt
```

Unter **Server** die Zielsysteme anlegen. Unter **GroupAlarm** die beiden Flows einrichten. Für den [lokalen Alarmempfang](../mobile/README.md) die App separat einschalten und pro Gerät einen QR-Code erzeugen. Das neue Volume enthält zunächst keine bestehenden Ziele oder Trigger. Der Start übernimmt keine Daten einer anderen Installation auf dem Host.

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
| `private/` | Adminpasswort, Zertifikate, Schlüssel und optionale lokale Konfiguration |
| `state/` | Server, Regeln, Versandziele, SQLite-Archiv, Profile, Versandbelege und App-Kopplungen |

Die Regeln und lokalen Verhaltensprofile sind auch ohne Modell-Dateien nutzbar. Eigene Modelle und Trainingsdaten können als `private/model.json` und `private/training.txt` ergänzt werden. Für den Verzeichnisabgleich gibt es `private/directory.json`. Die Dateien müssen für UID 10001 lesbar sein. Nach Änderungen den Dienst neu starten. Die synthetischen Beispieldaten im Programm sind für die Demo vorgesehen.

Vor dem Update die Überwachung geplant unterbrechen, den Server mit `docker compose stop server` anhalten und das gesamte Volume konsistent und verschlüsselt sichern. Eine Wiederherstellung in einer isolierten Testumgebung prüfen. Das Archiv und die private Identität gehören zusammen. `docker compose down -v` löscht das Volume.

```sh
docker compose up -d --build --force-recreate
docker compose ps
docker compose exec -T server arguswacht healthcheck
```

Die Prüfung verbindet sich intern mit der Webverwaltung, prüft das Zertifikat und erwartet die Anmeldeaufforderung. Sie prüft keine externen Versandwege. Nach dem Update zusätzlich den Empfang von den angeschlossenen Clients und die App-Verbindungen kontrollieren.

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
