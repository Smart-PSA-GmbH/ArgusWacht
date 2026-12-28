// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Command clientupdates builds only the supported native clients from this
// checkout. The signing key stays on the build workstation, outside the site.
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"feuerwache.local/monitor/internal/updates"
)

var targets = []string{"linux-amd64", "linux-arm64", "windows-amd64"}

// A release tag can advance the RC number without changing VERSION in main.
// Never use tags from a parent checkout, a different release series or a remote.
func sourceVersion() (string, error) {
	raw, err := os.ReadFile("VERSION")
	if err != nil {
		return "", err
	}
	v := strings.TrimSpace(string(raw))
	if !updates.ValidVersion(v) {
		return "", errors.New("VERSION prüfen")
	}
	base, _, rc := strings.Cut(v, "-rc.")
	if !rc {
		return v, nil
	}
	if info, err := os.Lstat(".git"); err != nil || !info.IsDir() && !info.Mode().IsRegular() {
		return v, nil
	}
	cmd := exec.Command("git", "--git-dir=.git", "for-each-ref", "--points-at=HEAD", "--format=%(refname:lstrip=2)", "refs/tags/")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_ALLOW_PROTOCOL=", "GIT_NO_LAZY_FETCH=1"}
	tags, err := cmd.Output()
	if err != nil {
		return v, nil
	}
	for _, tag := range strings.Split(string(tags), "\n") {
		if strings.HasPrefix(tag, base+"-rc.") && updates.CanUpgrade(v, tag) {
			v = tag
		}
	}
	return v, nil
}

func publisher(path string, initial bool) (ed25519.PrivateKey, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) && initial {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return nil, err
		}
		seed := make([]byte, ed25519.SeedSize)
		rand.Read(seed)
		_, err = f.Write(seed)
		if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
			return nil, err
		}
		fmt.Println("Neuer Signaturschlüssel. Getrennt und geschützt sichern unter", path)
		return ed25519.NewKeyFromSeed(seed), nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() != ed25519.SeedSize || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("Signaturschlüssel fehlt oder Zugriffsrechte prüfen. Bei bestehender Zentrale den bisherigen Schlüssel verwenden")
	}
	seed, err := os.ReadFile(path)
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("Signaturschlüssel nicht lesbar")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

func compile(target, output, version string, build int64) error {
	platform, arch, _ := strings.Cut(target, "-")
	flags := "-ldflags=-s -w -X main.versionFile=" + version + " -X main.clientBuild=" + strconv.FormatInt(build, 10)
	cmd := exec.Command("go", "build", "-mod=readonly", "-trimpath", "-buildvcs=false", flags, "-o", output, ".")
	cmd.Env = append(os.Environ(), "GOOS="+platform, "GOARCH="+arch, "CGO_ENABLED=0", "GOWORK=off", "GOFLAGS=", "GOAMD64=v1", "GOARM64=v8.0")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

func prepare(out, key, version string, build int64, compileTarget func(string, string, string, int64) error) error {
	if !updates.ValidVersion(version) {
		return errors.New("VERSION prüfen")
	}
	parent := filepath.Dir(out)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(out)
	initial := errors.Is(err, os.ErrNotExist)
	if !initial && (err != nil || !info.IsDir()) {
		return errors.New("Ungültiges Update-Verzeichnis")
	}
	private, err := publisher(key, initial)
	if err != nil {
		return err
	}
	pub := private.Public().(ed25519.PublicKey)
	if !initial {
		old, err := updates.ReadPublisher(out)
		if err != nil || !bytes.Equal(old, pub) {
			return errors.New("Signaturschlüssel passt nicht zu den vorhandenen Paketen")
		}
		entries, err := os.ReadDir(out)
		if err != nil || len(entries) != 1+2*len(targets) {
			return errors.New("Unerwartete Dateien im Update-Verzeichnis")
		}
		for _, target := range targets {
			platform, arch, _ := strings.Cut(target, "-")
			prev, err := updates.LoadRelease(out, platform, arch, pub)
			if err != nil || prev.Build >= build || !updates.CanUpgrade(prev.Version, version) || updates.VerifyBinary(updates.BinaryPath(out, platform, arch), prev) != nil {
				return errors.New("Vorhandene Pakete und Zeit auf dem Build-Rechner prüfen")
			}
		}
	}
	tmp, err := os.MkdirTemp(parent, ".release-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	dir := filepath.Join(tmp, "new")
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "publisher.pub"), pub, 0600); err != nil {
		return err
	}
	for _, target := range targets {
		platform, arch, _ := strings.Cut(target, "-")
		path := updates.BinaryPath(dir, platform, arch)
		fmt.Println("Erstelle und signiere", target, version, build)
		if err := compileTarget(target, path, version, build); err != nil {
			return err
		}
		if err := os.Chmod(path, 0600); err != nil {
			return err
		}
		r, err := updates.SignRelease(path, platform, arch, version, build, private)
		if err != nil {
			return err
		}
		data, err := json.Marshal(r)
		if err != nil {
			return err
		}
		if err := os.WriteFile(path+".json", data, 0600); err != nil {
			return err
		}
	}
	if initial {
		return os.Rename(dir, out)
	}
	// Never modify the currently served directory in place. Keep the old
	// packages if publishing fails, including when rollback itself fails.
	old := tmp + ".previous"
	if err := os.Rename(out, old); err != nil {
		return err
	}
	if err := os.Rename(dir, out); err != nil {
		return errors.Join(err, os.Rename(old, out))
	}
	return os.RemoveAll(old)
}

// Replace the operator's foreground installation only. No package or web
// request can select the path to the central program.
func replaceProgram(root, source string) error {
	path := filepath.Join(root, "monitor")
	now, err := os.Lstat(path)
	if err != nil || !now.Mode().IsRegular() {
		return errors.New("Programm der Zentrale fehlt")
	}
	f, err := os.Open(source)
	if err != nil {
		return err
	}
	defer f.Close()
	next, err := os.CreateTemp(root, ".monitor-")
	if err != nil {
		return err
	}
	defer os.Remove(next.Name())
	n, err := io.Copy(next, f)
	if err := errors.Join(err, next.Chmod(0700), next.Sync(), next.Close()); err != nil {
		return err
	}
	if n == 0 {
		return errors.New("Programm ist leer")
	}
	backup := next.Name() + ".previous"
	if err := os.Link(path, backup); err != nil {
		return err
	}
	if err := os.Rename(next.Name(), path); err != nil {
		return err
	}
	fmt.Println("Bisherige Programmdatei gesichert unter", backup)
	return nil
}

func serverState(root string) (string, error) {
	for _, base := range []string{root, filepath.Join(root, "arguswacht-data")} {
		path := filepath.Join(base, "installation.json")
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
			break
		}
		raw, err := os.ReadFile(path)
		var cfg struct {
			Role string `json:"role"`
		}
		if err != nil || json.Unmarshal(raw, &cfg) != nil || cfg.Role != "server" {
			break
		}
		state := filepath.Join(base, "state")
		for _, dir := range []string{root, base, state} {
			fi, err := os.Lstat(dir)
			if err != nil || !fi.IsDir() {
				return "", errors.New("Verzeichnis der Zentrale prüfen")
			}
		}
		return state, nil
	}
	return "", errors.New("Keine bestehende Zentrale im gewählten Ordner gefunden")
}

func run() error {
	printVersion := flag.Bool("print-version", false, "Lokale Quellversion für den Installer ausgeben")
	expected := flag.String("expect-version", "", "Erwartete Quellversion der bereits gebauten Zentrale")
	out := flag.String("out", "", "Neuer oder bisheriger Ordner für signierte Client-Pakete")
	central := flag.String("central", "", "Programmordner einer bestehenden Zentrale im Benutzerkonto")
	program := flag.String("program", "", "Neu gebautes Programm der Zentrale")
	key := flag.String("key", "", "Privater Signaturschlüssel des Build-Rechners")
	flag.Parse()
	v, err := sourceVersion()
	if err != nil {
		return err
	}
	if *printVersion && flag.NFlag() == 1 && flag.NArg() == 0 {
		fmt.Println(v)
		return nil
	}
	if *printVersion || flag.NArg() != 0 || (*out == "") == (*central == "") || (*program == "") != (*central == "") {
		return errors.New("Entweder -out oder -central und -program angeben")
	}
	if *expected != "" && v != *expected {
		return errors.New("Quellversion während des Builds geändert. Installation bitte erneut ausführen")
	}
	if *key == "" {
		config, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		*key = filepath.Join(config, "ArgusWacht", "update-signing.key")
	}
	if *central != "" {
		state, err := serverState(*central)
		if err != nil {
			return err
		}
		*out = filepath.Join(state, "updates")
	}
	if err := prepare(filepath.Clean(*out), *key, v, time.Now().UTC().Unix(), compile); err != nil {
		return err
	}
	if *central != "" {
		if err := replaceProgram(*central, *program); err != nil {
			return err
		}
	}
	fmt.Println("Pakete bereit unter", *out)
	return nil
}

func main() {
	log.SetFlags(0)
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
