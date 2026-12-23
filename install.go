// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"feuerwache.local/monitor/internal/identity"
	"feuerwache.local/monitor/internal/pairing"
)

// The client has no admin credentials, delivery settings or local policy.
type installation struct {
	Role    string `json:"role"`
	Server  string `json:"server"`
	Web     int    `json:"web,omitempty"`
	Sources string `json:"sources,omitempty"`
}

func serverEndpoint(value string) (string, error) {
	invalid := errors.New("Serveradresse als DNS-Name oder IP angeben, optional mit Port, z. B. 10.40.0.10:9443")
	host, port := value, "9443"
	if _, err := netip.ParseAddr(value); err != nil && strings.Contains(value, ":") {
		host, port, err = net.SplitHostPort(value)
		if err != nil || strings.HasPrefix(value, "[") && !strings.Contains(host, ":") {
			return "", invalid
		}
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 || len(port) > 5 {
		return "", invalid
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.Zone() != "" || ip.Is4In6() || !ip.IsGlobalUnicast() {
			return "", errors.New("Eine über das Netz erreichbare Server-IP angeben")
		}
		host = ip.String()
	} else if !identity.ValidDNSName(host) || strings.Trim(host, "0123456789.") == "" || strings.EqualFold(host, "localhost") {
		return "", invalid
	}
	return net.JoinHostPort(host, strconv.Itoa(int(n))), nil
}

// Only suggest an address that is suitable for remote clients and matches
// the TLS certificate. A manually configured listener may be loopback-only.
func clientAddress(listen string, cfg *tls.Config) string {
	addr, err := serverEndpoint(listen)
	if err != nil || len(cfg.Certificates) == 0 || len(cfg.Certificates[0].Certificate) == 0 {
		return ""
	}
	host, _, _ := net.SplitHostPort(addr)
	leaf, err := x509.ParseCertificate(cfg.Certificates[0].Certificate[0])
	if err != nil || leaf.VerifyHostname(host) != nil {
		return ""
	}
	return addr
}

func (c *installation) validate(platform string) error {
	addr, err := serverEndpoint(c.Server)
	if err != nil {
		return err
	}
	c.Server = addr
	switch c.Role {
	case "server":
		if c.Sources != "" || c.Web < 1 || c.Web > 65535 {
			return errors.New("Server benötigt einen Webport von 1 bis 65535 und keine lokalen Client-Quellen")
		}
		_, port, _ := net.SplitHostPort(addr)
		if port == strconv.Itoa(c.Web) {
			return errors.New("Für Verwaltung und Client-Verbindungen verschiedene Ports wählen")
		}
	case "client":
		if c.Web != 0 {
			return errors.New("Die Webverwaltung läuft nur auf dem Server")
		}
		_, err = localSources(platform, c.Sources)
		return err
	default:
		return errors.New("Bitte Server oder Client auswählen")
	}
	return nil
}

func install(args []string, in io.Reader, out io.Writer, platform string) error {
	return installWithPairing(args, in, out, platform, pairing.Join, pairing.Request)
}

type joinClient func(context.Context, pairing.Target, func(string)) ([]byte, error)
type requestClient func(ctx context.Context, server, name, hostname, platform string, sources []string, show func(string), acknowledge func() bool) ([]byte, error)

func installWithPairing(args []string, in io.Reader, out io.Writer, platform string, join joinClient, request requestClient) error {
	var c installation
	var target, bundle, pairAddress, account string
	var initiate bool
	var name, hostname string
	var peer *pairing.Target
	f := flag.NewFlagSet("install", flag.ContinueOnError)
	f.SetOutput(out)
	f.StringVar(&c.Role, "role", "", "Rolle server oder client vorgeben")
	f.StringVar(&c.Server, "server", "", "Adresse der Zentrale für Clients, DNS-Name oder IP, Standardport 9443")
	f.IntVar(&c.Web, "web", 0, "Nur Server, lokaler Verwaltungsport (Standard 8787)")
	f.StringVar(&c.Sources, "sources", "", "Nur Client, lokale Quellen (auto ohne Webprotokolle, z. B. native,nginx,apache für eine eigene Auswahl)")
	f.StringVar(&account, "account", "none", "Dienst registrieren mit new oder existing, ohne Dienst mit none")
	f.StringVar(&bundle, "zip", "", "Nur Client, Zertifikat-ZIP der Zentrale")
	f.StringVar(&pairAddress, "pair", "", "Client mit der Kopplungsadresse aus der Zentrale verbinden (ersetzt -server und -zip)")
	f.BoolVar(&initiate, "request", false, "Client bei der Zentrale anmelden (-server). Nummer auf beiden Seiten bestätigen")
	f.StringVar(&name, "name", "", "Alias für eine neue Clientanfrage, standardmäßig der Rechnername")
	f.StringVar(&target, "out", "", "Neuer Zielordner (Standard smart-psa-server bzw. smart-psa-client)")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return errors.New("Unerwartete Argumente. Hilfe mit monitor install -h")
	}
	supplied := map[string]bool{}
	f.Visit(func(option *flag.Flag) { supplied[option.Name] = true })
	dialog := !supplied["role"]
	input := bufio.NewScanner(in)
	var readErr error
	ask := func(prompt, fallback string) string {
		if !dialog || readErr != nil {
			return fallback
		}
		if fallback != "" {
			fmt.Fprintf(out, "%s [%s] > ", prompt, fallback)
		} else {
			fmt.Fprintf(out, "%s > ", prompt)
		}
		if !input.Scan() {
			readErr = errors.New("Installation abgebrochen. Eingabe unvollständig")
			return ""
		}
		if value := strings.TrimSpace(input.Text()); value != "" {
			return value
		}
		return fallback
	}
	if dialog {
		fmt.Fprintln(out, "ArgusWacht · Installation")
		if supplied["pair"] || initiate {
			c.Role = "client"
		} else {
			fmt.Fprintln(out, "1  Zentrale (Server) · Webverwaltung, Auswertung, Alarmregeln und GroupAlarm")
			fmt.Fprintln(out, "2  Client · lokale Protokolle an den Server melden (Linux oder Windows)")
			c.Role = ask("Rolle auswählen (1/2)", "")
		}
	}
	switch strings.ToLower(c.Role) {
	case "1", "server":
		c.Role = "server"
		if supplied["zip"] || supplied["pair"] || supplied["sources"] || initiate || supplied["name"] {
			return errors.New("-pair, -zip, -request, -name und -sources sind nur für Clients vorgesehen")
		}
		if !supplied["server"] {
			c.Server = ask("Eigene Serveradresse für Clients (DNS oder lokale IP, Port 9443)", "")
		}
		if !supplied["web"] {
			c.Web = 8787
		}
	case "2", "client":
		c.Role = "client"
		if platform != "linux" && platform != "windows" {
			return errors.New("Der Client benötigt Linux oder Windows. Auf macOS kann die Zentrale als Server laufen")
		}
		if supplied["web"] {
			return errors.New("-web ist nur für den Server vorgesehen")
		}
		if initiate && (supplied["pair"] || supplied["zip"]) {
			return errors.New("-request ohne -pair und -zip verwenden")
		}
		if !supplied["pair"] && !supplied["server"] {
			c.Server = ask("Serveradresse der Zentrale (DNS oder IP, Port 9443) oder Kopplungsadresse", "")
			if strings.ContainsAny(c.Server, "@#") {
				pairAddress = c.Server
			}
		}
		if supplied["pair"] || pairAddress != "" {
			if supplied["server"] || supplied["zip"] || initiate || supplied["name"] {
				return errors.New("Kopplungsadresse ohne -server, -zip, -request und -name angeben")
			}
			parsed, err := pairing.Parse(pairAddress)
			if err != nil {
				return err
			}
			peer = &parsed
			c.Server = parsed.Server
			fmt.Fprintf(out, "Client %s → %s · Kopplung per Nummernvergleich\n", parsed.Name, parsed.Server)
		}
	default:
		return errors.New("Bitte Server oder Client auswählen")
	}
	server, err := serverEndpoint(c.Server)
	if err != nil {
		return err
	}
	c.Server = server
	if c.Role == "client" {
		if peer == nil && !initiate && !supplied["zip"] && dialog {
			fmt.Fprintln(out, "Für eine Anmeldung ohne ZIP in der Zentrale „Neue Clientanfragen zulassen“ einschalten.")
			path := ask("Pfad zur ZIP-Datei oder Enter für eine neue Clientanfrage", "")
			if readErr != nil {
				return readErr
			}
			initiate = path == "" && !supplied["request"]
			bundle = strings.Trim(path, `"'`)
		}
		defaultSources := "auto"
		if initiate {
			host, err := os.Hostname()
			if err != nil {
				return errors.New("Rechnername konnte nicht ermittelt werden")
			}
			hostname = clientHostname(host)
			if !supplied["name"] {
				name = hostname
				if name == "localhost" {
					name = "client-" + strings.ToLower(rand.Text()[:8])
				}
			}
			if !identity.ValidAlias(name) {
				return errors.New("Als -name bis zu 63 Kleinbuchstaben, Ziffern oder Bindestriche angeben, beginnend mit Buchstabe oder Ziffer")
			}
			defaultSources = "native"
			fmt.Fprintf(out, "Neue Clientanfrage · %s · Rechner %s · Alias %s · Zentrale %s\n", strings.ToUpper(platform[:1])+platform[1:], hostname, name, server)
		} else if supplied["name"] {
			return errors.New("-name nur für neue Clientanfragen verwenden")
		} else if peer == nil && bundle == "" {
			return errors.New("Für den Client -request, eine Kopplungsadresse (-pair) oder ein Zertifikat-ZIP (-zip) angeben")
		}
		if !supplied["sources"] {
			c.Sources = ask("Lokale Quellen (auto ohne Webprotokolle oder Auswahl aus "+availableSources(platform)+",nginx,apache)", defaultSources)
			c.Sources = strings.ReplaceAll(c.Sources, " ", "")
		}
		if c.Sources == "auto" {
			c.Sources = availableSources(platform)
		}
		if strings.Contains(c.Sources, "nginx") || strings.Contains(c.Sources, "apache") {
			fmt.Fprintln(out, "Webprotokolle können personenbezogene Daten enthalten. Bitte nur erforderliche Felder protokollieren und Zugriffe sowie Löschfristen vorab festlegen.")
		}
	}
	if err := c.validate(platform); err != nil {
		return err
	}
	var requested []string
	if initiate {
		requested = strings.Split(c.Sources, ",")
		if i := slices.Index(requested, "json"); i >= 0 {
			if len(requested) == 1 {
				return errors.New("Für eine Clientanfrage mindestens eine andere Quelle als json wählen, z. B. native")
			}
			fmt.Fprintln(out, "Die Quelle json benötigt eingerichtete Anwendungen und wird bei dieser Clientanfrage ausgelassen.")
			requested = slices.Delete(requested, i, i+1)
			c.Sources = strings.Join(requested, ",")
		}
		if supplied["request"] {
			fmt.Fprintln(out, "Bitte in der eigenen Zentrale „Neue Clientanfragen zulassen“ einschalten.")
		}
		fmt.Fprintln(out, "Angefragte Quellen ·", c.Sources)
		if slices.Contains(requested, "native") {
			fmt.Fprintln(out, "Nach deiner Bestätigung sendet der Client die Namen der laufenden Dienste an die Zentrale.")
		}
	}
	if dialog && !supplied["account"] {
		preferred := "0"
		if isAdministrator() && platform == runtime.GOOS {
			preferred = "1"
		}
		fmt.Fprintln(out, "Systemdienst einrichten (benötigt Administratorrechte)")
		fmt.Fprintln(out, "1  Eigenes Dienstkonto einrichten und Dienst registrieren")
		fmt.Fprintln(out, "2  Bestehendes Dienstkonto verwenden und Dienst registrieren")
		fmt.Fprintln(out, "0  Ohne Dienst installieren")
		if platform == "linux" {
			fmt.Fprintln(out, "Der Installer aktiviert und startet den gewählten Systemdienst und prüft seinen Status.")
		}
		if c.Role == "client" {
			fmt.Fprintln(out, "Das neue Konto erhält Leserechte für die gewählten Quellen. Aktiviert werden sie in der Zentrale.")
			if platform == "linux" && c.Sources != "native" {
				fmt.Fprintln(out, "Bei Bedarf installiert der Assistent Hilfspakete für Protokollzugriffe über APT oder DNF.")
				if strings.Contains(c.Sources, "docker") {
					fmt.Fprintln(out, "Bei lokaler Docker Engine richtet er einen separaten Ereignisexport ein und startet ihn.")
				}
			}
		}
		account = ask("Dienstkonto (1/2/0)", preferred)
	}
	dir := "smart-psa-" + c.Role
	switch account {
	case "0", "none":
		account = "none"
	case "1", "new", "2", "existing":
		if platform != runtime.GOOS || !isAdministrator() || serviceScript(platform) == "" {
			return errors.New("Dienstinstallation als Administrator starten oder ohne Dienst installieren (-account none)")
		}
		if account == "1" {
			account = "new"
		}
		if account == "2" {
			account = "existing"
		}
		dir = serviceDir(platform, c.Role)
	default:
		return errors.New("Dienstkonto mit new, existing oder none auswählen")
	}
	if !supplied["out"] {
		target = strings.Trim(ask("Neuer Installationsordner", dir), `"'`)
	}
	if readErr != nil {
		return readErr
	}
	if target == "" {
		return errors.New("Neuen Installationsordner angeben")
	}
	root, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	if account != "none" && (platform == "linux" && !strings.HasPrefix(root, "/opt/") || platform == "darwin" && !strings.HasPrefix(root, "/Library/")) {
		return fmt.Errorf("Für einen Systemdienst unter %s installieren", filepath.Dir(dir))
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	alias, err := c.write(root, exe, platform, func(dir string) (string, error) {
		if peer != nil {
			return pairClient(peer.Name, dir, out, nil, func(ctx context.Context, show func(string), _ func() bool) ([]byte, error) {
				return join(ctx, *peer, show)
			})
		}
		if initiate {
			return pairClient(name, dir, out, input, func(ctx context.Context, show func(string), acknowledge func() bool) ([]byte, error) {
				return request(ctx, c.Server, name, hostname, platform, requested, show, acknowledge)
			})
		}
		return identity.ImportClientZIP(bundle, dir)
	})
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "Programm und Konfiguration liegen in", root)
	if c.Role == "server" {
		fmt.Fprintln(out, "Serveradresse für Clients ·", c.Server)
		fmt.Fprintf(out, "Verwaltung nach dem Start unter http://127.0.0.1:%d/ · Benutzer admin\n", c.Web)
		fmt.Fprintln(out, "Passwortdatei ·", filepath.Join(root, "private", "admin-password.txt"))
		fmt.Fprintln(out, "Beide GroupAlarm-Versandwege sind zunächst ausgeschaltet.")
	} else {
		fmt.Fprintf(out, "Client %s → %s · Quellen %s\n", alias, c.Server, c.Sources)
		if bundle != "" {
			fmt.Fprintln(out, "ZIP nach erfolgreicher Einrichtung geschützt entfernen.")
		}
		fmt.Fprintln(out, "Nach dem Start die Überwachung in der Zentrale einschalten und Verbindung prüfen.")
	}
	if account != "none" {
		return registerService(root, account, in, out)
	}
	if platform == "windows" {
		fmt.Fprintln(out, `Im Installationsordner .\monitor.exe start ausführen. Für den Windows-Dienst liegt register-service.ps1 bereit.`)
	} else {
		fmt.Fprintln(out, "Im Installationsordner ./monitor start ausführen.")
		if platform == "linux" {
			fmt.Fprintln(out, "Für systemd liegt register-service.sh bereit. Systemweit als root unter /opt installieren.")
		}
	}
	return nil
}

// A registration request needs only a short host label, never a DNS suffix.
func clientHostname(host string) string {
	label, _, _ := strings.Cut(host, ".")
	label = regexp.MustCompile(`[^a-z0-9-]+`).ReplaceAllString(strings.ToLower(label), "-")
	label = strings.Trim(label, "-")
	if len(label) > 63 {
		label = strings.TrimRight(label[:63], "-")
	}
	if label == "" {
		return "localhost"
	}
	return label
}

func confirmClientRequest(ctx context.Context, input *bufio.Scanner, out io.Writer) bool {
	if ctx.Err() != nil {
		return false
	}
	if _, err := fmt.Fprint(out, "Bestätige nur, wenn du diese Nummer selbst in deiner vertrauten Zentrale geprüft und dort angenommen hast.\nNummer in der eigenen Zentrale verglichen und dort angenommen? [j/N] > "); err != nil {
		return false
	}
	// A terminal read can outlive the pairing window. On cancellation the
	// installer exits without using this scanner again.
	answer := make(chan bool, 1)
	go func() {
		yes := false
		if input.Scan() {
			value := strings.ToLower(strings.TrimSpace(input.Text()))
			yes = value == "j" || value == "ja"
		}
		answer <- yes
	}()
	select {
	case yes := <-answer:
		return yes && ctx.Err() == nil
	case <-ctx.Done():
		return false
	}
}

func pairClient(expectedName, dir string, out io.Writer, input *bufio.Scanner, enroll func(context.Context, func(string), func() bool) ([]byte, error)) (string, error) {
	stopCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(stopCtx, 5*time.Minute)
	defer cancel()
	fmt.Fprintln(out, "Verbindung zur Zentrale wird hergestellt …")
	shown, accepted := false, false
	data, err := enroll(ctx, func(code string) {
		if len(code) != 8 || strings.Trim(code, "0123456789") != "" {
			cancel()
			return
		}
		if _, err := fmt.Fprintf(out, "Kopplungsnummer · %s %s\nNur bei gleicher Nummer in der Zentrale bestätigen. Sonst mit Strg+C abbrechen.\n", code[:4], code[4:]); err != nil {
			cancel()
			return
		}
		shown = true
	}, func() bool {
		accepted = input != nil && shown && confirmClientRequest(ctx, input, out)
		return accepted
	})
	defer clear(data)
	if err != nil {
		if ctx.Err() != nil {
			return "", errors.New("Kopplung abgebrochen oder abgelaufen. Bei Bedarf in der Zentrale neu starten")
		}
		return "", err
	}
	if !shown {
		return "", errors.New("Kopplungsnummer konnte nicht angezeigt werden")
	}
	if input != nil && !accepted {
		return "", errors.New("Clientanfrage auf diesem Rechner nicht bestätigt")
	}
	name, err := identity.ImportClientData(data, dir)
	if err != nil {
		return "", err
	}
	if name != expectedName {
		return "", errors.New("Das Zertifikat passt nicht zum ausgewählten Client")
	}
	return name, nil
}

// The last file is the startup configuration. An interrupted or failed
// installation cannot start with a partial identity or an empty password.
func (c installation) write(root, exe, platform string, importClient func(string) (string, error)) (alias string, err error) {
	if err := makeInstallDir(root); err != nil {
		if errors.Is(err, os.ErrExist) {
			return "", errors.New("Zielordner existiert bereits. Neue Installation in einem freien Ordner anlegen")
		}
		return "", fmt.Errorf("Installationsordner konnte nicht angelegt werden: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.RemoveAll(root))
		}
	}()
	if err := os.Mkdir(filepath.Join(root, "state"), 0700); err != nil {
		return "", err
	}
	// Check local files before asking the administrator to replace a certificate.
	binary := "monitor"
	if platform == "windows" {
		binary = "monitor.exe"
	}
	if err := c.serviceFiles(root, platform); err != nil {
		return "", err
	}
	if err := copyBinary(exe, filepath.Join(root, binary)); err != nil {
		return "", err
	}
	private := filepath.Join(root, "private")
	if c.Role == "client" {
		if err := os.Mkdir(private, 0700); err != nil {
			return "", err
		}
		alias, err = importClient(filepath.Join(private, "identity"))
		if err != nil {
			return "", err
		}
	} else {
		host, _, _ := net.SplitHostPort(c.Server)
		if err := identity.Provision(private, host, nil); err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(private, "admin-password.txt"), []byte(rand.Text()+"\n"), 0600); err != nil {
			return "", err
		}
	}
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return "", err
	}
	return alias, os.WriteFile(filepath.Join(root, "installation.json"), append(raw, '\n'), 0600)
}

func copyBinary(from, to string) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0700)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	return errors.Join(err, dst.Close())
}
