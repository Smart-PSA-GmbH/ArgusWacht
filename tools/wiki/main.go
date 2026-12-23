// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Command wiki prepares Markdown for the separate GitHub wiki without publishing it.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

const repo = "https://github.com/Smart-PSA-GmbH/ArgusWacht"

// Reuse the standalone guides under descriptive page names.
var guides = map[string]string{
	"docs/datenschutz.md":    "Datenschutz",
	"docs/directory.md":      "Kontoverzeichnisse",
	"docs/docker.md":         "Docker-Compose",
	"docs/web-monitoring.md": "Nginx-und-Apache",
	"mobile/README.md":       "Android-und-iPhone",
}

// Local inline links in the handbook use relative paths without spaces.
var localLink = regexp.MustCompile(`\]\(([-a-zA-Z0-9_./]+)(#[^)]*)?\)`)

func render(source string, pages map[string]string) (string, error) {
	data, err := os.ReadFile(source)
	if err != nil {
		return "", err
	}
	var linkErr error
	result := localLink.ReplaceAllStringFunc(string(data), func(link string) string {
		match := localLink.FindStringSubmatch(link)
		target := path.Join(path.Dir(source), match[1])
		if page, ok := pages[target]; ok {
			return "](" + repo + "/wiki/" + page + match[2] + ")"
		}
		info, err := os.Stat(target)
		if err != nil || !filepath.IsLocal(target) || path.Ext(target) == ".md" {
			linkErr = fmt.Errorf("%s links to unknown target %s", source, target)
			return link
		}
		kind := "blob"
		if info.IsDir() {
			kind = "tree"
		}
		return "](" + repo + "/" + kind + "/main/" + target + match[2] + ")"
	})
	return result, linkErr
}

func export(dest string) error {
	pages := make(map[string]string)
	for file, name := range guides {
		pages[file] = name
	}
	source, err := os.Stat("docs/wiki")
	if err != nil || !source.IsDir() {
		return fmt.Errorf("run from the project directory containing docs/wiki")
	}
	if dir, err := os.Stat(dest); err == nil && os.SameFile(source, dir) {
		return fmt.Errorf("output directory must differ from docs/wiki")
	}
	files, err := filepath.Glob("docs/wiki/*.md")
	if err != nil {
		return err
	}
	for _, file := range files {
		pages[filepath.ToSlash(file)] = strings.TrimSuffix(filepath.Base(file), ".md")
	}

	output := make(map[string]string)
	for file, name := range pages {
		if _, exists := output[name]; exists {
			return fmt.Errorf("duplicate wiki page %s", name)
		}
		data, err := render(file, pages)
		if err != nil {
			return err
		}
		output[name] = data
	}
	if err := os.MkdirAll(dest, 0755); err != nil {
		return err
	}
	root, err := os.OpenRoot(dest)
	if err != nil {
		return err
	}
	defer root.Close()
	for name, data := range output {
		if err := root.WriteFile(name+".md", []byte(data), 0644); err != nil {
			return err
		}
	}
	fmt.Printf("Prepared %d Markdown files in %s\n", len(output), dest)
	return nil
}

func main() {
	dest := flag.String("out", "bin/wiki", "local directory for generated wiki pages")
	flag.Parse()
	if err := export(*dest); err != nil {
		log.Fatal(err)
	}
}
