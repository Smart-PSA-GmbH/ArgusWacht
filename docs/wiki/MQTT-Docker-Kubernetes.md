<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# MQTT, Docker und Kubernetes

Unter **Server → Server hinzufügen → Lokaler Sammler mit Zertifikat** die gewünschten Quellen auswählen. Alle drei lassen sich in der **Übersicht** getrennt schalten. Der [Beispielserver portal-01](../../examples/policy.json) zeigt passende Freigaben. Die entsprechenden SSH-Quellen lassen sich bei [erkannten Diensten](Dienste.md) einzeln einschalten. Alle folgenden Befehle laufen dort, wo die vertrauenswürdige Ereignisquelle verfügbar ist. Der Monitor benötigt keine offene Docker-, Kubernetes- oder MQTT-Schnittstelle im LAN.

## MQTT-Broker in Docker

Bei eingeschalteter **Docker**-Quelle erscheint ein erkannter Broker unter **Server → Einrichten → MQTT**, auch wenn auf dem Host kein eigener Mosquitto-Systemdienst läuft. Ein Beispiel ist der Compose-Dienst `mqtt-broker` im Container `portal-mqtt-broker-1` mit dem Image `eclipse-mosquitto:2.0.22`.

- **Schon laufende Container unter Linux** erkennt ArgusWacht am Prozess `mosquitto` in einer Docker-Kontrollgruppe. Die Zentrale prüft das über SSH etwa einmal pro Minute. Ein Linux-Client meldet den Treffer beim nächsten Kontakt der Docker-Quelle. Dafür müssen `ps` und `awk` verfügbar und die Prozessinformationen für das Lesekonto sichtbar sein. Die Prüfung funktioniert unabhängig von der Lesbarkeit der Docker-Ereignisdatei.
- **Bei vorhandener Docker-CLI-Verbindung über SSH** prüft die Zentrale laufende Container anhand von Image und Name. Bekannte Broker sind beispielsweise Mosquitto, EMQX, HiveMQ und VerneMQ. Die Bestandsprüfung übermittelt nur das Ergebnis. Zusätzliche Docker-Rechte sind dafür nicht vorgesehen.
- **Docker-Ereignisse** liefern auf Linux und Windows weitere Hinweise über den Containernamen. Start, Neustart und Fortsetzen zählen je Instanz. Stopp, Beenden, Entfernen oder Pausieren nehmen den Hinweis zurück. Ohne neue Bestätigung verfallen Hinweise aus der Bestandsprüfung nach 150 Sekunden und aus Ereignissen nach 24 Stunden.

**MQTT-Broker in Docker erkannt** bietet die Quelle zur Auswahl an. Das ist kein Verbindungstest zum Broker. Die Erkennung abonniert keine Topics, schaltet keine Protokolle ein und löst selbst keinen Ausfallalarm aus.

Für Mosquitto unter Linux das [Brokerprotokoll](#mqtt-mit-mosquitto) auf dem Host als reguläre Datei unter `/var/log/mosquitto/mosquitto.log` bereitstellen. Bei einem Container dafür den vorhandenen Protokollordner über einen Bind-Mount auf dem Host zugänglich machen. Nur in die Standardausgabe des Containers geschriebene Meldungen reichen dafür nicht. Das Lesekonto muss die Datei auch nach der Rotation öffnen können.

Über SSH zuerst **Leserechte prüfen** wählen. Bei **Aus · Lesbar** lässt sich MQTT einschalten. Ein lokaler Client braucht die Quelle `mqtt` auch in seiner eigenen Freigabe. Für andere Broker den unten beschriebenen MQTT-Auditstrom verwenden. Die Docker-Ereignisse allein enthalten keine MQTT-Anmeldungen oder Topic-Zugriffe.

## MQTT mit Mosquitto

Der Sammler liest die Protokolldatei des Brokers ab dem aktuellen Ende. Er meldet keine MQTT-Sitzung an und abonniert keine Topics. Geprüft wurde Mosquitto 2.0.22 mit Unix-Zeitstempeln. Das folgende Beispiel setzt die [Protokolloptionen von Mosquitto](https://mosquitto.org/man/mosquitto-conf-5.html) voraus. Bestehende Ziele und Einstellungen vor der Übernahme abgleichen.

```conf
log_dest file /var/log/mosquitto/mosquitto.log
log_timestamp true
connection_messages true
log_type error
log_type warning
log_type notice
log_type information
log_type subscribe
log_type debug
```

`log_timestamp_format` ungesetzt lassen. Für die verwendete Textauswertung `unsubscribe` und `all` vermeiden, da sich einzelne Abmeldungen und Abonnements im Textformat ähneln können. `debug` wird für PUBLISH-Meldungen benötigt und kann viele Protokollzeilen erzeugen. Vorher Rotation, Speicherplatz und Leserechte prüfen.

```sh
./monitor collect -server 10.40.0.10:9443 -source mqtt -log /var/log/mosquitto/mosquitto.log
```

- **connect** erfasst Verbindungen und protokollierte Ablehnungen. Die Zuordnung von Client-ID zu Benutzer und IP ist auf 4.096 Verbindungen beschränkt und geht bei einem Sammlerneustart verloren. Sie wird beim nächsten Verbindungsaufbau erneuert.
- **subscribe** erfasst protokollierte Abonnements. Ein Abo allein belegt keinen Empfang der Nachrichten.
- **publish** unterscheidet `Denied PUBLISH` und `Received PUBLISH`. Letzteres belegt den Eingang beim Broker. Plugins können die Nachricht anschließend noch zurückweisen. Ein beobachteter Publish ohne passende Freigabe löst standardmäßig eine Warnung über die Regel **Messenger** aus. Er wird beim Modell weder als Erfolg noch als Fehlschlag gezählt.

Für jede Freigabe Benutzer und Aktion angeben. Client-ID und Quellnetze können zusätzlich einschränken. Bei `connect` bleibt der Bereich leer. Bei `publish` das exakte Topic und bei `subscribe` den angeforderten Filter eintragen. Groß- und Kleinschreibung zählen. `wache/status/#` gibt nur genau diesen Abo-Filter frei. Der Monitor übernimmt keine Nachrichteninhalte. Nicht jede Broker-Version protokolliert jede Ablehnung. Unbekannte oder mehrdeutige Logformate können übersprungen werden, etwa Client-IDs mit Leerzeichen.

Für andere Broker ohne `-log` die geprüften Audit-Daten über die Standardeingabe einspeisen. Je Zeile ein JSON-Objekt mit stabiler ID, Zeit, Dienst, Aktion und bestätigtem Ergebnis. Die folgende Zeile steht für eine bestätigte Veröffentlichung aus dem Broker-Audit.

```json
{"id":"mqtt-42","time":"2026-01-02T03:04:05Z","service":"mqtt","action":"publish","scope":"wache/status/1","user":"sensor","client_id":"sensor-01","ip":"10.40.0.8","success":true}
```

```sh
./monitor collect -server 10.40.0.10:9443 -source mqtt < mqtt-audit.jsonl
```

Das Topic darf bis zu 512 Byte und die Client-ID bis zu 256 Byte umfassen. Zusätzliche Felder wie `password` oder `payload` werden abgewiesen.

## Docker Events

Die Quelle verarbeitet den JSON-Zeilenstrom aus [Docker Events](https://docs.docker.com/reference/cli/docker/system/events/). Auf dem Docker-Host kann ein bereits berechtigter Prozess die Ereignisse an den Sammler weiterleiten. Den [privilegierten Docker-Daemon](https://docs.docker.com/engine/security/) nicht für die Zentrale im Netzwerk freigeben.

```sh
docker events --filter type=container --format '{{json .}}' | ./monitor collect -server 10.40.0.10:9443 -source docker
```

Erfasst werden Erstellen, Start, Stopp, Neustart, Löschen, Umbenennen, Änderungen, Pausen, Prozessende, Speichermangel und `exec_create`, `exec_start`, `exec_die`. Der Monitor verwirft Befehlsargumente, Labels und Imageangaben. Freigaben gelten für **Containername und Aktion**. Fehlt der Name, gilt die Container-ID. Ein Docker-Ereignis identifiziert den ausführenden Benutzer nicht zuverlässig. Im manuellen Modus lösen Aktionen ohne Freigabe die Regel **Messenger** aus. Den Empfang über die App oder GroupAlarm legt ihr unter [Benachrichtigung](GroupAlarm.md) fest. Im adaptiven Modus können normale Starts als Muster dienen. Sensible Aktionen wie `exec_start` ohne Freigabe führen zur Warnung. Eine personenbezogene Modellfolge lässt sich daraus nicht ableiten.

## Kubernetes-Audit

Eine vorhandene [Audit-Richtlinie des API-Servers](https://kubernetes.io/docs/tasks/debug/debug-cluster/audit/) mit Stufe `Metadata` für die relevanten Ressourcen nutzen. Im Cluster bereits eingerichtete Audit-Regeln erhalten. Häufige Routinezugriffe wie Lease-Updates vor der Übergabe gezielt filtern. Der Sammler braucht nur den autorisierten Audit-Datenstrom. Das folgende Beispiel liest eine bereitgestellte Datei einmalig.

```sh
./monitor collect -server 10.40.0.10:9443 -source kubernetes < audit.jsonl
```

Der Sammler erwartet [audit.k8s.io/v1](https://kubernetes.io/docs/reference/config-api/apiserver-audit.v1/) mit einem `Event` je Zeile. Er berücksichtigt `ResponseStarted` und `ResponseComplete` mit derselben Audit-ID. Erfasst werden Schreibzugriffe, `connect`, sensible Lesezugriffe auf Secrets und Unterressourcen wie `exec`, `attach`, `portforward`, `proxy` und `log` sowie 401/403 bei den unterstützten Verben. Ohne `objectRef.resource` oder verwertbaren Status wird der Eintrag übersprungen. Eine akzeptierte API-Anfrage bestätigt keine erfolgreiche Ausführung im Container.

Freigaben vergleichen den Benutzer, das API-Verb und den exakten Bereich `Namespace/Ressource/Name/Unterressource`. Fehlende Segmente werden durch `-` ersetzt. Beispiel für ein Deployment ist `wache/deployments/portal/-` mit `patch`, für eine Pod-Sitzung etwa `wache/pods/portal-01/exec` mit `create`. Bei mehreren weitergereichten Quelladressen bleibt die IP unbestimmt. Der Monitor übernimmt keine Abfrageparameter, Secret-Werte, Befehle oder Objektinhalte.

Für die drei Eingaben über stdin einen kontinuierlichen Ereignisstrom bereitstellen und die Wiederaufnahme bei Verbindungsabbrüchen am Absender organisieren. Mosquitto mit `-log` sichert seine Leseposition unter `state/mqtt.cursor`. Topics, Client-IDs, Containernamen und Ressourcennamen sind lokal sichtbar. Die ausgehenden Flows erhalten diese Felder nicht.
