// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package meshstick

import (
	"slices"
	"strings"
	"testing"
	"unsafe"
)

func TestWinUSBIdentification(t *testing.T) {
	for _, id := range []string{`USB\VID_1A86&PID_5512\1`, `usb\vid_1a86&pid_5512\5&ABC&0&4`} {
		if !winBridge(id) {
			t.Errorf("missed %s", id)
		}
	}
	for _, id := range []string{`USB\VID_1A86&PID_5512\`, `USB\VID_1A86&PID_55120\1`,
		`USB\VID_1A86&PID_5512&MI_00\1`, `USB\VID_1A86&PID_5523\1`, `HID\VID_1A86&PID_5512\1`} {
		if winBridge(id) {
			t.Errorf("matched %s", id)
		}
	}
}

func TestWinUSBPhysicalSelection(t *testing.T) {
	const a = "PCIROOT(0)#PCI(1400)#USBROOT(0)"
	const b = "PCIROOT(0)#PCI(1800)#USBROOT(0)"
	const portA = "usb-w49bfa022c4d8c214-11.3"
	const portB = "usb-w1d207e87c738ea1e-11.3"
	roots := []string{b, a}
	hub := "#USB(11)#USB(3)"
	second := winCandidate{location: b + hub, path: "second"}
	first := winCandidate{location: a + hub, path: "first"}
	unbound := winCandidate{location: b + "#USB(9)", issue: errWinDriver}
	all := []winCandidate{second, unbound, first}
	ports, path, err := selectWinPort(roots, all, "")
	if err != nil || path != "" || !slices.Equal(ports, []string{portB, portA}) {
		t.Fatalf("discovery: %v %q %v", ports, path, err)
	}
	for _, present := range [][]string{roots, {a, b}, {b}} {
		if _, path, err := selectWinPort(present, []winCandidate{second}, portB); err != nil || path != second.path {
			t.Fatalf("selection: %q %v", path, err)
		}
	}
	if _, path, err := selectWinPort(roots, all, portA); err != nil || path != first.path {
		t.Fatalf("selection: %q %v", path, err)
	}
	// Removing A leaves only B at the same physical port chain. Neither A's
	// previous assignment nor a numeric libusb bus may select B.
	for _, old := range []string{portA, "usb-1-11.3", "usb-2-11.3"} {
		if _, path, err := selectWinPort([]string{b}, []winCandidate{second}, old); path != "" || Classify(err) != Disconnected {
			t.Fatalf("%q selected another controller after undocking: %q %v", old, path, err)
		}
	}
	for _, tc := range []struct {
		set   []winCandidate
		want  string
		fault Fault
	}{
		{all, "usb-w49bfa022c4d8c214-9", Disconnected},
		{all, "usb-w1d207e87c738ea1e-9", DriverMissing},
		{[]winCandidate{unbound}, "", DriverMissing},
		{[]winCandidate{first, first}, portA, Unsupported},
		{[]winCandidate{{path: "unknown"}}, "", Unsupported},
	} {
		if _, path, err := selectWinPort(roots, tc.set, tc.want); path != "" || Classify(err) != tc.fault {
			t.Errorf("unexpected selection %q %v for %+v", path, err, tc)
		}
	}
	controllers, err := winRoots(roots, winController)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "#USB(0)", "#USB(02)", "#USB(1.2)", "#USB(256)", "#USB(1)#USBMI(0)",
		"#USB(3", strings.Repeat("#USB(1)", maxDepth+1)} {
		if port := winPort(controllers, a+bad); port != "" {
			t.Errorf("mapped %q to %q", bad, port)
		}
	}
	for _, bad := range [][]string{{a, a}, {b}, {""}, {"USBROOT(0)"}, {a + "#USB(1)"}, {"#USBROOT(0)"}} {
		if _, path, err := selectWinPort(bad, []winCandidate{first}, portA); path != "" || Classify(err) != Unsupported {
			t.Fatalf("accepted unclear root %q: %q %v", bad, path, err)
		}
	}
	if _, err := winRoots(roots, func(string) string { return "identical" }); Classify(err) != Unsupported {
		t.Fatal("accepted duplicate controller IDs")
	}
	for _, root := range []string{"PCIROOT()#PCI()#USBROOT(0)", "PCIROOT(0)#PCI(00GG)#USBROOT(0)", a + "#USBROOT(1)"} {
		if _, err := winRoots([]string{root}, winController); Classify(err) != Unsupported {
			t.Errorf("accepted malformed controller path %q", root)
		}
	}
	const nested = "PCIROOT(0)#PCI(0100)#PCI(0000)#USBROOT(0)"
	if _, err := winRoots([]string{nested}, winController); err != nil {
		t.Fatal(err)
	}
	if winLocation([]string{a, b}) != "" || winLocation([]string{"USBROOT(0)"}) != "" ||
		winLocation([]string{"ACPI(_SB_)", strings.ToLower(a)}) != a {
		t.Fatal("ambiguous or unstable location path")
	}
}

func TestValidWinUSBPort(t *testing.T) {
	const prefix = "usb-w0123456789abcdef-"
	for _, id := range []string{prefix + "1", prefix + "255.2.3.4.5.6.7", "usb-w0000000000000000-11.3"} {
		if !ValidPort(id) {
			t.Errorf("rejected %q", id)
		}
	}
	for _, id := range []string{"usb-w0123456789abcde-1", "usb-w0123456789abcdef0-1", "usb-w0123456789abcdeG-1",
		"usb-w0123456789abcdeA-1", "usb-W0123456789abcdef-1", "usb-w0123456789abcdeg-1", "usb-w0123456789abcde.-1",
		prefix + "01", prefix + "0", prefix + "1.256", prefix + "1.2.3.4.5.6.7.8", prefix + "1..3"} {
		if ValidPort(id) {
			t.Errorf("accepted %q", id)
		}
	}
}

func TestWinUSBRequiresBothBulkPipes(t *testing.T) {
	var p winPipeInfo
	if unsafe.Sizeof(p) != 12 || unsafe.Offsetof(p.id) != 4 || unsafe.Offsetof(p.maxPacket) != 6 || unsafe.Offsetof(p.interval) != 8 {
		t.Fatal("incorrect WINUSB_PIPE_INFORMATION layout")
	}
	pipes := []winPipeInfo{{kind: 3, id: 0x81}, {kind: 2, id: readEP}, {kind: 2, id: writeEP}}
	query := func(i byte, p *winPipeInfo) error { *p = pipes[i]; return nil }
	iface := [9]byte{9, 4, 0, 0, 3}
	if err := checkWinPipes(iface, query); err != nil {
		t.Fatal(err)
	}
	if err := checkWinPipes(iface, func(byte, *winPipeInfo) error { return errBusy }); err != errBusy {
		t.Fatal("lost pipe enumeration error")
	}
	for _, bad := range [][9]byte{{9, 4, 0, 0, 2}, {9, 4, 1, 0, 3}, {9, 4, 0, 1, 3}, {}} {
		if err := checkWinPipes(bad, query); Classify(err) != Unsupported {
			t.Errorf("accepted incompatible interface %v", bad)
		}
	}
	pipes[1].kind = 3
	if err := checkWinPipes(iface, query); Classify(err) != Unsupported {
		t.Error("accepted interrupt pipe instead of bulk")
	}
}
