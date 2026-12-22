// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package sequence

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLastEventExamples(t *testing.T) {
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("..", "..", "examples", "transformer", name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	train := read("train.txt")
	for _, file := range []string{"eval.txt", "check.txt", "extra-check.txt"} {
		t.Run(file, func(t *testing.T) {
			corpus := train
			if file == "extra-check.txt" {
				corpus = bytes.Join([][]byte{train, read("extra.txt")}, []byte("\n"))
			}
			m, err := Train(bytes.NewReader(corpus))
			if err != nil {
				t.Fatal(err)
			}
			type scores struct{ flagged, ordinary, skipped int }
			results := map[string]*scores{"normal": {}, "unusual": {}}
			for line := range strings.Lines(string(read(file))) {
				fields := strings.Fields(line)
				if len(fields) < 3 || results[fields[0]] == nil {
					t.Fatal("invalid evaluation case")
				}
				last := len(fields) - 1
				p, known := m.Score(fields[1:last], fields[last])
				r := results[fields[0]]
				switch {
				case !known:
					r.skipped++
				case p < 0.10:
					r.flagged++
				default:
					r.ordinary++
				}
			}
			t.Logf("context %d, normal %+v, unusual %+v", m.ContextSize(), *results["normal"], *results["unusual"])
			expected := map[string][2]scores{
				"eval.txt":        {{ordinary: 16}, {flagged: 16}},
				"check.txt":       {{ordinary: 20}, {flagged: 20}},
				"extra-check.txt": {{ordinary: 5, flagged: 1}, {flagged: 6}},
			}
			if got := [2]scores{*results["normal"], *results["unusual"]}; got != expected[file] {
				t.Fatalf("evaluation changed, got %+v, want %+v", got, expected[file])
			}
		})
	}
}
