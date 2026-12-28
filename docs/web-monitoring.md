<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Nginx und Apache überwachen

Für einen öffentlichen Webserver empfiehlt sich der lokale Client. Er liest die Dateien auf dem Server. Die Zentrale erhält Zähler und bei bestimmten Auffälligkeiten die Quell-IP über die bestehende mTLS-Verbindung. Beim SSH-Direktzugriff gelangen schon für die Lesekontrolle bis zu 256 Bytes je Datei verschlüsselt zur Zentrale. Im Betrieb liest sie ganze Abschnitte beider Protokolle. Diese können personenbezogene Daten und Geheimnisse enthalten. [Datenschutz für den Betrieb](datenschutz.md) vorab prüfen.

Die Überwachung ändert keine Webserver-Konfiguration und braucht keinen neuen Eingang auf Port 80 oder 443. Bei einem Upgrade sind `nginx` und `apache` reservierte Quellennamen. Falls sie bisher als eigene JSON-Anwendungen genutzt wurden, zuerst den Anwendungsnamen in der Registrierung, den Zuordnungen, Freigaben und im erzeugenden Dienst ändern.

## Einrichten

1. **Protokolle vorbereiten.** Für jede gewünschte Quelle müssen `access.log` und `error.log` als reguläre Dateien im selben Ordner lesbar sein. Das Lesekonto benötigt auch beim Wechsel der Dateien Leserechte. Keine symbolischen Links einsetzen. Bei Rotation die vorherige Datei zunächst unkomprimiert als `.1` bereithalten. Uhrzeit synchronisieren. Zeitangaben ohne Zeitzone im Fehlerprotokoll interpretiert die auswertende Maschine in ihrer Ortszeit.
2. **Leseweg wählen.** Für den lokalen Client die Quelle in der Zentrale und in der lokalen Liste erlauben. Bei der Clientinstallation z. B. `-sources native,nginx` angeben. `auto` schließt beide Webquellen aus. Für einen schon eingerichteten Sammler die Quellenliste im Startbefehl oder in `installation.json` ergänzen, Leserechte prüfen und den Sammler neu starten. Für SSH genügt das berechtigte Lesekonto. Die Zentrale und die beteiligten Clients auf denselben Stand bringen.
3. **Server aufklappen.** Unter **Übersicht** oder **Server → Einrichten** erscheinen erkannte und optionale Quellen. Für SSH zuerst **Leserechte prüfen** wählen. Dann Nginx oder Apache einschalten. Die erste Abfrage setzt beide Lesepositionen ans Dateiende. Eine erneute Freigabe nach dem Ausschalten überspringt die Pause. Bei Verbindungsverlust und unveränderter Freigabe können Einträge nachgeliefert werden.
4. **Schwellen prüfen.** Unter **Alarmregeln → Webserver** an die gewöhnliche Last anpassen. Zum Testen eine isolierte Installation mit den betreffenden Regeln auf **Nur protokollieren** oder die Webdemo verwenden. Schalter und Versandwege gelten in einer laufenden Zentrale sofort.

| Quelle | Linux | Windows |
| --- | --- | --- |
| `nginx` | `/var/log/nginx/` | `C:\ProgramData\ArgusWacht\nginx\` |
| `apache` | `/var/log/apache2/` | `C:\ProgramData\ArgusWacht\apache\` |

Bei anderen Pfaden, etwa `/var/log/httpd/`, die passenden Ausgaben an den festen Lesepfaden bereitstellen. Container benötigen einen Dateiexport oder ein passendes Volume auf dem Host. Reine Ausgaben an stdout und stderr reichen nicht. Die Webleser benötigen keinen Docker-Socket. Die separate Docker-Quelle kann bei Start, Neustart und Fortsetzung typischer Containernamen wie `nginx`, `httpd` oder `portal-nginx-1` eine Quelle vorschlagen. Diese Hinweise verfallen nach spätestens 24 Stunden. Bereits laufende Container ohne neues Ereignis lassen sich manuell auswählen.

## Möglichst wenig protokollieren

Der Leser versteht die üblichen Common- und Combined-Formate. Als erstes Feld eine numerische IPv4- oder IPv6-Adresse verwenden. Vor dieser Adresse kann ein **fest konfigurierter** Alias wie `site=portal` stehen. Er beginnt mit einem Kleinbuchstaben, enthält höchstens 32 Zeichen und erlaubt danach auch Ziffern, Bindestrich und Unterstrich. Für mehrere virtuelle Hosts je Website einen eigenen konstanten Alias setzen. Ohne Alias zählen Zugriffe gemeinsam je Server und Quelle. Für den Alias keine personenbezogenen Angaben, ungeprüften Host-Header oder dynamischen Werte übernehmen.

Die folgenden Formatbeispiele vermeiden Benutzernamen, Query-Strings, Cookies, Referrer und Browserkennungen. Nur benötigte Ausgaben konfigurieren. Prüfen, ob URL-Pfade bereits personenbezogene Angaben enthalten. Wo nur Status und Last benötigt werden, kann im Format ein fester Schrägstrich den Pfad ersetzen. Fehlende Pfad- oder Abfrageinformationen begrenzen die Erkennung entsprechender Muster. Auch Fehlerprotokolle können komplette Anfragen enthalten und benötigen eigene Schutzmaßnahmen.

### Nginx

Das Format gehört in den `http`-Block. Die passende `access_log`-Direktive an der gewünschten Stelle für diese Website einrichten. Eine vorhandene Protokollierung vorher prüfen, um Doppeleinträge zu vermeiden.

```nginx
log_format shield_portal 'site=portal $remote_addr - - [$time_local] "$request_method $uri $server_protocol" $status $body_bytes_sent';
access_log /var/log/nginx/access.log shield_portal;
```

Der [normalisierte Nginx-Pfad](https://nginx.org/en/docs/http/ngx_http_core_module.html#var_uri) kann sich bei einer internen Weiterleitung ändern. [Nginx-Protokollformate](https://nginx.org/en/docs/http/ngx_http_log_module.html)

### Apache HTTP Server

```apache
LogFormat "site=portal %a - - %t \"%m %U %H\" %>s %b" shield_portal
CustomLog "/var/log/apache2/access.log" shield_portal
```

Bei Apache enthält [`%U` nur den URL-Pfad](https://httpd.apache.org/docs/2.4/mod/mod_log_config.html#formats). Die Beispiele betreffen ausschließlich das Zugriffsprotokoll.

### Proxy und Besucheradresse

ArgusWacht wertet nur die protokollierte Adresse aus. Es liest keine weitergereichten Header zur Bestimmung der IP. Bei einem vorgeschalteten Proxy dessen konkrete Adressen nach der [Nginx-Real-IP-Dokumentation](https://nginx.org/en/docs/http/ngx_http_realip_module.html) bzw. [Apache mod_remoteip](https://httpd.apache.org/docs/2.4/mod/mod_remoteip.html) als vertrauenswürdig konfigurieren. Die Bereinigung der Header am ersten vertrauenswürdigen Proxy prüfen. Ist die Zuordnung unklar, können viele Zugriffe derselben Proxy-Adresse zugerechnet werden. Auch NAT kann eine Adresse für mehrere Personen bündeln.

## Voreinstellungen

Die Zentrale zählt je Server, Webdienst, Website-Alias und Kalenderminute. Eine Minute beginnt bei Sekunde 00. Auch bei zwei aktivierten Webservern bleiben ihre Zähler getrennt. Für jede Regel sind **Nur protokollieren**, **Messenger**, **Alarm** und **Alarm + Messenger** wählbar. Unter [Benachrichtigung](wiki/GroupAlarm.md) legt ihr den Versandweg für App und GroupAlarm fest.

| Signal | Schwelle | Voreingestellte Regel |
| --- | --- | --- |
| HTTP 401 und 403 zusammen | 10 je Quelladresse | Messenger |
| HTTP 404 | 30 je Quelladresse | Messenger |
| HTTP 429 | 5 je Quelladresse | Messenger |
| Anfragen nach sensiblen Dateien oder auffällige Eingabemuster | Je Regel 1 je Quelladresse | Messenger |
| HTTP 5xx und ausgewählte Fehlermeldungen | 10 Einträge | Messenger |
| Anzahl aller erkannten Anfragen | 1.000 | Messenger |
| Start- oder Stopphinweis im Fehlerprotokoll | Dienstmeldung | Nur protokollieren |
| Zuvor laufender Webdienst fehlt | Erste erfolgreiche Dienstabfrage ohne den Dienst | Messenger |
| Webdienst fehlt weiterhin | Erneute Bestätigung ab 5 Minuten nach der ersten Meldung | Alarm |
| Webdienst läuft wieder | Erste Bestätigung nach Ausfall | Nur protokollieren |
| Erfolgreiche Anmeldung nach auffälligen Webanfragen | Gleiche Adresse innerhalb von zehn Minuten, adaptive Auswertung beider Dienste | Messenger |

Jede erkannte Zugriffszeile zählt zum Gesamtaufkommen. Zusätzlich zählt höchstens eine Kategorie. Auffällige Eingabe- und Dateimuster haben Vorrang vor Statuscodes. Ausgewählte Proxy-, Upstream- und schwere Fehler im Fehlerprotokoll werden dienstweit ohne Website-Zuordnung gezählt. Ein technischer Fehler kann mehrere Einträge verursachen. Die Schwelle für das Anfrageaufkommen ist ein fester Grenzwert. Das Verfahren erkennt einzelne Muster, es validiert keinen Angriffserfolg. Ein 403 erhöht keinen SSH- oder Keycloak-Fehlversuchszähler.

Nur die erste Schwellenüberschreitung je Zähler erzeugt eine Meldung. Die Sperrzeit gilt je Server, Webdienst, Website und Regel gemeinsam für alle Besucher. Die Zähler und der Adressvergleich sind flüchtig und größenbegrenzt. Bei sehr hoher Last können frühere Beobachtungen verdrängt werden. Ein Neustart der Zentrale setzt den Webkontext zurück. Die Webereignisse trainieren keine Besucherprofile. Eine erfolgreiche Anmeldung aus einer eigenen Anmeldequelle kann im adaptiven Modus einen zusätzlichen Prüfhinweis erhalten. Stärkere Anmelderegeln behalten Vorrang.

**Ausfallgrenzen.** Die Zentrale benötigt zuerst eine erfolgreiche Abfrage mit laufendem Systemdienst. Lokale Clients melden diese Liste über `native`. Unter **Alarmregeln → Ausfälle · Webserver** sind die erste Verzögerung in Sekunden und die anschließende Frist in Minuten einstellbar. Für den Alarm muss eine neue Dienstabfrage ab dem Fristende den Ausfall bestätigen. Eine vorher gemeldete Rückkehr hebt die Eskalation auf. Beim Verlust des Serverkontakts greifen die [Regeln für Serverausfälle](wiki/Alarmregeln.md#serverausfälle-und-gestoppte-dienste). Docker-Hinweise und einzelne Stoppsignale belegen keinen Ausfall. Die Überwachung prüft weder HTTP-Erreichbarkeit von außen noch DNS oder die Gültigkeit von Zertifikaten.
