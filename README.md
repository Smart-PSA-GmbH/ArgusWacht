# ArgusWacht

**100 % Open Source. 0 € Lizenzkosten.** · [MIT-Lizenz](LICENSE)

ArgusWacht ist eine lokale IT-Überwachung für **Feuerwehren und Leitstellen**. Die Zentrale erkennt auffällige Anmeldungen, verknüpft Ereignisse über mehrere Dienste hinweg und meldet Ausfälle. Ihr könnt den Server im Gerätehaus ebenso überwachen wie die Dienste einer Leitstelle. Für öffentliche Statusmeldungen zu Leitstellenanbindungen und Alarmierungsdiensten legt ihr die Regeln je Anbieter fest.

**[Handbuch](docs/wiki/Home.md) · [GitHub-Wiki](https://github.com/Smart-PSA-GmbH/ArgusWacht/wiki) · [Release-Kandidaten](docs/wiki/Rollout.md) · [Docker Compose](docs/docker.md) · [Installation als Dienst](docs/wiki/Installation.md) · [Client-Updates](docs/wiki/Rollout.md#client-updates-über-die-zentrale)**

## Aus dem Quellcode installieren

Unter Linux mit systemd oder auf dem Mac im eigenen Benutzerkonto starten.

```sh
git clone https://github.com/Smart-PSA-GmbH/ArgusWacht.git
cd ArgusWacht
./install.sh
```

Das [Installationsskript](docs/wiki/Installation.md#aus-dem-quellcode-installieren) prüft Go, installiert bei Bedarf eine eigene Kopie für ArgusWacht und startet den Einrichtungsdialog. Unter Linux wählt ihr **Zentrale** oder **Client**, auf dem Mac **Zentrale**. Für einen neuen Client in der Zentrale **Server → Neue Clientanfragen zulassen** einschalten. Im Installer die Adresse der Zentrale eingeben, den ZIP-Pfad mit Enter überspringen und [die Nummer vergleichen](docs/wiki/Installation.md#client-per-nummer-koppeln). Unter Linux startet der Installer den gewählten Systemdienst automatisch. Die Überwachung schaltet ihr in der Zentrale ein.

## Lokal ausprobieren

Im Projektverzeichnis mit Go ab 1.26.0 starten und [http://127.0.0.1:8787](http://127.0.0.1:8787/) öffnen.

```sh
go run . demo -web 8787
```

Die [Demo](docs/wiki/Demo.md) zeigt unter **Ereignisse** unter anderem eine Reihe von Fehlanmeldungen und eine anschließende erfolgreiche Anmeldung. Sie verwendet synthetische Daten, braucht kein Passwort und versendet keine Nachrichten. Mit `Strg+C` beenden.

## Eigene lokale KI

ArgusWacht trainiert einen [eigenen Ereignis-Transformer](docs/wiki/Ereignis-Transformer.md) direkt auf der Zentrale. Unter **Lernen** seht ihr, ob genug geeignete Sitzungen vorliegen und wie das Modell neue Ereignisse einordnet. Erst **Für Hinweise freigeben** verbindet die lokale Modellbewertung mit euren Alarmregeln.

Mit `go run . ai-check` könnt ihr das Training und die Vorhersagen offline an synthetischen Fällen prüfen. Mit `go run . ai-check -stability` vergleicht ihr 20 weitere Aufteilungen mit dem Häufigkeitsmodell. Die Zentrale benötigt weder einen externen KI-Dienst noch fremde Modellgewichte.

Unter [Sicherheitsvorfälle](docs/wiki/Sicherheitsvorfaelle.md#lokale-ki) könnt ihr für jede Modellversion getrennt prüfen, wie viele bestätigte Vorfälle sie erkannt hat, wie häufig sie bei legitimen Zugriffen gewarnt hat und wo sie kein Urteil abgeben konnte.

## Mindestanforderungen

| Rolle | Voraussetzung |
| --- | --- |
| Zentrale | 64-Bit-Linux, Windows oder macOS. Für einen kleinen Pilotbetrieb mit 1 vCPU, 512 MiB freiem RAM und 1 GiB freiem Speicher plus Ereignisarchiv planen. |
| Docker-Variante | Linux-Container auf AMD64 oder ARM64, Docker mit BuildKit und Compose, feste private IPv4-Adresse und persistentes Volume |
| Überwachte Server | Linux mit systemd-Journal oder Windows Server ab 2016 mit aktivierter Anmeldeüberwachung. Pro Server [SSH](docs/wiki/SSH.md) oder einen [lokalen Sammler](docs/wiki/Sammler.md) wählen. |

Die Größenangaben sind Startwerte. Die [vollständigen Anforderungen](docs/wiki/Anforderungen.md) enthalten Ports, Leserechte und den Speicherbedarf je Quelle. Die CPU genügt. Unter **Lernen → GPU verwenden** kann die Zentrale eine vorhandene [OpenCL-GPU prüfen](docs/wiki/Ereignis-Transformer.md#gpu-der-zentrale) und für Vorhersagen nutzen. Go wird nur zum Bauen aus dem Quellcode benötigt.

## Erste Einrichtung

1. Beim [ersten Start](docs/wiki/Installation.md#einrichtung-im-browser) **Zentrale** wählen und vor der Aktivierung [Datenquellen und Löschfristen prüfen](docs/datenschutz.md).
2. Die [Anfrage des Clients annehmen oder einen Zielserver manuell einrichten](docs/wiki/Server.md). In der **Übersicht** die gewünschten [Dienste einschalten](docs/wiki/Dienste.md) und den ersten erfolgreichen Abruf prüfen.
3. [Alarmregeln](docs/wiki/Alarmregeln.md) in der Vorschau prüfen. Bei Bedarf [GroupAlarm](docs/wiki/GroupAlarm.md) für Messenger und Alarm getrennt aktivieren.
4. Optional ein [Android-Gerät oder iPhone per QR-Code koppeln](mobile/README.md). Die App kann kritische Alarme im WLAN empfangen, wenn GroupAlarm deren Annahme nicht bestätigt. Die iOS-Standardversion benötigt dafür die geöffnete App.
5. Optional unter [Anbieterstatus](docs/wiki/Anbieterstatus.md) öffentliche Statusmeldungen für die genutzten Leitstellen- und Alarmierungsdienste einschalten.

**Pilotbetrieb.** ArgusWacht liefert Hinweise zur Prüfung. Es sperrt keine Konten oder IP-Adressen. Ein auffälliges Ereignis allein beweist weder einen Angriff noch den Einsatz eines KI-Agenten.

[MIT-Lizenz](LICENSE) · Copyright (c) 2026 Smart PSA GmbH
