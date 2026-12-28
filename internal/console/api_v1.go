// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"feuerwache.local/monitor/internal/console/apidoc"
	"feuerwache.local/monitor/internal/users"
)

const apiPrefix = "/api/v1/"
const tokenPrefix = "aw1_"

var v1Document = openAPIDocument()

// OpenAPI returns only the static contract. Runtime settings and credentials
// must never become part of a downloadable or exportable document.
func OpenAPI() ([]byte, error) { return json.MarshalIndent(v1Document, "", "  ") }

func localAPIRequest(r *http.Request) bool {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := peer.Addr().Unmap()
	return ip.IsLoopback() || (ip.IsPrivate() && (r.TLS != nil || localHost(r.Host)))
}

func servePortal(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		reject(w, 405, "GET erforderlich")
		return
	}
	switch r.URL.Path {
	case "/apidoc":
		http.Redirect(w, r, "/apidoc/", http.StatusTemporaryRedirect)
	case "/apidoc/":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(apidoc.HTML)
	case "/apidoc/portal.js":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Write(apidoc.JS)
	case "/apidoc/portal.css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Write(apidoc.CSS)
	case "/apidoc/openapi.json", "/api/v1/openapi.json":
		w.Header().Set("Content-Disposition", `attachment; filename="openapi.json"`)
		reply(w, 200, v1Document)
	default:
		reject(w, 404, "Unbekannter Pfad")
	}
}

func apiError(w http.ResponseWriter, err error) {
	if errors.Is(err, users.ErrStorage) {
		reject(w, 503, users.ErrStorage.Error())
		return
	}
	reject(w, 401, "Anmeldung erforderlich oder Zugang abgelaufen")
}

// Map canonical allowlisted routes only. The existing handlers and their
// role-specific projections remain authoritative for both API versions.
func (a *accessControl) versioned(w http.ResponseWriter, r *http.Request, app *AppAccess) (users.User, bool) {
	var none users.User
	path := r.URL.Path
	if !localAPIRequest(r) || r.URL.RawPath != "" || r.URL.EscapedPath() != path {
		reject(w, 403, "Nur über die lokale Zentrale erreichbar")
		return none, false
	}
	if path == "/apidoc" || strings.HasPrefix(path, "/apidoc/") || path == apiPrefix+"openapi.json" {
		servePortal(w, r)
		return none, false
	}
	if !sameOrigin(r) || r.Method != "GET" && !consoleRequest(r) {
		reject(w, 403, "Herkunft oder X-Monitor prüfen")
		return none, false
	}
	name := strings.TrimPrefix(path, apiPrefix)
	contractPath := path
	id, individual := strings.CutPrefix(name, "tokens/")
	if individual && len(id) == 26 && !strings.Contains(id, "/") {
		contractPath = apiPrefix + "tokens/{id}"
	}
	methods, exists := v1Document["paths"].(oas)[contractPath].(oas)
	if !exists || contractPath == apiPrefix+"tokens/{id}" && (len(id) != 26 || strings.Contains(id, "/")) {
		reject(w, 404, "Unbekannter API-Pfad")
		return none, false
	}
	method := strings.ToLower(r.Method)
	op, ok := methods[method].(oas)
	if !ok || strings.ToUpper(method) != r.Method {
		reject(w, 405, "Methode nicht erlaubt")
		return none, false
	}
	auth := r.Header.Values("Authorization")
	if len(auth) > 1 || len(auth) > 0 && len(r.Header.Values("Cookie")) > 0 {
		reject(w, 403, "Nur eine Anmeldemethode verwenden")
		return none, false
	}
	if name == "app/logout" || name == "app/alarm" {
		if !app.appHTTPS(r) {
			apiError(w, users.ErrCredentials)
			return none, false
		}
		app.Serve(w, r, none)
		return none, false
	}
	if name == "app/claim" {
		app.Serve(w, r, none)
		return none, false
	}
	if name == "tokens" || individual || strings.HasPrefix(name, "app/") {
		cookie, err := r.Cookie(sessionCookie(r).Name)
		if err != nil || len(auth) > 0 {
			reject(w, 401, "Persönliche Websitzung erforderlich")
			return none, false
		}
		actor, err := a.session(cookie.Value)
		if err != nil {
			apiError(w, err)
			return none, false
		}
		if name == "tokens" || individual {
			a.tokens(w, r, actor, id)
		} else {
			app.Serve(w, r, actor)
		}
		return none, false
	}
	bearer, hasBearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	r.URL.Path = "/api/" + name
	if strings.HasPrefix(name, "downloads/") {
		r.URL.Path = "/" + name
	}
	if !hasBearer {
		return a.authorize(w, r)
	}
	if name == "login" || name == "logout" || name == "claim-owner" {
		reject(w, 403, "Dieser Pfad akzeptiert keine Bearer-Zugänge")
		return none, false
	}
	var actor users.User
	var err error
	if raw, token := strings.CutPrefix(bearer, tokenPrefix); token {
		peer, _ := netip.ParseAddrPort(r.RemoteAddr)
		if !validAppSecret(raw) || (r.TLS == nil && !peer.Addr().Unmap().IsLoopback()) {
			apiError(w, users.ErrCredentials)
			return none, false
		}
		var scope string
		actor, scope, err = a.store.TokenSession(sha256.Sum256([]byte(bearer)), time.Now())
		if err == nil {
			scopes, _ := op["x-token-scopes"].([]string)
			if !slices.Contains(scopes, scope) || scope == users.WriteToken && actor.Role == users.Viewer {
				reject(w, 403, "Für dieses API-Token nicht freigegeben")
				return none, false
			}
			if scope == users.ReadToken {
				actor.Role = users.Viewer
			}
		}
	} else {
		actor, err = app.Authenticate(r)
	}
	if err != nil {
		apiError(w, err)
		return none, false
	}
	return a.authorizeActor(w, r, actor)
}

func tokenMetadata(item users.AppDevice) map[string]any {
	var until *time.Time
	if !item.Unlimited {
		until = &item.ExpiresAt
	}
	return map[string]any{"id": item.ID, "name": item.Name, "scope": item.Scope, "created_at": item.CreatedAt, "expires_at": until}
}

func (a *accessControl) tokens(w http.ResponseWriter, r *http.Request, actor users.User, id string) {
	if r.URL.RawQuery != "" {
		reject(w, 400, "Keine Abfrageparameter zulässig")
		return
	}
	switch r.Method {
	case "GET":
		tokens, err := a.store.Tokens(actor, time.Now())
		if err != nil {
			apiError(w, err)
			return
		}
		out := make([]map[string]any, 0, len(tokens))
		for _, item := range tokens {
			out = append(out, tokenMetadata(item))
		}
		reply(w, 200, map[string]any{"tokens": out})
	case "POST":
		type issue struct {
			Name  string `json:"name"`
			Scope string `json:"scope"`
			Days  *int   `json:"days"`
		}
		body := appBody[issue](w, r)
		if body == nil {
			return
		}
		days := 30
		if body.Days != nil {
			days = *body.Days
		}
		if body.Scope == "" {
			body.Scope = users.ReadToken
		}
		if !users.ValidDeviceName(body.Name) || days < 0 || days > 365 || (body.Scope != users.ReadToken && body.Scope != users.WriteToken) {
			reject(w, 422, "Name mit 1–64 Zeichen, read oder write und 0–365 Tage angeben (0 für unbegrenzt)")
			return
		}
		token := tokenPrefix + appSecret()
		item, err := a.store.RegisterToken(actor, body.Name, sha256.Sum256([]byte(token)), time.Now(), body.Scope, days)
		switch err {
		case nil:
			a.log.Info("API-Token erstellt", "account", actor.Username, "scope", body.Scope, "days", days)
			reply(w, 201, map[string]any{"token": token, "access": tokenMetadata(item)})
		case users.ErrAppLimit:
			reject(w, 409, "Zugangslimit erreicht. Einen alten Zugang widerrufen")
		case users.ErrForbidden:
			reject(w, 403, "Schreibzugriff erfordert Owner oder Administrator")
		default:
			apiError(w, err)
		}
	case "DELETE":
		if r.ContentLength != 0 {
			reject(w, 400, "DELETE ohne Anfrageinhalt senden")
			return
		}
		err := a.store.RevokeToken(actor, id)
		if err == users.ErrForbidden {
			reject(w, 404, "Token nicht gefunden")
			return
		}
		if err != nil {
			apiError(w, err)
			return
		}
		a.log.Info("API-Token widerrufen", "account", actor.Username)
		w.WriteHeader(http.StatusNoContent)
	}
}
