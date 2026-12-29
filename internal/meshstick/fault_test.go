// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package meshstick

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUSBFaults(t *testing.T) {
	dir := t.TempDir()
	if err := checkBus(dir); err != nil {
		t.Fatal(err)
	}
	hidden := checkBus(filepath.Join(dir, "private-bus"))
	if hidden == nil || strings.Contains(hidden.Error(), dir) {
		t.Fatalf("missing bus error exposed a path or was lost: %v", hidden)
	}
	for _, tc := range []struct {
		err  error
		want Fault
	}{
		{hidden, BusHidden},
		{usbError(-3), AccessDenied},
		{os.ErrPermission, AccessDenied},
		{usbError(-4), Disconnected},
		{usbError(-6), PortBusy},
		{usbError(-7), Timeout},
		{context.DeadlineExceeded, Timeout},
		{usbError(-12), Unsupported},
		{errUnavailable, DriverMissing},
		{errors.New(errBusy.Error()), Unknown},
	} {
		if got := Classify(fmt.Errorf("private: %w", tc.err)); got != tc.want {
			t.Errorf("%v classified as %d, want %d", tc.err, got, tc.want)
		}
	}
}
