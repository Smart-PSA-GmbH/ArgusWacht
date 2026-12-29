// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"fmt"
	"strings"

	"feuerwache.local/monitor/internal/users"
)

type oas = map[string]any

func oasRef(name string) oas {
	return oas{"$ref": "#/components/schemas/" + name}
}

func oasResponse(description, media string, schema oas) oas {
	return oas{"description": description, "content": oas{media: oas{"schema": schema}}}
}

func oasFailure(status string) oas {
	message := map[string]string{
		"400": "Ungültige JSON-Felder, Aktion oder Abfrageparameter.",
		"401": "Anmeldung erforderlich oder Zugangsdaten ungültig.",
		"403": "Zugriff verweigert. Rolle, Betriebsart, Host, Herkunft und X-Monitor prüfen.",
		"404": "Ressource oder Funktion nicht verfügbar.",
		"405": "HTTP-Methode nicht erlaubt.",
		"409": "Stand veraltet oder Aktion derzeit nicht möglich. Daten neu laden und Änderung prüfen.",
		"413": "Anfrage zu groß oder unvollständig.",
		"415": "Content-Type application/json erforderlich.",
		"422": "Eingaben sind inhaltlich ungültig.",
		"429": "Zu viele Anmeldeversuche.",
		"500": "Änderung konnte nicht gespeichert werden.",
		"502": "SSH-Hostschlüssel konnte nicht abgerufen werden.",
		"503": "Dienst, Sitzungsspeicher oder Datenbank nicht verfügbar.",
	}[status]
	result := oasResponse(message, "application/json", oasRef("Error"))
	if status == "429" {
		result["headers"] = oas{"Retry-After": oas{"description": "Wartezeit in Sekunden.", "schema": oas{"type": "integer"}}}
	}
	return result
}

// The declared paths also serve as the explicit allowlist for versioned requests.
func openAPIDocument() map[string]any {
	paths := oas{}
	all := []string{users.Owner, users.Admin, users.Viewer}
	admin := []string{users.Owner, users.Admin}
	public := []string{}
	const (
		accounts   = "Anmeldung und Benutzer"
		monitoring = "Überwachung"
		config     = "Konfiguration"
		events     = "Sicherheitsvorfälle"
		models     = "Verhaltensanalyse und KI"
		collectors = "Sammler und Kopplung"
		alarm      = "Lokale Alarmierung"
		updatesTag = "Updates"
		downloads  = "Vorlagen"
	)
	add := func(method, path string, roles []string, id, group, title, description, body, result string, limit int, extraErrors ...string) oas {
		full := "/api/v1/" + path
		if paths[full] == nil {
			paths[full] = oas{}
		}
		responses := oas{}
		if result != "" {
			responses["200"] = oasResponse("Erfolgreich.", "application/json", oasRef(result))
		}
		op := oas{
			"operationId": id, "tags": []string{group}, "summary": title,
			"description": description, "x-roles": roles, "responses": responses,
		}
		if len(roles) == 0 {
			op["security"] = []oas{}
		}
		codes := []string{"401", "403", "405", "429", "503"}
		if body != "" {
			codes = append(codes, "400", "413", "415")
			op["requestBody"] = oas{
				"required": true, "description": fmt.Sprintf("Höchstens %d Bytes. Eindeutige Feldnamen und genaue Schreibweise erforderlich.", limit),
				"content": oas{"application/json": oas{"schema": oasRef(body)}}, "x-max-bytes": limit,
			}
		}
		needsHeader := method == "post" || method == "delete"
		switch path {
		case "spectrum", "providers", "groupalarm", "mobile", "updates", "server-update",
			"incidents", "incidents/feedback", "incidents/feedback/models", "learning/ai", "learning/gpu":
			needsHeader = true
		}
		if needsHeader {
			op["parameters"] = []oas{{
				"in": "header", "name": "X-Monitor", "required": true, "description": "Genau einmal mit dem Wert 1 senden.",
				"schema": oas{"type": "string", "enum": []string{"1"}},
			}}
		}
		for _, code := range append(codes, extraErrors...) {
			responses[code] = oasFailure(code)
		}
		paths[full].(oas)[method] = op
		return op
	}
	get := func(path string, roles []string, id, group, title, description, result string, failures ...string) oas {
		return add("get", path, roles, id, group, title, description, "", result, 0, failures...)
	}
	post := func(path string, roles []string, id, group, title, description, body, result string, limit int, failures ...string) oas {
		return add("post", path, roles, id, group, title, description, body, result, limit, failures...)
	}
	cookie := func(op oas) {
		op["responses"].(oas)["200"].(oas)["headers"] = oas{"Set-Cookie": oas{
			"description": "Sitzungscookie mit portabhängigem Namen setzen oder löschen. Den Cookie-Speicher des HTTP-Clients verwenden.",
			"schema":      oas{"type": "string"},
		}}
	}

	cookie(post("claim-owner", public, "claimOwner", accounts, "Erstes Owner-Passwort setzen",
		"Nur bei ausstehender Ersteinrichtung. Einmaligen Einrichtungscode und übereinstimmende Passwörter senden. Der Code darf nicht als Passwort dienen. Bei Erfolg beginnt die Sitzung.",
		"OwnerClaim", "Session", 16<<10, "409", "422"))
	cookie(post("login", public, "login", accounts, "Mit Benutzername und Passwort anmelden",
		"Öffnet eine Cookie-Sitzung für bis zu zwölf Stunden. Der Server prüft das Konto bei jedem Zugriff erneut. Bei einer Sperre die Wartezeit aus Retry-After beachten.",
		"Login", "Session", 16<<10))
	cookie(post("logout", all, "logout", accounts, "Sitzung beenden",
		"Ein leeres JSON-Objekt senden und lokale Sitzungsdaten nach dem Abmelden verwerfen.",
		"Empty", "Session", 16<<10))
	get("users", all, "getUsers", accounts, "Konten anzeigen",
		"Das Feld user enthält das eigene Konto. Nur der Owner erhält in users die vollständige Liste. Für alle anderen enthält sie nur das eigene Konto.", "Accounts")
	post("users", all, "changeUser", accounts, "Passwort oder Benutzerkonto ändern",
		"Alle angemeldeten Benutzer dürfen ihr eigenes Passwort mit dem aktuellen Passwort ändern. Nur der Owner verwaltet weitere Konten. Änderungen widerrufen Sitzungen des betroffenen Kontos. Nach eigener Passwortänderung erneut anmelden.",
		"UserChange", "AccountResult", 16<<10, "422")

	get("state", all, "getState", monitoring, "Übersicht laden",
		"Liefert Konfiguration, Server, Inventar, Diagnoseprotokoll, Ausfälle und gegebenenfalls den Stand der Kopplung. config.delivery_mode zeigt den Versandweg, local_notifications die Betriebsbereitschaft der lokalen Alarmierung. Bei Lesezugriff sind sensible Verbindungsdaten ausgeblendet. config.revision gilt für Einstellungen, Server und Sammler-Kopplung.", "State")
	get("spectrum", all, "getSpectrum", monitoring, "Funkspektrum anzeigen",
		"Liefert Messorte, Empfänger, Frequenzbänder und die letzte Auswertung der Signalstärke. Die Funküberwachung verwaltet ihre eigene Revision.", "Spectrum")
	post("spectrum", admin, "changeSpectrum", monitoring, "Frequenzband ändern",
		"save legt ohne ID ein Band an oder ersetzt mit ID die Einstellungen. reset lernt die Referenz neu und verwirft den Meldestatus. delete entfernt ein Band. Beide Fristen laufen ab dem ersten Befund.",
		"SpectrumEdit", "Spectrum", 4096, "409", "422")
	get("providers", all, "getProviders", monitoring, "Anbieterstatus anzeigen",
		"Liefert die überwachten Statusseiten, ihre Regeln und eine eigene Revision für die Anbieter.", "Providers")
	post("providers", admin, "changeProvider", monitoring, "Anbieterüberwachung anpassen",
		"Je Anfrage genau eine Änderung vornehmen. enabled schaltet die Überwachung um, rules setzt eigene Regeln und inherit mit dem Wert true übernimmt die zentralen Regeln.",
		"ProviderChange", "Providers", 1024, "409", "422")
	get("groupalarm", admin, "getGroupAlarm", config, "GroupAlarm-Ziele abrufen",
		"Die vollständigen Zieladressen enthalten vertrauliche Auslöser. Nur zur Bearbeitung anfordern und weder protokollieren noch zwischenspeichern.", "GroupAlarm")
	post("settings", admin, "changeSettings", config, "Überwachung, Alarmregeln und Benachrichtigung ändern",
		"Nur geänderte Felder mit der aktuellen Revision senden. Regeln werden nach Regelcode zusammengeführt. Ein geändertes Ziel schaltet seinen Flow aus, sofern er nicht gleichzeitig aktiviert und bestätigt wird. "+
			"delivery_mode muss zu den resultierenden Schaltern enabled und messenger_enabled passen (sonst HTTP 422). Ohne Angabe bleibt der bisherige Versandweg erhalten, solange durchgehend ein Flow aktiv ist. Beim Einschalten des ersten Flows gilt standardmäßig fallback, nach Abschalten des letzten Flows app. Die lokale Alarmierung separat über POST /api/v1/mobile einrichten.",
		"SettingsChange", "Configuration", 16<<10, "409", "422")
	server := post("servers", admin, "changeServer", config, "Server und Datenquellen verwalten",
		"Ändert Registrierung, Quellen, Dienstüberwachung oder Anzeigename. Neue und geänderte Verbindungen separat einschalten. identify liefert einen Fingerabdruck, test ein Prüfergebnis. enroll liefert ein vertrauliches ZIP mit der Client-Identität. Nach Änderung die Übersicht neu laden.",
		"ServerChange", "ServerResult", 64<<10, "409", "422", "502")
	server["responses"].(oas)["200"].(oas)["content"].(oas)["application/zip"] = oas{"schema": oas{"type": "string", "format": "binary"}}

	list := get("incidents", all, "listIncidents", events, "Vorfälle durchsuchen",
		"Neueste Einträge zuerst. Das optionale Feld pattern beschreibt das erkannte Muster bei Eingang. Jedes Ereignis bleibt einzeln abrufbar. alarm und messenger zeigen den GroupAlarm-Versand, local_alarm die Bereitstellung für die App. Nur die Risikostufe critical löst eine kritische App-Meldung aus. Jede Filteroption darf einmal vorkommen. Für die nächste Seite den positiven Wert next als before übergeben. Bei next gleich 0 ist das Ende erreicht.",
		"Incidents", "400")
	list["parameters"] = append(list["parameters"].([]oas), oasIncidentFilters()...)
	get("incidents/feedback", admin, "getFeedbackCounts", events, "Manuelle Bewertungen zählen",
		"Zeigt die Verteilung der Bewertungen im gesamten lokalen Archiv.", "FeedbackCounts", "400")
	post("incidents/feedback", admin, "setFeedback", events, "Vorfall bewerten",
		"Sequenznummer und ID des Vorfalls sowie die letzte Bewertungsrevision senden. Für die erste Bewertung gilt Revision 0. Bei Konflikt den Eintrag neu laden. false_positive kann Erinnerungen für dieselbe regelmäßige Messenger-Serie bis zu 24 Stunden ab Serienbeginn aussetzen.",
		"FeedbackChange", "Feedback", 2048, "404", "409")
	get("incidents/feedback/models", admin, "compareFeedbackModels", events, "Modellhinweise mit Bewertungen vergleichen",
		"Vergleicht archivierte Modellhinweise mit den manuellen Bewertungen am Standort.", "Comparison", "400")

	get("learning", all, "getLearning", models, "Lernprofile anzeigen",
		"Liefert die Lernstände der Server und beobachtete Verhaltensprofile mit ihren IDs.", "Learning")
	post("learning", admin, "reviewLearning", models, "Lernprofile prüfen",
		"Genau die angezeigten IDs bestätigen oder verwerfen. Nach der Prüfung die zurückgegebenen Profile mit aktualisierten IDs übernehmen.",
		"ProfileReview", "Learning", 16<<10, "409", "500")
	get("learning/ai", admin, "getAIStatus", models, "Lokales KI-Modell anzeigen",
		"Liefert Betriebsart, Version und Trainingsstand. fixed kennzeichnet ein fest vorgegebenes Modell.", "ModelStatus")
	post("learning/ai", admin, "changeAI", models, "Lokales KI-Modell steuern",
		"Aktuelle Modellversion senden. train stößt das Training an, shadow beobachtet, activate erlaubt Hinweise. disable pausiert und enable setzt die Analyse fort. delete löscht ein pausiertes Modell.",
		"ModelChange", "ActiveModelStatus", 1024, "409")
	get("learning/gpu", admin, "getGPUStatus", models, "GPU-Status anzeigen",
		"Liefert die Verfügbarkeit, Nutzung und gegebenenfalls Version der GPU-Einstellungen.", "GPUStatus", "400")
	post("learning/gpu", admin, "changeGPU", models, "GPU-Nutzung umstellen",
		"Die gewünschte Aktivierung mit der aktuellen Version der GPU-Einstellungen senden.",
		"GPUChange", "ConfiguredGPUStatus", 1024, "409")

	post("pairing", admin, "changePairing", collectors, "Sammler koppeln",
		"listen öffnet die Aufnahme für neue Clients. open bezieht sich auf einen vorhandenen Sammler. Nach Vergleich des Codes mit confirm bestätigen oder mit cancel abbrechen. Die aktuelle ID steht in state.pairing.",
		"PairingChange", "Empty", 1024, "404", "409")
	stream := get("pairing/events", admin, "watchPairing", collectors, "Auf neue Clientanfragen warten",
		"Server-Sent Events für das Aufnahmefenster. Bei changed die Übersicht erneut abrufen. Der Strom enthält keine Namen und Codes. Ohne offenes Fenster endet die Anfrage mit 204.", "", "404")
	stream["responses"].(oas)["200"] = oasResponse("Ereignisstrom bis zum Ende der Aufnahme.", "text/event-stream", oas{"type": "string", "example": "data: changed\n\n"})
	stream["responses"].(oas)["204"] = oas{"description": "Zurzeit ist kein Fenster für neue Clientanfragen offen."}
	get("mobile", admin, "getAlarmDevices", alarm, "Alarmgeräte anzeigen",
		"Liefert Empfänger, offene Alarme und den Kopplungsstatus der lokalen Alarmierung.", "AlarmDevices", "404")
	post("mobile", admin, "changeAlarmDevices", alarm, "Alarmgeräte verwalten",
		"enable aktiviert die lokale Alarmierung auf einer privaten IPv4-Adresse der Zentrale. Das Gerät muss die Zentrale im lokalen Netz erreichen. test löst eine Probe am gewählten Gerät aus. Die Aktionen pair und cancel bleiben für ältere Empfänger verfügbar und sind für Bearer-Zugänge gesperrt. Aktuelle Apps richten den Empfang nach der Anmeldung über POST /api/v1/app/alarm ein.",
		"AlarmDeviceChange", "AlarmDevices", 2048, "404", "409", "422")
	get("updates", admin, "getClientUpdates", updatesTag, "Client-Updates anzeigen",
		"Zeigt Paketstatus, verfügbare Versionen und die letzte Rückmeldung der Clients.", "ClientUpdates", "404")
	post("updates", admin, "changeClientUpdates", updatesTag, "Client-Pakete abrufen oder freigeben",
		"refresh aktualisiert den Paketbestand. approve und cancel beziehen sich auf einen bestimmten Client und die gewählte Buildnummer.",
		"ClientUpdateChange", "ClientUpdates", 1024, "404", "409")
	get("server-update", admin, "getServerUpdate", updatesTag, "Server-Update anzeigen",
		"Liefert die installierte und gegebenenfalls eine angebotene Version der Zentrale.", "ServerUpdate", "404")
	post("server-update", admin, "changeServerUpdate", updatesTag, "Server-Update prüfen oder freigeben",
		"check prüft den Paketstand. approve gibt genau die angegebene Version frei. Die Installation kann die aktuelle Verbindung unterbrechen.",
		"ServerUpdateChange", "ServerUpdate", 1024, "404", "409")

	for _, item := range []struct{ file, id, title, media string }{
		{"arguswacht-docker-events.service", "downloadDockerService", "Docker-Exportdienst", "text/plain"},
		{"groupalarm-flow.json", "downloadAlarmFlow", "GroupAlarm-Alarmvorlage", "application/json"},
		{"groupalarm-messenger-flow.json", "downloadMessengerFlow", "GroupAlarm-Messengervorlage", "application/json"},
	} {
		op := get("downloads/"+item.file, admin, item.id, downloads, item.title+" herunterladen",
			"Liefert die mit der Zentrale ausgelieferte Datei "+item.file+" als Download.", "")
		schema := oas{"type": "string"}
		if item.media == "application/json" {
			schema = oas{"type": "object"}
		}
		op["responses"].(oas)["200"] = oasResponse(item.title+" als Datei.", item.media, schema)
	}
	const app = "Persönliche App-Anmeldung"
	const integrations = "API-Tokens"
	cookieOnly := func(op oas) oas {
		op["security"] = []oas{{"cookieAuth": []string{}}}
		return op
	}
	cookieOnly(post("app/invite", all, "appInvite", app, "Persönlichen QR-Code erstellen",
		"Ein Scan genügt für die Anmeldung und bei entsprechender Berechtigung auch für den lokalen Alarmempfang. Der QR-Code im Format v2 erfordert eine Websitzung und HTTPS im LAN. Er ersetzt den vorherigen Einmalcode des Kontos und gilt zwei Minuten. Nur dem eigenen Gerät zeigen.", "Empty", "AppInvite", 16<<10))
	post("app/claim", public, "appClaim", app, "Einmalcode mit der App einlösen",
		"Die HTTPS-Adresse und den Zertifikatsfingerabdruck aus dem QR-Code prüfen. Den Einmalcode ohne Cookie und ohne Authorization senden. Das persönliche App-Token erhält die Rechte des Kontos und gilt 30 Tage. Sicher auf dem Gerät aufbewahren. Anschließend den lokalen Empfang über POST /api/v1/app/alarm einrichten.", "AppClaim", "AppLogin", 16<<10, "409", "422")
	appAlarm := post("app/alarm", all, "appAlarm", app, "Lokalen Alarmempfang nach der Anmeldung einrichten",
		"Direkt nach der Anmeldung ein leeres JSON-Objekt mit dem persönlichen Bearer-Token der App senden. Cookies und REST-Token sind ausgeschlossen. Nur Owner und Administratoren erhalten bei aktiver Alarmierung ein Ticket. Konten mit Leserechten erhalten HTTP 200 mit dem Status forbidden. Jede erfolgreiche Antwort enthält die device_id der aktuellen App-Sitzung, auch zur Zuordnung älterer Sitzungen. Die Anmeldung bleibt auch ohne Alarmempfang gültig. "+
			"Bei ready prüft die App das Zertifikat von alarm.url anhand von alarm.pin und sendet alarm.code als einziges JSON-Feld code an POST /v1/pair auf diesem HTTPS-Listener (Port 9643). Das Ticket gilt zwei Minuten. Das persönliche App-Token darf dabei nicht mitgesendet werden. Ein weiterer QR-Scan entfällt. "+
			"Vor der Umstellung der Zentrale die App aktualisieren. Im separaten Alarmabruf kennzeichnet der Status local_notice eine normale Mitteilung und local einen kritischen Alarm.",
		"Empty", "AppAlarm", 16<<10)
	appAlarm["security"] = []oas{{"bearerAuth": []string{}}}
	cookieOnly(get("app/devices", all, "appDevices", app, "Eigene angemeldete Geräte auflisten", "Zeigt die aktiven Geräte des Kontos. Den Status des lokalen Alarmempfangs prüft die App mit ihrem persönlichen Token über POST /api/v1/app/alarm.", "AppList"))
	cookieOnly(post("app/revoke", all, "appRevoke", app, "App-Zugang widerrufen", "Die Geräte-ID aus der Liste des angemeldeten Kontos übergeben. Der Widerruf beendet auch den mit diesem Gerät verknüpften Alarmempfang.", "DeviceID", "Confirmed", 16<<10))
	logout := post("app/logout", all, "appLogout", app, "Dieses Gerät abmelden", "Nur mit einem persönlichen App-Token möglich. Beendet die eigene Gerätesitzung und den damit verknüpften Alarmempfang.", "Empty", "Confirmed", 16<<10)
	logout["security"] = []oas{{"bearerAuth": []string{}}}
	cookieOnly(get("tokens", all, "listTokens", integrations, "Eigene API-Tokens auflisten", "Die Übersicht enthält nur aktive Zugänge des eigenen Kontos. Tokenwerte sind nicht abrufbar.", "TokenList"))
	create := cookieOnly(post("tokens", all, "createToken", integrations, "API-Token erstellen", "Nur mit Websitzung. Standardmäßig 30 Tage und Leserechte. Mit days = 0 bleibt der Zugang bis zum Widerruf oder einer Kontoänderung gültig. expires_at ist dann null. write erfordert Owner oder Administrator. Den Wert sofort sicher speichern. Kontosperren, Rollen- und Passwortwechsel entziehen den Zugriff.", "CreateToken", "NewToken", 16<<10, "409", "422"))
	responses := create["responses"].(oas)
	responses["201"] = responses["200"]
	delete(responses, "200")
	del := cookieOnly(add("delete", "tokens/{id}", all, "deleteToken", integrations, "API-Token widerrufen", "Die ID des eigenen Tokens aus der Übersicht verwenden. Kein JSON und keinen Tokenwert im Pfad übergeben.", "", "", 0, "400"))
	del["responses"].(oas)["204"] = oas{"description": "Zugang widerrufen."}
	del["parameters"] = append(del["parameters"].([]oas), oas{"name": "id", "in": "path", "required": true, "schema": oas{"type": "string", "minLength": 26, "maxLength": 26}})
	get("openapi.json", public, "openapiDocument", "Dokumentation", "OpenAPI-Datei herunterladen", "Statischer Vertrag ohne Zugangsdaten, Servernamen und Laufzeitdaten.", "OpenAPISpec")
	for route, value := range paths {
		for method, entry := range value.(oas) {
			op := entry.(oas)
			scopes := []string{}
			switch strings.TrimPrefix(route, apiPrefix) {
			case "state", "incidents", "learning", "spectrum", "providers":
				if method == "get" {
					scopes = append(scopes, users.ReadToken)
				}
				scopes = append(scopes, users.WriteToken)
			case "settings", "servers", "groupalarm", "mobile", "updates", "server-update", "pairing", "pairing/events", "learning/gpu", "learning/ai", "incidents/feedback", "incidents/feedback/models", "downloads/groupalarm-flow.json", "downloads/groupalarm-messenger-flow.json", "downloads/arguswacht-docker-events.service":
				scopes = append(scopes, users.WriteToken)
			case "logout":
				op["security"] = []oas{{"cookieAuth": []string{}}}
			}
			op["x-token-scopes"] = scopes
		}
	}
	return oasDocument(paths)
}

func oasDocument(paths oas) oas {
	return oas{
		"openapi": "3.1.1",
		"info": oas{
			"title": "ArgusWacht · API der Zentrale", "version": "1.0.0",
			"description": strings.Join([]string{
				"Verwaltungs-API für die eigene Zentrale. Die Pfade beginnen mit /api/v1. Im LAN ist die konfigurierte HTTPS-Adresse erforderlich.",
				"Für POST, DELETE und die gekennzeichneten GET-Anfragen den Header X-Monitor mit dem Wert 1 senden. Browserzugriffe müssen vom selben Ursprung stammen. Kein CORS.",
				"Zur Anmeldung genau eine der angegebenen Methoden verwenden. Zugangsdaten, QR-Codes, Sitzungsschlüssel und Versandziele niemals protokollieren. Ein QR-Scan verbindet die App mit der Zentrale. Bei entsprechender Berechtigung richtet die App damit auch den lokalen Alarmempfang ein.",
				"x-roles nennt die Rollen. x-token-scopes nennt erlaubte Integrationstokens. Eine leere Liste schließt Integrationstokens aus. Die aktuelle Revision oder Version vor Änderungen abrufen und Konflikte manuell auflösen.",
			}, "\n\n"),
			"license": oas{"name": "MIT License", "identifier": "MIT"},
		},
		"servers":  []oas{{"url": "/", "description": "Eigene ArgusWacht-Zentrale"}},
		"paths":    paths,
		"security": []oas{{"bearerAuth": []string{}}, {"cookieAuth": []string{}}, {"basicAuth": []string{}}},
		"components": oas{
			"schemas": oasSchemas(),
			"securitySchemes": oas{
				"bearerAuth": oas{"type": "http", "scheme": "bearer", "description": "Persönliche App-Sitzung aus der QR-Anmeldung oder separat erstelltes REST-Token mit beschränkten Rechten. Token der lokalen Alarmierung gelten ausschließlich für den Alarmempfang."},
				"cookieAuth": oas{"type": "apiKey", "in": "cookie", "name": "__Host-arguswacht_8787", "description": "Beispiel für HTTPS auf Port 8787. Den tatsächlich per Set-Cookie erhaltenen Namen einschließlich Port verwenden. Im lokalen HTTP-Betrieb entfällt das Präfix __Host-."},
				"basicAuth":  oas{"type": "http", "scheme": "basic", "description": "Nur für Zugriffe außerhalb des Browsers mit Benutzername und Passwort."},
			},
		},
	}
}
