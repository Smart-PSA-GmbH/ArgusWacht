# ArgusWacht für Android und iPhone

Die Flutter-App empfängt kritische IT-Alarme der eigenen Zentrale über das lokale Netzwerk. Die Zentrale führt zuerst den konfigurierten GroupAlarm-Alarmversand aus. Der lokale Empfang ist ein zusätzlicher Weg für den Fall, dass die Annahme ausbleibt.

| Ergebnis des Alarmversands | Verhalten der App |
| --- | --- |
| HTTP 2xx | Keine lokale Alarmierung. Dies bestätigt die Annahme durch den Endpunkt, nicht das Lesen durch eine Person. |
| HTTP-Antwort außerhalb 2xx | Lokaler Alarm mit Hinweis auf die Ablehnung |
| Verbindungsfehler oder Timeout | Lokaler Alarm mit Hinweis „Annahme unklar“. Der Vorgang kann auf beiden Wegen ankommen. |
| Messenger, geringeres Risiko, unterdrückte Wiederholung, Vorschau oder deaktivierter Alarmversand | Keine lokale Alarmierung |
| Internetausfall ohne kritischen Vorfall | Keine lokale Alarmierung |

Die Einstufung **Kritisch** und ein tatsächlich versuchter Alarmversand sind beide erforderlich. Das gilt auch für eine Ausfallregel, die nach der eingestellten Wartezeit eskaliert. Der Empfang erfordert eine laufende Zentrale, Strom und eine erreichbare LAN-Verbindung. Eine ausgeschaltete Zentrale oder ein ausgefallenes WLAN kann diese App nicht überbrücken.

## Gerät anmelden

1. Im Browser als Administrator **GroupAlarm → Lokale Alarmierung per App → QR-Code und Geräte** öffnen. Eine feste private IPv4-Adresse auswählen, die aus dem WLAN der Feuerwehr oder Leitstelle erreichbar ist. Die lokale Alarmierung einschalten. In Docker ist dies die konfigurierte IP des Hosts.
2. Einen technischen Gerätealias ohne Personenbezug vergeben, etwa `wache-tablet-1`. Für jedes Gerät einen eigenen QR-Code erzeugen. Dieser gilt zwei Minuten, ist einmal verwendbar und ersetzt einen zuvor ausgestellten Code.
3. Das Gerät mit dem internen WLAN verbinden. In ArgusWacht **QR-Code scannen** wählen, die Adresse prüfen und die Kopplung bestätigen. Auf dem iPhone bei einem Build mit Local Push den exakten WLAN-Namen eintragen. Kamera, lokalen Netzwerkzugriff und Mitteilungen erlauben.
4. In der App den Verbindungszustand und in der Zentrale den letzten Kontakt prüfen. Bei Gerätewechsel oder Verlust in der Zentrale **Zugang entziehen**. **Kopplung löschen** entfernt den lokalen Zugang vom Telefon.

Die App nutzt HTTPS auf TCP 9643. Der QR-Code enthält die Adresse der Zentrale, den SHA-256-Fingerabdruck des Dienstzertifikats und einen zufälligen Einmalcode. Die App prüft das Zertifikat bei der Verbindung. Der anschließende Gerätezugang dient nur dem Empfang und der Bestätigung. Das Adminpasswort, Clientzertifikate und Flow-URLs werden nicht übertragen. Der Code ist bis zur Verwendung vertraulich.

Bis zu 64 Geräte lassen sich koppeln. Offene Alarme bleiben in der Zentrale höchstens 15 Minuten abrufbar, auch nach einem Neustart. Bei mehr als 256 offenen Alarmen entfällt der älteste. Nur die zum Zeitpunkt des Versandfehlers registrierten Geräte erhalten den Alarm. Die Empfangsbestätigung erfolgt je Gerät nach Übergabe der Mitteilung an das Betriebssystem. Sie belegt weder einen hörbaren Ton noch die Kenntnisnahme durch eine Person. Pausieren auf dem Gerät beendet den laufenden Empfang. Noch ausstehende Meldungen können beim Fortsetzen eintreffen. Das Abschalten in der Zentrale leert die Warteschlange.

## Mitteilungen testen

- **Am Gerät** das Glockensymbol oder **Mitteilungen testen** wählen. **Normal testen** und **Kritisch testen** planen eine lokale Probe in fünf Sekunden. Bis dahin kann das Gerät gesperrt werden. Hierfür ist keine Kopplung nötig. Die App zeigt an, wenn iOS statt eines kritischen Hinweises nur eine normale Mitteilung erlaubt.
- **In der Zentrale** unter **GroupAlarm → QR-Code und Geräte** beim gewünschten Gerät **Normal testen** oder **Kritisch testen** wählen. Nach der Bestätigung hat die App 60 Sekunden Zeit, die Probe über das WLAN abzurufen und die Übergabe an das Betriebssystem zu bestätigen. Echte Alarme haben Vorrang. Dieser Test prüft den Weg von der Zentrale zum Gerät auch dann, wenn der GroupAlarm-Versand noch nicht aktiviert ist.

Beide Proben sind als Test erkennbar. Sie lösen keinen GroupAlarm-Flow aus. Bei einem kritischen Test ist ein lauter Ton möglich. Ton, Vibration und Anzeige am Gerät kontrollieren. Der lokale Fünf-Sekunden-Test prüft ausschließlich die Benachrichtigung auf dem Gerät. Für einen Test der Erreichbarkeit bei gesperrtem Bildschirm die Probe von der Zentrale aus starten.

## Plattformen

**Android ab API 24.** Der Nutzer startet den Empfang. Während des Betriebs läuft ein sichtbarer [Vordergrunddienst](https://developer.android.com/develop/background-work/services/fgs/service-types#special-use). Nach einem Neustart den Empfang in der App prüfen und gegebenenfalls erneut starten. Für den Kanal „Kritische IT-Alarme“ Ton und hohe Priorität zulassen. [Mitteilungsrechte](https://developer.android.com/develop/ui/views/notifications/notification-permission), Energiesparregeln, Netzverfügbarkeit und „Nicht stören“ beeinflussen den Empfang. Für eine Veröffentlichung über Google Play ist der Diensttyp `specialUse` zu erklären.

**iOS ab 15.** Die Standardversion empfängt im Vordergrund. Für den Hintergrund im hinterlegten WLAN ist Apples [Local Push Connectivity](https://developer.apple.com/documentation/networkextension/local-push-connectivity) mit Freigabe für `app-push-provider` bei Haupt-App und Erweiterung erforderlich. Apple muss [Critical Alerts](https://developer.apple.com/documentation/bundleresources/entitlements/com.apple.developer.usernotifications.critical-alerts) separat erlauben, damit ein Ton auch bei Stummschaltung oder Fokus möglich ist. Der Nutzer muss die Berechtigung erteilen. Eine normale lokale Mitteilung allein bietet diesen Schutz nicht.

## Bauen und prüfen

Im Verzeichnis `mobile` mit Flutter, Android SDK und für iOS zusätzlich Xcode ausführen.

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

Vor dem Einsatz bei einer Feuerwehr oder in einer Leitstelle den vollständigen Ablauf mit einer isolierten Testzentrale und einem Test-Endpunkt prüfen. Dazu zählen ein erfolgreicher Versand ohne App-Meldung, ein abgelehnter Alarm, ein Timeout, ein gesperrtes Gerät, Stromsparmodus, ein unterbrochener Internetzugang bei intaktem WLAN, erneute Verbindung und Gerätewiderruf. Keine produktiven Alarm-Flows für diese Übung verwenden.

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
