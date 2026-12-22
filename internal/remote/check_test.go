// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package remote

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestConnectionCheckOnlyReadsBookmark(t *testing.T) {
	for _, platform := range []string{"linux", "windows"} {
		calls := 0
		err := checkLogAccess(context.Background(), platform, func(_ context.Context, cmd string) ([]byte, error) {
			calls++
			if platform == "linux" && (!strings.Contains(cmd, "--output-fields=_UID ") || strings.Contains(cmd, "--cursor=")) || platform == "windows" && !strings.Contains(cmd, "/rd:true") {
				t.Fatal("unexpected command", cmd)
			}
			return watchPage(platform, 1, 1), nil
		})
		if err != nil || calls != 1 {
			t.Fatal(err, calls)
		}
	}
	err := checkLogAccess(context.Background(), "linux", func(context.Context, string) ([]byte, error) { return nil, errors.New("private output") })
	if !errors.Is(err, errCommand) || !strings.Contains(AccessError(err), "Leserechte") || strings.Contains(AccessError(err), "private") {
		t.Fatal("unsafe or unclear message")
	}
	if !strings.Contains(AccessError(errPassword), "Passwort") || !strings.Contains(AccessError(errHostKey), "Hostschlüssel") {
		t.Fatal("cause unavailable")
	}
}
