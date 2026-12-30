// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package ipasn

import "testing"

func TestLookup(t *testing.T) {
	for _, tc := range []struct {
		address     string
		asn         uint32
		name, block string
	}{
		{"1.0.0.0", 13335, "Cloudflare, Inc.", "1.0.0.0/24"},
		{"::ffff:1.0.0.255", 13335, "Cloudflare, Inc.", "1.0.0.0/24"},
		{"8.8.8.8", 15169, "Google LLC", "8.8.8.0/24"},
		{"2001:4860:4860::8888", 15169, "Google LLC", "2001:4860:4840::/42"},
		{"2606:4700:7f:ffff:ffff:ffff:ffff:ffff", 13335, "Cloudflare, Inc.", "2606:4700::/41"},
		{"2606:4700:80::", 13335, "Cloudflare, Inc.", "2606:4700:80::/42"},
	} {
		asn, name, block := Lookup(tc.address)
		if asn != tc.asn || name != tc.name || block != tc.block {
			t.Errorf("%s returned AS%d %q %q", tc.address, asn, name, block)
		}
	}
}

func TestNoMatch(t *testing.T) {
	for _, address := range []string{"", "1.0.1.1", "1.0.3.255", "127.0.0.1", "10.1.2.3", "::ffff:192.168.1.1", "fc00::1", "2001:db8::1", "2001:4860::1%test", "2001::1", "::", "invalid"} {
		if asn, name, block := Lookup(address); asn != 0 || name != "" || block != "" {
			t.Errorf("unexpected result for %q: AS%d %q %q", address, asn, name, block)
		}
	}
}

func TestInvalidData(t *testing.T) {
	for _, data := range [][]byte{nil, network[:len(network)-1]} {
		if decode(data) != nil {
			t.Error("accepted a broken database")
		}
	}
}
