// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"feuerwache.local/monitor/internal/identity"
)

//go:embed setupui/index.html setupui/setup.css setupui/setup.js
var setupAssets embed.FS

type setupSource struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Available bool   `json:"available"`
}

func (w setupWizard) sources() []setupSource {
	labels := map[string]string{
		"native": "Systemanmeldungen und Dienste", "docker": "Docker Events",
		"json": "Anwendungen (JSONL)", "kubernetes": "Kubernetes-Audit",
		"keycloak": "Keycloak", "mqtt": "MQTT (Mosquitto)", "fail2ban": "Fail2Ban",
		"ipban": "IPBan", "nginx": "Nginx", "apache": "Apache",
	}
	sources := []setupSource{}
	if w.platform != "linux" && w.platform != "windows" {
		return sources
	}
	var mounted []string
	if w.container() {
		mounted = containerSources()
	}
	for id := range strings.SplitSeq(availableSources(w.platform)+",nginx,apache", ",") {
		sources = append(sources, setupSource{id, labels[id], !w.container() || slices.Contains(mounted, id)})
	}
	return sources
}

func (w setupWizard) serve(ctx context.Context, out io.Writer) error {
	password, err := w.prepare()
	if err != nil {
		return err
	}
	saved := make(chan struct{})
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(w.web))
	s := newServer(addr, w.handler(password, saved))
	if w.container() {
		s.Addr = "0.0.0.0:8788"
		cfg, err := identity.Server(filepath.Join(w.dir, "private", "server"))
		if err != nil {
			return err
		}
		if s.TLSConfig, err = lanTLS(w.ip, cfg); err != nil {
			return err
		}
	}
	ln, err := net.Listen("tcp4", s.Addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	fmt.Fprintln(out, "ArgusWacht · Ersteinrichtung", w.origin()+"/", "· Benutzer admin")
	fmt.Fprintln(out, "Passwortdatei ·", filepath.Join(w.dir, "private", "admin-password.txt"))
	done := make(chan error, 1)
	go func() {
		if s.TLSConfig != nil {
			done <- s.ServeTLS(ln, "", "")
		} else {
			done <- s.Serve(ln)
		}
	}()
	select {
	case err = <-done:
		return err
	case <-ctx.Done():
		err = ctx.Err()
	case <-saved:
	}
	// Drain the confirmation response before handing the port to the console.
	timeout, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if s.Shutdown(timeout) != nil {
		// A browser may have preconnected another socket. Once the role is
		// committed, a slow connection must not prevent the service starting.
		s.Close()
	}
	<-done
	return err
}

func setupReply(rw http.ResponseWriter, status int, body any) {
	rw.Header().Set("Content-Type", "application/json; charset=utf-8")
	rw.WriteHeader(status)
	_ = json.NewEncoder(rw).Encode(body)
}

func (w setupWizard) handler(password string, saved chan struct{}) http.Handler {
	token := rand.Text()
	origin := w.origin()
	var mu sync.Mutex
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		h := rw.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Security-Policy", "default-src 'self'; base-uri 'none'; frame-ancestors 'none'; object-src 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		reject := func(status int, msg string) {
			setupReply(rw, status, map[string]string{"error": msg})
		}
		scheme := "http://"
		if r.TLS != nil {
			scheme = "https://"
		}
		if scheme+r.Host != origin || r.URL.RawQuery != "" ||
			(r.Header.Get("Sec-Fetch-Site") != "" && r.Header.Get("Sec-Fetch-Site") != "same-origin" && r.Header.Get("Sec-Fetch-Site") != "none") {
			reject(403, "Nur die angezeigte Adresse der Einrichtung verwenden")
			return
		}
		user, pw, ok := r.BasicAuth()
		if !ok || user != "admin" || len(password) < 16 || subtle.ConstantTimeCompare([]byte(pw), []byte(password)) != 1 {
			h.Set("WWW-Authenticate", `Basic realm="Monitor", charset="UTF-8"`)
			reject(401, "Zugangsdaten prüfen")
			return
		}
		if r.Method == http.MethodGet {
			if r.URL.Path == "/api/setup" {
				setupReply(rw, 200, map[string]any{
					"platform": w.platform, "ip": w.ip, "container": w.container(),
					"webPort": w.web, "sources": w.sources(), "csrf": token, "role": w.requested,
				})
				return
			}
			mime := map[string]string{"/": "text/html", "/setup.js": "text/javascript", "/setup.css": "text/css"}
			kind, ok := mime[r.URL.Path]
			if !ok {
				http.NotFound(rw, r)
				return
			}
			file := r.URL.Path
			if file == "/" {
				file = "/index.html"
			}
			data, _ := setupAssets.ReadFile("setupui" + file)
			h.Set("Content-Type", kind+"; charset=utf-8")
			_, _ = rw.Write(data)
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/api/setup" {
			reject(405, "Unzulässige Anfrage")
			return
		}
		if len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != origin ||
			len(r.Header.Values("X-Argus-Setup")) != 1 || r.Header.Get("X-Argus-Setup") != token {
			reject(403, "Einrichtung neu öffnen und erneut bestätigen")
			return
		}
		r.Body = http.MaxBytesReader(rw, r.Body, identity.MaxClientZIP+8192)
		c, bundle, err := readSetup(r)
		if err != nil {
			reject(400, err.Error())
			return
		}
		mu.Lock()
		defer mu.Unlock()
		select {
		case <-saved:
			reject(409, "Einrichtung bereits abgeschlossen")
			return
		default:
		}
		if err := w.save(c, bundle); err != nil {
			var fileError *os.PathError
			if errors.As(err, &fileError) {
				reject(500, "Einrichtung konnte nicht gespeichert werden. Zugriffsrechte und Speicherplatz prüfen")
				return
			}
			reject(400, err.Error())
			return
		}
		result := map[string]string{"message": "Client eingerichtet. Den Kontakt und die aktivierten Quellen in der Zentrale prüfen."}
		if c.Role == "server" {
			result["message"] = "Die Zentrale startet. Für die Verwaltung gelten dieselben Zugangsdaten."
			result["url"] = origin + "/"
			if !w.container() {
				result["url"] = "http://127.0.0.1:" + strconv.Itoa(c.Web) + "/"
			}
		}
		setupReply(rw, 200, result)
		close(saved)
	})
}

func readSetup(r *http.Request) (installation, []byte, error) {
	var c installation
	invalid := errors.New("Eingaben und Größe der ZIP-Datei prüfen")
	if err := r.ParseMultipartForm(256 << 10); err != nil {
		return c, nil, invalid
	}
	form := r.MultipartForm
	defer form.RemoveAll()
	for field, values := range form.Value {
		if !slices.Contains([]string{"role", "server", "web", "sources"}, field) || len(values) != 1 || len(values[0]) > 512 {
			return c, nil, invalid
		}
	}
	c.Role, c.Server, c.Sources = r.PostForm.Get("role"), r.PostForm.Get("server"), r.PostForm.Get("sources")
	if value := r.PostForm.Get("web"); value != "" {
		port, err := strconv.Atoi(value)
		if err != nil || port < 1 || port > 65535 {
			return c, nil, invalid
		}
		c.Web = port
	}
	if len(form.File) == 0 {
		return c, nil, nil
	}
	if c.Role != "client" || len(form.File) != 1 || len(form.File["identity"]) != 1 {
		return c, nil, invalid
	}
	zip := form.File["identity"][0]
	if zip.Size > identity.MaxClientZIP {
		return c, nil, invalid
	}
	f, err := zip.Open()
	if err != nil {
		return c, nil, invalid
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return c, nil, invalid
	}
	return c, data, nil
}
