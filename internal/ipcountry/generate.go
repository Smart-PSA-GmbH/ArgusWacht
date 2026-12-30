// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

//go:build ignore

// Build the offline lookup tables from the two locally verified CSV files.
// See NOTICE.txt for provenance and regeneration instructions.
package main

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/csv"
	"fmt"
	"io"
	"log"
	"net/netip"
	"os"
	"strings"
	"time"
)

// Explicit list keeps withdrawn, regional, and user-assigned codes from
// silently becoming evidence of a foreign login.
const iso = " AD AE AF AG AI AL AM AO AQ AR AS AT AU AW AX AZ BA BB BD BE BF BG BH BI BJ BL BM BN BO BQ BR BS BT BV BW BY BZ " +
	"CA CC CD CF CG CH CI CK CL CM CN CO CR CU CV CW CX CY CZ DE DJ DK DM DO DZ EC EE EG EH ER ES ET FI FJ FK FM FO FR " +
	"GA GB GD GE GF GG GH GI GL GM GN GP GQ GR GS GT GU GW GY HK HM HN HR HT HU ID IE IL IM IN IO IQ IR IS IT JE JM JO JP " +
	"KE KG KH KI KM KN KP KR KW KY KZ LA LB LC LI LK LR LS LT LU LV LY MA MC MD ME MF MG MH MK ML MM MN MO MP MQ MR MS MT MU MV MW MX MY MZ " +
	"NA NC NE NF NG NI NL NO NP NR NU NZ OM PA PE PF PG PH PK PL PM PN PR PS PT PW PY QA RE RO RS RU RW " +
	"SA SB SC SD SE SG SH SI SJ SK SL SM SN SO SR SS ST SV SX SY SZ TC TD TF TG TH TJ TK TL TM TN TO TR TT TV TW TZ UA UG UM US UY UZ VA VC VE VG VI VN VU WF WS YE YT ZA ZM ZW "

func encode(w io.Writer, path string, width int) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = 3
	r.ReuseRecord = true
	columns := make([][]byte, width)
	var codes []byte
	add := func(a netip.Addr, code string) {
		for j, b := range a.AsSlice() {
			columns[j] = append(columns[j], b)
		}
		codes = append(codes, code...)
	}
	const unknown = "\x00\x00"
	var last netip.Addr
	for {
		fields, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		first, err := netip.ParseAddr(fields[0])
		if err != nil {
			return err
		}
		end, err := netip.ParseAddr(fields[1])
		if err != nil {
			return err
		}
		if first.BitLen() != 8*width || end.BitLen() != 8*width || first.Zone() != "" || end.Zone() != "" || first.Compare(last) <= 0 || first.Compare(end) > 0 {
			return fmt.Errorf("invalid or overlapping interval %s–%s", first, end)
		}
		if last.IsValid() && first != last.Next() {
			add(last.Next(), unknown)
		}
		code := fields[2]
		if len(code) != 2 || code[0] < 'A' || code[0] > 'Z' || code[1] < 'A' || code[1] > 'Z' {
			return fmt.Errorf("invalid country %q", code)
		}
		if !strings.Contains(iso, " "+code+" ") {
			code = unknown
		}
		add(first, code)
		last = end
	}
	if !last.IsValid() {
		return fmt.Errorf("empty input %s", path)
	}
	if last.Next().IsValid() {
		add(last.Next(), unknown)
	}
	if err := binary.Write(w, binary.BigEndian, uint32(len(codes)/2)); err != nil {
		return err
	}
	for _, column := range columns {
		if _, err := w.Write(column); err != nil {
			return err
		}
	}
	_, err = w.Write(codes)
	return err
}

func main() {
	if len(os.Args) != 4 {
		log.Fatal("go run generate.go YYYY-MM-DD user-country-ipv4.csv user-country-ipv6.csv")
	}
	if _, err := time.Parse(time.DateOnly, os.Args[1]); err != nil {
		log.Fatal(err)
	}
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	w.Name = "user-country-" + os.Args[1]
	for i, width := range []int{4, 16} {
		if err := encode(w, os.Args[i+2], width); err != nil {
			log.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("country.gz", buf.Bytes(), 0644); err != nil {
		log.Fatal(err)
	}
}
