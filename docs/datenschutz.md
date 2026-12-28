<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Datenschutz im Betrieb von ArgusWacht

Dieses Blatt dient den IT-Verantwortlichen und Datenschutzbeauftragten von Feuerwehren und Leitstellen zur Prüfung vor der ersten Aktivierung und bei Änderungen. Auch bei lokaler Verarbeitung können IP-Adressen, Konten, Zeitstempel und Kombinationen daraus personenbezogen sein. Ein kurzlebiger Vergleichswert ist weiterhin schutzbedürftig. Die Eignung des konkreten Betriebs hängt unter anderem von Träger, Einsatzzweck, Rechtsgrundlage, Empfängern und Fristen ab.

## Vor der Freigabe

- [ ] Verantwortliche Stelle, Ansprechpartner und Zweck der Überwachung festhalten. Je Quelle dokumentieren, welche Sicherheitsfrage sie beantwortet, welche Datenfelder erforderlich sind und welche Rechtsgrundlage gilt. Für öffentliche Stellen die konkrete Aufgabennorm und das einschlägige Landesrecht prüfen. Die Nutzung für Personal- oder Leistungskontrolle ausschließen.
- [ ] Datenschutzbeauftragte früh beteiligen. Informationspflichten, Beschäftigtendatenschutz, Beteiligungsrechte, Verzeichnis der Verarbeitungstätigkeiten und die Notwendigkeit einer Datenschutz-Folgenabschätzung prüfen. Die dienstübergreifende Verhaltensanalyse gesondert bewerten. Verfahren für Auskunft, Berichtigung, Löschung und Sicherheitsvorfälle festlegen.
- [ ] Betrieb, Administration und Empfängerkreise festlegen. Bei Hosting, GroupAlarm, Relay und Messenger Rollen, mögliche Auftragsverarbeitung, Unterauftragnehmer, Speicherorte, Drittlandbezug und erforderliche Verträge prüfen. Versand zunächst ausgeschaltet lassen. Zugriffs- und Löschkonzept auch auf der Empfängerseite prüfen.
- [ ] Nur erforderliche Quellen freischalten. Dienstkonten auf Leserechte begrenzen. Verwaltungszugriff und Sicherungen absichern. Änderungen mit synthetischen Daten prüfen und dokumentieren. Kritische Befunde vor Maßnahmen gegen Personen fachlich prüfen.

Grundlagen sind insbesondere Art. 5, 6, 12–22, 25, 28, 30, 32 und 35 der [DSGVO im Amtsblatt der EU](https://eur-lex.europa.eu/legal-content/DE/ALL/?VonAbsatz=1&VonArtikel=6&uri=CELEX%3A32016R0679). Die [BfDI erläutert Datenschutz durch Technikgestaltung und Voreinstellungen](https://www.bfdi.bund.de/SharedDocs/Downloads/DE/Broschueren/INFO6.pdf?__blob=publicationFile&v=9#page=15). Die [Datenschutzkonferenz beschreibt die Bewertung von Risiken](https://www.datenschutzkonferenz-online.de/media/kp/dsk_kpnr_18.pdf).

## Automatische Versionsprüfung

Nativ installierte Zentralen mit [Server-Updates](wiki/Updates.md) rufen beim Start und alle sechs Stunden öffentliche Release-Informationen von GitHub ab. Die Prüfung lässt sich auch im Browser anstoßen. Dabei sieht GitHub die öffentliche Quell-IP, den Zeitpunkt und den Programmtyp. Bei neueren Versionen enthält der Abruf der signierten Metadaten auch die Zielversion, das Betriebssystem und die Prozessorarchitektur. Der Abruf überträgt keine überwachten Ereignisse, Konten oder Clientlisten. Die Zentrale lädt das Serverprogramm erst nach Freigabe herunter. Für [Client-Updates](#client-updates) ruft sie die Programme vor der Freigabe ab.

## Daten je Quelle begrenzen

| Quelle | Verarbeitung und Schutzmaßnahme |
| --- | --- |
| Nginx und Apache | Lokalen Client bevorzugen. Zugriffszahlen ohne Besucherkennung und Auffälligkeiten in festen Kategorien. Bei HTTP-Ablehnungen, 404, 429 und verdächtigen Anfragemustern erhält die Zentrale die IP zur Zählung und Zuordnung. Kein Rohtext, URL-Pfad, Query-String, Cookie, Benutzername, Referrer oder User-Agent im Webereignis. Beim SSH-Leseweg erhält die Zentrale die gelesenen Protokollabschnitte im Arbeitsspeicher. [Format und Grenzen](web-monitoring.md) |
| SSH, sudo und Windows-Anmeldungen | Konten und IP-Adressen können für Fehlversuchsserien und die Vorfallsprüfung erforderlich sein. Sitzungsmerkmale und Schlüsselfingerabdrücke schützen. Getrennte Dienstkonten nutzen. Erforderlichkeit der Überwachung pro System dokumentieren. |
| Anwendungen und Keycloak | Im Export nur erforderliche Ereignistypen, technische Kontokennungen und neutrale Bereichsnamen verwenden. Keine Passwörter, Tokens, Header, Anfrageinhalte, Einsatzadressen oder Patientendaten eintragen. Auch frei vergebene Dienst- und Aktionsnamen können nach außen gelangen. |
| Fail2Ban und IPBan | Sperr- und Entsperrereignisse können IP-Adressen enthalten. Eine Sperre ist ein technischer Hinweis. |
| MQTT | Topics, Client-IDs und Konten können Personen oder Einsatzdaten benennen. Nur die benötigten Protokolle bereitstellen und neutrale Kennungen einsetzen. Nutzdaten von Nachrichten aus den Exporten heraushalten. |
| Docker und Kubernetes | Technische Container- und Ressourcennamen wählen. Für Docker den schmalen Ereignisexport und für Kubernetes begrenzte Audit-Metadaten bevorzugen. Befehlsargumente, Secret-Inhalte, Labels und Anfragekörper aus den Exporten heraushalten. Die bestehende Docker-Quelle kann auch bei deaktiviertem Webleser den Containernamen archivieren. |
| Diensteliste, Verzeichnis und Lernen | Dienstnamen, Profilmerkmale und Kontenverknüpfungen auf das Erforderliche beschränken. Zuordnungen prüfen. Konten mehrerer Systeme nur bei belegter Zusammengehörigkeit verknüpfen. Lokale Trainingsdaten, Modelle, Sicherungen und Bewertungen getrennt schützen und aus der öffentlichen Versionsverwaltung heraushalten. |

### Neue Clientanfragen

Bei der [direkten Aufnahme](wiki/Installation.md#client-per-nummer-koppeln) erhält die angegebene Zentrale schon vor der Bestätigung den gekürzten Rechnernamen, Alias, Plattform, gewählte Quellen und das öffentliche Clientzertifikat. Die Zentrale sieht die Quell-IP der Verbindung. Vorher die Zieladresse prüfen und technische Namen ohne Personenbezug verwenden. Die Webverwaltung zeigt die Anfrage höchstens fünf Minuten an. Das Verwaltungsprotokoll kann die Aktion und den Alias enthalten.

Nach dem Nummernvergleich und beiden Bestätigungen speichert die Zentrale die Registrierung mit dem öffentlichen Zertifikat. Bei `native` überträgt der Client einmalig die Namen der laufenden Dienste, auch bei ausgeschalteter Überwachung. Die Vorschau liegt nur im Arbeitsspeicher und entfällt bei Aktivierung, Änderung der Quellen, Entfernung des Servers oder Neustart der Zentrale.

### Client-Updates

Ein nativer Client mit [Updatefunktion](wiki/Rollout.md#client-updates-über-die-zentrale) meldet der gekoppelten Zentrale Plattform, Prozessorarchitektur, Version, Build und den Stand der Installation. Auch bei pausierter Protokollüberwachung fragt ein laufender Client nach Freigaben. Die Zentrale ordnet die Meldung über das Clientzertifikat zu und hält den letzten Kontakt und offene Freigaben im Arbeitsspeicher. Das Verwaltungsprotokoll enthält bei Freigabe und Rücknahme die technische Server-ID und die Build-Nummer. Der Anzeigename bleibt in der lokalen Verwaltung.

Ab `v0.1.0-rc.6` lädt die Zentrale bei Bedarf das signierte Programm zur eigenen Version und zur gemeldeten Plattform von GitHub. Die Clients verbinden sich dafür ausschließlich mit der Zentrale. GitHub sieht die öffentliche Quell-IP der Zentrale und die Abrufzeit. Der angeforderte Dateipfad enthält die Zielversion, das Betriebssystem und die Prozessorarchitektur. Die Zentrale übermittelt dabei keine individuellen Versionsmeldungen, Rechnernamen, Clientzertifikate oder Protokollinhalte.

Die Zentrale speichert geprüfte Programme und signierte Metadaten unter `state/official-client-updates/`. Erst nach Freigabe durch den Inhaber oder einen Administrator erhält der ausgewählte Client das Programm. Existiert beim Start der Zentrale `state/updates`, entfällt der automatische Abruf für Clients. Dann gilt die [lokale Paketverteilung](wiki/Rollout.md#eigene-client-pakete).

### Persönliche App-Anmeldung und lokaler Alarmempfang

Der persönliche QR-Code enthält die HTTPS-Adresse der Zentrale, ihren Zertifikatsfingerabdruck und einen einmaligen Anmeldecode für zwei Minuten. Nur auf dem eigenen Gerät scannen. Die App übernimmt die Rechte des Kontos für bis zu 30 Tage. Die Zentrale speichert in `state/users/app-devices.json` die Zuordnung zum Konto, die Gerätekennung, den gewählten Namen, die Kontoversion, die Laufzeit und einen Hash des Zugangsschlüssels. Möglichst einen technischen Gerätenamen wählen.

Für den lokalen Alarmempfang erhält die App bei entsprechender Freigabe über dieselbe Anmeldung einen kurzlebigen Einmalcode. Die Zentrale hält in `state/mobile.json` das eigene TLS-Schlüsselmaterial, die LAN-Adresse, Gerätekennungen, technische Aliase, Prüfsummen zufälliger Zugangsschlüssel und ausstehende Alarme vor. Die Gerätekennung verknüpft den Empfänger mit der App-Anmeldung. Der letzte Gerätekontakt steht nur im Arbeitsspeicher der Zentrale. Bei Verlust den Zugang im [Benutzerkonto](wiki/Benutzer.md#app-verbinden) widerrufen. Eigenständig eingerichtete ältere Empfänger unter **Benachrichtigung → Lokale Alarmierung per App** entfernen.

Bei einer lokalen Meldung erhält die App den Serveralias, die technische Dienstbezeichnung, den Regeltitel, den Zeitpunkt, die Vorgangs-ID und den Meldungsstatus. Je nach [Versandweg](wiki/GroupAlarm.md) erfolgt die Bereitstellung ausschließlich im WLAN, parallel zum externen Versand oder als Backup für fehlende oder erfolglose GroupAlarm-Flows. Quell-IP, Konten, freie Protokolltexte und Trigger-URLs werden dafür nicht übernommen. Die Warteschlange verwirft abgeschlossene Einträge. Nach 15 Minuten werden verbliebene Meldungen nicht mehr ausgeliefert. Die Bereinigung erfolgt im laufenden Betrieb oder beim nächsten Start. Das Vorfallsarchiv der Zentrale hat eigene Aufbewahrungsfristen.

Die App schützt den Gerätezugang mit Android Keystore oder iOS-Schlüsselbund. Unter Android verbleiben Alarmdetails im Arbeitsspeicher, unter iOS im lokalen Schlüsselbund. Der Verlauf wird beim Empfang und beim Abrufen auf dem Gerät nach 15 Minuten bereinigt. Bei nicht laufender App kann diese Bereinigung später erfolgen. Die Benachrichtigung zeigt einen allgemeinen Hinweis. Betriebssystemprotokolle, Sperrbildschirm, Geräteverwaltung und lokale Sicherungen gesondert bewerten. Der technische Empfangsbeleg ist keine persönliche Quittierung.

### Verfügbarkeit von Servern und Diensten

Die aktuelle Liste der laufenden Dienste bleibt im Arbeitsspeicher. Bei zusätzlich ausgewählten Diensten speichert die Zentrale die Zuordnung von Dienstname und technischem Alias in den lokalen Einstellungen. Einen Alias ohne Personenbezug wählen. In Vorfällen und ausgehenden Ausfallmeldungen erscheint für diese Dienste der Alias. Die Meldungen enthalten keine Konten, IP-Adressen oder Protokollzeilen.

Für die Ausfallerkennung hält die lokale Datenbank je aktivem Ziel die Kennung der Überwachung, den zuletzt bestätigten Betriebszustand und bei Ausfällen die Zeitpunkte und Meldestufe vor. Einzelne Kontaktmeldungen werden dafür nicht archiviert. Nach der Rückkehr entfällt der Ausfallstatus, nach dem Abschalten auch der gespeicherte Betriebszustand. Bereits erfasste Vorfälle und Versandbelege unterliegen ihren eigenen Aufbewahrungsfristen.

### Funkspektrum

Bei lokaler Freigabe übermittelt der Client über die Verbindung mit beidseitiger Zertifikatsprüfung die USB-Anschlusskennungen passender Geräte sowie für zugewiesene Bänder die Empfangspegel, Durchlaufdauer und Fehlerzustände. Die Messung erfasst keine Sprach- oder Nachrichteninhalte. Der Wasserfall bleibt im Browser. Die Zentrale hält die letzte Pegelreihe im Arbeitsspeicher. In `state/spectrum.json` speichert sie Bandpläne, Messstellen, Anschlusskennungen, zusammengefasste Lernwerte und den Meldestatus. Beim Löschen eines Bands entfällt sein gespeichertes Profil.

Archiv, Protokoll und freigeschaltete Empfänger können Messort, Bandnamen, USB-Port und bei Auffälligkeiten Frequenz, Pegel, Dauer und Begründung enthalten. Neutrale Bandnamen wählen. Das Löschen eines Plans berührt frühere Vorfälle und bereits zugestellte Nachrichten nicht. Details zur [Einrichtung der Funkmessung](wiki/Funkspektrum.md).

### Öffentliche Statusseiten

Die [Anbieterabfragen](wiki/Anbieterstatus.md) sind einzeln ausgeschaltet. Pro aktivierter Quelle fragt die Zentrale alle fünf Minuten die fest hinterlegten öffentlichen HTTPS-Endpunkte ab. Für DIVERA und collact erfolgt der Abruf bei Instatus. Bei Störungen und Wartung kann eine Abfrage der Komponentennamen hinzukommen. Für AlarmPunkt werden Monitorliste und Messwerte getrennt abgerufen. DNS-Anfragen und Verbindungsdaten wie die öffentliche Quell-IP und der Zeitpunkt können für die beteiligten Betreiber sichtbar sein. Die Anfrage enthält keine internen Dienstnamen, Konten, Einsatzdaten, Anmeldeinformationen oder Protokollzeilen. Beim manuellen Öffnen des Links verbindet sich der Browser direkt mit der Statusseite.

Die Zentrale speichert in `state/providers.json` die aktivierten Kennungen, die Meldestufe, gegebenenfalls den Beginn der Frist und die individuellen Alarmregeln. Eine gespeicherte Regel kann auch nach dem Ausschalten der Abfrage bestehen bleiben. Die Antworttexte werden nicht archiviert. Ausgewählte Komponentennamen bleiben im Arbeitsspeicher. Vorfälle und gegebenenfalls App- oder GroupAlarm-Meldungen enthalten den festgelegten Anbieternamen, Zeitpunkt, Regel und technischen Status. Beim Ausschalten der Quelle entfällt ihr aktueller Zustand. Für vorhandene Vorfälle und Versandbelege gelten die jeweiligen Löschfristen.

### Webanfragen und Anmeldungen getrennt betrachten

Der Client bündelt Anfragen je gelesenem Abschnitt und Kalenderminute. Bei den oben genannten Auffälligkeiten verarbeitet die Zentrale die Adresse auch unterhalb einer Meldeschwelle. Sie bildet für den Vergleich einen HMAC mit einem zufälligen, nur im laufenden Prozess vorliegenden Schlüssel. Die begrenzten Zähler und Vergleichswerte laufen nach zehn Minuten ohne Aktualisierung aus. Vor jeder Auswertung werden abgelaufene Einträge entfernt, bei Inaktivität läuft die Bereinigung alle 15 Sekunden. Ein Neustart verwirft den Webkontext. Die Zustandsdateien der Leser enthalten Dateipositionen, Prüfsummen und während einer Übertragung eine zufällige Kennung für die Wiederaufnahme.

Das Archiv erhält von den Weblesern nur ausgelöste Regel- und Statusmeldungen mit technischen Angaben wie Serveralias, Zeitpunkt, Regel, Trefferzahl und optionalem Website-Alias. IP-Adressen oder deren Vergleichswerte werden für diese Meldungen weder archiviert noch als Modellmerkmale verwendet. Aus gewöhnlichen Webseitenbesuchen entstehen keine Lernprofile. Ein Login über SSH oder Keycloak bleibt ein eigenständiges Anmeldeereignis. Er kann die Quell-IP, das Konto und im adaptiven Modus einen Hinweis auf vorangegangene Webanfragen enthalten. Mehrere Menschen können dieselbe Adresse nutzen.

## Zugriff und Löschung

- **Zentrale.** Webverwaltung auf den Administrationskreis beschränken. Standardmäßig ist sie lokal erreichbar. Private Schlüssel, Zertifikate, Trigger-URLs und die Dateien in `private` und `state` wie Zugangsdaten schützen. Die Datenbank liegt im Klartext auf dem Datenträger. Datenträgerverschlüsselung, Betriebssystemberechtigungen, Zugriff auf Speicherabbilder und verschlüsselte Backups einplanen.
- **[Benutzer der Webverwaltung](wiki/Benutzer.md).** Pro Person die erforderliche Rolle festlegen und nicht mehr benötigte Konten sperren oder löschen. Die lokale Datenbank in `state/users/` enthält Benutzernamen, Rollen, Sperrstatus und gesalzene Passwort-Hashes. Änderungen über die Webverwaltung erscheinen mit Aktion und beteiligten Kontonamen im Betriebsprotokoll. Bei neuen Installationen kann der Name des Inhabers auch in `installation.json` stehen. Der einmalige Einrichtungscode liegt in `private/admin-password.txt` im Klartext. Den Code nur der Person zugänglich machen, die den Inhaberzugang einrichtet. Nach erfolgreicher Passwortvergabe prüfen, ob die Datei entfernt wurde. Frühere Kopien in Sicherungen berücksichtigen.
- **Diagnose.** Die Webverwaltung zeigt bis zu 300 Meldungen der letzten Stunde. Bei anderen Quellen als den Weblesern können dort IP-Adressen, Konten und Gerätekennungen erscheinen. Die reguläre Dienstprotokollausgabe der Zentrale lässt die strukturierten Felder für Konto, IP, Bereich, Gerät, Client-ID, SSH-Schlüssel und Vorschau-Nutzdaten weg. Eigene Betriebssystem-, Proxy- und Fehlerprotokolle sowie bereits angelegte Kopien separat prüfen.
- **Vorfallsarchiv.** Die [Aufbewahrung in der Zentrale](wiki/Sicherheitsvorfaelle.md#aufbewahrung-der-sicherheitsvorfälle) vor Inbetriebnahme in `state/retention.json` festlegen. Die voreingestellten 30 Tage für geringes Risiko, 90 für Warnungen und 365 für kritische Ereignisse und angenommene Belege sind technische Vorgaben. Die zulässigen Fristen muss der Betreiber begründen. Offene Versandvorgänge sind von der automatischen Löschung ausgenommen und erfordern regelmäßige Klärung. Die Bereinigung in der Datenbank löscht keine externen Kopien.
- **Profile.** Für lokale Lernprofile gelten eigene Fristen seit der letzten Beobachtung. Unbestätigte Profile laufen nach 30 Tagen, bestätigte nach 90 Tagen aus. Wiederkehrende Beobachtungen können die Laufzeit verlängern. Unter **Lernen** regelmäßig prüfen und unnötige Profile verwerfen.
- **Externer Versand.** Bei Nutzung der optionalen Flows erhält GroupAlarm technische Angaben, insbesondere den Serveralias, den Dienst, die Aktion, die Begründung, die Zeit und die Vorgangs-ID. Neutrale Aliase verwenden. Die Webmeldungen enthalten weder Website-Alias noch Besucher-IP. Auch technische Angaben können im Kontext Personenbezug haben. Aufbewahrung im Flow, im Messenger, auf Endgeräten und in Belegen mit den zuständigen Stellen abstimmen.
- **Weitere Kopien.** Rotation, Zugriff und Löschung auf Quellservern, bei Hostern, in Logsystemen, Datenexporten, Modellartefakten und Sicherungen getrennt festlegen. Die Zentrale verändert die Originalprotokolle nicht.

## Abnahme vor dem Betrieb

Mit getrennten Testdaten je aktivierter Quelle ein unauffälliges und ein auffälliges Ereignis durchspielen. Dienstprotokoll, Webansicht, Archiv, Profile, Vorschau und Empfängerkreis prüfen. Eine erneute Freigabe nach Pause sowie die Löschung anhand einer isolierten Testinstallation kontrollieren. Nach jeder neuen Quelle, Verknüpfung oder geänderten Übermittlung die betroffenen Punkte erneut bewerten. Prüfergebnis, Zuständige und nächsten Termin dokumentieren.

## Lokales Training

Vor dem Einsatz festlegen, für welche Systeme die [lokale KI](wiki/Ereignis-Transformer.md) ausgewertet werden darf. Ohne fest vorgegebenes Modell startet die Zentrale in der Lernphase. Unter **Lernen → KI pausieren** lassen sich Training und Auswertung ausschalten. Die übrige Ereignisaufzeichnung läuft nach den konfigurierten Regeln weiter.

Der lokale Trainingsleser gruppiert geeignete archivierte Ereignisse mit einem pseudonymen Vergleichswert. Die Trainingsfunktion selbst erhält nur Typen im Format `dienst.aktion.ok`. Für eigene Anwendungen feste Aktionsnamen ohne Personenbezug verwenden. Bei Kubernetes ergänzt die Zentrale feste Ressourcenklassen ohne Namen von Objekten oder Namespaces. Aus den gespeicherten Werten für direkte Übergänge lassen sich die Häufigkeiten aufeinanderfolgender Aktionen im Training ableiten. Das Modell kann sensible betriebliche Muster enthalten. Im Ereignisarchiv verknüpft eine Modellkennung die jeweilige Vorhersage mit der trainierten Version und ihrem Betriebsmodus. Zugriffe und Löschfristen für `state/site-model.json`, das Archiv und Sicherungen getrennt festlegen. Das Löschen einzelner Ereignisse entfernt ihren Einfluss auf bereits trainierte Gewichte nicht. Bei Bedarf die KI pausieren, das Modell löschen und nur mit dem bereinigten Bestand neu trainieren.

Bei aktivierter GPU erhält ein lokaler Unterprozess numerische Gewichte und Indizes der Ereignistypen. Es gibt keinen externen KI-Aufruf. Die Auswahl der GPU ändert weder die Aufbewahrung noch die konfigurierten Meldewege.
