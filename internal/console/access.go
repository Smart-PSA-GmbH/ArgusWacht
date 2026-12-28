// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"crypto/rand"
	_ "embed"
	"errors"
	"html/template"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"feuerwache.local/monitor/internal/policy"
	"feuerwache.local/monitor/internal/users"
)

//go:embed login.html
var loginHTML string

var loginPage = template.Must(template.New("login").Parse(loginHTML))

//go:embed login.css
var loginStyle string

//go:embed login.js
var loginScript string

type session struct {
	user  users.User
	until time.Time
}

type attempts struct {
	count int
	until time.Time
}

type accessControl struct {
	store    *users.Store
	retire   func() error
	log      *slog.Logger
	mu       sync.Mutex
	sessions map[string]session
	attempts map[string]*attempts
}

func newAccess(store *users.Store, retire func() error, log *slog.Logger) *accessControl {
	if store == nil {
		return nil
	}
	return &accessControl{store: store, retire: retire, log: log, sessions: make(map[string]session), attempts: make(map[string]*attempts)}
}

// Reserve a slot before starting an expensive password check. Count failed
// and in-flight attempts per peer, never trust forwarded addresses.
func (a *accessControl) allow(w http.ResponseWriter, r *http.Request) *attempts {
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		peer = r.RemoteAddr
	}
	now := time.Now()
	a.mu.Lock()
	for key, entry := range a.attempts {
		if now.After(entry.until) {
			delete(a.attempts, key)
		}
	}
	entry := a.attempts[peer]
	if entry == nil && len(a.attempts) < 1024 {
		entry = &attempts{until: now.Add(time.Minute)}
		a.attempts[peer] = entry
	}
	if entry == nil || entry.count >= 8 {
		a.mu.Unlock()
		w.Header().Set("Retry-After", "60")
		reject(w, 429, "Zu viele Versuche. Bitte in einer Minute erneut anmelden.")
		return nil
	}
	entry.count++
	a.mu.Unlock()
	return entry
}

func (a *accessControl) success(entry *attempts) {
	a.mu.Lock()
	defer a.mu.Unlock()
	entry.count--
}

func sessionCookie(r *http.Request) *http.Cookie {
	_, port, _ := net.SplitHostPort(r.Host)
	name := "arguswacht_" + port
	if r.TLS != nil {
		name = "__Host-" + name
	}
	return &http.Cookie{Name: name, Path: "/", HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode}
}

func (a *accessControl) setSession(w http.ResponseWriter, r *http.Request, user users.User) {
	cookie := sessionCookie(r)
	cookie.MaxAge = -1
	now := time.Now()
	a.mu.Lock()
	if old, err := r.Cookie(cookie.Name); err == nil {
		delete(a.sessions, old.Value)
	}
	for id, s := range a.sessions {
		if !now.Before(s.until) || user.Username == s.user.Username && user.Version != s.user.Version {
			delete(a.sessions, id)
		}
	}
	if user.Username != "" {
		if len(a.sessions) >= 1024 {
			a.mu.Unlock()
			reject(w, 503, "Zu viele aktive Sitzungen")
			return
		}
		cookie.Value, cookie.MaxAge = rand.Text(), 0
		a.sessions[cookie.Value] = session{user, now.Add(12 * time.Hour)}
	}
	a.mu.Unlock()
	http.SetCookie(w, cookie)
	reply(w, 200, map[string]bool{"reauthenticate": user.Username == ""})
}

func (a *accessControl) session(id string) (users.User, error) {
	a.mu.Lock()
	s, found := a.sessions[id]
	a.mu.Unlock()
	if !found || !time.Now().Before(s.until) {
		return users.User{}, users.ErrCredentials
	}
	// Read through to SQLite on every request. A CLI reset in another
	// process changes Version even if the new password happens to match.
	current, err := a.store.Lookup(s.user.Username)
	if err != nil {
		return users.User{}, err
	}
	if current.Disabled || current != s.user {
		a.mu.Lock()
		delete(a.sessions, id)
		a.mu.Unlock()
		return users.User{}, users.ErrCredentials
	}
	return current, nil
}

func decodeAccountRequest(w http.ResponseWriter, r *http.Request, dst any) bool {
	if r.Method != http.MethodPost {
		reject(w, 405, "POST erforderlich")
		return false
	}
	if !consoleRequest(r) || r.URL.RawQuery != "" {
		reject(w, 403, "Anfrage nicht zugelassen")
		return false
	}
	data, ok := jsonBody(w, r, 16<<10)
	if !ok {
		return false
	}
	defer clear(data)
	if policy.DecodeJSON(data, dst) != nil {
		reject(w, 400, "Ungültige Kontodaten")
		return false
	}
	return true
}

func (a *accessControl) authenticate(w http.ResponseWriter, r *http.Request, name, password string) (users.User, bool) {
	entry := a.allow(w, r)
	if entry == nil {
		return users.User{}, false
	}
	u, err := a.store.Authenticate(name, password)
	if errors.Is(err, users.ErrStorage) {
		reject(w, 503, users.ErrStorage.Error())
		return users.User{}, false
	}
	if err != nil {
		reject(w, 401, users.ErrCredentials.Error())
		return users.User{}, false
	}
	a.success(entry)
	return u, true
}

func (a *accessControl) retireInitialSecret() {
	if a.retire != nil && a.retire() != nil {
		a.log.Warn("Ungültige Datei private/admin-password.txt manuell entfernen")
	}
}

func (a *accessControl) claimOwner(w http.ResponseWriter, r *http.Request) {
	var claim struct {
		Code         string `json:"code"`
		Password     string `json:"password"`
		Confirmation string `json:"confirmation"`
	}
	if !decodeAccountRequest(w, r, &claim) {
		return
	}
	if claim.Password != claim.Confirmation {
		reject(w, 422, "Die Passwörter stimmen nicht überein.")
		return
	}
	entry := a.allow(w, r)
	if entry == nil {
		return
	}
	user, err := a.store.ClaimOwner(claim.Code, claim.Password)
	if err != nil {
		switch {
		case errors.Is(err, users.ErrCredentials):
			reject(w, 401, "Der Einrichtungscode ist ungültig.")
		case errors.Is(err, users.ErrForbidden):
			reject(w, 409, "Das Owner-Konto ist bereits eingerichtet. Bitte melde dich an.")
		case errors.Is(err, users.ErrStorage):
			reject(w, 503, users.ErrStorage.Error())
		default:
			reject(w, 422, err.Error())
		}
		return
	}
	a.success(entry)
	a.retireInitialSecret()
	a.log.Info("Benutzerverwaltung", "operation", "claim-owner", "account", user.Username)
	a.setSession(w, r, user)
}

func viewerMayRead(r *http.Request) bool {
	if r.Method == http.MethodGet {
		switch r.URL.Path {
		case "/", "/app.css", "/app.js", "/api/state", "/api/spectrum", "/api/providers", "/api/learning", "/api/incidents":
			return true
		}
	}
	return false
}

// Only the login assets and session endpoints are available before auth.
// Basic remains available to non-browser monitoring clients. In particular,
// a browser must not reuse cached Basic credentials from the setup wizard.
func (a *accessControl) authorize(w http.ResponseWriter, r *http.Request) (users.User, bool) {
	var actor users.User
	switch r.URL.Path {
	case "/login.js", "/login.css":
		if r.Method != http.MethodGet {
			reject(w, 405, "GET erforderlich")
		} else if r.URL.Path == "/login.js" {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			io.WriteString(w, loginScript)
		} else {
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
			io.WriteString(w, loginStyle)
		}
		return actor, false
	case "/api/claim-owner":
		a.claimOwner(w, r)
		return actor, false
	case "/api/login":
		var login struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if decodeAccountRequest(w, r, &login) {
			if user, ok := a.authenticate(w, r, login.Username, login.Password); ok {
				a.setSession(w, r, user)
			}
		}
		return actor, false
	case "/api/logout":
		if decodeAccountRequest(w, r, &struct{}{}) {
			a.setSession(w, r, actor)
		}
		return actor, false
	}
	html := r.URL.Path == "/" && r.Method == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/html")
	browser := html || r.Header.Get("Sec-Fetch-Mode") != ""
	if cookie, err := r.Cookie(sessionCookie(r).Name); err == nil {
		actor, err = a.session(cookie.Value)
		if errors.Is(err, users.ErrStorage) {
			reject(w, 503, users.ErrStorage.Error())
			return users.User{}, false
		}
	} else if name, password, ok := r.BasicAuth(); ok && !browser {
		actor, ok = a.authenticate(w, r, name, password)
		if !ok {
			return users.User{}, false
		}
	}
	if actor.Username == "" {
		if html {
			owner, err := a.store.PendingOwner()
			if err != nil {
				reject(w, 503, users.ErrStorage.Error())
				return actor, false
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_ = loginPage.Execute(w, owner)
		} else {
			if !browser && r.Header.Get("X-Monitor") == "" {
				w.Header().Set("WWW-Authenticate", `Basic realm="Monitor", charset="UTF-8"`)
			}
			reject(w, 401, "Anmeldung erforderlich")
		}
		return actor, false
	}
	return a.authorizeActor(w, r, actor)
}

func (a *accessControl) authorizeActor(w http.ResponseWriter, r *http.Request, actor users.User) (users.User, bool) {
	if r.URL.Path == "/api/users" {
		a.accounts(w, r, actor)
		return actor, false
	}
	if actor.Role != users.Owner && actor.Role != users.Admin && !(actor.Role == users.Viewer && viewerMayRead(r)) {
		reject(w, 403, "Keine Berechtigung für diese Aktion")
		return actor, false
	}
	return actor, true
}

func (a *accessControl) accounts(w http.ResponseWriter, r *http.Request, actor users.User) {
	if r.Method != http.MethodGet {
		var c users.Change
		if !decodeAccountRequest(w, r, &c) {
			return
		}
		var attempt *attempts
		if c.Operation == "password" {
			attempt = a.allow(w, r)
			if attempt == nil {
				return
			}
		}
		err := a.store.Apply(actor, c)
		if attempt != nil && !errors.Is(err, users.ErrCredentials) {
			a.success(attempt)
		}
		if err != nil {
			switch {
			case errors.Is(err, users.ErrForbidden):
				reject(w, 403, users.ErrForbidden.Error())
			case errors.Is(err, users.ErrCredentials):
				reject(w, 403, "Das aktuelle Passwort ist falsch")
			case errors.Is(err, users.ErrStorage):
				reject(w, 503, users.ErrStorage.Error())
			default:
				reject(w, 422, err.Error())
			}
			return
		}
		a.mu.Lock()
		for id, s := range a.sessions {
			if strings.EqualFold(s.user.Username, c.Username) {
				delete(a.sessions, id)
			}
		}
		a.mu.Unlock()
		a.log.Info("Benutzerverwaltung", "operation", c.Operation, "account", actor.Username+" → "+c.Username)
		if c.Operation == "password" {
			if actor.Role == users.Owner {
				a.retireInitialSecret()
			}
			a.setSession(w, r, users.User{})
			return
		}
	}
	list := []users.User{actor}
	if actor.Role == users.Owner {
		var err error
		list, err = a.store.List()
		if err != nil {
			reject(w, 503, users.ErrStorage.Error())
			return
		}
	}
	reply(w, 200, map[string]any{"user": actor, "users": list})
}
