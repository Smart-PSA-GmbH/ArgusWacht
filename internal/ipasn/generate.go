// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

//go:build ignore

// Build the offline origin-AS index using local, checksummed CSV files.
package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"encoding/csv"
	"fmt"
	"io"
	"log"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type operators struct {
	index map[uint32]uint32
	data  []byte
}

func (o *operators) add(asn uint32, name string) (uint32, error) {
	// Keep operator names displayable even if a source contains control characters.
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, name))
	if len(name) > 255 || !utf8.ValidString(name) || asn == 0 {
		return 0, fmt.Errorf("invalid AS data for %d", asn)
	}
	if offset, ok := o.index[asn]; ok {
		start := int(offset) + 5
		if string(o.data[start:start+int(o.data[start-1])]) != name {
			return 0, fmt.Errorf("inconsistent name for AS%d", asn)
		}
		return offset, nil
	}
	if len(o.data)+5+len(name) > 1<<24 {
		return 0, fmt.Errorf("AS dictionary too large")
	}
	offset := uint32(len(o.data))
	o.index[asn] = offset
	o.data = binary.BigEndian.AppendUint32(o.data, asn)
	o.data = append(o.data, byte(len(name)))
	o.data = append(o.data, name...)
	return offset, nil
}

func read(path string, ipv4 bool, operators *operators) ([]byte, error) {
	checksum, err := os.ReadFile(path + ".sha256")
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	hash := sha256.New()
	r := csv.NewReader(io.TeeReader(f, hash))
	r.FieldsPerRecord = 3
	r.ReuseRecord = true
	var data []byte
	var prev netip.Prefix
	var last uint64
	for row := 1; ; row++ {
		fields, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		p, err := netip.ParsePrefix(fields[0])
		if err != nil || p.Addr().Is4() != ipv4 || p.Bits() > 64 || p != p.Masked() ||
			prev.IsValid() && (!prev.Addr().Less(p.Addr()) || prev.Contains(p.Addr())) {
			return nil, fmt.Errorf("%s:%d: invalid, overlapping or unsupported prefix", path, row)
		}
		asn, err := strconv.ParseUint(fields[1], 10, 32)
		if err != nil {
			return nil, err
		}
		offset, err := operators.add(uint32(asn), fields[2])
		if err != nil {
			return nil, err
		}
		// Encode the difference to the previous start for better compression.
		raw := p.Addr().AsSlice()
		if ipv4 {
			start := binary.BigEndian.Uint32(raw)
			data = binary.BigEndian.AppendUint32(data, start-uint32(last))
			last = uint64(start)
		} else {
			start := binary.BigEndian.Uint64(raw)
			data = binary.BigEndian.AppendUint64(data, start-last)
			last = start
		}
		data = binary.BigEndian.AppendUint32(data, uint32(p.Bits())<<24|offset)
		prev = p
	}
	parts := strings.Fields(string(checksum))
	if len(data) == 0 || len(parts) == 0 || parts[0] != fmt.Sprintf("%x", hash.Sum(nil)) {
		return nil, fmt.Errorf("%s: empty file or SHA-256 mismatch", path)
	}
	return data, nil
}

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: go run generate.go <ipv4-cidr.csv> <ipv6-cidr.csv>")
	}
	o := operators{index: make(map[uint32]uint32)}
	v4, err := read(os.Args[1], true, &o)
	if err != nil {
		log.Fatal(err)
	}
	v6, err := read(os.Args[2], false, &o)
	if err != nil {
		log.Fatal(err)
	}
	var buf bytes.Buffer
	z, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		log.Fatal(err)
	}
	blocks := [][]byte{v4, v6, o.data}
	for _, block := range blocks {
		if err := binary.Write(z, binary.BigEndian, uint32(len(block))); err != nil {
			log.Fatal(err)
		}
	}
	for _, block := range blocks {
		if _, err := z.Write(block); err != nil {
			log.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("network.gz", buf.Bytes(), 0644); err != nil {
		log.Fatal(err)
	}
	log.Printf("%d IPv4 and %d IPv6 ranges, %d operators, %d bytes embedded, %d bytes decoded", len(v4)/8, len(v6)/12, len(o.index), buf.Len(), len(v4)+len(v6)+len(o.data))
}
