// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"feuerwache.local/monitor/internal/identity"
)

const volume = "/var/lib/arguswacht"

// Only the explicit container entrypoint translates the certified host IP to
// a wildcard bind inside the network namespace. The normal CLI never does.
func containerCommand(ctx context.Context, args []string, out io.Writer) error {
	ip, err := netip.ParseAddr(os.Getenv("ARGUSWACHT_LAN_IP"))
	if err != nil || !ip.Is4() || !ip.IsPrivate() || len(args) != 1 {
		return errors.New("ARGUSWACHT_LAN_IP muss die private IPv4-Adresse des Docker-Hosts enthalten")
	}
	requested := os.Getenv("ARGUSWACHT_ROLE")
	role, err := dockerRole(volume, ip.String(), requested)
	if err != nil {
		return err
	}
	if args[0] == "healthcheck" {
		if role == "client" {
			return checkContainerClient(ctx, volume)
		}
		return checkContainer(ctx, volume, ip.String())
	}
	if role == "setup" {
		w := setupWizard{dir: volume, platform: "linux", ip: ip.String(), web: 8788, requested: requested}
		if err := w.serve(ctx, out); err != nil {
			return err
		}
		role, err = dockerRole(volume, ip.String(), requested)
		if err != nil {
			return err
		}
	}
	if role == "client" {
		c, err := loadInstallation(volume, "linux")
		if err != nil {
			return err
		}
		return runContainerClient(ctx, volume, c, nil)
	}
	if role != "server" {
		return errors.New("Rolle konnte nicht eingerichtet werden")
	}
	password, err := initializeContainer(volume, ip.String())
	if err != nil {
		return err
	}
	private := filepath.Join(volume, "private")
	command := []string{"serve", "-config", "", "-listen", ip.String() + ":9443", "-web", "8788", "-web-ip", ip.String(), "-identity", filepath.Join(private, "server"), "-state", filepath.Join(volume, "state")}
	command = optionalInputs(command, private)
	return runCommand(ctx, command, out, &installedServer{password: password, ready: func() {}, bridge: true})
}

// Prepare the whole identity off to the side. Never replace a partial
// installation, a changed host address or missing credentials on restart.
func initializeContainer(dir, ip string) (string, error) {
	private := filepath.Join(dir, "private")
	if info, err := os.Lstat(private); errors.Is(err, os.ErrNotExist) {
		if _, err := os.Lstat(filepath.Join(dir, "state")); !errors.Is(err, os.ErrNotExist) {
			return "", errors.New("Zustand ohne Serveridentität. Das vollständige Volume wiederherstellen")
		}
		tmp, err := os.MkdirTemp(dir, ".setup-")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(tmp)
		staging := filepath.Join(tmp, "private")
		if err := identity.Provision(staging, ip, nil); err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(staging, "admin-password.txt"), []byte(rand.Text()+"\n"), 0600); err != nil {
			return "", err
		}
		if err := os.Rename(staging, private); err != nil {
			return "", err
		}
	} else if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return "", errors.New("Privates Serververzeichnis und Zugriffsrechte prüfen")
	}
	cfg, err := identity.Server(filepath.Join(private, "server"))
	if err != nil {
		return "", fmt.Errorf("Serveridentität prüfen: %w", err)
	}
	if _, err := lanTLS(ip, cfg); err != nil {
		return "", errors.New("ARGUSWACHT_LAN_IP stimmt nicht mit dem bestehenden Zertifikat überein. Ursprüngliche Host-IP und Volume prüfen")
	}
	password, err := privateFile(filepath.Join(private, "admin-password.txt"), 1024)
	if err != nil || len(strings.TrimSpace(string(password))) < 16 {
		return "", errors.New("Private Admin-Passwortdatei im Volume prüfen")
	}
	return strings.TrimSpace(string(password)), nil
}

// Validate the real certificate, Host check and authentication challenge
// over container loopback. A health probe never needs the admin password.
func checkContainer(ctx context.Context, dir, ip string) error {
	roots := x509.NewCertPool()
	pem, err := os.ReadFile(filepath.Join(dir, "private", "server", "ca.pem"))
	if err != nil || !roots.AppendCertsFromPEM(pem) {
		return errors.New("Lokale CA nicht verfügbar")
	}
	client := &http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{
		DisableKeepAlives: true, TLSClientConfig: &tls.Config{RootCAs: roots, ServerName: ip, MinVersion: tls.VersionTLS13},
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "tcp4", "127.0.0.1:8788")
		},
	}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+ip+":8788/", nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized || !strings.HasPrefix(resp.Header.Get("Www-Authenticate"), "Basic ") {
		return errors.New("Webverwaltung nicht bereit")
	}
	return nil
}
