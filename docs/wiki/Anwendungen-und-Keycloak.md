<!-- Copyright (c) 2026 Smart PSA GmbH -->
<!-- SPDX-License-Identifier: MIT -->

# Anwendungen und Keycloak

Für die folgenden Befehle zuerst das [Sammlerzertifikat](Sammler.md) auf dem jeweiligen Rechner einrichten. Die Servernamen stammen aus der [Beispielkonfiguration](../../examples/policy.json).

Auf `portal-01` und `sso-01` jeweils die passende Quelle zusätzlich zu `native` starten. Die Beispiele lesen je eine Datei bis zum Ende. Für den Dauerbetrieb pro Quelle einen kontinuierlichen, vertrauenswürdigen Datenstrom an die Standardeingabe anschließen.

```sh
./monitor collect -server 10.40.0.10:9443 -source json < portal.jsonl
./monitor collect -server 10.40.0.10:9443 -source keycloak < keycloak.jsonl
```

**Anwendungen** liefern serverseitig bestätigte Aktionen als UTF-8-JSON, ein Objekt pro Zeile. PHP, Java, JavaScript und HTML sind im Beispiel konfigurierbare Dienstnamen. Für statische Seiten kann etwa das Deployment eine Dateiprüfung melden. Der Monitor prüft keine Webseiten selbst. Browserangaben allein sind keine verlässliche Grundlage.

```json
{"id":"portal-4711","time":"2026-01-02T03:04:05Z","service":"php","action":"roster_read","user":"portal-41","ip":"10.40.0.3","success":true}
```

`id`, `time` im RFC-3339-Format, `service`, `action`, `user` und der Wahrheitswert `success` sind Pflicht. Optional sind `ip`, `scope` und `device`. Ein Beispiel für eine Gerätekennung ist `platz-01`. Der erste Buchstabe oder die erste Ziffer darf von bis zu 127 ASCII-Buchstaben, Ziffern, Punkten, Doppelpunkten, Unterstrichen oder Bindestrichen gefolgt werden. Bei nativen Windows-Ereignissen verwendet der Sammler, sofern vorhanden, `WorkstationName`. Eine Gerätekennung ist ein Hinweis und kein Identitätsnachweis. Unbekannte oder doppelte Felder führen zum Abbruch. Keine Passwörter, Sitzungsschlüssel oder Freitexte übertragen.

**Keycloak** erwartet einzelne [Benutzer- und Adminereignisse](https://www.keycloak.org/docs-api/latest/rest-api/index.html) aus einer vertrauenswürdigen Weiterleitung. Den Export separat einrichten und Antwortlisten in einzelne Objekte zerlegen. Die Zeit steht in Unix-Millisekunden.

```json
{"id":"kc-17","time":1767323040000,"type":"LOGIN","realmId":"wache","userId":"u-41","ipAddress":"10.40.0.3"}
```

`LOGIN` und `LOGIN_ERROR` ergeben `login`. Bei Adminaktionen kommt der Akteur aus `authDetails.userId`, der Bereich aus `realmId`. Der Sammler erkennt Zuweisung und Entzug von Realm- und Clientrollen, Erstellen, Ändern und Löschen von Benutzern und Clients sowie Änderungen am Realm. Andere Ereignistypen überspringt er.

Für beide Quellen gibt es keine gespeicherte Leseposition. Bei ungültigen Zeilen oder Übertragungsabbrüchen muss der Absender die Daten mit stabilen Ereignis-IDs erneut liefern können.
