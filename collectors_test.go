// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"io"
	"slices"
	"testing"
)

func TestLocalSourceAllowlist(t *testing.T) {
	for _, tc := range []struct{ platform, list string }{
		{"linux", "native,ipban"}, {"windows", "fail2ban"}, {"linux", "native,../docker"},
		{"linux", "docker,docker"}, {"linux", ""}, {"linux", "shell"}, {"darwin", "native"},
	} {
		if _, err := localSources(tc.platform, tc.list); err == nil {
			t.Fatalf("invalid reader list accepted: %s %s", tc.platform, tc.list)
		}
	}
	ids, err := localSources("linux", "native,docker,mqtt")
	if err != nil || !slices.Equal(ids, []string{"native", "docker", "mqtt"}) {
		t.Fatal(ids, err)
	}
	for _, flag := range []string{"-source", "-cursor", "-log"} {
		if err := run(t.Context(), []string{"collect", "-sources", "native,docker", flag, "foo"}, io.Discard); err == nil || err.Error() != "-sources kann nicht mit -source, -cursor oder -log kombiniert werden" {
			t.Fatal("ambiguous CLI", flag, err)
		}
	}
}
