<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Direktzugriff mit Dienstkonto

Die Zentrale fragt die Systemanmeldungen über eine wiederverwendete SSH-Verbindung ab. Beim ersten Abruf setzt sie die Leseposition an das aktuelle Protokollende. Sie prüft anschließend ungefähr alle fünf Sekunden auf neue Einträge. Gespeicherte Positionen liegen in `state/remote` und sind an Alias und SSH-Hostschlüssel gebunden. Bei geändertem Hostschlüssel zunächst dessen Herkunft klären. Nach dem Wechsel beginnt die Abfrage am aktuellen Ende.

- **Windows** verwendet ein eigenes Active-Directory-Konto wie `wache\svc_monitor` oder `svc_monitor@wache.intern`. Das Konto braucht SSH-Zugang und Leserechte auf das Sicherheitsprotokoll. Die [Microsoft-Dokumentation zur Schlüsselanmeldung](https://learn.microsoft.com/en-us/windows-server/administration/openssh/openssh_keymanagement) beschreibt die Einrichtung für Domänenkonten. Der Dienst verwendet weder WinRM noch ein gespeichertes Domänenpasswort.
- **Linux** verwendet ein eigenes Konto wie `svc_monitor` ohne Root-Zugang. Den Lesezugriff auf das Journal gezielt prüfen. Eine Mitgliedschaft in `systemd-journal` gibt Zugriff auf das gesamte Systemjournal, wie im [Handbuch von journalctl](https://man7.org/linux/man-pages/man1/journalctl.1.html) beschrieben.

Unter **Server → Server hinzufügen** eine private IP oder einen internen DNS-Namen, SSH-Port und Lesekonto eintragen. Für externe Server und Cloud-VMs **Öffentliches SSH-Ziel** aktivieren. Dann sind ein vollständiger DNS-Name oder eine öffentliche IPv4- oder IPv6-Adresse zulässig. Adresse und Port in getrennte Felder eintragen. Bei einem vorhandenen Eintrag unter **Einrichten → Server bearbeiten** ändern.

Die Einstellung gilt je Server. Im LAN verbindet sich die Zentrale ausschließlich mit privaten IP-Adressen. Liefert der Router für einen lokalen Namen neben einer privaten IPv4-Adresse auch eine reguläre globale IPv6-Adresse, nutzt die Zentrale ausschließlich die private IPv4-Adresse. Auch bei einem Verbindungsfehler wechselt sie nicht auf die globale IPv6-Adresse. Andere Mischungen aus privaten und öffentlichen Adressen sowie unzulässige Sonderadressen blockieren den Zugriff. Bei einem öffentlichen SSH-Ziel müssen alle DNS-Antworten reguläre öffentliche Adressen sein.

Die Zentrale prüft den Ed25519-Hostschlüssel in beiden Modi. Ein Web- oder Proxy-Endpunkt kann auf einen anderen Rechner als der SSH-Dienst zeigen.

Bei ausgeschalteter Überwachung nach der Einrichtung unter **Server → Einrichten → SSH-Zugang testen** einmalig die Anmeldung und den Lesezugriff auf das Systemprotokoll prüfen. Der Test verwendet den gespeicherten Zugang und den bestätigten Hostschlüssel. Er verändert die Leseposition nicht und löst selbst keinen Versand aus. **Übersicht** und **Server** zeigen das Ergebnis mit Uhrzeit und gegebenenfalls Fehlergrund.

Das Lesekonto erhält durch die Einrichtung keine automatische Freigabe. Die eigene SSH-Anmeldung kann im überwachten Protokoll auftauchen. Im Vorschaumodus prüfen und nur für den passenden Dienst und die tatsächliche Quelladresse der Zentrale freigeben.

## Neues SSH-Lesekonto per Skript

Unter **Server → Server hinzufügen → Linux → Direktzugriff über SSH** die Anmeldung wählen. **Neues SSH-Lesekonto einrichten · Linux** öffnen und einen freien Kontonamen wie `svc_monitor` einsetzen. Der Assistent ist für Ubuntu und Debian mit systemd und eingerichtetem OpenSSH-Server gedacht. Bestehende Konten können direkt eingetragen werden.

1. Nur die benötigten Zusatzquellen auswählen. Die Vorschau prüfen und **Skript kopieren** wählen. Das Skript als Administrator im Terminal des **Linux-Zielservers** einfügen. Die Zentrale führt es nicht selbst aus. Der einmalige Aufruf mit `sudo` legt ein eigenes Konto mit Lesezugriff auf das **gesamte Systemjournal** an. Es erhält keine sudo-Freigabe. Bei einem vorhandenen Konto, einer gleichnamigen Gruppe oder einem vorhandenen Home-Verzeichnis bricht das Skript ab.
2. **Mit Passwort** das neue Passwort im Terminal zweimal verdeckt eingeben und im Formular hinterlegen. Nach dem Speichern unter **Einrichten → Serveridentität prüfen** den Fingerabdruck mit der Terminalausgabe vergleichen. Nur bei Übereinstimmung bestätigen. Die SSH-Passwortanmeldung muss am Ziel bereits erlaubt sein. Die Zwischenablage enthält kein Passwort.
3. **Mit Schlüssel** den angezeigten SHA256-Wert im Formular eintragen und speichern. Unter **Einrichten → Anmeldeschlüssel kopieren** die öffentliche Schlüsselzeile holen und in das wartende Terminal einfügen. Alternativ nach dem Speichern das Skript direkt unter **Einrichten** mit dem öffentlichen Schlüssel kopieren. Nur eine Variante ausführen.
4. Bei ausgeschalteter Überwachung **SSH-Zugang testen**, anschließend den Server einschalten und die [Leserechte je Quelle prüfen](Dienste.md).

**Optionale Quellen** sind anfangs ausgeschaltet. Für Nginx, Apache und Mosquitto benötigt der Zielserver das Paket `acl`. Der Assistent gibt nur vorhandene Dateien an den [festen Lesepfaden](Dienste.md#feste-lesepfade) frei. Die Rechte nach der Logrotation erneut prüfen. Für einen neuen [Docker-Export](Dienste.md#docker-mit-einem-lesekonto) braucht der Host die lokale Docker Engine und `logrotate`. Der Exportdienst läuft als root. Die Datei und die Rotation verwenden die eigene Gruppe des neuen Kontos. Vorhandene Exporte bleiben bestehen.

Bricht die Einrichtung nach dem Anlegen des Kontos ab, den gemeldeten Schritt gezielt prüfen und abschließen. Ein erneuter Skriptaufruf überschreibt das Konto nicht.

## Systemjournal unter Ubuntu

Für den Direktzugriff braucht der Zielserver keinen ArgusWacht-Client. Die Zentrale ruft `journalctl` mit dem gespeicherten SSH-Konto **ohne sudo** auf. Auch ein Konto, das `sudo` verwenden darf, kann dabei an fehlenden Leserechten scheitern.

Auf dem **Zielserver** mit diesem SSH-Konto anmelden. Die Prüfung zeigt keine Journalinhalte an.

```sh
id -un
id -nG
/usr/bin/journalctl --system --no-pager --output=json --output-fields=_UID --lines=1 |
  grep -q '"__CURSOR"' && echo 'Systemprotokoll lesbar'
```

Fehlen die Rechte, darf die Administration das Konto nur dann in `systemd-journal` aufnehmen, wenn es das **gesamte Systemjournal** lesen darf. In allen Beispielen `svc_monitor` durch den hinterlegten SSH-Benutzernamen ersetzen.

```sh
sudo usermod -aG systemd-journal svc_monitor
```

Nach jeder Gruppenänderung eine **neue SSH-Verbindung** aufbauen. Zum Nachprüfen neu anmelden und den ersten Block wiederholen. In der Zentrale die Überwachung dieses Servers ausschalten, unter **Server → Einrichten → SSH-Zugang testen** auf **Systemprotokoll lesbar** prüfen und die Überwachung wieder einschalten. Ein Serverneustart ist dafür nicht nötig.

Der Test prüft nur das Systemprotokoll. Für [Docker](Dienste.md#docker-mit-einem-lesekonto) und [Nginx](Dienste.md#nginx-leserechte-unter-ubuntu) die Leserechte separat einrichten und bei bestehender SSH-Verbindung je ausgeschalteter Quelle **Leserechte prüfen** wählen.

## Linux mit Benutzername und Passwort

1. Unter **Server → Server hinzufügen** die Optionen **Linux**, **Direktzugriff über SSH** und **Benutzername und Passwort** wählen. Das Lesekonto muss sich bereits über die SSH-Methode `password` anmelden können. Interaktive Rückfragen und Einmalcodes kann der Dienst nicht beantworten.
2. Benutzername und Passwort eingeben und speichern. Das Formular benötigt keinen SHA-Wert. Für diese Anmeldemethode entfällt die Einrichtung eines öffentlichen Schlüssels beim Dienstkonto.
3. Im regulären Betrieb unter **Einrichten → Serveridentität prüfen** den Fingerabdruck abrufen. Der Abruf erfolgt ohne Anmeldung. Den angezeigten Wert über einen unabhängigen Zugang mit `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub` auf dem Zielserver vergleichen. Nur bei Übereinstimmung bestätigen. Dieser [Vergleich des Hostschlüssels](https://man.openbsd.org/ssh.1#VERIFYING_HOST_KEYS) schützt die Zuordnung zum Zielserver.
4. **SSH-Zugang testen**, dann die Überwachung einschalten. Die Zentrale prüft bei jedem Verbindungsaufbau den bestätigten Hostschlüssel vor der Passwortübermittlung. Bei einem abweichenden Schlüssel bleibt das Passwort lokal. Scheitert die Passwortanmeldung des Dienstkontos im laufenden Betrieb, zeigt die Zentrale den Fehler an und pausiert den Zugriff auf diesen Server bereits beim ersten Fehlschlag. Zugang prüfen, bei Bedarf korrigieren und die Überwachung erneut einschalten.

Bei unverändertem Ziel und Dienstkonto behält ein leeres Passwortfeld beim Bearbeiten das gespeicherte Passwort. Bei einem Wechsel von Adresse, Port oder Benutzername ist es erneut einzugeben. Das gilt auch beim Wechsel zwischen privatem und öffentlichem Ziel, wenn der Hostschlüssel bereits bestätigt wurde. Wer von Schlüssel- zu Passwortanmeldung wechselt, sollte den bisherigen öffentlichen Monitor-Schlüssel aus `.ssh/authorized_keys` des Lesekontos entfernen. Die Demo überträgt und speichert kein Passwort und ruft keine Serveridentität ab.

## SSH-Schlüssel für Linux und Windows

Den Ed25519-Hostschlüssel direkt am Ziel über einen vertrauenswürdigen Zugang prüfen. Das Formular zeigt den passenden `ssh-keygen`-Befehl. Nur den Teil `SHA256:…` eintragen.

Der Fingerabdruck identifiziert den Zielserver. Die Anmeldung der Zentrale erfolgt mit einem eigenen Schlüsselpaar pro Eintrag. Nach dem Speichern unter **Einrichten → Anmeldeschlüssel kopieren** die vollständige öffentliche Schlüsselzeile in `.ssh/authorized_keys` des Lesekontos hinterlegen. Die Zentrale erzeugt je Server ein eigenes Schlüsselpaar. Lehnt der Server die Schlüsselanmeldung ab, pausiert die Zentrale die Überwachung dieses Ziels, damit sie keine Serie abgelehnter Anmeldungen verursacht. Nach Korrektur den Einzeltest verwenden und die Überwachung wieder einschalten. Bei Wechsel von Konto oder Hostschlüssel den neuen öffentlichen Schlüssel einrichten und den alten Eintrag am Ziel entfernen. Auch beim Löschen des Zugangs oder Wechsel zum Sammler den bisherigen Schlüssel am Ziel entfernen.

## SSH-Schlüssel und sudo unter Linux

Bei einer Anmeldung mit öffentlichem Schlüssel liest die Zentrale den SHA256-Fingerabdruck des Benutzerschlüssels aus der OpenSSH-Meldung, sofern er vorhanden ist. Die Regel **SSH-Anmeldung mit Schlüssel** protokolliert diesen Vorgang standardmäßig lokal. Der Fingerabdruck zeigt, welcher Schlüssel benutzt wurde. Wer den Schlüssel tatsächlich verwendet hat, lässt sich daraus allein nicht ableiten.

Die Regel **Fehlgeschlagene sudo-Versuche** zählt die von sudo gemeldeten Fehleingaben innerhalb von zehn Minuten nach einer SSH-Anmeldung. Die Zentrale vergleicht Server, Konto und, sofern verfügbar, die Sitzungskennung des Journals. Fehlt diese, wird ein rein zeitlicher Zusammenhang ausdrücklich als unbestätigt gekennzeichnet. Bei abweichenden Sitzungskennungen werden keine Versuche zusammengezählt. Unter **Alarmregeln** lässt sich bereits bei einer gemeldeten Fehleingabe ein Alarm wählen.

Der Leser verarbeitet englische Zusammenfassungen von `/usr/bin/sudo` oder `/bin/sudo` im systemd-Journal. Einträge können mehrere Versuche enthalten. Einzeln protokollierte PAM-Fehler werden nicht zusätzlich gezählt. Bei anderen Meldungsformaten oder ohne Passwortabfrage kann der Hinweis ausbleiben. Die Zentrale speichert keine Befehlsargumente aus diesen Meldungen. Benutzerschlüssel, Konten und Sitzungskennungen werden nicht an GroupAlarm gesendet.
