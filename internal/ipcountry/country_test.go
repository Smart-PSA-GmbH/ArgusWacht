// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package ipcountry

import (
	"testing"
	"time"
)

func TestCountry(t *testing.T) {
	if _, err := time.Parse(time.DateOnly, Edition); err != nil {
		t.Fatal(err)
	}
	for ip, want := range map[string]string{
		"31.150.0.0": "DE", "31.150.255.255": "DE", "31.151.0.0": "NL", "31.151.255.255": "NL",
		"::ffff:31.151.1.1": "NL", "::ffff:1f96:101": "DE",
		"2001:67c:4::1": "DE", "2001:4860:7:200::1": "NL",
		"2001:200::": "JP", "2001:200:ffff:ffff:ffff:ffff:ffff:ffff": "JP",
		"2001:201::": "", "2001:208::": "SG", "36.255.123.1": "",
	} {
		if got := Lookup(ip); !Public(ip) || got != want {
			t.Errorf("%s got %q want %q", ip, got, want)
		}
	}
}

func TestSpecialAddresses(t *testing.T) {
	for _, ip := range []string{
		"", "unknown", "root", "1.1.1.1:20", "example.org", "1.1.1.1/32", "2001:67c:4::1%wlan0",
		"127.0.0.1", "0.1.2.3", "10.0.0.1", "172.31.255.255", "192.168.3.15", "169.254.1.1",
		"100.64.0.0", "100.127.255.255", "198.18.0.1", "192.0.2.1", "198.51.100.1", "203.0.113.1",
		"192.0.0.9", "192.88.99.1", "224.0.0.1", "240.0.0.1", "255.255.255.255",
		"::", "::1", "fc00::1", "fd12::1", "fe80::1", "ff02::1", "fec0::1", "2001:db8::1", "3fff::1",
		"2001:2::1", "2002:0101:0101::1", "64:ff9b::101:101", "::ffff:100.64.0.1", "::ffff:127.0.0.1",
		"::ffff:192.168.0.1", "::ffff:203.0.113.1", "::ffff:224.0.0.1",
	} {
		if Public(ip) || Lookup(ip) != "" {
			t.Errorf("unexpected classification for %q", ip)
		}
	}
}

func TestRangeGaps(t *testing.T) {
	// Two assigned ranges, 0x0102..0x0103 and 0x0106..0x0107.
	ranges := table{starts: "\x01\x01\x01\x01\x02\x04\x06\x08", codes: "DE\x00\x00NL\x00\x00"}
	for low, want := range []string{"", "", "DE", "DE", "", "", "NL", "NL", "", ""} {
		if got := ranges.country([]byte{1, byte(low)}); got != want {
			t.Errorf("low=%d got %q want %q", low, got, want)
		}
	}
}
