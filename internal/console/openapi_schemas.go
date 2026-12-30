// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"net/netip"
	"reflect"
	"strings"
	"time"

	"feuerwache.local/monitor/internal/behavior"
	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/gpu"
	"feuerwache.local/monitor/internal/incidents"
	"feuerwache.local/monitor/internal/lanalarm"
	"feuerwache.local/monitor/internal/localai"
	"feuerwache.local/monitor/internal/pairing"
	"feuerwache.local/monitor/internal/policy"
	"feuerwache.local/monitor/internal/provider"
	"feuerwache.local/monitor/internal/serverupdate"
	"feuerwache.local/monitor/internal/spectrum"
	"feuerwache.local/monitor/internal/updates"
	"feuerwache.local/monitor/internal/users"
)

func oasObject(properties oas, required ...string) oas {
	schema := oas{"type": "object", "properties": properties, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func oasEnum(values ...string) oas { return oas{"type": "string", "enum": values} }

func oasRoute() oas {
	route := oasEnum("local", "messenger", "alarm", "both")
	route["description"] = "Die Regel local („Nur protokollieren“) bleibt bei jedem Versandweg still. messenger, alarm und both („Alarm + Messenger“) lösen eine Meldung gemäß delivery_mode aus und bestimmen die gewünschten GroupAlarm-Flows."
	return route
}

func oasArray(items oas) oas { return oas{"type": "array", "items": items} }

func oasMap(items oas) oas { return oas{"type": "object", "additionalProperties": items} }

func oasNullable(schema oas) oas { return oas{"anyOf": []oas{schema, {"type": "null"}}} }

func oasInt(low, high int) oas { return oas{"type": "integer", "minimum": low, "maximum": high} }

// Use the actual public DTOs to describe responses. Never inspect a live
// instance, a request, a state file or user data to generate documentation.
func oasType(t reflect.Type) oas {
	switch t {
	case reflect.TypeFor[time.Time]():
		return oas{"type": "string", "format": "date-time"}
	case reflect.TypeFor[netip.Prefix]():
		return oas{"type": "string", "description": "Quellnetz in CIDR-Schreibweise."}
	}
	switch t.Kind() {
	case reflect.Struct:
		fields := oas{}
		var required []string
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			name, options, _ := strings.Cut(f.Tag.Get("json"), ",")
			if !f.IsExported() || name == "-" || name == "training_key" {
				continue
			}
			if f.Anonymous && name == "" {
				part := oasType(f.Type)
				for k, v := range part["properties"].(oas) {
					fields[k] = v
				}
				keys, _ := part["required"].([]string)
				required = append(required, keys...)
				continue
			}
			if name == "" {
				name = f.Name
			}
			optional := strings.Contains(options, "omitempty") || strings.Contains(options, "omitzero")
			if !optional {
				required = append(required, name)
			}
			field := f.Type
			if optional && field.Kind() == reflect.Pointer {
				field = field.Elem()
			}
			schema := oasType(field)
			switch {
			case t == reflect.TypeFor[policy.Rule]() && (name == "route" || name == "default_route"):
				schema = oasRoute()
			case t == reflect.TypeFor[incidents.IPOrigin]() && name == "ip_country":
				schema["description"] = "Lokal geschätztes Land der Quell-IP (ISO 3166-1 alpha-2). Fehlt bei unbekannter Herkunft. Kein Standortnachweis."
				schema["pattern"] = "^[A-Z]{2}$"
			case t == reflect.TypeFor[incidents.IPOrigin]() && name == "ip_country_edition":
				schema["description"] = "Stand der lokalen Ländertabelle. Bei älteren Ereignissen gilt ip_country_current."
				schema["format"] = "date"
			case t == reflect.TypeFor[incidents.Event]() && name == "ip_country_current":
				schema["description"] = "Das Land wurde beim Lesen nachträglich ermittelt. Die ursprüngliche Risikobewertung bleibt erhalten."
			case t == reflect.TypeFor[incidents.Event]() && name == "ip_public":
				schema["description"] = "Die gespeicherte Quelladresse ist für die lokale Herkunftssuche geeignet."
			case t == reflect.TypeFor[incidents.Event]() && name == "ip_asn":
				schema["description"] = "Nummer des autonomen Systems gemäß aktuellem lokalen Datenbestand."
			case t == reflect.TypeFor[incidents.Event]() && name == "ip_network":
				schema["description"] = "Netzbetreiber laut lokaler ASN-Tabelle."
			case t == reflect.TypeFor[incidents.Event]() && name == "ip_prefix":
				schema["description"] = "Netzblock der lokalen ASN-Tabelle in CIDR-Schreibweise. Kann vom gerouteten Präfix abweichen."
			case t == reflect.TypeFor[incidents.Event]() && name == "ip_network_edition":
				schema["description"] = "Datenstand für die angezeigte Netzzuteilung."
				schema["format"] = "date"
			case t == reflect.TypeFor[incidents.Event]() && name == "local_alarm":
				schema = oasEnum("queued", "failed", "no_devices")
				schema["description"] = "queued bedeutet „Für App bereitgestellt“. Der Empfang auf einem Gerät bleibt offen. failed steht für eine fehlgeschlagene Bereitstellung, no_devices für ein fehlendes Alarmgerät. Ohne lokalen Status fehlt das Feld."
			case t == reflect.TypeFor[incidents.Event]() && name == "pattern":
				schema["description"] = "Zeitlicher Zusammenhang bei Eingang. Gleiche id verbindet zusammengehörige Hinweise. count umfasst alle Einzelereignisse einschließlich beider Phasen eines Docker-Aufrufs."
			case t == reflect.TypeFor[incidents.Event]() && name == "repetitions":
				schema["description"] = "Nur in der kompakten Übersicht. count zählt die zusätzlich gebündelten Wiederholungen, last_at nennt deren jüngste Ereigniszeit und false_positives zählt die darunter ausdrücklich als Fehlalarm bewerteten Einträge. Das Original behält seine eigene Bewertung."
			case t == reflect.TypeFor[incidents.Pattern]() && name == "reason":
				schema = oasEnum("pair", "recurring", "false_positive")
				schema["description"] = "Versand gebündelt wegen zeitlich passender Docker-Phasen, eines regelmäßigen Musters oder einer zusätzlichen Fehlalarmbewertung."
			}
			if !optional && (field.Kind() == reflect.Slice || field.Kind() == reflect.Map) {
				schema = oasNullable(schema)
			}
			fields[name] = schema
		}
		return oasObject(fields, required...)
	case reflect.Pointer:
		return oasNullable(oasType(t.Elem()))
	case reflect.Array, reflect.Slice:
		return oasArray(oasType(t.Elem()))
	case reflect.Map:
		return oasMap(oasType(t.Elem()))
	case reflect.Bool:
		return oas{"type": "boolean"}
	case reflect.Int64, reflect.Uint64:
		return oas{"type": "integer", "format": "int64"}
	case reflect.Int, reflect.Uint, reflect.Int32, reflect.Uint32:
		return oas{"type": "integer"}
	case reflect.Float64, reflect.Float32:
		return oas{"type": "number"}
	case reflect.String:
		return oas{"type": "string"}
	default:
		panic("missing OpenAPI type for " + t.String())
	}
}

func oasIncidentFilters() []oas {
	filters := []oas{}
	add := func(name, description string, schema oas) {
		filters = append(filters, oas{"name": name, "in": "query", "description": description, "schema": schema})
	}
	level := oasEnum("incident", "critical", "all", "pending")
	level["default"] = "incident"
	add("level", "Warnungen und Alarme, nur kritische Ereignisse, alle Ereignisse oder offene Versandbelege.", level)
	add("view", "compact bündelt passende Wiederholungen vor der Seitenauswahl beim ursprünglichen Hinweis. Nur für level=incident, optional mit host und account. Ohne view erscheinen alle Einzeleinträge.", oasEnum("compact"))
	add("repeat_of", "Sequenznummer des Originals. Liefert den Hinweis samt gebündelten Wiederholungen einzeln. Ohne view verwenden.", oas{"type": "integer", "format": "int64", "minimum": 1})
	add("feedback", "Nach manueller Bewertung oder noch unbewerteten Einträgen filtern.", oasEnum("unreviewed", "legitimate", "incident", "false_positive", "maintenance", "unclear"))
	add("host", "Technischer Servername.", oas{"type": "string", "maxLength": 63})
	add("account", "Konto des Ereignisses mit höchstens 512 Bytes.", oas{"type": "string", "maxLength": 512})
	add("before", "Nur kleinere Sequenznummern als der übergebene Cursor.", oas{"type": "integer", "format": "int64", "minimum": 0})
	add("related_to", "Weitere Ereignisse derselben Identität wie beim gewählten Eintrag.", oas{"type": "integer", "format": "int64", "minimum": 1})
	add("since", "Frühester Zeitpunkt einschließlich, als RFC 3339.", oas{"type": "string", "format": "date-time"})
	add("until", "Spätester Zeitpunkt einschließlich, als RFC 3339.", oas{"type": "string", "format": "date-time"})
	add("limit", "Maximale Zahl der Einträge.", oas{"type": "integer", "minimum": 1, "maximum": 100, "default": 50})
	return filters
}

func oasSchemas() oas {
	s := oas{}
	for name, dto := range map[string]any{
		"User": users.User{}, "Configuration": control.View{}, "GroupAlarm": control.FlowSettings{},
		"Server": control.ServerView{}, "Connection": control.Connection{}, "Outage": policy.Outage{},
		"Pairing": pairing.View{}, "Incidents": incidents.Page{}, "Feedback": incidents.Feedback{},
		"FeedbackCounts": incidents.FeedbackCounts{}, "Comparison": incidents.Comparison{},
		"Learning": behavior.View{}, "ActiveModelStatus": localai.Status{}, "ConfiguredGPUStatus": gpu.Status{},
		"Spectrum": spectrum.View{}, "Providers": provider.View{}, "AlarmDevices": lanalarm.View{},
		"ClientUpdates": updates.View{}, "ServerUpdate": serverupdate.Status{},
	} {
		s[name] = oasType(reflect.TypeOf(dto))
	}
	str := oas{"type": "string"}
	boolean := oas{"type": "boolean"}
	date := oas{"type": "string", "format": "date-time"}
	version := oas{"type": "string", "minLength": 1}
	rev := oas{"type": "integer", "minimum": 1}
	s["Empty"] = oasObject(oas{})
	ident := oas{"type": "string", "minLength": 26, "maxLength": 26}
	label := oas{"type": "string", "minLength": 1, "maxLength": 64, "description": "Druckbare Zeichen ohne Leerzeichen am Anfang und Ende."}
	code := oas{"type": "string", "pattern": "^[A-Za-z0-9_-]{43}$"}
	s["AppInvite"] = oasObject(oas{
		"qr":         oas{"type": "string", "description": "PNG als Daten-URL. Der QR-Code enthält v = 2, die HTTPS-Adresse url, den Zertifikatsfingerabdruck pin und den Einmalcode code."},
		"expires_at": date,
		"url":        oas{"type": "string", "format": "uri", "description": "HTTPS-Adresse der Zentrale zum Vergleich mit der App."},
		"pin":        oas{"type": "string", "pattern": "^[a-f0-9]{64}$", "description": "SHA-256-Fingerabdruck des HTTPS-Zertifikats der Zentrale."},
	}, "qr", "expires_at", "url", "pin")
	s["AppClaim"] = oasObject(oas{"code": code, "name": label}, "code", "name")
	s["AppLogin"] = oasObject(oas{"token": code, "device_id": ident, "expires_at": date, "user": oasObject(oas{"username": oas{"type": "string"}, "role": oasEnum(users.Owner, users.Admin, users.Viewer)}, "username", "role")}, "token", "user", "device_id", "expires_at")
	s["AppAlarmTicket"] = oasObject(oas{
		"v":    oas{"type": "integer", "const": 1, "description": "Interne Ticketversion für den Alarmempfang."},
		"url":  oas{"type": "string", "format": "uri", "pattern": `^https://([0-9]{1,3}\.){3}[0-9]{1,3}:9643$`, "description": "HTTPS-Adresse des lokalen Alarmdienstes im privaten Netz."},
		"pin":  oas{"type": "string", "pattern": "^[a-f0-9]{64}$", "description": "SHA-256-Fingerabdruck des Zertifikats des Alarmdienstes."},
		"code": code,
	}, "v", "url", "pin", "code")
	withoutTicket := oasEnum("disabled", "unavailable", "forbidden", "full", "paired")
	withoutTicket["description"] = "disabled bedeutet ausgeschaltet, unavailable derzeit nicht verfügbar, forbidden fehlende Berechtigung, full erreichte Gerätegrenze und paired bereits gekoppeltes Gerät."
	s["AppAlarm"] = oas{"oneOf": []oas{
		oasObject(oas{"device_id": ident, "status": oasEnum("ready"), "alarm": oasRef("AppAlarmTicket")}, "device_id", "status", "alarm"),
		oasObject(oas{"device_id": ident, "status": withoutTicket}, "device_id", "status"),
	}}
	s["AppDevice"] = oasObject(oas{"id": ident, "name": label, "created_at": date, "expires_at": date}, "id", "name", "created_at", "expires_at")
	s["DeviceID"] = oasObject(oas{"id": ident}, "id")
	s["AppList"] = oasObject(oas{"devices": oasArray(oasRef("AppDevice"))}, "devices")
	s["Confirmed"] = oasObject(oas{"ok": oas{"type": "boolean", "const": true}}, "ok")
	scope := oasEnum(users.ReadToken, users.WriteToken)
	scope["default"] = users.ReadToken
	days := oasInt(0, 365)
	days["description"] = "1 bis 365 Tage oder 0 für einen unbefristeten Zugang. Ohne Angabe gelten 30 Tage."
	days["default"] = 30
	s["CreateToken"] = oasObject(oas{"name": label, "scope": scope, "days": days}, "name")
	s["TokenMetadata"] = oasObject(oas{"id": ident, "name": label, "scope": scope, "created_at": date, "expires_at": oasNullable(date)}, "id", "name", "scope", "created_at", "expires_at")
	s["TokenList"] = oasObject(oas{"tokens": oasArray(oasRef("TokenMetadata"))}, "tokens")
	s["NewToken"] = oasObject(oas{"token": oas{"type": "string", "pattern": "^aw1_[A-Za-z0-9_-]{43}$"}, "access": oasRef("TokenMetadata")}, "access", "token")
	s["OpenAPISpec"] = oas{"type": "object", "description": "OpenAPI 3.1.1"}
	s["Error"] = oasObject(oas{"error": str}, "error")
	s["Session"] = oasObject(oas{"reauthenticate": boolean}, "reauthenticate")
	s["User"].(oas)["properties"].(oas)["role"] = oasEnum(users.Owner, users.Admin, users.Viewer)
	s["Accounts"] = oasObject(oas{"user": oasRef("User"), "users": oasArray(oasRef("User"))}, "user", "users")
	s["AccountResult"] = oas{"oneOf": []oas{oasRef("Accounts"), oasRef("Session")}}
	username := oas{"type": "string", "pattern": "^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$"}
	password := oas{"type": "string", "format": "password", "writeOnly": true}
	newPassword := oas{"type": "string", "format": "password", "writeOnly": true, "minLength": 16, "maxLength": 1024, "description": "Mindestens 16 Zeichen und höchstens 1024 Bytes in UTF-8."}
	s["Login"] = oasObject(oas{"username": username, "password": password}, "username", "password")
	s["OwnerClaim"] = oasObject(oas{"code": password, "password": newPassword, "confirmation": newPassword}, "code", "password", "confirmation")
	role := oasEnum(users.Admin, users.Viewer)
	s["UserChange"] = oas{"oneOf": []oas{
		oasObject(oas{"operation": oasEnum("password"), "username": username, "current_password": password, "password": newPassword}, "operation", "username", "current_password", "password"),
		oasObject(oas{"operation": oasEnum("create"), "username": username, "password": newPassword, "role": role}, "operation", "username", "password", "role"),
		oasObject(oas{"operation": oasEnum("reset"), "username": username, "password": newPassword}, "operation", "username", "password"),
		oasObject(oas{"operation": oasEnum("role"), "username": username, "role": role}, "operation", "username", "role"),
		oasObject(oas{"operation": oasEnum("disable", "enable", "delete"), "username": username}, "operation", "username"),
	}}

	source := oasObject(oas{"status": str, "last_seen": date}, "status")
	host := oasObject(oas{"platform": str, "status": str, "sources": oasMap(source)}, "platform", "status", "sources")
	s["Inventory"] = oasObject(oas{"updated_at": date, "hosts": oasMap(host)}, "updated_at", "hosts")
	local := oasEnum("off", "unavailable", "waiting", "ready")
	local["description"] = "Lokale Alarmierung der Zentrale. off bedeutet ausgeschaltet, unavailable steht für einen nicht verfügbaren Empfangsdienst. Bei waiting läuft der Dienst ohne eingerichtetes Gerät. Bei ready ist mindestens ein Gerät eingerichtet. Ob es gerade verbunden ist, bleibt offen."
	s["State"] = oasObject(oas{
		"config": oasRef("Configuration"), "hosts": oasNullable(oasArray(oasRef("Server"))), "inventory": oasNullable(oasRef("Inventory")),
		"logs": oasArray(oas{"type": "object", "additionalProperties": true}), "collector_address": str,
		"outages": oasNullable(oasArray(oasRef("Outage"))), "pairing": oasNullable(oasRef("Pairing")), "user": oasRef("User"),
		"local_notifications": local,
	}, "config", "hosts", "inventory", "logs", "collector_address", "outages", "pairing", "local_notifications")

	mode := oasEnum("app", "fallback", "both", "groupalarm")
	mode["description"] = "app („Nur App“) setzt zwei ausgeschaltete GroupAlarm-Flows voraus. Für die anderen Versandwege muss mindestens ein Flow aktiv sein. Bei fallback („GroupAlarm mit App als Backup“) genügt ein fehlender oder unbestätigter Flow der Regel für eine App-Meldung. both („App + GroupAlarm“) sendet parallel. groupalarm („Nur GroupAlarm“) verzichtet auf das App-Backup. Die App erhält pro Vorfall höchstens eine Meldung."
	alarmEnabled := oas{"type": "boolean", "description": "Steuert den Alarm-Flow von GroupAlarm."}
	messengerEnabled := oas{"type": "boolean", "description": "Steuert den Messenger-Flow von GroupAlarm."}
	config := s["Configuration"].(oas)["properties"].(oas)
	config["delivery_mode"], config["enabled"], config["messenger_enabled"] = mode, alarmEnabled, messengerEnabled
	route := oasRoute()
	setting := oasObject(oas{"route": route, "threshold": oas{"type": "integer", "description": "Schwelle gemäß min und max der Regel. Bei Regeln ohne Schwelle weglassen."}}, "route")
	s["SettingsChange"] = oasObject(oas{
		"revision": rev, "rules": oasMap(setting), "disabled": oas{"type": "array", "items": str, "description": "Vollständige Liste der pausierten Server und Dienste, jeweils Servername oder Servername/Dienst."},
		"cooldown": oasInt(1, 3600), "delivery_mode": mode, "enabled": alarmEnabled, "messenger_enabled": messengerEnabled,
		"endpoint": password, "messenger_endpoint": password,
		"confirm_alarm":     oas{"type": "boolean", "description": "Bei geändertem endpoint und gleichzeitigem enabled=true ausdrücklich auf true setzen."},
		"confirm_messenger": oas{"type": "boolean", "description": "Bei geändertem messenger_endpoint und gleichzeitigem messenger_enabled=true ausdrücklich auf true setzen."},
	}, "revision")
	s["ServerResult"] = oas{"oneOf": []oas{oasRef("Configuration"), oasRef("Connection"), oasObject(oas{"fingerprint": str}, "fingerprint")}}
	s["ServerChange"] = oasServerChange(rev)
	s["PairingChange"] = oasObject(oas{
		"revision": rev, "operation": oasEnum("listen", "open", "confirm", "cancel"),
		"name": oas{"type": "string", "description": "Für open und confirm erforderlich. Bei listen weglassen."},
		"id":   oas{"type": "string", "description": "Bei confirm und cancel die aktuelle Kopplungs-ID senden."},
	}, "revision", "operation")
	s["FeedbackChange"] = oasObject(oas{
		"seq": oas{"type": "integer", "format": "int64", "minimum": 1}, "id": oas{"type": "string", "minLength": 1, "maxLength": 128},
		"revision": oas{"type": "integer", "format": "int64", "minimum": 0}, "label": oasEnum("legitimate", "incident", "false_positive", "maintenance", "unclear"),
	}, "seq", "id", "revision", "label")
	s["ProfileReview"] = oasObject(oas{
		"operation": oasEnum("approve", "discard"), "ids": oas{"type": "array", "items": str, "minItems": 1, "maxItems": 100, "uniqueItems": true},
	}, "operation", "ids")
	s["ModelStatus"] = oas{"oneOf": []oas{oasRef("ActiveModelStatus"), oasObject(oas{"mode": oasEnum("fixed")}, "mode")}}
	s["ModelChange"] = oasObject(oas{"action": oasEnum("train", "activate", "shadow", "disable", "enable", "delete"), "version": version}, "action", "version")
	s["GPUStatus"] = oas{"oneOf": []oas{oasRef("ConfiguredGPUStatus"), oasObject(oas{"available": oas{"type": "boolean", "const": false}}, "available")}}
	s["GPUChange"] = oasObject(oas{"enabled": boolean, "version": version}, "enabled", "version")

	s["Band"] = oasObject(oas{
		"id":   oas{"type": "string", "description": "Für ein neues Band leer lassen, sonst die vorhandene ID angeben."},
		"name": oas{"type": "string", "minLength": 1, "maxLength": 48}, "node": oas{"type": "string", "pattern": "^(central|client:[a-z0-9][a-z0-9-]{0,62})$"},
		"port":    oas{"type": "string", "description": "USB-Kennung des Empfängers. Für ein aktives Band erforderlich."},
		"profile": oasEnum("tetra", "uplink", "downlink", "eu868", "custom"), "mode": oasEnum("busy", "adaptive"), "enabled": boolean,
		"start_hz": oasInt(150000000, 960000000), "end_hz": oasInt(150000000, 960000000), "step_hz": oasInt(25000, 500000),
		"threshold_dbm": oas{"type": "number", "minimum": -125, "maximum": -10}, "delta_db": oas{"type": "number", "minimum": 3, "maximum": 40},
		"warn_seconds": oasInt(5, 86400), "alarm_seconds": oas{"type": "integer", "minimum": 6, "maximum": 604800, "description": "Muss größer als warn_seconds sein."},
	}, "name", "node", "profile", "mode", "enabled", "start_hz", "end_hz", "step_hz", "threshold_dbm", "delta_db", "warn_seconds", "alarm_seconds")
	s["SpectrumEdit"] = oas{"oneOf": []oas{
		oasObject(oas{"revision": rev, "action": oasEnum("save"), "band": oasRef("Band")}, "revision", "action", "band"),
		oasObject(oas{"revision": rev, "action": oasEnum("reset", "delete"), "band": oasObject(oas{"id": version}, "id")}, "revision", "action", "band"),
	}}
	s["ProviderRules"] = oasObject(oas{
		"warning": route, "alarm": route, "minutes": oasInt(5, 1440), "recovery": route, "outage_only": boolean,
	}, "warning", "alarm", "minutes", "recovery")
	s["ProviderChange"] = oas{"oneOf": []oas{
		oasObject(oas{"revision": rev, "id": version, "enabled": boolean}, "revision", "id", "enabled"),
		oasObject(oas{"revision": rev, "id": version, "rules": oasRef("ProviderRules")}, "revision", "id", "rules"),
		oasObject(oas{"revision": rev, "id": version, "inherit": oas{"type": "boolean", "const": true}}, "revision", "id", "inherit"),
	}}
	legacyPair := oasObject(oas{"revision": rev, "operation": oasEnum("pair"), "name": oas{"type": "string", "pattern": "^[a-z][a-z0-9_-]{0,31}$"}}, "revision", "operation", "name")
	legacyCancel := oasObject(oas{"revision": rev, "operation": oasEnum("cancel")}, "revision", "operation")
	for _, old := range []oas{legacyPair, legacyCancel} {
		old["deprecated"] = true
		old["description"] = "Nur für ältere Alarmempfänger. Aktuelle Apps verwenden nach dem QR-Scan POST /api/v1/app/alarm."
	}
	s["AlarmDeviceChange"] = oas{"oneOf": []oas{
		oasObject(oas{"revision": rev, "operation": oasEnum("enable"), "address": version}, "revision", "operation", "address"),
		oasObject(oas{"revision": rev, "operation": oasEnum("disable")}, "revision", "operation"),
		legacyPair, legacyCancel,
		oasObject(oas{"revision": rev, "operation": oasEnum("test"), "id": version, "critical": boolean}, "revision", "operation", "id", "critical"),
		oasObject(oas{"revision": rev, "operation": oasEnum("revoke"), "id": version}, "revision", "operation", "id"),
	}}
	s["ClientUpdateChange"] = oas{"oneOf": []oas{
		oasObject(oas{"operation": oasEnum("refresh")}, "operation"),
		oasObject(oas{"operation": oasEnum("approve", "cancel"), "name": version, "build": oas{"type": "integer", "format": "int64", "minimum": 1}}, "operation", "name", "build"),
	}}
	s["ServerUpdateChange"] = oas{"oneOf": []oas{
		oasObject(oas{"operation": oasEnum("check")}, "operation"),
		oasObject(oas{"operation": oasEnum("approve"), "version": oas{"type": "string", "maxLength": 80, "pattern": `^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-rc\.[1-9][0-9]*)?$`}}, "operation", "version"),
	}}
	return s
}

func oasServerChange(rev oas) oas {
	name := oas{"type": "string", "pattern": "^[a-z0-9][a-z0-9-]{0,62}$"}
	server := oasObject(oas{"name": name}, "name")
	registration := oasType(reflect.TypeFor[control.Registration]())
	registration["required"] = []string{"name", "platform", "method"}
	fields := registration["properties"].(oas)
	fields["name"] = name
	fields["platform"] = oasEnum("linux", "windows")
	fields["method"] = oasEnum("ssh", "collector")
	fields["ssh_auth"] = oasEnum("", "key", "password")
	fields["detection"] = oasEnum("", "manual", "adaptive")
	fields["sensitivity"] = oasEnum("", "low", "normal", "high")
	alias := oas{"type": "string", "pattern": "^[a-z][a-z0-9_-]{0,31}$"}
	str := oas{"type": "string", "minLength": 1}
	return oas{"oneOf": []oas{
		oasObject(oas{"revision": rev, "operation": oasEnum("create", "update"), "server": registration,
			"password": oas{"type": "string", "format": "password", "writeOnly": true, "description": "Nur für Linux mit SSH-Passwortanmeldung."}},
			"revision", "operation", "server"),
		oasObject(oas{"revision": rev, "operation": oasEnum("rename"), "server": server, "display_name": oas{"type": "string", "maxLength": 64}},
			"revision", "operation", "server", "display_name"),
		oasObject(oas{"revision": rev, "operation": oasEnum("enroll", "remove", "test", "identify"), "server": server},
			"revision", "operation", "server"),
		oasObject(oas{"revision": rev, "operation": oasEnum("pin"), "server": oasObject(oas{"name": name, "fingerprint": str}, "name", "fingerprint")},
			"revision", "operation", "server"),
		oasObject(oas{"revision": rev, "operation": oasEnum("probe_source", "enable_source"), "server": server, "source": str},
			"revision", "operation", "server", "source"),
		oasObject(oas{"revision": rev, "operation": oasEnum("watch_service"), "server": server, "watch_unit": str, "watch_alias": alias},
			"revision", "operation", "server", "watch_unit", "watch_alias"),
		oasObject(oas{"revision": rev, "operation": oasEnum("unwatch_service"), "server": server, "watch_alias": alias},
			"revision", "operation", "server", "watch_alias"),
	}}
}
