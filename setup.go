// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"feuerwache.local/monitor/internal/identity"
)

const dataFolder = "arguswacht-data"

// Treat inaccessible files as existing. Never initialize over an unreadable site.
func exists(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, os.ErrNotExist)
}

func firstStart(ctx context.Context, args []string, out io.Writer) error {
	f := flag.NewFlagSet("setup", flag.ContinueOnError)
	f.SetOutput(out)
	port := f.Int("web", 8787, "Lokaler Port für die Ersteinrichtung")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || *port < 1 || *port > 65535 {
		return errors.New("Aufruf: monitor setup [-web 8787]")
	}
	base, err := executableDir()
	if err != nil {
		return err
	}
	if exists(filepath.Join(base, "installation.json")) {
		return runInstallation(ctx, base, false, out)
	}
	dir := filepath.Join(base, dataFolder)
	if !exists(dir) {
		if exists(filepath.Join(base, "private")) || exists(filepath.Join(base, "state")) {
			return errors.New("Vorhandene Daten neben dem Programm. Bisherigen Startbefehl verwenden oder in einem neuen Ordner einrichten")
		}
		if err := makeInstallDir(dir); err != nil {
			return fmt.Errorf("Geschützten Datenordner neben dem Programm anlegen: %w", err)
		}
	}
	if err := checkDataDir(dir); err != nil {
		return err
	}
	if !exists(filepath.Join(dir, "installation.json")) {
		w := setupWizard{dir: dir, platform: runtime.GOOS, web: *port}
		if err := w.serve(ctx, out); err != nil {
			return err
		}
	}
	return runInstallation(ctx, dir, false, out)
}

func checkDataDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
		return errors.New("Geschützten Datenordner und Zugriffsrechte prüfen")
	}
	return nil
}

// An existing pre-wizard Docker volume contains a complete server identity
// but no installation.json. Never expose a role change on such an upgrade.
func dockerRole(dir, ip, requested string) (string, error) {
	if requested != "" && requested != "server" && requested != "client" {
		return "", errors.New("ARGUSWACHT_ROLE leer lassen oder server bzw. client angeben")
	}
	if exists(filepath.Join(dir, "installation.json")) {
		c, err := loadInstallation(dir, "linux")
		if err != nil {
			return "", err
		}
		if requested != "" && requested != c.Role {
			return "", errors.New("ARGUSWACHT_ROLE widerspricht der gespeicherten Rolle. Bestehendes Volume prüfen")
		}
		if c.Role == "server" && (c.Server != ip+":9443" || c.Web != 8788) {
			return "", errors.New("Die Docker-Adresse stimmt nicht mit der gespeicherten Zentrale überein")
		}
		if !exists(filepath.Join(dir, "private")) {
			return "", errors.New("Private Identität fehlt. Vollständiges Volume wiederherstellen")
		}
		return c.Role, nil
	}
	private := filepath.Join(dir, "private")
	if exists(filepath.Join(private, "setup-pending")) {
		return "setup", nil
	}
	if exists(private) {
		if requested == "client" || exists(filepath.Join(private, "identity")) || !exists(filepath.Join(private, "server")) {
			return "", errors.New("Bestehendes Volume ohne passende Konfiguration. Kein Rollenwechsel möglich")
		}
		return "server", nil
	}
	if exists(filepath.Join(dir, "state")) {
		return "", errors.New("Zustand ohne Identität. Das vollständige Volume wiederherstellen")
	}
	if requested == "server" {
		return "server", nil
	}
	return "setup", nil
}

// Only the container entrypoint is allowed to expose setup over LAN HTTPS.
type setupWizard struct {
	dir, platform, ip, requested string
	web                          int
}

func (w setupWizard) container() bool { return w.ip != "" }

func (w setupWizard) origin() string {
	if w.container() {
		return "https://" + w.ip + ":8788"
	}
	return "http://127.0.0.1:" + strconv.Itoa(w.web)
}

func (w setupWizard) prepare() (string, error) {
	private := filepath.Join(w.dir, "private")
	if exists(filepath.Join(w.dir, "installation.json")) || exists(filepath.Join(w.dir, "state")) {
		return "", errors.New("Vorhandene Installation prüfen. Neue Einrichtung abgelehnt")
	}
	if !exists(private) {
		tmp, err := os.MkdirTemp(w.dir, ".bootstrap-")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(tmp)
		p := filepath.Join(tmp, "private")
		if w.container() {
			if _, err := initializeContainer(tmp, w.ip); err != nil {
				return "", err
			}
		} else {
			if err := os.Mkdir(p, 0700); err != nil {
				return "", err
			}
			if err := os.WriteFile(filepath.Join(p, "admin-password.txt"), []byte(rand.Text()+"\n"), 0600); err != nil {
				return "", err
			}
		}
		if err := os.WriteFile(filepath.Join(p, "setup-pending"), []byte("setup\n"), 0600); err != nil {
			return "", err
		}
		if err := os.Rename(p, private); err != nil {
			return "", err
		}
	}
	if err := checkDataDir(private); err != nil {
		return "", err
	}
	if !exists(filepath.Join(private, "setup-pending")) || exists(filepath.Join(private, ".applying")) ||
		exists(filepath.Join(private, "identity")) || (!w.container() && exists(filepath.Join(private, "server"))) {
		return "", errors.New("Einrichtung unvollständig. Datenordner vor einem erneuten Start prüfen")
	}
	if w.container() {
		return initializeContainer(w.dir, w.ip)
	}
	data, err := privateFile(filepath.Join(private, "admin-password.txt"), 1024)
	password := strings.TrimSpace(string(data))
	if err != nil || len(password) < 16 {
		return "", errors.New("Zugang für die Ersteinrichtung prüfen")
	}
	return password, nil
}

func (w setupWizard) validate(c *installation, bundle []byte) error {
	if w.requested != "" && w.requested != c.Role {
		return errors.New("Rolle und ARGUSWACHT_ROLE stimmen nicht überein")
	}
	if w.container() && c.Role == "server" {
		if c.Server != w.ip || c.Web != 0 {
			return errors.New("Für Docker die feste Hostadresse verwenden")
		}
		c.Web = 8788
	}
	if err := c.validate(w.platform); err != nil {
		return err
	}
	if c.Role == "client" {
		if len(bundle) == 0 || len(bundle) > identity.MaxClientZIP {
			return errors.New("Persönliches Client-ZIP der Zentrale auswählen")
		}
		if w.container() {
			allowed := containerSources()
			for id := range strings.SplitSeq(c.Sources, ",") {
				if !slices.Contains(allowed, id) {
					return errors.New("Nur lesbare, schreibgeschützt eingebundene Protokolle auswählen")
				}
			}
		}
		return nil
	}
	if len(bundle) > 0 {
		return errors.New("Die Zentrale benötigt kein Client-ZIP")
	}
	if !w.container() {
		ln, err := net.Listen("tcp", c.Server)
		if err != nil {
			return errors.New("Eigene erreichbare Adresse und freien Client-Port der Zentrale prüfen")
		}
		defer ln.Close()
		if !ln.Addr().(*net.TCPAddr).IP.IsGlobalUnicast() {
			return errors.New("Eine eigene Netzwerkadresse der Zentrale verwenden")
		}
		if c.Web != w.web {
			admin, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(c.Web))
			if err != nil {
				return errors.New("Verwaltungsport ist bereits belegt")
			}
			admin.Close()
		}
	}
	return nil
}

// Keep the upload in memory. Publish only validated credentials and make
// installation.json the final commit point before starting the selected role.
func (w setupWizard) save(c installation, bundle []byte) error {
	if err := w.validate(&c, bundle); err != nil {
		return err
	}
	private := filepath.Join(w.dir, "private")
	lock := filepath.Join(private, ".applying")
	if err := os.Mkdir(lock, 0700); err != nil {
		return errors.New("Einrichtung läuft bereits oder Ordner ist schreibgeschützt")
	}
	defer os.RemoveAll(lock)
	final := filepath.Join(w.dir, "installation.json")
	if exists(final) || !exists(filepath.Join(private, "setup-pending")) {
		return errors.New("Rolle ist bereits eingerichtet")
	}
	tmp := filepath.Join(lock, "installation.json")
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(tmp, append(data, '\n'), 0600); err != nil {
		return err
	}
	var installed string
	if c.Role == "client" {
		installed = filepath.Join(private, "identity")
		if _, err := identity.ImportClientData(bundle, installed); err != nil {
			return err
		}
	} else if !w.container() {
		host, _, _ := net.SplitHostPort(c.Server)
		stage := filepath.Join(lock, "keys")
		if err := identity.Provision(stage, host, nil); err != nil {
			return err
		}
		installed = filepath.Join(private, "server")
		if exists(installed) {
			return errors.New("Serveridentität existiert bereits")
		}
		if err := os.Rename(filepath.Join(stage, "server"), installed); err != nil {
			return err
		}
	}
	if err := os.Rename(tmp, final); err != nil {
		if installed != "" {
			os.RemoveAll(installed)
		}
		return err
	}
	if c.Role == "client" {
		// The ephemeral setup login and TLS key have no role on a collector.
		os.Remove(filepath.Join(private, "admin-password.txt"))
		if w.container() {
			for _, name := range []string{"key.pem", "cert.pem", "ca.pem"} {
				os.Remove(filepath.Join(private, "server", name))
			}
			os.Remove(filepath.Join(private, "server"))
		}
	}
	os.Remove(filepath.Join(private, "setup-pending"))
	return nil
}
