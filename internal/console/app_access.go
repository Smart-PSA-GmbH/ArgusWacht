// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"feuerwache.local/monitor/internal/lanalarm"
	"feuerwache.local/monitor/internal/users"
	"github.com/skip2/go-qrcode"
)

type appInvite struct {
	user    users.User
	expires time.Time
}

type appAlarmHub interface {
	InviteApp(id string) (*lanalarm.AppTicket, string)
	UnlinkApp(id string)
}

// One instance is shared by the console and the dedicated HTTPS listener.
// Unredeemed invitations never leave memory and expire on restart.
type AppAccess struct {
	store   *users.Store
	alarms  appAlarmHub
	host    string
	pin     string
	now     func() time.Time
	mu      sync.Mutex
	invites map[[sha256.Size]byte]appInvite
}

// BindAlarms connects the two listeners before serving console requests.
func (a *AppAccess) BindAlarms(h *lanalarm.Hub) {
	if a == nil || h == nil {
		return
	}
	a.alarms = h
	h.BindApps(func(id string) (bool, error) {
		return a.store.AlarmDeviceActive(id, a.now())
	})
}

func NewAppAccess(store *users.Store, host string, certDER []byte) *AppAccess {
	u, err := url.Parse("https://" + host)
	if store == nil || len(certDER) == 0 || err != nil || u.Host != host || u.Hostname() == "" || u.User != nil || strings.HasSuffix(host, ":") {
		return nil
	}
	pin := sha256.Sum256(certDER)
	return &AppAccess{store: store, host: host, pin: hex.EncodeToString(pin[:]), now: time.Now, invites: make(map[[sha256.Size]byte]appInvite)}
}

func appSecret() string {
	var secret [32]byte
	rand.Read(secret[:])
	return base64.RawURLEncoding.EncodeToString(secret[:])
}

func validAppSecret(s string) bool {
	if len(s) != 43 {
		return false
	}
	var raw [32]byte
	n, err := base64.RawURLEncoding.Strict().Decode(raw[:], []byte(s))
	return err == nil && n == len(raw)
}

func (a *AppAccess) appHTTPS(r *http.Request) bool {
	return a != nil && r.TLS != nil && r.Host == a.host
}

func (a *AppAccess) session(r *http.Request) (users.User, string, error) {
	header := r.Header.Values("Authorization")
	if !a.appHTTPS(r) || len(r.Header.Values("Cookie")) != 0 || len(header) != 1 {
		return users.User{}, "", users.ErrCredentials
	}
	token, ok := strings.CutPrefix(header[0], "Bearer ")
	if !ok || !validAppSecret(token) {
		return users.User{}, "", users.ErrCredentials
	}
	return a.store.AppSession(sha256.Sum256([]byte(token)), a.now())
}

func (a *AppAccess) Authenticate(r *http.Request) (users.User, error) {
	user, _, err := a.session(r)
	return user, err
}

func (a *AppAccess) issue(actor users.User) (string, time.Time, error) {
	current, err := a.store.Lookup(actor.Username)
	if err != nil {
		return "", time.Time{}, err
	}
	if current.Disabled || actor != current {
		return "", time.Time{}, users.ErrCredentials
	}
	pending, err := a.store.PendingOwner()
	if err != nil {
		return "", time.Time{}, err
	}
	if pending != "" {
		return "", time.Time{}, users.ErrCredentials
	}
	code := appSecret()
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now().UTC()
	for hash, invite := range a.invites {
		if !now.Before(invite.expires) || invite.user.Username == actor.Username {
			delete(a.invites, hash)
		}
	}
	expires := now.Add(2 * time.Minute).Truncate(time.Second)
	a.invites[sha256.Sum256([]byte(code))] = appInvite{actor, expires}
	return code, expires, nil
}

func (a *AppAccess) take(code string) (users.User, error) {
	if !validAppSecret(code) {
		return users.User{}, users.ErrCredentials
	}
	hash := sha256.Sum256([]byte(code))
	a.mu.Lock()
	defer a.mu.Unlock()
	invite, ok := a.invites[hash]
	delete(a.invites, hash)
	if !ok || !a.now().Before(invite.expires) {
		return users.User{}, users.ErrCredentials
	}
	return invite.user, nil
}

func appError(w http.ResponseWriter, err error) {
	switch err {
	case users.ErrStorage:
		reject(w, 503, users.ErrStorage.Error())
	case users.ErrAppLimit:
		reject(w, 409, users.ErrAppLimit.Error())
	case users.ErrForbidden:
		reject(w, 403, "Kein Zugriff auf dieses Gerät")
	default:
		reject(w, 401, "App-Anmeldung ungültig oder abgelaufen")
	}
}

// A pointer target distinguishes a JSON object from null.
func appBody[T any](w http.ResponseWriter, r *http.Request) *T {
	var body *T
	if !decodeAccountRequest(w, r, &body) {
		return nil
	}
	if body == nil {
		reject(w, 400, "JSON-Objekt erwartet")
	}
	return body
}

func (a *AppAccess) qrPayload(code string) []byte {
	raw, _ := json.Marshal(map[string]any{"v": 2, "url": "https://" + a.host, "pin": a.pin, "code": code})
	return raw
}

func (a *AppAccess) invite(w http.ResponseWriter, r *http.Request, actor users.User) {
	cookie, err := r.Cookie(sessionCookie(r).Name)
	if err != nil || cookie.Value == "" || len(r.Header.Values("Authorization")) != 0 {
		reject(w, 403, "Für den QR-Code in der Webverwaltung anmelden")
		return
	}
	if appBody[struct{}](w, r) == nil {
		return
	}
	code, expires, err := a.issue(actor)
	if err != nil {
		appError(w, err)
		return
	}
	png, err := qrcode.Encode(string(a.qrPayload(code)), qrcode.Medium, 480)
	if err != nil {
		reject(w, 503, "QR-Code konnte nicht erstellt werden")
		return
	}
	reply(w, 200, map[string]any{
		"qr":         "data:image/png;base64," + base64.StdEncoding.EncodeToString(png),
		"expires_at": expires, "url": "https://" + a.host, "pin": a.pin,
	})
}

func (a *AppAccess) claim(w http.ResponseWriter, r *http.Request) {
	if !a.appHTTPS(r) || len(r.Header.Values("Authorization")) != 0 || len(r.Header.Values("Cookie")) != 0 {
		reject(w, 403, "App-Anmeldung nur über den HTTPS-Zugang")
		return
	}
	type claim struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}
	body := appBody[claim](w, r)
	if body == nil {
		return
	}
	if !users.ValidDeviceName(body.Name) {
		reject(w, 422, "Gerätenamen mit 1 bis 64 druckbaren Zeichen wählen")
		return
	}
	actor, err := a.take(body.Code)
	if err != nil {
		appError(w, err)
		return
	}
	token := appSecret()
	device, err := a.store.RegisterApp(actor, body.Name, sha256.Sum256([]byte(token)), a.now())
	if err != nil {
		appError(w, err)
		return
	}
	reply(w, 200, map[string]any{"token": token, "device_id": device.ID, "expires_at": device.ExpiresAt,
		"user": map[string]string{"username": actor.Username, "role": actor.Role}})
}

func (a *AppAccess) alarm(w http.ResponseWriter, actor users.User, id string) {
	status := "unavailable"
	var ticket *lanalarm.AppTicket
	if actor.Role != users.Admin && actor.Role != users.Owner {
		status = "forbidden"
	} else if a.alarms != nil {
		ticket, status = a.alarms.InviteApp(id)
	}
	result := map[string]any{"device_id": id, "status": status}
	if ticket != nil {
		result["alarm"] = ticket
	}
	reply(w, 200, result)
}

func (a *AppAccess) revoke(w http.ResponseWriter, actor users.User, id string) {
	if err := a.store.RevokeApp(actor, id); err != nil {
		appError(w, err)
		return
	}
	if a.alarms != nil {
		a.alarms.UnlinkApp(id)
	}
	reply(w, 200, map[string]bool{"ok": true})
}

// Browser routes receive their authenticated user from the console wrapper.
// Alarm setup and logout derive both identity and device from the app bearer.
func (a *AppAccess) Serve(w http.ResponseWriter, r *http.Request, actor users.User) {
	w.Header().Set("Cache-Control", "no-store")
	if a == nil {
		reject(w, 503, "App-Anmeldung nicht eingerichtet")
		return
	}
	if (!a.appHTTPS(r) && !(localHost(r.Host) && len(r.Header.Values("Authorization")) == 0)) ||
		r.URL.RawQuery != "" || r.URL.RawPath != "" || !sameOrigin(r) {
		reject(w, 403, "Anfrage nicht zugelassen")
		return
	}
	switch r.URL.Path {
	case "/api/v1/app/invite":
		a.invite(w, r, actor)
	case "/api/v1/app/claim":
		a.claim(w, r)
	case "/api/v1/app/devices":
		if r.Method != http.MethodGet {
			reject(w, 405, "GET erforderlich")
			return
		}
		devices, err := a.store.AppDevices(actor, a.now())
		if err != nil {
			appError(w, err)
			return
		}
		reply(w, 200, map[string]any{"devices": devices})
	case "/api/v1/app/revoke":
		type revoke struct {
			ID string `json:"id"`
		}
		body := appBody[revoke](w, r)
		if body == nil {
			return
		}
		if body.ID == "" {
			reject(w, 400, "Gerät auswählen")
			return
		}
		a.revoke(w, actor, body.ID)
	case "/api/v1/app/logout", "/api/v1/app/alarm":
		current, id, err := a.session(r)
		if err != nil {
			appError(w, err)
			return
		}
		if appBody[struct{}](w, r) == nil {
			return
		}
		if r.URL.Path == "/api/v1/app/alarm" {
			a.alarm(w, current, id)
		} else {
			a.revoke(w, current, id)
		}
	default:
		reject(w, 404, "Unbekannter App-Aufruf")
	}
}
