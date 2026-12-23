// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestHandbookExport(t *testing.T) {
	t.Chdir("../..")
	dir := t.TempDir()
	if err := export(dir); err != nil {
		t.Fatal(err)
	}
	pages := map[string]string{}
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		data, err := os.ReadFile(filepath.Join(dir, file.Name()))
		if err != nil {
			t.Fatal(err)
		}
		pages[strings.TrimSuffix(file.Name(), ".md")] = string(data)
	}
	for _, name := range []string{"Home", "_Sidebar", "_Footer"} {
		if pages[name] == "" {
			t.Errorf("missing %s", name)
		}
	}
	links := regexp.MustCompile(`\]\(([^)]+)\)`)
	for name, page := range pages {
		if !strings.HasPrefix(name, "_") && !strings.Contains(pages["_Sidebar"], "]("+repo+"/wiki/"+name+")") {
			t.Errorf("%s is missing from the sidebar", name)
		}
		for _, match := range links.FindAllStringSubmatch(page, -1) {
			target, _, _ := strings.Cut(match[1], "#")
			if target == "" {
				continue
			}
			if other, ok := strings.CutPrefix(target, repo+"/wiki/"); ok {
				if pages[other] == "" {
					t.Errorf("%s links to missing page %s", name, other)
				}
			} else if !strings.HasPrefix(target, "https://") && !strings.HasPrefix(target, "http://") {
				t.Errorf("%s has an unresolved link %s", name, target)
			}
		}
	}
}
