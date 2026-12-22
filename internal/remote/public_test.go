// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package remote

import (
	"net/netip"
	"strings"
	"testing"

	"feuerwache.local/monitor/internal/control"
)

func TestPublicEndpoints(t *testing.T) {
	// All public addresses here are data only. No DNS or socket calls.
	v4 := netip.MustParseAddr("8.8.8.8")
	v6 := netip.MustParseAddr("2606:4700:4700::1111")
	mapped := netip.MustParseAddr("::ffff:8.8.8.8")
	for _, tc := range []struct {
		ips  []netip.Addr
		want string
	}{
		{[]netip.Addr{v4, v6}, "8.8.8.8:2222"},
		{[]netip.Addr{mapped}, "8.8.8.8:2222"},
		{[]netip.Addr{v6, mapped}, "[2606:4700:4700::1111]:2222"},
	} {
		if got, err := sshEndpoint(tc.ips, 2222, true); err != nil || got != tc.want {
			t.Errorf("public %v: %q, %v", tc.ips, got, err)
		}
		if got, err := sshEndpoint(tc.ips, 2222, false); got != "" || err != errPublicApproval || !strings.Contains(err.Error(), "Öffentliches SSH-Ziel") {
			t.Errorf("public without permission: %q, %v", got, err)
		}
	}
	for _, port := range []int{-1, 0, 65536} {
		if _, err := publicEndpoint([]netip.Addr{v4}, port); err != errPort {
			t.Fatal("invalid port accepted")
		}
	}
	if _, err := publicEndpoint(nil, 22); err != errPublicAddress {
		t.Fatal("empty result accepted")
	}
	if _, err := publicEndpoint([]netip.Addr{{}}, 22); err != errPublicAddress {
		t.Fatal("invalid address accepted")
	}
}

func TestPublicSSHRejectsSpecialAndMixedAnswers(t *testing.T) {
	good := netip.MustParseAddr("2606:4700:4700::1111")
	for _, raw := range []string{
		"0.0.0.0", "0.1.2.3", "10.0.0.1", "100.64.0.0", "100.100.100.200", "100.127.255.255", "127.99.0.1",
		"168.63.129.16", "169.254.169.254", "172.16.0.1", "192.0.0.9", "192.0.2.1", "192.31.196.1", "192.52.193.1",
		"192.88.99.1", "192.168.3.2", "192.175.48.1", "198.18.0.1", "198.19.255.255", "198.51.100.1", "203.0.113.1",
		"224.1.2.3", "239.255.0.1", "240.0.0.0", "255.255.255.255",
		"::", "::1", "::127.0.0.1", "::ffff:10.1.1.1", "::ffff:169.254.169.254", "::ffff:198.51.100.2",
		"::ffff:8.8.8.8%en0", "64:ff9b::a9fe:a9fe", "64:ff9b:1::1", "100::1", "2001::1", "2001:2::1",
		"2001:20::1", "2001:db8::1", "2002:7f00:1::1", "2620:4f:8000::1", "3ffe::1", "3fff:fff::1",
		"5f00::1", "fd00:ec2::254", "fe80::1", "fec0::1", "ff02::1", "2606:4700:4700::1111%lo",
	} {
		bad := netip.MustParseAddr(raw)
		for _, list := range [][]netip.Addr{{bad}, {good, bad}, {bad, good}} {
			if addr, err := sshEndpoint(list, 22, true); addr != "" || err != errPublicAddress {
				t.Errorf("allowed %s as public", raw)
			}
		}
		for _, list := range [][]netip.Addr{{good, bad}, {bad, good}} {
			addr, err := sshEndpoint(list, 22, false)
			if v4 := bad.Unmap(); v4.Is4() && v4.IsPrivate() {
				if err != nil || addr != v4.String()+":22" {
					t.Errorf("LAN did not select private IPv4 from %v: %q, %v", list, addr, err)
				}
			} else if addr != "" || err != errAddress {
				t.Errorf("unexpected LAN result for %v: %q, %v", list, addr, err)
			}
		}
	}
}

func TestLANDualStackChecksEveryAddress(t *testing.T) {
	lan := netip.MustParseAddr("192.168.1.50")
	global := netip.MustParseAddr("2606:4700:4700::1111")
	ula := netip.MustParseAddr("fd00::7")
	for _, list := range [][]netip.Addr{
		{global, lan}, {lan, global}, {ula, global, lan}, {global, lan, netip.MustParseAddr("10.1.2.3")},
	} {
		if got, err := sshEndpoint(list, 2222, false); got != "192.168.1.50:2222" || err != nil {
			t.Errorf("LAN %v: %q, %v", list, got, err)
		}
		if got, err := sshEndpoint(list, 2222, true); got != "" || err != errPublicAddress {
			t.Errorf("public %v: %q, %v", list, got, err)
		}
	}
	for _, raw := range []string{
		"8.8.8.8", "::ffff:8.8.8.8", "127.0.0.1", "::1", "169.254.169.254", "fe80::1",
		"2001:db8::1", "::ffff:10.1.2.3%en0", "2606:4700:4700::1111%lo", "fd00::1%lo",
	} {
		bad := netip.MustParseAddr(raw)
		for _, list := range [][]netip.Addr{{lan, bad}, {global, lan, bad}, {bad, lan, global}} {
			if got, err := sshEndpoint(list, 22, false); got != "" || err != errAddress {
				t.Errorf("unexpected LAN result for %v: %q, %v", list, got, err)
			}
		}
	}
}

func TestPublicModeOnIdentificationAndDial(t *testing.T) {
	target := control.Target{Public: true, Account: "reader", Signer: testSigner(t), Fingerprint: "untrusted", Address: "127.0.0.1", Port: 22}
	if c, err := Dial(t.Context(), target); c != nil || err != errPublicAddress {
		t.Fatalf("dial: %v", err)
	}
	if fp, err := IdentifyPublic(t.Context(), target.Address, target.Port); fp != "" || err != errPublicAddress || strings.Contains(err.Error(), target.Address) {
		t.Fatalf("identify: %v", err)
	}
	if _, err := IdentifyPublic(t.Context(), target.Address, 0); err != errPort {
		t.Fatalf("invalid port: %v", err)
	}
}
