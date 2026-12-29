// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package meshstick

import (
	"context"
	"errors"
	"os"
)

// Fault is a closed set of diagnostics. Driver errors and device details
// stay out of receiver reports and the web console.
type Fault uint8

const (
	Unknown Fault = iota
	BusHidden
	AccessDenied
	PortBusy
	Disconnected
	Timeout
	RadioFault
	DriverMissing
	Unsupported
)

type failure struct {
	kind Fault
	text string
}

func (e failure) Error() string { return e.text }

func Classify(err error) Fault {
	var f failure
	switch {
	case errors.As(err, &f):
		return f.kind
	case errors.Is(err, os.ErrPermission):
		return AccessDenied
	case errors.Is(err, context.DeadlineExceeded):
		return Timeout
	default:
		return Unknown
	}
}

// Linux services with a private /dev can lose the entire USB bus. Check
// before libusb can turn this into an empty list or a generic init error.
func checkBus(path string) error {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrPermission) {
		return failure{AccessDenied, "Zugriff auf den USB-Bus verweigert."}
	}
	if errors.Is(err, os.ErrNotExist) || err == nil && !info.IsDir() {
		return failure{BusHidden, "Kein USB-Bus für diesen Prozess sichtbar."}
	}
	if err != nil {
		return errors.New("USB-Bus konnte nicht geprüft werden.")
	}
	return nil
}
