<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Demo auf dem eigenen Rechner

Im Projektverzeichnis mit Go ab 1.26.0 ausführen und die [lokale Weboberfläche](http://127.0.0.1:8787/) öffnen.

```sh
go run . demo -web 8787
```

In der Demo meldet sich `wartung` erfolgreich per SSH von außerhalb des erlaubten Netzes an. Im Ereignisprotokoll stehen die Alarmvorschau und die unterdrückte Wiederholung. In der Webdemo zeigt `wache-demo` unter [Lernen](http://127.0.0.1:8787/#learning) drei Profile. Unter **Ereignisse** lassen sich eine MQTT-Warnung, eine Serie von Fehlanmeldungen und eine kritische Folge aus Fehlanmeldungen, Erfolg und Rollenzuweisung prüfen.

Die Demo benötigt kein Passwort. Sie baut keine SSH-Verbindungen auf und versendet weder Alarme noch Messenger-Nachrichten. Nur Beispiel-URLs eintragen. Änderungen bleiben im Arbeitsspeicher der Demo. Ohne `-web` endet sie nach der Konsolenausgabe. Für echte Verbindungstests die Zentrale mit `serve` starten. Bei Verwendung desselben Webports vorher die Demo mit Strg+C beenden.

## Nach der Demo

Für eigene Server die Demo beenden und eine [Zentrale einrichten](Home.md#zentrale-starten). Erst im regulären Betrieb stehen das dauerhafte Vorfallsarchiv, echte Verbindungsprüfungen und die [Kopplung von Mobilgeräten](../../mobile/README.md) zur Verfügung.
