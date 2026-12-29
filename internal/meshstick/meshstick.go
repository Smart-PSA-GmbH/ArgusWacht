// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Package meshstick samples received power through a CH341/SX1262.
// Device discovery never opens an interface. Scans require an explicit port.
package meshstick

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
)

var (
	loadUSB        = sync.OnceValues(load)
	inUse          sync.Map
	errBusy        = failure{PortBusy, "USB-Anschluss ist bereits belegt."}
	errUnavailable = failure{DriverMissing, "libusb 1.0 fehlt oder ist nicht kompatibel."}
)

// Devices returns the physical bus and port paths of matching USB bridges.
// The radio family is checked only after an explicit Scan.
func Devices() ([]string, error) {
	if runtime.GOOS == "linux" {
		if err := checkBus("/dev/bus/usb"); err != nil {
			return nil, err
		}
	}
	api, err := loadUSB()
	if err != nil {
		return nil, err
	}
	return api.devices()
}

func (api *usbAPI) devices() ([]string, error) {
	var ports []string
	err := api.session(func(c uintptr) error {
		var err error
		ports, _, err = api.discover(c, "")
		return err
	})
	return ports, err
}

// ValidPort checks a libusb bus or a WinUSB controller ID and its port chain.
func ValidPort(id string) bool {
	bus, path, ok := strings.Cut(strings.TrimPrefix(id, "usb-"), "-")
	if !ok || !strings.HasPrefix(id, "usb-") || len(id) > 64 {
		return false
	}
	number := func(s string, allowZero bool) bool {
		n, err := strconv.ParseUint(s, 10, 8)
		return err == nil && (allowZero || n > 0) && strconv.FormatUint(n, 10) == s
	}
	win := len(bus) == 17 && bus[0] == 'w' && strings.Trim(bus[1:], "0123456789abcdef") == ""
	if (!win && !number(bus, true)) || strings.Count(path, ".") >= maxDepth {
		return false
	}
	for part := range strings.SplitSeq(path, ".") {
		if !number(part, false) {
			return false
		}
	}
	return true
}

func validFrequency(hz int64, narrow bool) bool {
	if !narrow {
		return hz >= 150_000_000 && hz <= 960_000_000
	}
	return hz%25_000 == 12_500 && ((hz >= 380_000_000 && hz < 385_000_000) || (hz >= 390_000_000 && hz < 395_000_000))
}

// Scan emits a fresh dBm slice for each complete pass, in the requested order.
// Cancellation and callback errors stop the scan and release the interface.
func Scan(ctx context.Context, port string, frequenciesHz []int64, narrow bool, emit func([]float64) error) error {
	return ScanFocused(ctx, port, frequenciesHz, narrow, nil, emit)
}

// ScanFocused samples additional grid indices on the same USB handle.
// The callback may update its selection while a sweep is in progress.
func ScanFocused(ctx context.Context, port string, frequenciesHz []int64, narrow bool, focus func() []int, emit func([]float64) error) error {
	if ctx == nil || emit == nil || !ValidPort(port) {
		return errors.New("Ungültiger Meshstick-Anschluss oder Messauftrag.")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(frequenciesHz) == 0 || len(frequenciesHz) > 400 {
		return errors.New("1 bis 400 Messpunkte erforderlich.")
	}
	frequencies := slices.Clone(frequenciesHz)
	for _, hz := range frequencies {
		if !validFrequency(hz, narrow) {
			return errors.New("Frequenz liegt außerhalb des Messprofils.")
		}
	}
	if _, busy := inUse.LoadOrStore(port, struct{}{}); busy {
		return errBusy
	}
	defer inUse.Delete(port)
	api, err := loadUSB()
	if err != nil {
		return err
	}
	return api.scan(ctx, port, frequencies, narrow, focus, emit)
}
