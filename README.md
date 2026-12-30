# ArgusWacht

**100 % Open Source. 0 € Lizenzkosten.** · [MIT-Lizenz](LICENSE)

ArgusWacht ist eine lokale IT-Überwachung für **Feuerwehren und Leitstellen**. Die Zentrale erkennt auffällige Anmeldungen, verknüpft Ereignisse über mehrere Dienste hinweg und meldet Ausfälle. Ihr könnt den Server im Gerätehaus ebenso überwachen wie die Dienste einer Leitstelle. Für öffentliche Statusmeldungen zu Leitstellenanbindungen und Alarmierungsdiensten legt ihr die Regeln je Anbieter fest.

**[Handbuch](docs/wiki/Home.md) · [Updates](docs/wiki/Updates.md) · [GitHub-Wiki](https://github.com/Smart-PSA-GmbH/ArgusWacht/wiki) · [Release-Kandidaten](docs/wiki/Rollout.md) · [Docker Compose](docs/docker.md) · [Installation als Dienst](docs/wiki/Installation.md) · [Client-Updates](docs/wiki/Updates.md#client-aktualisieren)**

## Aus dem Quellcode installieren

Unter Linux mit systemd oder auf dem Mac im eigenen Benutzerkonto starten.

```sh
git clone https://github.com/Smart-PSA-GmbH/ArgusWacht.git
cd ArgusWacht
./install.sh
```

Das [Installationsskript](docs/wiki/Installation.md#aus-dem-quellcode-installieren) prüft Go, installiert bei Bedarf eine eigene Kopie für ArgusWacht und startet den Einrichtungsdialog. Unter Linux wählt ihr **Zentrale** oder **Client**, auf dem Mac **Zentrale**. Für einen neuen Client in der Zentrale **Server → Neue Clientanfragen zulassen** einschalten. Im Installer die Adresse der Zentrale eingeben, den ZIP-Pfad mit Enter überspringen und [die Nummer vergleichen](docs/wiki/Installation.md#client-per-nummer-koppeln). Unter Linux startet der Installer den gewählten Systemdienst automatisch. Die Überwachung schaltet ihr in der Zentrale ein.

Für eine neue Zentrale legt `./install.sh -owner leitung` den Inhabernamen fest. Standard ist `admin`. Ab `v0.1.0-rc.5` enthält `private/admin-password.txt` im Installationsordner einen einmaligen **Einrichtungscode**. Prüft unter **Owner-Passwort festlegen** den angezeigten Inhabernamen. Gebt den Code und zweimal euer eigenes Passwort ein. Es muss sich vom Code unterscheiden, mindestens 16 Zeichen lang sein und darf höchstens 1024 Byte umfassen. Danach seid ihr direkt angemeldet und könnt [persönliche Konten einrichten](docs/wiki/Benutzer.md).

**Nach der Linux-Installation** läuft die Zentrale als Dienst. Öffnet die [Webverwaltung auf dem Server oder im LAN](docs/wiki/Installation.md#linux-zentrale-öffnen). Ein manueller Start mit `./monitor` im Projektordner entfällt. Für ältere Linux-Dienste gibt es einen [einmaligen Update-Befehl](docs/wiki/Updates.md#linux-zentrale-aktualisieren).

**Bestehende Linux-Installationen** behalten beim Update ihre bisherigen Namen. Ab `v0.1.0-rc.7` könnt ihr [Dienste, Konten und Ordner auf ArgusWacht umstellen](docs/wiki/Linux-Migration.md). Aktualisiert zuerst die Zentrale und dann die Clients. Plant für die freiwillige Umstellung ein Wartungsfenster ein.

Nach einem Merge in `main` vergibt die [Release-Action](docs/wiki/Rollout.md#veröffentlichung-über-github) die nächste RC-Nummer automatisch. Die Datei `VERSION` legt während einer RC-Serie die Untergrenze fest. Für eine stabile Veröffentlichung wird die genaue Version dort ausdrücklich eingetragen.

Unter **Server → Server-Updates** können Inhaber und Administratoren [neue Versionen der Zentrale freigeben](docs/wiki/Updates.md). Die Zentrale prüft beim Start und alle sechs Stunden die [GitHub-Releases](https://github.com/Smart-PSA-GmbH/ArgusWacht/releases).

Ab `v0.1.0-rc.6` lädt die Zentrale für gekoppelte Linux- und Windows-Clients die signierten Programme zur eigenen Version automatisch von GitHub. Unter **Server → Client-Updates** gebt ihr [jedes Update pro Rechner frei](docs/wiki/Updates.md#client-aktualisieren). Die Clients brauchen dafür keinen Internetzugang. Wenn ihr eigene Pakete in `state/updates` bereitstellt, bleibt die [lokale Verteilung](docs/wiki/Rollout.md#eigene-client-pakete) aktiv.

Den [Docker-Sammler auf Linux-Clients](docs/wiki/Installation.md#docker-sammler-über-die-zentrale-einschalten) aktiviert ihr unter **Server → Einrichten**. Fehlt bei bestehenden Installationen die lokale Freigabe, bereitet `./install.sh --enable-docker` den Export einmalig auf dem Client vor.

**Direktzugriff über SSH ohne Client** braucht eigene Leserechte auf dem Zielserver. Die Zentrale führt die Abfragen ohne `sudo` aus. Prüft den Zugriff auf das [Systemjournal unter Ubuntu](docs/wiki/SSH.md#systemjournal-unter-ubuntu), den [Docker-Export mit Logrotation](docs/wiki/Dienste.md#docker-mit-einem-lesekonto) und die [Nginx-Protokolle](docs/wiki/Dienste.md#nginx-leserechte-unter-ubuntu) jeweils für die gewünschten Quellen.

Unter **Sicherheitsvorfälle** zeigt die Zentrale die [Herkunft der Quell-IP](docs/wiki/Sicherheitsvorfaelle.md#herkunft-der-quell-ip). Land, Netzbetreiber und Netzblock werden lokal ermittelt. Ein Zugriff aus einem Netz außerhalb Deutschlands erhält mindestens die Stufe **Mittel**. Der zusätzliche Hinweis bleibt standardmäßig lokal.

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
3. Die [Alarmregeln](docs/wiki/Alarmregeln.md) prüfen. Unter [Benachrichtigung](docs/wiki/GroupAlarm.md) die lokale Alarmierung per App einschalten und die [App mit dem persönlichen QR-Code verbinden](mobile/README.md). Über das WLAN empfängt sie normale Mitteilungen und kritische Alarme. Die iOS-Standardversion benötigt dafür die geöffnete App.
4. Bei Bedarf unter **+ GroupAlarm** den Messenger- oder Alarm-Flow aktivieren. Standardmäßig springt die App ein, wenn ein benötigter Flow fehlt oder die Annahme ausbleibt. Alternativ könnt ihr beide Wege parallel nutzen oder nur über GroupAlarm senden.
5. Optional unter [Anbieterstatus](docs/wiki/Anbieterstatus.md) öffentliche Statusmeldungen für die genutzten Leitstellen- und Alarmierungsdienste einschalten.
6. Unter [Funkspektrum](docs/wiki/Funkspektrum.md) eigene Bandpläne für Meshsticks an der Zentrale oder an Clients vorbereiten und Warnzeiten für Dauerbelegung oder auffällige Pegel festlegen.

**Pilotbetrieb.** ArgusWacht liefert Hinweise zur Prüfung. Es sperrt keine Konten oder IP-Adressen. Ein auffälliges Ereignis allein beweist weder einen Angriff noch den Einsatz eines KI-Agenten.

[MIT-Lizenz](LICENSE) · Copyright (c) 2026 Smart PSA GmbH
