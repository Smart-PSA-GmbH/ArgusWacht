// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package behavior

import (
	"slices"
	"time"
)

// DetectCadence finds the longest regular suffix ending at the new event.
// The caller supplies up to 25 timestamps for one context, oldest first.
// A zero period means that no run of at least four events was found.
func DetectCadence(times []time.Time) (start int, period time.Duration) {
	if len(times) < 4 {
		return 0, 0
	}
	gaps := make([]time.Duration, 0, len(times)-1)
	for i := len(times) - 2; i >= 0; i-- {
		gap := times[i+1].Sub(times[i])
		if gap < 5*time.Second || gap > 30*time.Minute {
			break
		}
		pos, _ := slices.BinarySearch(gaps, gap)
		gaps = slices.Insert(gaps, pos, gap)
		n := len(gaps)
		if n < 3 {
			continue
		}
		// Adding an earlier gap can shift the median. Check every suffix
		// and require every gap to fall within 5%, capped at two seconds.
		median := (gaps[(n-1)/2] + gaps[n/2]) / 2
		if MatchesCadence(median, gaps[0]) && MatchesCadence(median, gaps[n-1]) {
			start, period = i, median
		}
	}
	return start, period
}

// MatchesCadence compares each new observation to the original period so
// gradual changes cannot carry a review over to a different rhythm.
func MatchesCadence(period, gap time.Duration) bool {
	jitter := min(period/20, 2*time.Second)
	return gap >= 5*time.Second && gap <= 30*time.Minute &&
		gap >= period-jitter && gap <= period+jitter
}
