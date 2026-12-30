// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Package ipcountry estimates a public IP's country from a bundled snapshot.
// The mapping describes a network address, not a person's physical location.
package ipcountry

import (
	"compress/gzip"
	_ "embed"
	"encoding/binary"
	"io"
	"net/netip"
	"sort"
	"strings"
	"sync"
)

// Edition identifies the user-country dataset used when recording an event.
const Edition = "2026-12-25"

//go:embed country.gz
var snapshot string

// Only servers that process public addresses need the expanded tables.
var countries = sync.OnceValue(load)

// Each column holds one byte of the sorted range starts. Storing common
// prefixes together makes the snapshot small without truncating IPv6.
type table struct {
	starts string
	codes  string
}

type database struct{ v4, v6 table }

func load() database {
	r, err := gzip.NewReader(strings.NewReader(snapshot))
	if err != nil {
		return database{}
	}
	defer r.Close()
	if r.Name != "user-country-"+Edition {
		return database{}
	}
	var db database
	for i, t := range []*table{&db.v4, &db.v6} {
		var n uint32
		if binary.Read(r, binary.BigEndian, &n) != nil || n == 0 || n > 1_000_000 {
			return database{}
		}
		width := []int{4, 16}[i]
		size := int(n) * (width + 2)
		var data strings.Builder
		data.Grow(size)
		if _, err := io.CopyN(&data, r, int64(size)); err != nil {
			return database{}
		}
		t.starts, t.codes = data.String()[:size-int(n)*2], data.String()[size-int(n)*2:]
	}
	// Require a clean EOF, including gzip's checksum.
	if _, err := io.ReadFull(r, make([]byte, 1)); err != io.EOF {
		return database{}
	}
	return db
}

func (t table) country(addr []byte) string {
	n := len(t.codes) / 2
	// Find the last range whose start is <= addr. Unmapped gaps have
	// explicit empty entries, including the tail after the last range.
	i := sort.Search(n, func(i int) bool {
		for column, b := range addr {
			if v := t.starts[column*n+i]; v != b {
				return v > b
			}
		}
		return false
	}) - 1
	if i < 0 || t.codes[2*i] == 0 {
		return ""
	}
	return t.codes[2*i : 2*i+2]
}

// Lookup returns an ISO 3166-1 alpha-2 code or "" for unknown and special addresses.
func Lookup(ip string) string {
	a := publicAddr(ip)
	if !a.IsValid() {
		return ""
	}
	if a.Is4() {
		b := a.As4()
		return countries().v4.country(b[:])
	}
	b := a.As16()
	return countries().v6.country(b[:])
}

// Public reports whether an address is eligible for country lookup.
func Public(ip string) bool { return publicAddr(ip).IsValid() }

// IANA IPv4/IPv6 Special-Purpose Address Registries. Exclude protocol
// assignments and anycast services even when they are globally reachable.
var special = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.31.196.0/24"),
	netip.MustParsePrefix("192.52.193.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("192.175.48.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("2620:4f:8000::/48"),
	netip.MustParsePrefix("3fff::/20"),
}

func publicAddr(ip string) netip.Addr {
	a, err := netip.ParseAddr(ip)
	if err != nil || a.Zone() != "" {
		return netip.Addr{}
	}
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return netip.Addr{}
	}
	// IPv6 global allocations currently lie in 2000::/3. IANA reserves
	// 2d00:: and above within that prefix, including the former 6bone.
	if a.Is6() {
		if first := a.As16()[0]; first < 0x20 || first >= 0x2d {
			return netip.Addr{}
		}
	}
	for _, p := range special {
		if p.Contains(a) {
			return netip.Addr{}
		}
	}
	return a
}
