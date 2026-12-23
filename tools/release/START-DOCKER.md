<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# ArgusWacht mit Docker Compose

Für einen Pilotbetrieb auf Linux mit Docker Compose das Compose-ZIP und das zum Host passende Docker-TAR derselben Version verwenden. AMD64 gilt für x86-64, ARM64 etwa für einen Raspberry Pi mit 64-Bit-Linux. Vorher Herkunft und Prüfsummen beider Dateien anhand einer vertrauenswürdigen Kopie der `SHA256SUMS` prüfen. Das ZIP entpacken. Das TAR neben dem entpackten Ordner ablegen.

## Erster Start

Im entpackten Ordner die eigene feste private IPv4-Adresse des Docker-Hosts und die passende Architektur einsetzen. Auf einem neuen Testhost beginnen. Compose verwendet ein dauerhaftes Volume im Projekt `arguswacht`. Eine bestehende Installation im selben Projekt vorher sichern.

```sh
export ARGUSWACHT_LAN_IP=192.168.10.20
arch=arm64
docker image load -i "../arguswacht-$(cat VERSION)-docker-${arch}.tar"
docker compose config --quiet
docker compose up -d --no-build --pull never
docker compose ps
```

Für **Client-Betrieb** mit vorbereiteten Exportdateien den Befehl `docker compose up` im Beispiel durch die folgende Variante ersetzen. Der Exportordner muss bereits existieren und die Dateien für UID 10001 lesbar sein. Weitere Quellen stehen in `compose.client.yaml`. Keinen Docker-Socket einbinden.

```sh
export ARGUSWACHT_EXPORT_DIR=/var/log/smart-psa
docker compose -f compose.yaml -f compose.client.yaml up -d --no-build --pull never
```

## Verwalten und prüfen

Die Weboberfläche im Beispiel unter `https://192.168.10.20:8788/` öffnen. Den SHA-256-Fingerabdruck im Browser mit dem am Docker-Host ermittelten Wert vergleichen. Erst danach mit `admin` und dem angezeigten Passwort anmelden. Die Befehle in einem geschützten Terminal ausführen.

```sh
docker compose exec -T server cat private/server/cert.pem | openssl x509 -noout -fingerprint -sha256
docker compose exec -T server cat private/admin-password.txt
```

Rolle auswählen und den Assistenten abschließen. Für einen Client werden die Adresse der Zentrale und das individuelle Zertifikat-ZIP benötigt. Kontakt und Protokollzugriff in der Zentrale kontrollieren. Für externe Benachrichtigungen getrennte Testempfänger verwenden. Die Freigaben auf die vorgesehenen Verwaltungsgeräte, Clients und Mobilgeräte begrenzen.

Vor einem Wechsel den Dienst geplant stoppen und das **gesamte Volume** geschützt sichern. Zur Rückkehr das vorherige Image, die passende Compose-Datei und die dazugehörige Sicherung verwenden. `docker compose down -v` löscht das Volume.

[Handbuch](https://github.com/Smart-PSA-GmbH/ArgusWacht/wiki) · [Datenschutz](https://github.com/Smart-PSA-GmbH/ArgusWacht/wiki/Datenschutz)
