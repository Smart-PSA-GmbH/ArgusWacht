// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// Get notices from the exact transitive dependencies selected by each target.
// Nothing from a local replacement, a module directory name or a Git URL is
// copied into the release metadata.
func thirdParty() ([]byte, map[string]string, error) {
	sums := make(map[string]string)
	dirs := make(map[string]string)
	for _, target := range targets {
		data, err := goCommand(target, "list", "-mod=readonly", "-deps", "-json=Module", ".").Output()
		if err != nil {
			return nil, nil, err
		}
		dec := json.NewDecoder(bytes.NewReader(data))
		for dec.More() {
			var pkg struct {
				Module struct {
					Path, Version, Dir, Sum string
					Main                    bool
					Replace                 *struct{}
				}
			}
			if err := dec.Decode(&pkg); err != nil {
				return nil, nil, err
			}
			m := pkg.Module
			if m.Main || m.Path == "" {
				continue
			}
			if m.Replace != nil || m.Version == "" || m.Dir == "" || m.Sum == "" {
				return nil, nil, fmt.Errorf("unverified or replaced module %s", m.Path)
			}
			key := m.Path + "@" + m.Version
			sums[key], dirs[key] = m.Sum, m.Dir
		}
	}
	var text bytes.Buffer
	for _, path := range []string{"internal/ipcountry/NOTICE.txt", "internal/ipasn/NOTICE.txt"} {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, nil, err
		}
		fmt.Fprintf(&text, "===== %s =====\n\n%s\n\n", path, data)
	}
	dirs["Go "+runtime.Version()] = runtime.GOROOT()
	var names []string
	for key := range dirs {
		names = append(names, key)
	}
	slices.Sort(names)
	for _, name := range names {
		dir := dirs[name]
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, nil, err
		}
		found := false
		for _, entry := range entries {
			file := entry.Name()
			if !strings.HasPrefix(file, "LICENSE") && file != "PATENTS" && file != "NOTICE" {
				continue
			}
			if !entry.Type().IsRegular() {
				return nil, nil, fmt.Errorf("unexpected notice type in %s", name)
			}
			data, err := os.ReadFile(filepath.Join(dir, file))
			if err != nil {
				return nil, nil, err
			}
			fmt.Fprintf(&text, "===== %s / %s =====\n\n%s\n\n", name, file, data)
			found = found || file == "LICENSE"
		}
		if !found && dir == runtime.GOROOT() && filepath.Base(dir) == "libexec" {
			// Homebrew installs the Go license next to libexec.
			data, err := os.ReadFile(filepath.Join(dir, "..", "LICENSE"))
			if err != nil {
				return nil, nil, err
			}
			fmt.Fprintf(&text, "===== %s / LICENSE =====\n\n%s\n\n", name, data)
			found = true
		}
		if !found {
			return nil, nil, fmt.Errorf("missing LICENSE for %s", name)
		}
	}
	return text.Bytes(), sums, nil
}

// Read only JSON metadata. Docker archives are never unpacked or imported.
func readTarJSON(data []byte, name string, dst any) error {
	r := tar.NewReader(bytes.NewReader(data))
	for {
		h, err := r.Next()
		if err != nil {
			return fmt.Errorf("Docker archive %s: %w", name, err)
		}
		if h.Name != name {
			continue
		}
		if h.Typeflag != tar.TypeReg || h.Size > 1<<20 {
			return errors.New("invalid Docker metadata")
		}
		raw, err := io.ReadAll(r)
		if err != nil {
			return err
		}
		return json.Unmarshal(raw, dst)
	}
}

func saveImage(dir, input, version, arch string) error {
	info, err := os.Lstat(input)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("expected a Docker tar file")
	}
	data, err := os.ReadFile(input)
	if err != nil {
		return err
	}
	var images []struct {
		Config           string
		RepoTags, Layers []string
	}
	if err := readTarJSON(data, "manifest.json", &images); err != nil {
		return err
	}
	tag := "arguswacht:" + version
	if len(images) != 1 || len(images[0].Layers) == 0 || len(images[0].RepoTags) != 1 || strings.TrimPrefix(images[0].RepoTags[0], "docker.io/library/") != tag {
		return fmt.Errorf("expected a single Docker image tagged %s", tag)
	}
	var config struct{ OS, Architecture string }
	if err := readTarJSON(data, images[0].Config, &config); err != nil {
		return err
	}
	if config.OS != "linux" || config.Architecture != arch {
		return fmt.Errorf("expected a Linux %s image in %s", arch, input)
	}
	return os.WriteFile(filepath.Join(dir, filepath.Base(dir)+"-docker-"+arch+".tar"), data, 0644)
}
