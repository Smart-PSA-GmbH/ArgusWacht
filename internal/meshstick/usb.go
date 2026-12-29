// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package meshstick

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"unsafe"
)

const maxDepth = 7

// The two native-endian IDs start at byte 8 of libusb_device_descriptor.
type descriptor struct {
	_               [8]byte
	vendor, product uint16
	_               [6]byte
}

// libusb 1.0 uses ssize_t for the list length, C int for return codes,
// and pointer-sized opaque handles. No detach or USB reset functions.
type usbAPI struct {
	init           func(*uintptr) int32
	exit           func(uintptr)
	list           func(uintptr, **uintptr) int
	free           func(*uintptr, int32)
	descriptor     func(uintptr, *descriptor) int32
	bus            func(uintptr) byte
	ports          func(uintptr, *byte, int32) int32
	open           func(uintptr, *uintptr) int32
	close          func(uintptr)
	claim, release func(uintptr, int32) int32
	bulk           func(uintptr, byte, *byte, int32, *int32, uint32) int32
}

func bind(symbol func(string) (uintptr, error), register func(any, uintptr)) (*usbAPI, error) {
	a := new(usbAPI)
	for _, f := range []struct {
		name string
		dst  any
	}{
		{"libusb_init", &a.init},
		{"libusb_exit", &a.exit},
		{"libusb_get_device_list", &a.list},
		{"libusb_free_device_list", &a.free},
		{"libusb_get_device_descriptor", &a.descriptor},
		{"libusb_get_bus_number", &a.bus},
		{"libusb_get_port_numbers", &a.ports},
		{"libusb_open", &a.open},
		{"libusb_close", &a.close},
		{"libusb_claim_interface", &a.claim},
		{"libusb_release_interface", &a.release},
		{"libusb_bulk_transfer", &a.bulk},
	} {
		addr, err := symbol(f.name)
		if err != nil || addr == 0 {
			return nil, errUnavailable
		}
		register(f.dst, addr)
	}
	return a, nil
}

func usbError(code int32) error {
	switch code {
	case -3:
		return failure{AccessDenied, "Keine Berechtigung für den Meshstick."}
	case -4:
		return failure{Disconnected, "Meshstick wurde getrennt."}
	case -6:
		return errBusy
	case -7:
		return failure{Timeout, "Zeitüberschreitung am Meshstick."}
	case -12:
		return failure{Unsupported, "USB-Treiber unterstützt libusb nicht."}
	}
	return fmt.Errorf("USB-Fehler am Meshstick (%d).", code)
}

// Each scan owns a separate context and handle. The library stays loaded
// while scans on other ports and enumeration may run concurrently.
func (a *usbAPI) session(run func(uintptr) error) error {
	var c uintptr
	if rc := a.init(&c); rc < 0 {
		return usbError(rc)
	}
	if c == 0 {
		return errors.New("USB-Initialisierung fehlgeschlagen.")
	}
	defer a.exit(c)
	return run(c)
}

func (a *usbAPI) portID(dev uintptr) string {
	var path [maxDepth]byte
	n := a.ports(dev, &path[0], maxDepth)
	if n < 1 || n > maxDepth {
		return ""
	}
	id := "usb-" + strconv.Itoa(int(a.bus(dev))) + "-"
	for i, part := range path[:n] {
		if part == 0 {
			return ""
		}
		if i != 0 {
			id += "."
		}
		id += strconv.Itoa(int(part))
	}
	return id
}

// Open only after checking the whole list for ambiguous paths. libusb_open
// takes its own reference before the enumerated device list is released.
func (a *usbAPI) discover(c uintptr, want string) ([]string, uintptr, error) {
	var list *uintptr
	count := a.list(c, &list)
	if count < 0 {
		return nil, 0, usbError(int32(count))
	}
	if list != nil {
		defer a.free(list, 1)
	}
	if count > 0 && list == nil {
		return nil, 0, errors.New("USB-Geräteliste ist unvollständig.")
	}
	byPort := make(map[string]uintptr)
	ids := []string{}
	var noPath bool
	for _, dev := range unsafe.Slice(list, count) {
		var d descriptor
		if dev == 0 || a.descriptor(dev, &d) != 0 || d.vendor != 0x1a86 || d.product != 0x5512 {
			continue
		}
		id := a.portID(dev)
		if id == "" {
			noPath = true
			continue
		}
		if _, duplicate := byPort[id]; duplicate {
			return nil, 0, errors.New("Meshstick-Anschluss ist nicht eindeutig.")
		}
		byPort[id] = dev
		ids = append(ids, id)
	}
	if len(ids) == 0 && noPath {
		return nil, 0, errors.New("USB-Portpfad des Meshsticks fehlt.")
	}
	if want == "" {
		slices.Sort(ids)
		return ids, 0, nil
	}
	dev, ok := byPort[want]
	if !ok {
		return nil, 0, failure{Disconnected, "Am gewählten Anschluss fehlt der Meshstick."}
	}
	var h uintptr
	if rc := a.open(dev, &h); rc < 0 {
		return nil, 0, usbError(rc)
	}
	if h == 0 {
		return nil, 0, errors.New("Meshstick konnte nicht geöffnet werden.")
	}
	return nil, h, nil
}

func (a *usbAPI) scan(ctx context.Context, port string, frequencies []int64, narrow bool, focus func() []int, emit func([]float64) error) error {
	return a.session(func(c uintptr) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		_, h, err := a.discover(c, port)
		if err != nil {
			return err
		}
		defer a.close(h)
		if err := ctx.Err(); err != nil {
			return err
		}
		if rc := a.claim(h, 0); rc < 0 {
			return usbError(rc)
		}
		defer a.release(h, 0)
		if err := ctx.Err(); err != nil {
			return err
		}
		bridge := &ch341{bulk: func(endpoint byte, data []byte, timeout uint32) (int, error) {
			var n int32
			if rc := a.bulk(h, endpoint, &data[0], int32(len(data)), &n, timeout); rc < 0 {
				return 0, usbError(rc)
			}
			return int(n), nil
		}}
		r := radio{bus: bridge, narrow: narrow}
		return r.scanFocused(ctx, frequencies, focus, emit)
	})
}
