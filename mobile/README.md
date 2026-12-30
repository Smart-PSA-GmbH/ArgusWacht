# ArgusWacht für Android und iPhone

Ein persönlicher QR-Code meldet dich in der Zentrale an und richtet bei entsprechender Freigabe den lokalen Alarmempfang im WLAN ein. Die persönliche Übersicht funktioniert auch dann, wenn die lokale Alarmierung ausgeschaltet oder noch nicht eingerichtet ist.

## Mit einem QR-Code anmelden

1. Das Mobilgerät mit dem internen WLAN verbinden. Im Browser mit dem eigenen Konto die HTTPS-Weboberfläche der Zentrale öffnen. **Benutzer** (Owner) oder **Mein Konto** wählen und unter **App verbinden → QR-Code anzeigen** einen Code für dieses Gerät erstellen. Der Code gilt einmalig für zwei Minuten. Den QR-Code vertraulich behandeln.
2. In der App **QR-Code scannen** wählen. Die Adresse und den SHA-256-Fingerabdruck mit der eigenen Zentrale vergleichen. Einen Gerätenamen vergeben. Auf dem iPhone bei einem Build mit Local Push den exakten WLAN-Namen für den Hintergrundempfang eintragen.
3. **Anmelden** wählen. Kamera, lokalen Netzwerkzugriff und Mitteilungen bei Bedarf erlauben. Für Inhaber und Administratoren richtet die App den lokalen Empfang ein, wenn er in der Zentrale aktiviert ist. Bei einem reinen Lesezugang bleibt es bei der Übersicht.
4. Nach der Anmeldung öffnet sich die Serverübersicht. Über **Vorfälle** und **Funk** wechselst du direkt zu den Meldungen. Ein Tipp auf einen Eintrag mit Pfeil zeigt weitere Details. **Mehr** enthält die Lernfortschritte, die Anbieter und das eigene Konto. Die Berichte sind schreibgeschützt. Zum Aktualisieren nach unten ziehen oder oben auf den Pfeilkreis tippen.
5. Den Verbindungsstatus des Alarmempfängers unter **Empfang** prüfen. Bei fehlender Freigabe, fehlenden Mitteilungsrechten oder unterbrochener Verbindung zuerst die Ursache beheben. Unter **Empfang → Alarmempfang einrichten** lässt sich die Einrichtung ohne erneuten Scan wiederholen.

**Mehr → Abmelden** widerruft den persönlichen Zugang und beendet den damit verknüpften Alarmempfang. Eine zuvor eigenständig eingerichtete Alarmkopplung bleibt bei der Anmeldung und beim Abmelden erhalten. Die App ersetzt sie nicht automatisch. Bei ausbleibender Bestätigung die Abmeldung wiederholen. Wer den Zugang nur auf dem Gerät entfernt oder das Gerät verliert, widerruft den Zugang zusätzlich in der Weboberfläche.

Die App verbindet sich direkt per HTTPS mit der angegebenen Zentrale. Der Hostname muss im Netz des Geräts auf eine private IPv4-Adresse oder eine lokale IPv6-Adresse aus dem Bereich `fc00::/7` auflösen. Eine solche IP-Adresse kann auch direkt verwendet werden. Die App prüft bei jeder Verbindung die Gültigkeitsdauer und den SHA-256-Fingerabdruck des Serverzertifikats, bevor sie den Code oder das Zugangstoken sendet. Sie folgt keinen Weiterleitungen. Nach einem Zertifikatswechsel den alten Zugang widerrufen und einen neuen QR-Code verwenden.

Der persönliche Zugang gilt bis zu 30 Tage. Der Schlüsselbund unter iOS und ein eigener Schlüssel im Android Keystore schützen den Zugang auf dem Gerät. Die App speichert die abgerufenen Berichte nicht dauerhaft. Bei einem Verbindungsfehler bleibt die Anmeldung erhalten. Bei Ablauf oder einer Widerrufsantwort der Zentrale löscht die App den lokalen Zugang.

Unter **Vorfälle** zeigen die Details bei verfügbarer Zuordnung die Quell-IP, das Länderkürzel und den Netzbetreiber. Die App erhält diese Angaben von der Zentrale. Bei älteren Vorfällen kennzeichnet sie die nachträgliche Zuordnung. Das angezeigte Land beschreibt die IP-Adresse und kann vom Aufenthaltsort der Person abweichen.

## Lokalen Alarmempfang einrichten

**Vor dem Server-Update zuerst die App auf allen Geräten aktualisieren.** Ältere Apps können das neue Meldungsformat nicht verarbeiten. Nach der Umstellung den [Empfang auf jedem Gerät testen](#mitteilungen-testen).

Bei aktivierter lokaler Alarmierung empfängt die App im WLAN normale Mitteilungen (Status `local_notice`) und kritische Alarme (Status `local`). Maßgeblich ist die Risikostufe des Ereignisses. Die Auswahl **Alarm** allein macht aus einer normalen Meldung keinen kritischen Alarm. **Nur protokollieren** löst keine Mitteilung aus.

Der [Versandweg der Zentrale](../docs/wiki/GroupAlarm.md) bestimmt, wann die App eine Meldung erhält.

| Einstellung unter Benachrichtigung | Wann meldet sich die App? |
| --- | --- |
| **Nur App** | Direkt bei einer meldepflichtigen Regel. Beide GroupAlarm-Flows sind ausgeschaltet. |
| **GroupAlarm mit App als Backup** | Wenn mindestens ein für die Regel benötigter Flow fehlt, die Anfrage ablehnt oder die Annahme nicht bestätigt. Das ist die Voreinstellung beim Einschalten eines Flows. |
| **App + GroupAlarm** | Parallel zum externen Versand, auch wenn GroupAlarm die Annahme bestätigt. |
| **Nur GroupAlarm** | Die App bleibt für diese Vorfälle still, auch bei einem Versandfehler. |

Die Zentrale stellt höchstens eine App-Meldung pro Vorfall bereit. Bei **Alarm + Messenger** genügt im Backup-Betrieb ein fehlender oder fehlgeschlagener Flow für diese eine Meldung. Ist die HTTP-Antwort ausgeblieben, kann die Nachricht zusätzlich über GroupAlarm eintreffen.

Für den Empfang muss die Zentrale laufen und vom Gerät im lokalen Netz erreichbar sein. **Nur App** funktioniert auch ohne Internetzugang oder GroupAlarm-Konto.

### Lokale Alarmierung vorbereiten

In der Zentrale unter **Benachrichtigung → Lokale Alarmierung per App** eine feste private IPv4-Adresse auswählen, die aus dem WLAN der Feuerwehr oder Leitstelle erreichbar ist. In Docker ist dies die konfigurierte IP des Hosts. Die lokale Alarmierung einschalten. Das Gerät anschließend wie oben beschrieben anmelden. Bei einer bestehenden Anmeldung genügt **Alarmempfang einrichten**.

Für eine neue Kopplung ruft die App nach der Anmeldung über die persönliche HTTPS-Verbindung ein einmaliges, zwei Minuten gültiges Alarmticket ab. Die App reicht es direkt an den nativen Empfänger weiter. Das Ticket wird nicht dauerhaft gespeichert. Die Verbindung zum Alarmdienst auf TCP 9643 nutzt ein eigenes HTTPS-Zertifikat. Die App prüft dessen Fingerabdruck und die Zuordnung zum angemeldeten Gerät. Der anschließende Gerätezugang dient nur dem Empfang und der Bestätigung. In der Geräteübersicht ist ein solcher Empfänger am Präfix `app-` zu erkennen.

Bis zu 64 Geräte lassen sich koppeln. Offene Meldungen bleiben in der Zentrale höchstens 15 Minuten abrufbar, auch nach einem Neustart. Bei mehr als 256 offenen Meldungen entfällt die älteste. Nur die bei der Bereitstellung gekoppelten Geräte können die jeweilige Meldung abrufen. Die Empfangsbestätigung erfolgt je Gerät nach Übergabe der Mitteilung an das Betriebssystem. Sie belegt weder einen hörbaren Ton noch die Kenntnisnahme durch eine Person. Pausieren auf dem Gerät beendet den laufenden Empfang. Noch ausstehende Meldungen können beim Fortsetzen eintreffen. Das Abschalten in der Zentrale leert die Warteschlange.

## Mitteilungen testen

- **Am Gerät** unter **Empfang** oder direkt auf der Anmeldeseite **Mitteilungen testen** wählen. **Normal testen** und **Kritisch testen** planen eine lokale Probe in fünf Sekunden. Bis dahin kann das Gerät gesperrt werden. Hierfür ist keine Kopplung nötig. Die App zeigt an, wenn iOS statt eines kritischen Hinweises nur eine normale Mitteilung erlaubt.
- **In der Zentrale** in der **Geräteübersicht der lokalen Alarmierung** beim gewünschten Gerät **Normal testen** oder **Kritisch testen** wählen. Nach der Bestätigung hat die App 60 Sekunden Zeit, die Probe über das WLAN abzurufen und die Übergabe an das Betriebssystem zu bestätigen. Echte Alarme haben Vorrang. Dieser Test prüft die Verbindung von der Zentrale zum Gerät über das WLAN.

Beide Proben sind als Test erkennbar. Sie lösen keinen GroupAlarm-Flow aus. Bei einem kritischen Test ist ein lauter Ton möglich. Ton, Vibration und Anzeige am Gerät kontrollieren. Der lokale Fünf-Sekunden-Test prüft ausschließlich die Benachrichtigung auf dem Gerät. Für einen Test der Erreichbarkeit bei gesperrtem Bildschirm die Probe von der Zentrale aus starten.

## Plattformen

**Android ab API 24.** Der Nutzer startet den Empfang. Während des Betriebs läuft ein sichtbarer [Vordergrunddienst](https://developer.android.com/develop/background-work/services/fgs/service-types#special-use). Nach einem Neustart den Empfang in der App prüfen und gegebenenfalls erneut starten. Für den Kanal „Kritische IT-Alarme“ Ton und hohe Priorität zulassen. [Mitteilungsrechte](https://developer.android.com/develop/ui/views/notifications/notification-permission), Energiesparregeln, Netzverfügbarkeit und „Nicht stören“ beeinflussen den Empfang. Für eine Veröffentlichung über Google Play ist der Diensttyp `specialUse` zu erklären.

**iOS ab 15.** Die Standardversion empfängt im Vordergrund. Für den Hintergrund im hinterlegten WLAN ist Apples [Local Push Connectivity](https://developer.apple.com/documentation/networkextension/local-push-connectivity) mit Freigabe für `app-push-provider` bei Haupt-App und Erweiterung erforderlich. Apple muss [Critical Alerts](https://developer.apple.com/documentation/bundleresources/entitlements/com.apple.developer.usernotifications.critical-alerts) separat erlauben, damit ein Ton auch bei Stummschaltung oder Fokus möglich ist. Der Nutzer muss die Berechtigung erteilen. Eine normale lokale Mitteilung allein bietet diesen Schutz nicht.

## Bauen und prüfen

Im Verzeichnis `mobile` mit Flutter, Android SDK und für iOS zusätzlich Xcode ausführen. Die TLS-Tests erzeugen mit `openssl req -addext` ein kurzlebiges Testzertifikat und kommunizieren ausschließlich über Loopback.

```sh
flutter pub get
flutter analyze
flutter test
flutter build apk --debug
flutter build ios --simulator --debug
```

Die Android-Testdatei liegt unter `build/app/outputs/flutter-apk/app-debug.apk`. Für eine Verteilung die Signierung für die jeweilige Plattform einrichten. Das iOS-Projekt verwendet `de.smartpsa.arguswacht` und für die optionale Erweiterung `de.smartpsa.arguswacht.ArgusPush`. Beide Targets benötigen passende Provisioning-Profile und bei Local Push dieselbe Keychain-Gruppe. Die [Anträge für verwaltete Apple-Funktionen](https://developer.apple.com/help/account/capabilities/capability-requests) stellt bei einer Organisation der Account Holder.

Nach Erteilung der Apple-Freigaben aktiviert das Ruby-Skript mit dem Gem `xcodeproj` die passenden Xcode-Ziele und Entitlements. Die Optionen sind einzeln wählbar. Das Skript ändert das Projekt. Für die Standardversion `ruby ios/configure_alarm.rb --reset` ausführen.

```sh
ruby ios/configure_alarm.rb --local-push --critical-alerts
open ios/Runner.xcworkspace
```

Vor dem Einsatz bei einer Feuerwehr oder in einer Leitstelle den vollständigen Ablauf mit einer isolierten Testzentrale und einem Test-Endpunkt prüfen. Für **Nur App** normale und kritische Meldungen prüfen. Im Backup-Betrieb den erfolgreichen Versand ohne App-Meldung, einen abgelehnten Alarm und einen Timeout prüfen. **App + GroupAlarm** und **Nur GroupAlarm** jeweils mit ihren vorgesehenen Empfängern prüfen. Zusätzlich ein gesperrtes Gerät, Stromsparmodus, einen unterbrochenen Internetzugang bei intaktem WLAN, erneute Verbindung und Gerätewiderruf berücksichtigen. Keine produktiven Alarm-Flows für diese Übung verwenden.

## Mobile Release-Kandidaten

Aus dem Verzeichnis `mobile` lokal ausführen. Für beide Plattformen werden Flutter, das Android SDK mit Build-Tools, Java sowie macOS mit Xcode benötigt. `android` oder `ios` statt `all` baut nur die jeweilige Plattform. Das Skript nutzt die Projektdatei `VERSION`, die Buildnummer aus `pubspec.yaml` und die festgeschriebenen Paketversionen. Für neue Store-Builds die Buildnummer über `ARGUSWACHT_BUILD_NUMBER` erhöhen.

```sh
./tool/build-candidate.sh all
(cd "../bin/mobile-rc/$(cat ../VERSION)" && shasum -a 256 -c SHA256SUMS)
```

Der Build prüft Flutter-Analyse und Tests, für Android auch die nativen Unit-Tests und die APK-Signatur. Unter `bin/mobile-rc/<Version>/` liegen die Pakete, Nutzungshinweise und Prüfsummen. Ein vorhandener Ordner bleibt unangetastet. Für einen weiteren Lauf ein anderes Ausgabeverzeichnis in `ARGUSWACHT_MOBILE_OUT` angeben. Es erfolgt kein Upload.

| Datei | Verwendung |
| --- | --- |
| `*-android-debug.apk` | Installierbare Testversion mit Debug-Signatur. Nur intern und mit Testdaten verwenden. |
| `*-android-unsigned.aab` | Optimiertes Android App Bundle. Vor der Store-Verteilung mit dem Upload-Schlüssel signieren. |
| `*-ios-device-unsigned.zip` | Optimierte, unsignierte `Runner.app` zur Prüfung. Für TestFlight oder Geräte ein signiertes Archiv in Xcode erstellen. |
| `*-ios-simulator-debug.zip` | Entpackte `Runner.app` für den iOS-Simulator. |

Optional erzeugt `./tool/build-candidate.sh android --sign-android` ein signiertes AAB. Dazu vorab `ARGUSWACHT_KEYSTORE` als absoluten Pfad außerhalb des Projekts, `ARGUSWACHT_KEY_ALIAS`, `ARGUSWACHT_STORE_PASSWORD` und `ARGUSWACHT_KEY_PASSWORD` über eine geschützte Umgebung bereitstellen. Keine Passwörter oder Schlüssel im Projekt speichern.

Die iOS-Pakete verwenden die numerische Version ohne RC-Zusatz. Der Standardbuild setzt das unveränderte Xcode-Projekt voraus. Er aktiviert weder Local Push noch Critical Alerts und ändert keine Berechtigungen bei Apple. Die Prüfung des WLAN-Empfangs, der Anzeige und des Tons auf echter Hardware ist Teil der Abnahme vor Ort.
