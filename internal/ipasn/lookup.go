// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Package ipasn resolves addresses against an offline origin-AS snapshot.
// CIDRs describe the database's ranges and may aggregate several BGP routes.
package ipasn

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/binary"
	"io"
	"net/netip"
	"sort"
	"sync"
)

const Edition = "2026-12-25"

//go:embed network.gz
var network []byte

// The collector and headless processing paths need no decoded tables.
var load = sync.OnceValue(func() *database { return decode(network) })

type database struct {
	v4, v6, operators []byte
}

// A row stores the address start, one byte of CIDR length and a 24-bit
// offset into the shared operator dictionary. All IPv6 starts have a zero
// lower half. The generator rejects source prefixes longer than /64.
func decode(data []byte) *database {
	z, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	defer z.Close()
	var sizes [3]uint32
	if binary.Read(z, binary.BigEndian, &sizes) != nil || sizes[0]%8 != 0 || sizes[1]%12 != 0 ||
		sizes[0] > 16<<20 || sizes[1] > 16<<20 || sizes[2] > 1<<24 {
		return nil
	}
	var db database
	for i, target := range []*[]byte{&db.v4, &db.v6, &db.operators} {
		*target = make([]byte, sizes[i])
		if _, err := io.ReadFull(z, *target); err != nil {
			return nil
		}
	}
	var extra [1]byte
	if n, err := z.Read(extra[:]); n != 0 || err != io.EOF {
		return nil
	}
	// Reconstruct starts in place. Searches allocate no table or trie nodes.
	var v4 uint32
	for i := 0; i < len(db.v4); i += 8 {
		v4 += binary.BigEndian.Uint32(db.v4[i:])
		binary.BigEndian.PutUint32(db.v4[i:], v4)
	}
	var v6 uint64
	for i := 0; i < len(db.v6); i += 12 {
		v6 += binary.BigEndian.Uint64(db.v6[i:])
		binary.BigEndian.PutUint64(db.v6[i:], v6)
	}
	return &db
}

// Lookup returns a database range for display only. The caller filters
// non-public addresses. A gap or unreadable data yields zero values.
func Lookup(ip string) (asn uint32, name string, prefix string) {
	addr, err := netip.ParseAddr(ip)
	if err != nil || addr.Zone() != "" {
		return
	}
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() {
		return
	}
	db := load()
	if db == nil {
		return
	}

	rows, width := db.v6, 8
	if addr.Is4() {
		rows, width = db.v4, 4
	}
	key := addr.AsSlice()[:width]
	stride := width + 4
	i := sort.Search(len(rows)/stride, func(i int) bool {
		return bytes.Compare(rows[i*stride:i*stride+width], key) > 0
	})
	if i == 0 {
		return
	}
	row := rows[(i-1)*stride : i*stride]
	bits := int(row[width])
	if bits > width*8 {
		return
	}
	block := netip.PrefixFrom(addr, bits).Masked()
	if !bytes.Equal(block.Addr().AsSlice()[:width], row[:width]) {
		return
	}

	offset := int(binary.BigEndian.Uint32(row[width:]) & 0xffffff)
	if offset+5 > len(db.operators) {
		return
	}
	entry := db.operators[offset:]
	end := 5 + int(entry[4])
	if end > len(entry) {
		return
	}
	return binary.BigEndian.Uint32(entry), string(entry[5:end]), block.String()
}
