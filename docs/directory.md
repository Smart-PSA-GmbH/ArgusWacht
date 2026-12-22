# Kontoverzeichnisse für die Verhaltensanalyse

Über `-directory` kann die Zentrale den Status eines Kontos aus einer vertrauten Quelle ergänzen. Ein aktives Konto kann missbraucht werden. Sein Status bestätigt weder die Person noch die Berechtigung für eine konkrete Aktion. Ein fehlender Eintrag bedeutet „unbekannt“.

## Einrichtung

1. Für jede Quelle die Server-Aliase aus der Zentrale und die passenden Dienste festlegen. Nur Systeme mit derselben Kontoverwaltung zusammenfassen. Überlappende Zuordnungen vermeiden.
2. Die benötigten Einträge aus dem Beispiel in `private/directory.json` übernehmen. Relative Dateipfade beziehen sich auf dieses Verzeichnis. Einträge, die vor Ort entfallen, vollständig entfernen.
3. Dem Prozess die im Beispiel benannten Umgebungsvariablen über die Geheimnisverwaltung des Dienstes bereitstellen. Für den Abgleich eigene Lesekonten mit eingeschränkten Rechten verwenden. Die Konfigurationsdatei vor Änderungen durch andere Benutzer schützen, da sie die Ziele der Verbindungen festlegt.
4. Beim [Start der Zentrale](../README.md#server-über-die-weboberfläche-einrichten) `-directory private/directory.json` ergänzen. Änderungen an dieser Datei oder an den Zugangsdaten erfordern einen Neustart. Ohne die Option findet kein Abgleich statt.

```json
{
  "sources": [
    {
      "name": "ad-wache",
      "hosts": ["windows-01", "windows-02"],
      "services": ["rdp", "network", "interactive"],
      "ca_file": "wache-ca.pem",
      "ldap": {
        "url": "ldaps://dc.wache.intern",
        "bind_dn": "svc_reader@wache.intern",
        "password_env": "MONITOR_AD_PASSWORD",
        "base_dn": "OU=Personal,DC=wache,DC=intern",
        "domain": "WACHE"
      }
    },
    {
      "name": "ldap-linux",
      "hosts": ["linux-01"],
      "services": ["ssh"],
      "ldap": {
        "url": "ldaps://ldap.wache.intern",
        "bind_dn": "uid=monitor,ou=system,dc=wache,dc=intern",
        "password_env": "MONITOR_LDAP_PASSWORD",
        "base_dn": "ou=people,dc=wache,dc=intern",
        "status_attribute": "accountStatus",
        "active_value": "active",
        "disabled_value": "disabled"
      }
    },
    {
      "name": "sso",
      "hosts": ["sso-01"],
      "services": ["keycloak"],
      "scope": "realm-id-aus-dem-ereignis",
      "keycloak": {
        "url": "https://sso.wache.intern",
        "realm": "wache",
        "client_id": "monitor",
        "secret_env": "MONITOR_KEYCLOAK_SECRET"
      }
    },
    {
      "name": "cluster",
      "hosts": ["portal-01"],
      "services": ["kubernetes"],
      "snapshot": "serviceaccounts.json"
    }
  ]
}
```

Der Abgleich läuft unabhängig von eingehenden Ereignissen beim Start und alle fünf Minuten. Die Zentrale hält die Daten im Arbeitsspeicher. Bis zum ersten erfolgreichen Abruf, nach einem Abruffehler, bei mehreren Treffern oder ab einem Alter von 15 Minuten bleibt der Status unbekannt. Ein fehlerhafter Datensatz verwirft den gesamten Abruf der betreffenden Quelle. Die Zentrale warnt im Protokoll und versucht es beim nächsten Durchlauf erneut. Pro Quelle sind maximal 25.000 Konten vorgesehen.

## Verbindungen und Zuordnung

Die Zentrale prüft die TLS-Zertifikate der Gegenstellen. Standardmäßig gilt der Vertrauensspeicher des Betriebssystems. Mit `ca_file` gelten für diese Quelle ausschließlich die angegebenen CA-Zertifikate im PEM-Format. Die Zentrale folgt keinen HTTP-Weiterleitungen und keinen LDAP-Verweisen.

- **Active Directory** über LDAPS, standardmäßig TCP 636. Nur Benutzer im Teilbaum unter `base_dn` werden abgefragt. Für Windows gilt der Domänenname aus dem Ereignis, beispielsweise `WACHE\Leitstelle`. Groß- und Kleinschreibung spielen hier keine Rolle. Das Bit [ACCOUNTDISABLE](https://learn.microsoft.com/en-us/troubleshoot/windows-server/active-directory/useraccountcontrol-manipulate-account-properties) im Attribut `userAccountControl` zeigt die Deaktivierung an. Eine temporäre Sperre oder Anmeldebeschränkung wertet dieser Abgleich nicht aus.
- **LDAP** über LDAPS für Verzeichnisse mit `posixAccount` und `uid`. Das Statusfeld und seine beiden Werte müssen dem lokalen Schema entsprechen. Der Vergleich ist exakt. Nur bei lesbarer `entryUUID` oder bei AD mit 16 Byte langer `objectGUID` verknüpft die Zentrale Ereignisse dieser Identität über die eingetragenen Server hinweg.
- **Keycloak** über HTTPS, standardmäßig TCP 443. Der Dienstclient braucht Leserechte auf die Benutzerliste des betreffenden Realms. Die Zentrale holt ein [Zugriffstoken](https://www.keycloak.org/securing-apps/oidc-layers) mit `client_credentials` und ruft die [Benutzerliste der Admin-API](https://www.keycloak.org/docs-api/latest/rest-api/index.html#_users) seitenweise ab. Sie verwendet `id` und `enabled`. In `realm` steht der Realm-Name für die API, in `scope` die exakte `realmId` aus den Ereignissen. Die zugehörigen Benutzer-IDs müssen aus diesem Realm stammen.
- **Anwendungen** mit Mandantenkennung brauchen pro Bereich eine Quelle mit passendem `scope`. Bei MQTT und Kubernetes gehören Topics und Objektpfade zur Aktion. Für die Kontozuordnung zählt der Benutzername auf dem eingetragenen Server und Dienst.

## Lokale Konten und Kubernetes

Eine vertrauenswürdige Inventarisierung kann für lokale Linux- und Windows-Konten oder Kubernetes-Servicekonten regelmäßig eine Datei erzeugen. Das Feld `snapshot` verweist auf diese Datei auf der Zentrale. Der Import ist lesend. Die Routine für den Export und den geschützten Transport richtet der Betreiber ein. Ausschließlich Kontonamen und Status aus der zuständigen Verwaltung übernehmen. Bei unklarem Status das Konto auslassen. Keine Kennwörter, Token, Secret-Inhalte oder Hashes exportieren.

Beispiel für `serviceaccounts.json` mit einem bei der Erzeugung zu ersetzenden UTC-Zeitstempel und dem vollständigen Namen aus dem Kubernetes-Auditprotokoll.

```json
{
  "generated_at": "2026-01-15T12:00:00Z",
  "accounts": [
    {"user": "system:serviceaccount:wache:portal", "status": "active"}
  ]
}
```

Für SSH wäre eine eigene Datei mit einem Eintrag wie `{"user":"wartung","status":"active"}` geeignet, für Windows etwa `{"user":"SERVER01\\Leitstelle","status":"disabled"}`. Pro Server mit lokalen Konten eine eigene Quelle anlegen. Windows-Dienste getrennt von anderen Diensten konfigurieren. Ein gleicher Name in zwei Dateien verbindet keine Personen. Nur wenn das Inventarsystem eine eindeutige gemeinsame Identität garantiert, kann es in den zugehörigen Einträgen denselben optionalen `principal` setzen, etwa `"person-42"`. Diese Kennung gilt über alle lokalen Exportdateien hinweg.

Die Datei als UTF-8 ohne BOM schreiben und nach vollständiger Erzeugung atomar ersetzen. Sie darf höchstens 16 MiB groß sein. Nur die Inventarisierung darf sie verändern. Die Uhren synchron halten und den Zeitstempel bei jeder erfolgreichen Bestandsaufnahme aktualisieren. Veraltete oder in der Zukunft datierte Bestände werden verworfen.
