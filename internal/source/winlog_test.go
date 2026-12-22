// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"feuerwache.local/monitor/internal/event"
)

const securityFixture = `<Events>
<Event xmlns='http://schemas.microsoft.com/win/2004/08/events/event'>
  <System>
    <Provider Name='Microsoft-Windows-Security-Auditing' Guid='{54849625-5478-4994-A5BA-3E3B0328C30D}'/>
    <EventID>4624</EventID>
    <Version>2</Version>
    <TimeCreated SystemTime='2026-03-19T20:45:14.0797852Z'/>
    <EventRecordID>211</EventRecordID>
    <Channel>Security</Channel>
    <Computer>WIN01.wehr.example</Computer>
  </System>
  <EventData>
    <Data Name='SubjectUserName'>WIN01$</Data>
    <Data Name='TargetUserName'>Müller</Data>
    <Data Name='TargetDomainName'>WEHR</Data>
    <Data Name='LogonType'>10</Data>
    <Data Name='IpAddress'>::ffff:192.0.2.17</Data>
  </EventData>
</Event></Events>`

func winBytes(s string) []byte {
	units := utf16.Encode([]rune("\uFEFF" + s))
	data := make([]byte, len(units)*2)
	for i, unit := range units {
		binary.LittleEndian.PutUint16(data[2*i:], unit)
	}
	return data
}

func TestWindowsLogons(t *testing.T) {
	for _, tc := range []struct{ kind, service string }{
		{"10", "rdp"}, {"12", "rdp"}, {"3", "network"}, {"8", "network"}, {"2", "interactive"}, {"7", "interactive"}, {"11", "interactive"}, {"13", "interactive"},
	} {
		fixture := strings.Replace(securityFixture, ">10<", ">"+tc.kind+"<", 1)
		records, err := decodeWindows(winBytes(fixture))
		if err != nil || len(records) != 1 {
			t.Fatalf("unexpected XML result %v %v", records, err)
		}
		got := records[0].login()
		ts := time.Date(2026, 3, 19, 20, 45, 14, 79785200, time.UTC)
		want := event.Record{ID: fmt.Sprintf("win-211-%d", ts.UnixNano()), Time: ts, Service: tc.service, User: `WEHR\Müller`, IP: "192.0.2.17", Success: true}
		if got == nil || *got != want {
			t.Errorf("logon type %s got %+v, want %+v", tc.kind, got, want)
		}
	}
}

func TestWindowsFailureAndIrrelevantEvents(t *testing.T) {
	fixture := strings.NewReplacer("4624", "4625", "::ffff:192.0.2.17", "-", ">WEHR<", ">-<").Replace(securityFixture)
	records, err := decodeWindows(winBytes(fixture))
	if err != nil {
		t.Fatal(err)
	}
	if got := records[0].login(); got == nil || got.Success || got.IP != "" || got.User != "Müller" {
		t.Errorf("bad failure %+v", got)
	}
	for _, pair := range [][2]string{{">10<", ">5<"}, {"4624", "4634"}, {"Microsoft-Windows-Security-Auditing", "Fake-Provider"}} {
		records, err = decodeWindows(winBytes(strings.Replace(securityFixture, pair[0], pair[1], 1)))
		if err != nil || records[0].login() != nil {
			t.Errorf("accepted unrelated event %v", pair)
		}
	}
	for _, input := range [][]byte{winBytes("<Events><Event></Event></Events>"), winBytes("<Events>secret"), {1}} {
		if _, err := decodeWindows(input); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("invalid input: %v", err)
		}
	}
}

func TestWindowsBookmarkAndPaging(t *testing.T) {
	ctx := context.Background()
	records, err := decodeWindows(winBytes(securityFixture))
	if err != nil {
		t.Fatal(err)
	}
	page := make([]winRecord, winPageSize+2)
	for i := range page {
		page[i] = records[0]
		page[i].System.EventRecordID = uint64(i + 1)
	}
	latest := page[:1]
	query := func(_ context.Context, start, end uint64) ([]winRecord, error) {
		if end == 0 {
			return latest[len(latest)-1:], nil
		}
		from := int(start) - 1
		return latest[from:min(len(latest), from+winPageSize)], nil
	}
	n := 0
	emit := func(cursor string, login *event.Record) error {
		if cursor != page[n].cursor() || (n == 0) != (login == nil) {
			t.Fatalf("out of order or replayed login %d %q %+v", n, cursor, login)
		}
		n++
		return nil
	}
	cursor, more, err := pollWindows(ctx, "", emit, query)
	if err != nil || more || n != 1 {
		t.Fatalf("init %v %v", more, err)
	}
	latest = page
	cursor, more, err = pollWindows(ctx, cursor, emit, query)
	if err != nil || !more || n != winPageSize {
		t.Fatalf("first page %d %v %v", n, more, err)
	}
	cursor, more, err = pollWindows(ctx, cursor, emit, query)
	if err != nil || more || n != len(page) {
		t.Fatalf("second page %d %v %v", n, more, err)
	}
	if _, _, err = pollWindows(ctx, cursor, emit, query); err != nil || n != len(page) {
		t.Errorf("duplicate %v", err)
	}
}

func TestWindowsGapAndEmitError(t *testing.T) {
	records, err := decodeWindows(winBytes(securityFixture))
	if err != nil {
		t.Fatal(err)
	}
	first, last := records[0], records[0]
	last.System.EventRecordID++
	page := []winRecord{first, last}
	query := func(_ context.Context, start, end uint64) ([]winRecord, error) {
		if end == 0 {
			return []winRecord{last}, nil
		}
		return page, nil
	}
	stop := errors.New("stop")
	emit := func(string, *event.Record) error { return stop }
	ctx := context.Background()
	if _, _, err := pollWindows(ctx, first.cursor(), emit, query); !errors.Is(err, stop) {
		t.Fatal(err)
	}
	page = page[1:]
	for _, cursor := range []string{first.cursor(), "win-212-2", "win-213-2"} {
		if _, _, err := pollWindows(ctx, cursor, emit, query); !errors.Is(err, errWinGap) {
			t.Errorf("gap %q %v", cursor, err)
		}
	}
	if _, _, err := pollWindows(ctx, "win-211-0 + secret", emit, nil); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("bad cursor %v", err)
	}
}

func TestWindowsEmptySecurityLog(t *testing.T) {
	var page []winRecord
	query := func(context.Context, uint64, uint64) ([]winRecord, error) { return page, nil }
	var seen []*event.Record
	emit := func(_ string, login *event.Record) error { seen = append(seen, login); return nil }
	ctx := context.Background()
	cursor, _, err := pollWindows(ctx, "", emit, query)
	if err != nil || cursor == "" || len(seen) != 1 || seen[0] != nil {
		t.Fatalf("no initial bookmark %q %v %v", cursor, seen, err)
	}
	page, err = decodeWindows(winBytes(securityFixture))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = pollWindows(ctx, cursor, emit, query); err != nil || len(seen) != 2 || seen[1] == nil {
		t.Fatalf("missed first logon after empty log %v %v", seen, err)
	}
}

func TestWorkstationAndDeviceFields(t *testing.T) {
	records, err := decodeWindows(winBytes(strings.Replace(securityFixture, "</EventData>", `<Data Name='WorkstationName'>DESK-01</Data></EventData>`, 1)))
	if err != nil || len(records) != 1 || records[0].login().Device != "desk-01" {
		t.Fatal(err, records)
	}
	line := `{"id":"id","time":"2026-03-19T20:45:14Z","service":"portal","action":"login","user":"demo","device":"desk-01","success":true}`
	if x, ok := normalizedEvent("json", []byte(line)); !ok || x.Device != "desk-01" {
		t.Fatal(x)
	}
	if _, ok := normalizedEvent("json", []byte(strings.Replace(line, "desk-01", "private details", 1))); ok {
		t.Fatal("free text in device field")
	}
}
