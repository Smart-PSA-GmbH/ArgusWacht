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
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

//go:embed START-NATIVE.md
var nativeStart []byte

//go:embed START-DOCKER.md
var dockerStart []byte

var targets = []string{"linux-amd64", "linux-arm64", "windows-amd64", "darwin-amd64", "darwin-arm64"}

type manifest struct {
	Version   string            `json:"version"`
	Revision  string            `json:"revision"`
	Go        string            `json:"go"`
	Modules   map[string]string `json:"go_module_sums"`
	Artifacts map[string]string `json:"artifact_sha256"`
}

var validVersion = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)-rc\.[1-9][0-9]*$`)

func version() (string, error) {
	b, err := os.ReadFile("VERSION")
	if err != nil {
		return "", err
	}
	v := strings.TrimSpace(string(b))
	if !validVersion.MatchString(v) || len(v) > 80 {
		return "", errors.New("VERSION must be vMAJOR.MINOR.PATCH-rc.N")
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

func build(target, revision, dir string, common []file) error {
	fmt.Println("Building", target)
	exe, ext := "monitor", ".tar.gz"
	if strings.HasPrefix(target, "windows-") {
		exe, ext = "monitor.exe", ".zip"
	}
	path := filepath.Join(dir, exe)
	cmd := goCommand(target, "build", "-mod=readonly", "-trimpath", "-buildvcs=false",
		"-ldflags=-s -w -X main.revision="+revision, "-o", path, ".")
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", target, err)
	}
	binary, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	return bundle(dir, target, ext, append(common, file{exe, binary, 0755}, file{"START.md", nativeStart, 0644}))
}

func prepare(root string, images map[string]string) error {
	v, err := version()
	if err != nil {
		return err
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
		if err := build(target, rev, dir, common); err != nil {
			return err
		}
	}
	info := manifest{v, rev, runtime.Version(), sums, map[string]string{}}
	if err := checksums(dir, info); err != nil {
		return err
	}
	if err := os.Rename(dir, dest); err != nil {
		return err
	}
	fmt.Printf("Prepared %s at %s from %s\n", v, dest, rev)
	return nil
}

func checksums(dir string, info manifest) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var sums strings.Builder
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return err
		}
		digest := fmt.Sprintf("%x", sha256.Sum256(data))
		info.Artifacts[entry.Name()] = digest
		fmt.Fprintf(&sums, "%s  %s\n", digest, entry.Name())
	}
	raw, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	fmt.Fprintf(&sums, "%x  manifest.json\n", sha256.Sum256(raw))
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(sums.String()), 0644)
}

func main() {
	root := flag.String("out", "bin/releases", "parent of a new version directory")
	amd := flag.String("docker-amd64", "", "optional Linux AMD64 Docker image tar")
	arm := flag.String("docker-arm64", "", "optional Linux ARM64 Docker image tar")
	flag.Parse()
	if flag.NArg() != 0 {
		log.Fatal("unexpected arguments")
	}
	if err := prepare(*root, map[string]string{"amd64": *amd, "arm64": *arm}); err != nil {
		log.Fatal(err)
	}
}
