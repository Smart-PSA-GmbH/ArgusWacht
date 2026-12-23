<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Server über die Weboberfläche einrichten

Bei einer laufenden Zentrale genügt die Anmeldung als `admin`. Öffne bei [Docker Compose](../docker.md) die HTTPS-Adresse des Hosts auf Port 8788. Beim [Installationsassistenten](Installation.md) ist die Verwaltung standardmäßig [lokal auf Port 8787](http://127.0.0.1:8787/#network) erreichbar. Für eine neue Zentrale ohne Assistenten zuerst die [manuelle Einrichtung](#zentrale-manuell-starten) durchführen.

## Server hinzufügen

Für einen neuen Linux- oder Windows-Client genügt **Server → Neue Clientanfragen zulassen**. Der [Terminal-Installer](Installation.md#client-per-nummer-koppeln) meldet sich mit der Adresse der Zentrale. Vergleiche die achtstellige Nummer und bestätige erst in der Zentrale, dann am Client. Die Überwachung bleibt bis zur Freigabe aus.

Für SSH, eigene JSON-Anwendungen, ZIP oder eine gezielte Kopplung kannst du den Server auch vorab anlegen.

1. **Server → Server hinzufügen** öffnen. Alias und Betriebssystem wählen. Den Alias dauerhaft eindeutig halten, weil er auch zur Zuordnung von Ereignissen und Belegen dient.
2. **Direktzugriff über SSH** oder **Lokaler Sammler mit Zertifikat** auswählen. Pro Alias ist eine Methode aktiv. Ein Wechsel erfolgt unter **Einrichten → Server bearbeiten**. Für Linux steht auch [Benutzername und Passwort](SSH.md#linux-mit-benutzername-und-passwort) zur Wahl.
3. Unter **Zugriffe bewerten** ist bei neuen Servern **Lokale Verhaltensanalyse** ausgewählt. Die Liste der Freigaben darf leer bleiben. Bei Bedarf Empfindlichkeit und Kennzeichnung als kritisches System einstellen. Für bestehende Server lässt sich das Prüfverfahren einzeln ändern.
4. Speichern und den [SSH-Zugang](SSH.md) prüfen oder das [Sammlerzertifikat](Sammler.md) erstellen. Die Überwachung ist nach dem Anlegen und nach Änderungen unter **Server bearbeiten** ausgeschaltet. Anschließend die Überwachung einschalten und in der **Übersicht** die [einzelnen Dienste auswählen](Dienste.md). Erreichbarkeit und erste Ereignisse kontrollieren, bevor ein Versandweg aktiviert wird.

Die Webeinträge stehen in `state/settings.json`. Eine vorhandene [statische Serverliste](Serverliste.md) in `policy.json` kann parallel über `-config policy.json` geladen werden. Diese Rechner werden im Web als dateiverwaltet angezeigt und in der Datei bearbeitet. Die Zugänge der beiden Varianten bleiben getrennt.

## Server umbenennen

Unter **Server → Umbenennen** kannst du einem Rechner einen lokalen Anzeigenamen wie `Wache Nord (Keller)` geben. Erlaubt sind bis zu 64 Zeichen aus Buchstaben, Ziffern, Leerzeichen, Punkten, Bindestrichen, Unterstrichen und runden Klammern. Leere das Feld und speichere, um wieder die technische ID anzuzeigen.

Der technische Alias, das Zertifikat und der Ereignisverlauf bleiben erhalten. Die Überwachung läuft ohne erneute Kopplung weiter. Externe Alarmmeldungen verwenden weiterhin den technischen Alias.

## Zentrale manuell starten

Für die manuelle Einrichtung einer neuen Zentrale ohne Installationsassistent und ohne statische Serverliste die folgenden Befehle in Bash oder Zsh verwenden. Im Beispiel ist `10.40.0.10` die **LAN-Adresse der Zentrale**. Diese Adresse durch die eigene ersetzen. Das leere Argument bei `-config` wählt ausschließlich die Serververwaltung im Web. `init` nur einmal ausführen. Bei `read` ein zufälliges Passwort mit mindestens 16 Zeichen eingeben. Die Eingabe bleibt unsichtbar.

```sh
go build -trimpath -o bin/monitor .
./bin/monitor init -config "" -server 10.40.0.10
read -rs MONITOR_ADMIN_PASSWORD
export MONITOR_ADMIN_PASSWORD
./bin/monitor serve -config "" -listen 10.40.0.10:9443 -web 8787
```

Als `admin` auf der [Serverseite](http://127.0.0.1:8787/#network) anmelden. Wer ausschließlich SSH-Ziele nutzt, kann `-listen` weglassen. Für die zusätzliche Modellbewertung die [Startoptionen für den Hybridbetrieb](Ereignis-Transformer.md#hybridbetrieb) wählen. Der erste Start ist im Vorschaumodus.

Die [Verwaltung im LAN](Serverliste.md#verwaltung-im-lan-für-die-manuelle-einrichtung) ist optional. Bei späteren Starts die vorhandenen Zertifikate und das bisherige Datenverzeichnis weiterverwenden. Nur das Passwort für die Verwaltung einlesen und exportieren, anschließend den `serve`-Befehl erneut ausführen.
