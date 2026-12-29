<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Funkspektrum überwachen

Mit ArgusWacht könnt ihr prüfen, ob eine Frequenz über längere Zeit belegt ist, der Pegel ungewöhnlich ansteigt oder ein erwarteter Träger fehlt. Die Zentrale wertet die Messungen auch bei geschlossenem Browser aus.

Pro aktivem Band braucht ihr einen kompatiblen USB-Funkempfänger, zum Beispiel einen Meshstick mit CH341 und SX1262. So könnt ihr an der Zentrale TETRA und an einem Client gleichzeitig EU 868 beobachten. Die Empfänger messen ausschließlich die Signalstärke.

## Ohne Hardware ausprobieren

Öffnet das [Funkspektrum in der Live-Demo](https://www.arguswacht.de/demo/index.html#spectrum). Die Pegelkurven und der Wasserfall zeigen simulierte Messungen. Alle Änderungen bleiben bis zum Neuladen im Browser. Es werden keine Nachrichten oder Alarme verschickt.

1. Bei **TETRA** unter **Funklage** erst **Normalbetrieb**, dann **Pegelanstieg** oder **Träger fehlt** wählen. Bei **EU 868** lässt sich eine **Dauerbelegung** simulieren.
2. Mit **Zur Warnung** und **Zum Alarm** die Wartezeit überspringen. Unter **Vorfälle ansehen** den simulierten Verlauf prüfen. Die Standardwerte sind **60 Sekunden bis zum Messenger-Hinweis** und **300 Sekunden bis zum Alarm**, jeweils ab der ersten Auffälligkeit.
3. Über **Bearbeiten** die Fristen pro Band ändern. Mit **Messausfall** prüfen, wie die Anzeige bei ausbleibenden Messwerten aussieht.

Die [lokale Demo](Demo.md) verwendet für ihre beiden schreibgeschützten Beispielbänder verkürzte Fristen von 10 und 30 Sekunden.

## Band vorbereiten

1. **Funkspektrum → + Band hinzufügen** öffnen. Einen kurzen Namen vergeben und die **Zentrale** oder einen registrierten Client auswählen. SSH-Ziele können keine Messaufträge empfangen.
2. Den Bandplan wählen. Für einen einzigen Messpunkt dieselbe Frequenz als Start und Ende eintragen. Komma und Punkt sind möglich. Bis der Empfänger bereit ist, den USB-Port leer lassen und **Messung einschalten** ausgeschaltet lassen.
3. Die Auswertung wählen. Für einen normalerweise freien Kanal eignet sich **Dauerbelegung**. Für ein normalerweise vorhandenes Signal eignet sich **Lernend**. Schwelle, Abweichung und beide Fristen festlegen. **Band speichern**.
4. Den passenden Empfänger anschließen und über **Bearbeiten** seinen USB-Port auswählen. Den Anschluss bei mehreren gleichen Empfängern durch einzelnes Anstecken prüfen. **Messung einschalten** und speichern. Je aktivem Band ist ein eigener Empfänger erforderlich. Bis zu 64 Pläne und 16 aktive Empfänger je Messstelle sind möglich.
5. Nach den ersten Durchläufen die Pegelkurve, die Dauer eines Durchlaufs und den Wasserfall prüfen. Die Belegung bezeichnet den Anteil der Messpunkte ab der Schwelle im aktuellen Durchlauf. Der Wasserfall zeigt bis zu 60 im Browser empfangene Durchläufe. Die neueste Zeile steht oben.

| Profil | Messpunkte im vollständigen Plan | Schritt |
| --- | --- | --- |
| EU 868 | 863 bis 870 MHz | 25 bis 500 kHz |
| TETRA Uplink | 380,0125 bis 384,9875 MHz | 25 kHz |
| TETRA Downlink | 390,0125 bis 394,9875 MHz | 25 kHz |
| TETRA Uplink und Downlink | Je 200 Punkte in beiden Bereichen, die Lücke wird übersprungen | 25 kHz |
| Freie Wahl | Ausschnitt zwischen 150 und 960 MHz | 25 bis 500 kHz |

Start und Ende müssen auf dem gewählten Raster liegen. Pro Durchlauf sind höchstens 400 Punkte möglich. Bei TETRA beträgt die Empfangsbandbreite rund 23,4 kHz, sonst rund 117,3 kHz. Die Punkte werden nacheinander gemessen. Kurze Aussendungen können zwischen zwei Messungen liegen. Für eine schnellere Wiederholung einen kleineren Ausschnitt wählen.

## Nachmessungen bei TETRA

Im Modus **Dauerbelegung** beginnen die Nachmessungen, sobald der Pegel die Schwelle erreicht. Im Modus **Lernend** beginnen sie bei einem ungewöhnlichen Pegelanstieg gegenüber der gelernten Referenz. Der Empfänger prüft bis zu drei auffällige Frequenzen jeweils bis zu zwölfmal zusätzlich, verteilt über den nächsten Durchlauf. Länger auffällige Frequenzen haben Vorrang, bei gleichem Beginn die stärkeren. Der Empfänger misst weiterhin das ganze eingestellte Band. Ein Durchlauf kann dadurch etwas länger dauern.

Für jede nachgemessene Frequenz gilt der höhere Wert aus der regulären Messung und der zweitstärksten Nachmessung. So können zwei Treffer einen verpassten Impuls ausgleichen. Ein einzelner zusätzlicher Ausschlag reicht dafür nicht. Alle Werte eines Durchlaufs zählen zusammen als **eine** Messung für die Warn- und Alarmfrist. Die Frist beginnt mit dem ersten erkannten Treffer. Wie lange jemand die Sendetaste gedrückt hat, kann der Empfänger daraus nicht bestimmen.

Die Nachmessungen laufen automatisch. Bei einem Empfänger am Client müssen Zentrale und Client die Funktion unterstützen. Ältere Clients messen das Band im bisherigen Rhythmus weiter. Ein fehlender Träger allein löst keine Nachmessungen aus.

## Was die Zentrale meldet

**Dauerbelegung** prüft ab dem ersten Durchlauf, ob derselbe Messpunkt die eingestellte Schwelle durchgehend erreicht. Der Startwert von −85 dBm ist ein Beispiel. Vor der Freigabe am eigenen Standort anpassen. Eine wandernde Pegelspitze hält die Frist auf der vorherigen Frequenz nicht am Laufen.

**Lernend** bildet während der ersten 30 vollständigen Durchläufe eine feste Referenz pro Frequenz. Die Lernzeit muss typischen Betrieb abbilden. Die Zentrale verwirft bei der Bestimmung der Grenzen die jeweils drei niedrigsten und höchsten Werte. Sie erkennt einen Anstieg über die obere Grenze um mindestens die eingestellte Abweichung, anfangs 12 dB. Ein Träger gilt als erwartet, wenn er in mindestens 27 der 30 Durchläufe die Pegelschwelle erreicht hat. Er gilt als fehlend, wenn sein Pegel unter die Schwelle und um mindestens die Abweichung unter die untere Referenzgrenze fällt.

Das lokale KI-Modell gruppiert typische Pegelmuster mit Online-k-Means. Bei TETRA vergleicht es Uplink und Downlink getrennt. Es ergänzt die Begründung etwa um Hinweise auf breit verteilte Pegelanstiege. Die Freigabe einer Meldung hängt vom Messwert und seiner Dauer ab. Bei **Dauerbelegung** lernt das Modell nur aus Durchläufen unter der Schwelle. Nach einem Wechsel von Empfänger, Antenne oder Standort über **Referenz neu lernen** ein neues Profil aufbauen. Das löscht auch den laufenden Meldestatus des Bands. Ein Neustart erhält die gelernte Referenz und unterbricht die Zeitmessung.

| Befund | Voreingestellte Regel |
| --- | --- |
| Dieselbe Auffälligkeit in mindestens drei aufeinanderfolgenden Durchläufen über mindestens 60 Sekunden | Einmal Messenger |
| Auffälligkeit seit insgesamt 300 Sekunden und Warnung bereits erfasst | Einmal Alarm beim nächsten passenden Durchlauf |
| Mindestens drei unauffällige Messungen über mindestens fünf Sekunden | Nur protokollieren (Entwarnung) |
| Über 45 Sekunden ohne vollständige Messung, etwa nach Abziehen des Empfängers | Eigene Messenger-Meldung zum Messausfall |
| Erster vollständiger Durchlauf nach Messausfall | Nur protokollieren (Messung wieder verfügbar) |

Beide Fristen laufen ab der ersten Auffälligkeit. Die Warnzeit ist von 5 bis 86.400 Sekunden wählbar. Der Alarm muss später und spätestens nach sieben Tagen erfolgen. Messfehler und längere Lücken unterbrechen die Zeitmessung. Pro Band verwaltet die Zentrale jeweils einen laufenden Vorfall. Unter [Alarmregeln](Alarmregeln.md) legt ihr für jede der fünf Funkregeln fest, ob und wie die Zentrale melden soll. Unter [Benachrichtigung](GroupAlarm.md) wählt ihr den Versandweg. Bei unveränderten Regeln und **Nur App** erhält das gekoppelte Gerät zunächst eine normale Mitteilung und bei kritischer Eskalation einen Alarm. Für den externen Versand lassen sich Messenger- und Alarm-Flow getrennt aktivieren.

## Befunde vor Ort prüfen

Ein fehlendes Referenzsignal bei weiterlaufenden Messungen ist ein Anlass, die Gegenstelle, Antenne und Empfangslage zu prüfen. Fällt die Messung selbst aus, ist die Funklage unbekannt. Ein starker oder breit erhöhter Pegel kann auch durch regulären Betrieb entstehen. Aus der Empfangsleistung allein lassen sich weder absichtliches Jamming noch der Ausfall einer bestimmten Gegenstelle nachweisen. Beim Vergleich zweier Standorte helfen unabhängig erfasste Messwerte und der Betriebsstatus der Gegenstelle.

Die Erfassung ist passiv. Der Empfänger sendet nichts und liest weder Sprache noch Nachrichten. Der auswählbare Bereich garantiert keine Empfangsempfindlichkeit des konkreten Geräts. Für 380 und 390 MHz insbesondere Antenne und Eingangsfilter prüfen. Ein ausschließlich für 868 MHz ausgelegter Aufbau kann einen vorhandenen Träger übersehen.

## USB am Messort einrichten

Der Treiber unterstützt die CH341/SX1262-Platine mit der USB-Kennung `1a86:5512`. Diese Kennung identifiziert nur die USB-Brücke. Ordnet nur dafür vorgesehene Geräte zu. Andere Programme wie `meshtasticd` und Meshstick Control müssen den Empfänger vor der Messung freigeben. ArgusWacht beendet keine fremden Prozesse und löst keine Kernel-Treiber.

**Zentrale.** Die Zentrale sucht automatisch nach passenden USB-Anschlüssen. Schließt den Empfänger an und wählt unter **Funkspektrum → Bearbeiten** den USB-Port des Bands aus. Aktiviert **Messung einschalten**, speichert das Band und wartet auf einen vollständigen Durchlauf. Erst dabei prüft ArgusWacht den Funkchip.

**Client.** Erlaubt die Messung am Client bei der Einrichtung über **Passive Funkmessung mit Meshsticks erlauben** oder mit `-meshstick` bei `monitor install`. Bestehende Clients können die Freigabe über `ARGUSWACHT_MESHSTICK=1` in der Dienstumgebung erhalten. Startet den Clientdienst danach neu. Der lokale Sammler braucht eine freigegebene Quellenkonfiguration und ein Clientzertifikat. In der Zentrale muss der Client unter **Server** eingeschaltet sein. Prüft nach einer Neuregistrierung Messstelle und Port und speichert den Plan erneut.

### Linux

**Neue Zentrale mit systemd.** Startet `./install.sh` und wählt die Zentrale. Die USB-Freigabe erfolgt automatisch, auch auf einem Raspberry Pi. Ihr könnt den Empfänger später im laufenden Betrieb anschließen. Für einen neuen Linux-Client mit systemd wählt ihr die Funkmessung ausdrücklich aus, etwa mit `./install.sh -meshstick`.

**Bestehende Zentrale mit systemd.** Führt auf der Zentrale einmal im aktuellen ArgusWacht-Quellordner folgenden Befehl aus. Ihr braucht dafür Root-Rechte über `sudo`. Ein Programmupdate über die Weboberfläche allein ändert die USB-Rechte des Dienstes nicht.

```sh
./install.sh --enable-meshstick
```

Der Befehl erkennt eine Standardinstallation als `arguswacht-server.service` oder unter dem früheren Namen `smart-psa-server.service`. Bei Änderungen sichert er die Dienstdateien im Installationsordner unter `.previous-usb.*` und startet eine laufende Zentrale einmal neu. Plant dafür eine kurze Unterbrechung ein. Ein gestoppter Dienst bleibt gestoppt. Bei unveränderter Dienstdatei ist ein Neustart nur nötig, wenn der Assistent die Bibliothek oder Gruppe nachrüstet oder der laufende Prozess den vorhandenen USB-Bus nicht sieht. Eigene Dienstanpassungen und zusätzliche systemd-Konfigurationsdateien müsst ihr manuell prüfen.

**USB-Rechte.** Der Assistent benötigt udev und installiert bei Bedarf libusb 1.0 über APT (`libusb-1.0-0`) oder DNF (`libusb1`). Die [udev-Regel](../../examples/70-arguswacht-meshstick.rules) unter `/etc/udev/rules.d/99-zz-arguswacht-meshstick.rules` vergibt Lese- und Schreibrechte an die Gruppe `meshstick-usb` für Geräte mit `1a86:5512`. systemd gibt dem Dienst diese Zusatzgruppe und macht den USB-Bus bei aktivem `PrivateDevices=yes` sichtbar. Die Gruppe muss daher bei `id` für das Dienstkonto nicht erscheinen.

Die Regel gilt für bereits angeschlossene und später eingesteckte Empfänger. Falls die Freigabe bei der Installation scheiterte, behebt die gemeldete Ursache und führt auf der Zentrale `./install.sh --enable-meshstick` erneut aus. Steckt den Empfänger bei Bedarf einmal ab und wieder an. Falls libusb erst im laufenden Betrieb installiert wurde und der Dienst weiter eine fehlende Bibliothek meldet, startet ihn einmal neu.

#### Manuelle Einrichtung für bestehende Clients und angepasste Dienste

Eine funktionierende manuelle Freigabe könnt ihr beibehalten. Das folgende Beispiel gilt für einen Client mit systemd. Wählt den tatsächlichen [Dienstnamen](Linux-Migration.md#bisherige-namen), installiert libusb 1.0 und prüft vorab, ob bereits eigene USB-Regeln vorhanden sind. Übernehmt die benötigten Einstellungen in eure Konfiguration, ohne eigene Regeln zu überschreiben. Nutzt bei einer Standardzentrale den obigen Nachrüstbefehl, da zusätzliche systemd-Konfigurationsdateien die automatische Prüfung beim Update verhindern können.

```sh
dienst=arguswacht-client.service
getent group meshstick-usb >/dev/null || sudo groupadd --system meshstick-usb
sudo install -m 0644 examples/70-arguswacht-meshstick.rules /etc/udev/rules.d/99-zz-arguswacht-meshstick.rules
sudo udevadm control --reload-rules
sudo systemctl edit "$dienst"
```

Ergänzt bei einem privaten Geräteverzeichnis die folgenden Einstellungen. Die letzte Zeile ist nur für Clients erforderlich, deren Installation die Funkmessung noch nicht erlaubt.

```ini
[Service]
BindPaths=-/dev/bus/usb
DeviceAllow=char-usb_device rw
SupplementaryGroups=meshstick-usb
Environment=ARGUSWACHT_MESHSTICK=1
```

Steckt den Empfänger erneut ein und startet den Dienst mit `sudo systemctl restart "$dienst"` neu. Prüft anschließend einen vollständigen Durchlauf in der Webverwaltung.

### Windows x64

ArgusWacht kann den Empfänger direkt über **WinUSB** ohne zusätzliche libusb-DLL ansprechen. Dazu muss für das Gerät `USB\VID_1A86&PID_5512` der WinUSB-Treiber mit einer aktiven, registrierten Geräteschnittstelle eingerichtet sein. Prüft bei einem fehlenden Port im Geräte-Manager die Hardware-ID und den zugeordneten Treiber. Ein WCH-Treiber allein genügt für den direkten WinUSB-Zugriff nicht. ArgusWacht installiert oder wechselt keine Treiber. Klärt einen Wechsel mit eurer IT, da andere Anwendungen den bisherigen Treiber benötigen können.

Eine kompatible `libusb-1.0.dll` in `System32` hat Vorrang. In diesem Fall braucht der Empfänger einen dazu passenden Treiber. Kann ArgusWacht die Bibliothek laden und einbinden, wechselt es bei einem Zugriffsfehler nicht automatisch zu WinUSB. Startet ArgusWacht nach einer Treiber- oder Bibliotheksänderung neu und prüft die Portzuordnung.

### Anschluss und Messung prüfen

Im Installationsordner listet `./monitor meshstick-check` unter Linux oder `.\monitor.exe meshstick-check` in PowerShell die erkannten Anschlüsse auf. Im Quellordner geht das mit `go run . meshstick-check`. Ein sichtbarer Port allein bestätigt weder die Zugriffsrechte des laufenden Dienstes noch die Funktion des Funkchips.

Bei libusb beschreibt eine Kennung wie `usb-1-2.4` den Bus und die Anschlussfolge. WinUSB bildet eine feste Anschlusskennung aus dem USB-Controller und der Portfolge, etwa `usb-w…-11.3`. Ein anderer Empfänger am selben Anschluss kann dieselbe Kennung haben.

Wählt nach einem Wechsel zwischen libusb und WinUSB unter **Funkspektrum → Bearbeiten** den Port erneut aus und speichert das Band. Prüft die Zuordnung auch nach dem Umstecken, einem Hubwechsel oder einer geänderten Busnummer.

| Hinweis unter **Funkspektrum** | Prüfung vor Ort |
| --- | --- |
| USB-Bus nicht sichtbar oder USB-Zugriff verweigert | Unter Linux mit `lsusb -d 1a86:5512` das Gerät prüfen, danach Dienstfreigabe und udev-Regel. Unter Windows Treiber und Zugriffsrechte des Dienstkontos prüfen. |
| USB-Anschluss belegt | Andere Programme schließen, die denselben Empfänger verwenden. |
| Empfänger getrennt oder Zeitüberschreitung | Anschluss, Kabel und Stromversorgung prüfen. |
| Funkchip antwortet nicht wie erwartet | Prüfen, ob hinter der USB-Brücke ein kompatibler SX1262 angeschlossen ist. |

### Weitere Plattformen

- **macOS** als Zentrale benötigt libusb, etwa über `brew install libusb`.
- **Docker auf Linux** benötigt die Freigabe der tatsächlich genutzten Gerätedateien und die numerische GID der Gruppe `meshstick-usb`. Mit `lsusb -d 1a86:5512` und `getent group meshstick-usb` die Werte für den Host ermitteln. Die folgende Ergänzung für [Compose](../docker.md) zeigt ein Beispiel für Bus 001, Gerät 004 und GID 985. Weitere Empfänger einzeln hinzufügen. Nach erneutem Einstecken die Gerätenummer prüfen und den Container bei geänderter Zuordnung neu erstellen.

```yaml
services:
  server:
    group_add: ["985"]
    devices:
      - /dev/bus/usb/001/004:/dev/bus/usb/001/004:rw
```
