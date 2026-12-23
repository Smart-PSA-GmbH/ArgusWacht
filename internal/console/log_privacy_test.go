// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"
)

func TestConsoleLogExpiryAfterRingWrap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs Logs
		for n := 0; n < 310; n++ {
			fmt.Fprintf(&logs, `{"n":%d}`, n)
		}
		time.Sleep(45 * time.Minute)
		fmt.Fprint(&logs, `{"new":true}`)
		if len(logs.snapshot()) != 300 {
			t.Fatal("wrong capacity")
		}
		time.Sleep(15 * time.Minute)
		logs.Prune(time.Now())
		entries := logs.snapshot()
		if len(entries) != 1 || string(entries[0]) != `{"new":true}` {
			t.Fatal("failed age-based removal")
		}
		time.Sleep(time.Hour)
		logs.Prune(time.Now())
		if len(logs.snapshot()) != 0 {
			t.Fatal("quiet console kept old details")
		}
		for _, row := range logs.entries {
			if row != nil {
				t.Fatal("retained expired log bytes")
			}
		}
	})
}
