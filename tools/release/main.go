// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Command release packages local candidates. It never tags or publishes.
package main

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"feuerwache.local/monitor/internal/serverupdate"
	"feuerwache.local/monitor/internal/updates"
)

//go:embed START-NATIVE.md
var nativeStart []byte

//go:embed START-DOCKER.md
var dockerStart []byte

var targets = []string{"linux-amd64", "linux-arm64", "windows-amd64", "darwin-amd64", "darwin-arm64"}

type manifest struct {
	Version     string            `json:"version"`
	Revision    string            `json:"revision"`
	ClientBuild int64             `json:"client_build,omitempty"`
	Go          string            `json:"go"`
	Modules     map[string]string `json:"go_module_sums"`
	Artifacts   map[string]string `json:"artifact_sha256"`
}

func version() (string, error) {
	b, err := os.ReadFile("VERSION")
	if err != nil {
		return "", err
	}
	v := strings.TrimSpace(string(b))
	if !updates.ValidVersion(v) {
		return "", errors.New("VERSION must be vMAJOR.MINOR.PATCH or vMAJOR.MINOR.PATCH-rc.N")
	}
	return v, nil
}

func currentRevision() (string, error) {
	sha, err := exec.Command("git", "rev-parse", "--verify", "HEAD").Output()
	if err != nil {
		return "", fmt.Errorf("run from a Git checkout: %w", err)
	}
	status, err := exec.Command("git", "status", "--porcelain").Output()
	revision := strings.TrimSpace(string(sha))
	if len(status) > 0 {
		revision += "+dirty"
	}
	return revision, err
}

func goCommand(target string, args ...string) *exec.Cmd {
	platform, arch, _ := strings.Cut(target, "-")
	cmd := exec.Command("go", args...)
	cmd.Env = append(os.Environ(), "GOOS="+platform, "GOARCH="+arch, "CGO_ENABLED=0",
		"GOWORK=off", "GOFLAGS=", "GOAMD64=v1", "GOARM64=v8.0")
	cmd.Stderr = os.Stderr
	return cmd
}

func nativeNames(target string) (string, string) {
	if strings.HasPrefix(target, "windows-") {
		return "monitor.exe", ".zip"
	}
	return "monitor", ".tar.gz"
}

func build(target, revision, v, dir string, common []file, clientBuild int64) error {
	fmt.Println("Building", target)
	exe, _ := nativeNames(target)
	path := filepath.Join(dir, exe)
	flags := "-ldflags=-s -w -X main.revision=" + revision + " -X main.versionFile=" + v
	platform, arch, _ := strings.Cut(target, "-")
	if clientBuild > 0 && updates.ValidTarget(platform, arch) {
		flags += fmt.Sprintf(" -X main.clientBuild=%d", clientBuild)
	}
	cmd := goCommand(target, "build", "-mod=readonly", "-trimpath", "-buildvcs=false",
		flags, "-o", path, ".")
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", target, err)
	}
	return packageNative(dir, target, common, clientBuild > 0)
}

func packageNative(dir, target string, common []file, serverAssets bool) error {
	exe, ext := nativeNames(target)
	path := filepath.Join(dir, exe)
	binary, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if serverAssets {
		err = os.Rename(path, filepath.Join(dir, serverName(target)))
	} else {
		err = os.Remove(path)
	}
	if err != nil {
		return err
	}
	return bundle(dir, target, ext, append(common, file{exe, binary, 0755}, file{"START.md", nativeStart, 0644}))
}

func prepare(root string, images map[string]string, serverAssets bool) error {
	for _, name := range []string{signingSeed, clientSigningSeed} {
		if _, ok := os.LookupEnv(name); ok {
			return errors.New("provide signing seeds only for -sign-server")
		}
	}
	v, err := packageVersion(serverAssets)
	if err != nil {
		return err
	}
	var clientBuild int64
	if serverAssets {
		clientBuild, err = clientBuildTime()
		if err != nil {
			return err
		}
	}
	dest := filepath.Join(root, v)
	if _, err := os.Lstat(dest); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("use a new output directory, %s is unavailable or already exists", dest)
	}
	rev, err := currentRevision()
	if err != nil {
		return err
	}
	license, err := os.ReadFile("LICENSE")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0755); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(root, ".candidate-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	dir := filepath.Join(staging, "arguswacht-"+v)
	if err := os.Mkdir(dir, 0755); err != nil {
		return err
	}
	for arch, input := range images {
		if input != "" {
			if err := saveImage(dir, input, v, arch); err != nil {
				return err
			}
		}
	}
	notices, sums, err := thirdParty()
	if err != nil {
		return err
	}
	common := []file{
		{"LICENSE", license, 0644},
		{"THIRD_PARTY_NOTICES.txt", notices, 0644},
		{"VERSION", []byte(v + "\n"), 0644},
	}
	compose, err := os.ReadFile("compose.yaml")
	if err != nil {
		return err
	}
	client, err := os.ReadFile("compose.client.yaml")
	if err != nil {
		return err
	}
	const local = "    image: arguswacht:local\n    build: .\n"
	if bytes.Count(compose, []byte(local)) != 1 {
		return errors.New("unexpected compose.yaml image/build settings")
	}
	compose = bytes.Replace(compose, []byte(local), []byte("    image: arguswacht:"+v+"\n"), 1)
	if err := bundle(dir, "compose", ".zip", append(common,
		file{"compose.yaml", compose, 0644},
		file{"compose.client.yaml", client, 0644},
		file{"START.md", dockerStart, 0644})); err != nil {
		return err
	}
	for _, target := range targets {
		if err := build(target, rev, v, dir, common, clientBuild); err != nil {
			return err
		}
	}
	info := manifest{Version: v, Revision: rev, ClientBuild: clientBuild, Go: runtime.Version(), Modules: sums}
	if err := checksums(dir, info); err != nil {
		return err
	}
	if err := os.Rename(dir, dest); err != nil {
		return err
	}
	fmt.Printf("Prepared %s at %s from %s\n", v, dest, rev)
	return nil
}

func (info *manifest) hashArtifacts(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	info.Artifacts = make(map[string]string)
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			return errors.New("release directory must contain regular files only")
		}
		if entry.Name() == "manifest.json" || entry.Name() == "SHA256SUMS" {
			continue
		}
		f, err := os.Open(filepath.Join(dir, entry.Name()))
		if err != nil {
			return err
		}
		hash := sha256.New()
		_, err = io.Copy(hash, f)
		if err = errors.Join(err, f.Close()); err != nil {
			return err
		}
		info.Artifacts[entry.Name()] = fmt.Sprintf("%x", hash.Sum(nil))
	}
	return nil
}

func (info manifest) metadata() ([]byte, []byte, error) {
	raw, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return nil, nil, err
	}
	raw = append(raw, '\n')
	var sums strings.Builder
	for _, name := range slices.Sorted(maps.Keys(info.Artifacts)) {
		fmt.Fprintf(&sums, "%s  %s\n", info.Artifacts[name], name)
	}
	fmt.Fprintf(&sums, "%x  manifest.json\n", sha256.Sum256(raw))
	return raw, []byte(sums.String()), nil
}

func checksums(dir string, info manifest) error {
	if err := info.hashArtifacts(dir); err != nil {
		return err
	}
	return info.writeMetadata(dir)
}

func (info manifest) writeMetadata(dir string) error {
	raw, sums, err := info.metadata()
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "SHA256SUMS"), sums, 0644)
}

func main() {
	root := flag.String("out", "bin/releases", "parent of a new version directory")
	amd := flag.String("docker-amd64", "", "optional Linux AMD64 Docker image tar")
	arm := flag.String("docker-arm64", "", "optional Linux ARM64 Docker image tar")
	assets := flag.Bool("server-assets", false, "also keep native binaries for signing")
	sign := flag.Bool("sign-server", false, "sign server and client assets without running build tools")
	plan := flag.Bool("plan", false, "write the release plan for a full Git checkout to GitHub Actions outputs")
	flag.Parse()
	if flag.NArg() != 0 {
		log.Fatal("unexpected arguments")
	}
	if *plan {
		if *sign || *assets || *amd != "" || *arm != "" {
			log.Fatal("-plan cannot be combined with build or signing options")
		}
		if err := planRelease(os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *sign {
		if *assets || *amd != "" || *arm != "" {
			log.Fatal("-sign-server cannot be combined with build options")
		}
		if err := signAssets(*root, serverupdate.Verify, updates.OfficialPublisher()); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := prepare(*root, map[string]string{"amd64": *amd, "arm64": *arm}, *assets); err != nil {
		log.Fatal(err)
	}
}
