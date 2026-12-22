// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"feuerwache.local/monitor/internal/event"
)

const winPageSize = 128

var errWinGap = errors.New("Windows-Sicherheitsprotokoll zurückgesetzt oder Leseposition überschrieben, Protokolllücke prüfen")

type winRecord struct {
	System struct {
		Provider struct {
			Name string `xml:"Name,attr"`
		}
		Channel       string
		EventID       uint32
		EventRecordID uint64
		TimeCreated   struct {
			SystemTime time.Time `xml:"SystemTime,attr"`
		}
	}
	Data []struct {
		Name  string `xml:"Name,attr"`
		Value string `xml:",chardata"`
	} `xml:"EventData>Data"`
}

func (r winRecord) cursor() string {
	if r.System.EventRecordID == 0 {
		return "win-0-0"
	}
	return fmt.Sprintf("win-%d-%d", r.System.EventRecordID, r.System.TimeCreated.SystemTime.UnixNano())
}

func (r winRecord) login() *event.Record {
	s := r.System
	if s.Channel != "Security" || s.Provider.Name != "Microsoft-Windows-Security-Auditing" || (s.EventID != 4624 && s.EventID != 4625) {
		return nil
	}
	fields := make(map[string]string, len(r.Data))
	for _, v := range r.Data {
		fields[v.Name] = v.Value
	}
	login := &event.Record{ID: r.cursor(), Time: s.TimeCreated.SystemTime.UTC(), Success: s.EventID == 4624}
	switch fields["LogonType"] {
	case "10", "12":
		login.Service = "rdp"
	case "3", "8":
		login.Service = "network"
	case "2", "7", "11", "13":
		login.Service = "interactive"
	default:
		return nil
	}
	if device := fields["WorkstationName"]; event.ValidDevice(device) {
		login.Device = strings.ToLower(device)
	}
	user, domain := fields["TargetUserName"], fields["TargetDomainName"]
	if user != "" && user != "-" && domain != "" && domain != "-" {
		user = domain + "\\" + user
	}
	if user != "-" && len(user) <= 512 && strings.IndexFunc(user, unicode.IsControl) < 0 {
		login.User = user
	}
	if ip, err := netip.ParseAddr(fields["IpAddress"]); err == nil && !ip.Unmap().IsUnspecified() {
		login.IP = ip.Unmap().WithZone("").String()
	}
	return login
}

// WatchWindows starts at the end of the Security log on first use. Callers
// persist each cursor only after accepting the corresponding login.
func WatchWindows(ctx context.Context, cursor string, emit func(string, *event.Record) error) error {
	for {
		next, more, err := pollWindows(ctx, cursor, emit, queryWindows)
		if err != nil {
			return err
		}
		cursor = next
		if !more {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(3 * time.Second):
			}
		}
	}
}

func pollWindows(ctx context.Context, cursor string, emit func(string, *event.Record) error, query func(context.Context, uint64, uint64) ([]winRecord, error)) (string, bool, error) {
	var start uint64
	var stamp int64
	if cursor != "" {
		_, err := fmt.Sscanf(cursor, "win-%d-%d", &start, &stamp)
		if err != nil || fmt.Sprintf("win-%d-%d", start, stamp) != cursor || (start == 0 && stamp != 0) {
			return "", false, errors.New("ungültige Windows-Leseposition")
		}
	}
	latest, err := query(ctx, 0, 0)
	if err != nil {
		return "", false, err
	}
	var end winRecord
	if len(latest) > 0 {
		end = latest[0]
	}
	if cursor == "" {
		return end.cursor(), false, emit(end.cursor(), nil)
	}
	if cursor == end.cursor() {
		return cursor, false, nil
	}
	if end.System.EventRecordID <= start {
		return "", false, errWinGap
	}
	page, err := query(ctx, start, end.System.EventRecordID)
	if err != nil {
		return "", false, err
	}
	// Both endpoints are included even when they are not logons. This also
	// advances the bookmark when the channel has only unrelated activity.
	if len(page) == 0 {
		return "", false, errWinGap
	}
	last := page[len(page)-1]
	if (len(page) < winPageSize || last.System.EventRecordID == end.System.EventRecordID) && last.cursor() != end.cursor() {
		return "", false, errWinGap
	}
	if start > 0 {
		if page[0].cursor() != cursor {
			return "", false, errWinGap
		}
		page = page[1:]
	}
	for _, r := range page {
		if ctx.Err() != nil {
			return "", false, ctx.Err()
		}
		if r.System.EventRecordID <= start || r.System.EventRecordID > end.System.EventRecordID {
			return "", false, errWinGap
		}
		start, cursor = r.System.EventRecordID, r.cursor()
		if err := emit(cursor, r.login()); err != nil {
			return "", false, err
		}
	}
	return cursor, cursor != end.cursor(), nil
}

func windowsArgs(start, end uint64) []string {
	args := []string{"qe", "Security", "/f:xml", "/e:Events", "/uni:true"}
	if end == 0 {
		args = append(args, "/rd:true", "/c:1")
	} else {
		filter := fmt.Sprintf("/q:*[System[EventRecordID=%d or EventRecordID=%d or (EventRecordID>%d and EventRecordID<%d and (EventID=4624 or EventID=4625))]]", start, end, start, end)
		args = append(args, "/rd:false", fmt.Sprintf("/c:%d", winPageSize), filter)
	}
	return args
}

func queryWindows(ctx context.Context, start, end uint64) ([]winRecord, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	exe := filepath.Join(os.Getenv("SystemRoot"), "System32", "wevtutil.exe")
	if !filepath.IsAbs(exe) {
		return nil, errors.New("Windows-Systemverzeichnis fehlt")
	}
	cmd := exec.CommandContext(ctx, exe, windowsArgs(start, end)...)
	cmd.Env = []string{"SystemRoot=" + os.Getenv("SystemRoot")}
	data, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, errors.New("wevtutil konnte das Sicherheitsprotokoll nicht lesen, Leserechte prüfen")
	}
	return decodeWindows(data)
}

func decodeWindows(data []byte) ([]winRecord, error) {
	var page struct {
		XMLName xml.Name    `xml:"Events"`
		Records []winRecord `xml:"Event"`
	}
	invalid := errors.New("ungültige XML-Ausgabe von wevtutil")
	// /uni:true writes UTF-16LE independently of the console code page.
	if len(data)%2 != 0 {
		return nil, invalid
	}
	units := make([]uint16, len(data)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(data[2*i:])
	}
	text := strings.TrimPrefix(string(utf16.Decode(units)), "\uFEFF")
	if err := xml.Unmarshal([]byte(text), &page); err != nil {
		return nil, invalid
	}
	for _, r := range page.Records {
		if r.System.Channel != "Security" || r.System.EventRecordID == 0 || r.System.TimeCreated.SystemTime.IsZero() {
			return nil, invalid
		}
	}
	return page.Records, nil
}
