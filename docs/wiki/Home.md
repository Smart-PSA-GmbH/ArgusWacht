<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# ArgusWacht – Handbuch

Mit ArgusWacht überwachen Feuerwehren und Leitstellen ihre IT vor Ort. Die Software wertet Anmeldungen, Anwendungsereignisse und Ausfälle im eigenen Netz aus. Die Zentrale verwaltet Server, Regeln, Lernprofile und Benachrichtigungen. Sie kann auch freigegebene externe Server über SSH überwachen.

**Zum Ausprobieren** genügt die [lokale Demo](Demo.md). Sie zeigt Beispieldaten ohne Verbindung zu Zielservern oder GroupAlarm.

Für eine Testinstallation mit fertigen Paketen sind die [Paketwahl, Abnahme und Wiederherstellung](Rollout.md) beschrieben.

## Zentrale starten

Zuerst die [Anforderungen und Netzwerkverbindungen](Anforderungen.md) und die [Datenschutz-Checkliste](../datenschutz.md) durchgehen. Anschließend einen Installationsweg wählen.

| Gewünschter Betrieb | Anleitung | Webverwaltung beim ersten Start |
| --- | --- | --- |
| Container auf einem Server, einer VM oder einem Raspberry Pi | [Docker Compose](../docker.md) | HTTPS auf der privaten Host-IP, Port 8788 |
| Native Testinstallation im Vordergrund | [Webeinrichtung](Installation.md#einrichtung-im-browser) | Lokal auf dem Server, Port 8787 |
| Systemdienst unter Linux, Windows oder macOS | [Installationsassistent](Installation.md) | Lokal auf dem Server, Port 8787 |
| Manueller Start aus dem Quellcode | [Zentrale manuell starten](Server.md#zentrale-manuell-starten) | Lokal auf dem Server, Port 8787 |
| Server und Freigaben als Datei pflegen | [Statische Serverliste](Serverliste.md) | [Lokale Verwaltung oder HTTPS im LAN](Serverliste.md#verwaltung-im-lan-für-die-manuelle-einrichtung) |

Die Befehle mit `go`, `examples/` oder `docker compose` beziehen sich auf das [Projektverzeichnis](https://github.com/Smart-PSA-GmbH/ArgusWacht). Die Links zu `127.0.0.1` gelten für die lokale Standardinstallation. Bei Docker die HTTPS-Adresse der Zentrale verwenden.

## Ersten Server verbinden

1. [Server hinzufügen](Server.md) und je Ziel einen Zugangsweg wählen. Beim [SSH-Direktzugriff](SSH.md) verbindet sich die Zentrale mit einem Lesekonto. Ein [lokaler Sammler](Sammler.md) läuft auf dem Ziel und verbindet sich mit der Zentrale.
2. In der **Übersicht** die [laufenden Dienste und Lesepfade](Dienste.md) prüfen. **Erkannt · aus** zeigt einen vorhandenen Dienst. Erst **Überwacht** bestätigt den erfolgreichen Abruf der Quelle.
3. Unter **Ereignisse** die ersten Meldungen prüfen. Den Versand bis zur Kontrolle der Regeln und Empfänger ausgeschaltet lassen.

| Welche Quelle soll hinzukommen? | Anleitung |
| --- | --- |
| Statusmeldungen der Anbieter von Leitstellen- und Alarmierungssoftware | [Anbieterstatus und Quellenliste](Anbieterstatus.md) |
| SSH, sudo, Windows-Anmeldungen, Fail2Ban und IPBan | [SSH-Schlüssel und sudo](SSH.md#ssh-schlüssel-und-sudo-unter-linux) · [Sammler je Quelle](Sammler.md#einzelne-sammler) |
| Nginx oder Apache hinter einem Proxy | [Webprotokolle und Besucheradresse](../web-monitoring.md) |
| Anwendung oder Identitätsdienst | [Anwendungsereignisse und Keycloak](Anwendungen-und-Keycloak.md) |
| MQTT-Broker, Container oder Cluster | [Mosquitto](MQTT-Docker-Kubernetes.md#mqtt-mit-mosquitto) · [Docker Events](MQTT-Docker-Kubernetes.md#docker-events) · [Kubernetes-Audit](MQTT-Docker-Kubernetes.md#kubernetes-audit) |

## Alarme einrichten und prüfen

| Aufgabe | Anleitung |
| --- | --- |
| Fehlversuche, Kontoübernahmen und Ausfälle beurteilen | [Alarmregeln und Schwellen](Alarmregeln.md) · [Ausfallzeiten](Alarmregeln.md#serverausfälle-und-gestoppte-dienste) |
| Warnungen an einen Chat und kritische Alarme an die IT-Bereitschaft senden | [GroupAlarm-Flows einrichten](GroupAlarm.md) |
| Ein Gerät im WLAN koppeln und den Empfang testen | [Android und iPhone](../../mobile/README.md) · [Testnachrichten](../../mobile/README.md#mitteilungen-testen) |
| Quell-IP, zeitlichen Verlauf oder Versandbeleg prüfen | [Sicherheitsvorfälle](Sicherheitsvorfaelle.md) |
| Verbindungsfehler beheben und Daten sichern | [Betrieb und Fehlersuche](Betrieb.md) · [Aufbewahrungsfristen](Sicherheitsvorfaelle.md#aufbewahrung-der-sicherheitsvorfälle) |

## Lokale Analyse verstehen

Die [Verhaltensanalyse](Verhaltensanalyse.md) lernt wiederkehrende Zugriffsmuster pro Server. Für dienstübergreifende Auswertungen lassen sich [Konten verknüpfen](Verhaltensanalyse.md#konten-über-mehrere-dienste-verknüpfen) und mit [Active Directory, LDAP oder Keycloak](../directory.md) abgleichen. Unser [lokaler Ereignis-Transformer](Ereignis-Transformer.md) lernt aus geeigneten Sitzungen vor Ort. Unter **Lernen** prüft ihr seine Hinweise, entscheidet über die Freigabe und könnt die [GPU der Zentrale](Ereignis-Transformer.md#gpu-der-zentrale) testen.

**Grenzen im Pilotbetrieb.** Ein Hinweis muss geprüft werden. Der Monitor sperrt keine Konten oder Adressen. Eine HTTP-Annahme bestätigt nur die Rückmeldung des Endpunkts. Empfang und Alarmierung der IT-Bereitschaft vor Ort gesondert testen.
