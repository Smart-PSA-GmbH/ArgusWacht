// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package meshstick

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"slices"
	"strings"
)

// Match the whole USB device instance, never a composite interface or a
// neighbouring product. The device descriptor is checked again after opening.
func winBridge(id string) bool {
	const prefix = `USB\VID_1A86&PID_5512\`
	return len(id) > len(prefix) && strings.EqualFold(id[:len(prefix)], prefix) &&
		!strings.Contains(id[len(prefix):], `\`)
}

// A device can also have ACPI aliases. Select a unique physical PCI path,
// never a display name, device address or an index in the current device set.
func winLocation(paths []string) string {
	var location string
	for _, path := range paths {
		path = strings.ToUpper(path)
		if !strings.HasPrefix(path, "PCIROOT(") {
			continue
		}
		if location != "" && location != path {
			return ""
		}
		location = path
	}
	return location
}

func winController(root string) string {
	sum := sha256.Sum256([]byte(root))
	return "w" + hex.EncodeToString(sum[:8])
}

var winRootPath = regexp.MustCompile(`^PCIROOT\([0-9A-F]+\)(?:#PCI\([0-9A-F]{4}\))+#USBROOT\([0-9]+\)$`)

// Keep the full controller path including USBROOT in the identity. Neither
// docking nor removal of a different controller should renumber the port.
func winRoots(roots []string, key func(string) string) (map[string]string, error) {
	controllers := make(map[string]string)
	seen := make(map[string]bool)
	for _, root := range roots {
		id := key(root)
		if !winRootPath.MatchString(root) || seen[id] {
			return nil, failure{Unsupported, "USB-Controller des Meshsticks ist nicht eindeutig."}
		}
		seen[id] = true
		controllers[root] = id
	}
	return controllers, nil
}

func winPort(roots map[string]string, location string) string {
	root, rest, ok := strings.Cut(location, "#USB(")
	bus, found := roots[root]
	if !ok || !found {
		return ""
	}
	parts := strings.Split(rest, "#USB(")
	if len(parts) > maxDepth {
		return ""
	}
	for i, part := range parts {
		value, ok := strings.CutSuffix(part, ")")
		if !ok || strings.Contains(value, ".") {
			return ""
		}
		parts[i] = value
	}
	id := "usb-" + bus + "-" + strings.Join(parts, ".")
	if !ValidPort(id) {
		return ""
	}
	return id
}

type winCandidate struct {
	location, path string
	issue          error
}

var errWinDriver = failure{DriverMissing, "Für diesen Meshstick fehlt eine aktive WinUSB-Schnittstelle."}

// Complete enumeration before opening anything. One unbound bridge must not
// stop monitoring an unrelated working port.
func selectWinPort(roots []string, candidates []winCandidate, want string) ([]string, string, error) {
	ports := []string{}
	if len(candidates) == 0 && want == "" {
		return ports, "", nil
	}
	controllers, err := winRoots(roots, winController)
	if err != nil {
		return nil, "", err
	}
	byPort := make(map[string]winCandidate)
	var issue error
	for _, dev := range candidates {
		if dev.path == "" && dev.issue == nil {
			dev.issue = errWinDriver
		}
		port := winPort(controllers, dev.location)
		if port == "" {
			return nil, "", failure{Unsupported, "USB-Portpfad des Meshsticks fehlt."}
		}
		if _, duplicate := byPort[port]; duplicate {
			return nil, "", failure{Unsupported, "Meshstick-Anschluss ist nicht eindeutig."}
		}
		byPort[port] = dev
		if dev.issue != nil {
			issue = dev.issue
		} else {
			ports = append(ports, port)
		}
	}
	if want != "" {
		if dev, ok := byPort[want]; ok {
			return nil, dev.path, dev.issue
		}
		return nil, "", failure{Disconnected, "Am gewählten Anschluss fehlt der Meshstick."}
	}
	if len(ports) == 0 && issue != nil {
		return nil, "", issue
	}
	slices.Sort(ports)
	return ports, "", nil
}

// WINUSB_PIPE_INFORMATION uses the platform's natural C alignment.
type winPipeInfo struct {
	kind      uint32
	id        byte
	maxPacket uint16
	interval  byte
}

func checkWinPipes(iface [9]byte, query func(byte, *winPipeInfo) error) error {
	if iface[0] != 9 || iface[1] != 4 || iface[2] != 0 || iface[3] != 0 {
		return failure{Unsupported, "USB-Schnittstelle des Meshsticks passt nicht."}
	}
	var in, out bool
	for i := range iface[4] {
		var pipe winPipeInfo
		if err := query(i, &pipe); err != nil {
			return err
		}
		if pipe.kind == 2 { // UsbdPipeTypeBulk
			in = in || pipe.id == readEP
			out = out || pipe.id == writeEP
		}
	}
	if !in || !out {
		return failure{Unsupported, "USB-Datenkanäle des Meshsticks fehlen."}
	}
	return nil
}
