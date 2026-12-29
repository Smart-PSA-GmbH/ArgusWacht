// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package behavior

import (
	"testing"
	"time"
)

func TestDetectCadence(t *testing.T) {
	if start, period := DetectCadence(nil); start != 0 || period != 0 {
		t.Fatal("empty history produced a cadence")
	}
	for _, tc := range []struct {
		name   string
		gaps   []int
		start  int
		period time.Duration
	}{
		{"three events", []int{30, 30}, 0, 0},
		{"minimum", []int{5, 5, 5}, 0, 5 * time.Second},
		{"maximum", []int{1800, 1800, 1800}, 0, 30 * time.Minute},
		{"too fast", []int{4, 4, 4}, 0, 0},
		{"too slow", []int{1801, 1801, 1801}, 0, 0},
		{"jitter", []int{30, 31, 30}, 0, 30 * time.Second},
		{"even median", []int{30, 31, 30, 31}, 0, 30500 * time.Millisecond},
		{"longest suffix", []int{12, 31, 32, 30, 30}, 1, 30500 * time.Millisecond},
		{"another period", []int{91, 91, 90, 91, 92}, 0, 91 * time.Second},
		{"late arrival", []int{30, 30, 30, 40}, 0, 0},
		{"missed cycle", []int{30, 30, 30, 60, 30, 30}, 0, 0},
		{"new run after pause", []int{30, 30, 30, 240, 17, 17, 17}, 4, 17 * time.Second},
		{"clock jump", []int{30, 30, 30, 3600, 30, 30, 30}, 4, 30 * time.Second},
		{"simultaneous", []int{30, 30, 30, 0}, 0, 0},
		{"reversed", []int{30, 30, 30, -30}, 0, 0},
		{"bounded jitter", []int{600, 600, 610}, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			times := []time.Time{time.Unix(1_800_000_000, 0).UTC()}
			for _, gap := range tc.gaps {
				times = append(times, times[len(times)-1].Add(time.Duration(gap)*time.Second))
			}
			start, period := DetectCadence(times)
			if start != tc.start || period != tc.period {
				t.Fatalf("got (%d, %s), want (%d, %s)", start, period, tc.start, tc.period)
			}
		})
	}
}
