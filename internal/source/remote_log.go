// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"feuerwache.local/monitor/internal/event"
)

var (
	ErrRemoteLogSource  = errors.New("Protokollquelle für diese Plattform nicht unterstützt")
	ErrRemoteLogMissing = errors.New("Protokolldatei nicht gefunden. Pfad und Zugriff auf den Ordner prüfen.")
	ErrRemoteLogRead    = errors.New("Protokolldatei nicht lesbar. Dateityp und Leserechte des Dienstkontos prüfen.")
	ErrRemoteLogGap     = errors.New("Protokolldatei gekürzt oder rotiert. Leseposition und mögliche Protokolllücke prüfen.")
	ErrRemoteLogCursor  = errors.New("Ungültige Leseposition für die Protokolldatei")
	ErrRemoteLogFormat  = errors.New("Ungültige Protokolldaten oder zu lange Zeile. Format der Quelle prüfen.")
	remoteLogDigest     = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// RemoteLogPath is the complete allowlist. No log path comes from a request,
// a service name, the server's output or a persisted bookmark.
func RemoteLogPath(platform, kind string) string {
	switch platform {
	case "linux":
		switch kind {
		case "nginx":
			return "/var/log/nginx/access.log"
		case "apache":
			return "/var/log/apache2/access.log"
		case "docker", "kubernetes", "keycloak":
			return "/var/log/smart-psa/" + kind + ".jsonl"
		case "mqtt":
			return "/var/log/mosquitto/mosquitto.log"
		case "fail2ban":
			return "/var/log/fail2ban.log"
		}
	case "windows":
		switch kind {
		case "nginx", "apache":
			return `C:\ProgramData\SmartPSA\` + kind + `\access.log`
		case "docker", "kubernetes", "keycloak":
			return `C:\ProgramData\SmartPSA\` + kind + ".jsonl"
		case "mqtt":
			return `C:\ProgramData\SmartPSA\mosquitto.log`
		case "ipban":
			return `C:\IPBan\logfile.txt`
		}
	}
	return ""
}

// RemoteLog belongs to one target and one source. Only the cursor is persisted.
type RemoteLog struct {
	mqtt    mosquittoParser
	started map[string]bool
	recent  []string
	next    int
}

func remoteLogOffset(kind, cursor string) (int64, error) {
	if cursor == "" {
		return -1, nil
	}
	if len(cursor) > 128 {
		return 0, ErrRemoteLogCursor
	}
	source, rest, _ := strings.Cut(cursor, ":")
	number, digest, _ := strings.Cut(rest, ":")
	offset, err := strconv.ParseInt(number, 10, 64)
	if source != kind || err != nil || offset < 0 || strconv.FormatInt(offset, 10) != number || !remoteLogDigest.MatchString(digest) {
		return 0, ErrRemoteLogCursor
	}
	return offset, nil
}

func servicePageLimit(kind, cursor string) int64 {
	if cursor == "" {
		return 0
	}
	switch kind {
	case "docker", "keycloak", "json":
		return 1 << 20
	case "kubernetes":
		return 4 << 20
	}
	return banPageSize
}

// The length and the bytes come from the same open handle. The first call
// returns only the final 256 bytes for detecting replacement on the next poll.
// Subsequent calls include this overlap plus at most one page of new data.
const linuxLogRead = `LC_ALL=C; export LC_ALL; f='%s'; o=%d; limit=%d;
[ ! -L "$f" ] || exit 1
[ -e "$f" ] || { printf 'missing\n'; exit 0; }
[ -f "$f" ] || exit 1
exec 3<"$f" || exit 1
n=$(/usr/bin/stat -Lc %%s /proc/self/fd/3) || exit 1
printf 'size %%s\n' "$n"
[ "$o" -ge 0 ] || o=$n
[ "$o" -le "$n" ] || exit 0
base=$((o-256))
[ "$base" -ge 0 ] || base=0
count=$((n-o))
[ "$count" -le "$limit" ] || count=$limit
/usr/bin/dd bs=65536 iflag=skip_bytes,count_bytes skip="$base" count="$((count+o-base))" status=none <&3`

// Windows OpenSSH with the default cmd.exe shell. Write raw bytes to stdout
// so log encodings, CRLFs and byte positions are preserved across the wire.
const windowsLogRead = `powershell.exe -NoLogo -NoProfile -NonInteractive -Command "` +
	`$ErrorActionPreference='Stop'; $p='%s'; $o=[long]%d; $limit=%d; $out=[Console]::OpenStandardOutput(); ` +
	`if (![IO.File]::Exists($p)) { [Console]::WriteLine('missing'); exit 0 }; ` +
	`if ([IO.File]::GetAttributes($p) -band [IO.FileAttributes]::ReparsePoint) { exit 1 }; ` +
	`$f=[IO.File]::Open($p,'Open','Read',([IO.FileShare]::ReadWrite -bor [IO.FileShare]::Delete)); try { ` +
	`$n=$f.Length; [Console]::WriteLine('size '+$n); [Console]::Out.Flush(); ` +
	`if ($o -lt 0) { $o=$n }; if ($o -le $n) { ` +
	`$f.Position=[Math]::Max([long]0,($o-256)); $left=[Math]::Min([long]$limit,($n-$o))+($o-$f.Position); ` +
	`$b=New-Object byte[] 65536; while ($left -gt 0) { $r=$f.Read($b,0,[Math]::Min(65536,[int]$left)); ` +
	`if (!$r) { exit 1 }; $out.Write($b,0,$r); $left-=$r } } } finally { $f.Dispose() }"`

func remoteLogPage(ctx context.Context, platform, kind, cursor string, archive, errorLog bool, execute func(context.Context, string) ([]byte, error)) (banPage, bool, error) {
	var p banPage
	path := RemoteLogPath(platform, kind)
	if errorLog {
		path = WebErrorPath(platform, kind)
		kind += "-error"
	}
	if path == "" {
		return p, false, ErrRemoteLogSource
	}
	if archive {
		path += ".1"
	}
	offset, err := remoteLogOffset(kind, cursor)
	if err != nil {
		return p, false, err
	}
	limit := servicePageLimit(kind, cursor)
	template := linuxLogRead
	if platform == "windows" {
		template = windowsLogRead
	}
	if ctx.Err() != nil {
		return p, false, ctx.Err()
	}
	data, err := execute(ctx, fmt.Sprintf(template, path, offset, limit))
	if ctx.Err() != nil {
		return p, false, ctx.Err()
	}
	if err != nil {
		return p, false, ErrRemoteLogRead
	}
	header, body, ok := bytes.Cut(data, []byte{'\n'})
	if !ok || len(header) > 32 {
		return p, false, ErrRemoteLogFormat
	}
	line := strings.TrimSuffix(string(header), "\r")
	if line == "missing" && len(body) == 0 {
		return p, false, ErrRemoteLogMissing
	}
	s, ok := strings.CutPrefix(line, "size ")
	n, err := strconv.ParseInt(s, 10, 64)
	if !ok || err != nil || n < 0 {
		return p, false, ErrRemoteLogFormat
	}
	if offset < 0 {
		offset = n
	}
	if offset > n {
		return p, false, ErrRemoteLogGap
	}
	p.base = max(0, offset-256)
	p.start = int(offset - p.base)
	p.data = body
	if len(body) != p.start+int(min(limit, n-offset)) {
		return p, false, ErrRemoteLogRead
	}
	if cursor != "" && banCursor(kind, p.base, body[:p.start]) != cursor {
		return p, false, ErrRemoteLogGap
	}
	return p, n-offset > limit, nil
}

func (r *RemoteLog) parse(kind string, line []byte, id string) (*event.Record, string, error) {
	var rec *event.Record
	var ok bool
	switch kind {
	case "fail2ban", "ipban":
		return parseBan(kind, string(line), id), "", nil
	case "mqtt":
		return r.mqtt.parse(string(line), id), "", nil
	case "docker":
		rec, ok = dockerEvent(line)
	case "json":
		if utf8.Valid(line) {
			rec, ok = normalizedEvent(kind, line)
		}
	case "keycloak":
		if utf8.Valid(line) {
			rec, ok = keycloakEvent(line)
		}
	case "kubernetes":
		record, stage, err := kubernetesEvent(line)
		if err != nil {
			return nil, "", ErrRemoteLogFormat
		}
		if record != nil && !r.started[record.ID] {
			return record, stage, nil
		}
		return nil, "", nil
	}
	if !ok {
		return nil, "", ErrRemoteLogFormat
	}
	return rec, "", nil
}

// Keep one record for each long-running Kubernetes request across pages.
func (r *RemoteLog) rememberStart(id string) {
	if r.started == nil {
		r.started = make(map[string]bool)
		r.recent = make([]string, 4096)
	}
	delete(r.started, r.recent[r.next])
	r.recent[r.next], r.started[id] = id, true
	r.next = (r.next + 1) % len(r.recent)
}

// Poll reads a bounded snapshot. An empty cursor is a read check and a
// bookmark at the current EOF. It never feeds historical events to emit.
func (r *RemoteLog) Poll(ctx context.Context, platform, kind, cursor string, execute func(context.Context, string) ([]byte, error), emit func(string, *event.Record) error) (bool, error) {
	if event.IsWeb(kind) {
		return pollWeb(ctx, kind, cursor, func(pos string, errorLog, archive bool) (banPage, bool, error) {
			return remoteLogPage(ctx, platform, kind, pos, archive, errorLog, execute)
		}, emit)
	}
	p, more, err := remoteLogPage(ctx, platform, kind, cursor, false, false, execute)
	archive := err == ErrRemoteLogGap && platform == "linux"
	if archive {
		p, more, err = remoteLogPage(ctx, platform, kind, cursor, true, false, execute)
		if err != nil && ctx.Err() == nil {
			return false, ErrRemoteLogGap
		}
	}
	if err != nil {
		return false, err
	}
	return r.consumePage(ctx, kind, cursor, p, more, archive, emit)
}

// consumePage is shared by SSH and local file readers. A checkpoint advances
// only after the receiver accepts each event or a run of ignored lines.
func (r *RemoteLog) consumePage(ctx context.Context, kind, cursor string, p banPage, more, archive bool, emit func(string, *event.Record) error) (bool, error) {
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if cursor == "" {
		*r = RemoteLog{}
		return false, emit(banCursor(kind, p.base, p.data), nil)
	}
	end := p.start + bytes.LastIndexByte(p.data[p.start:], '\n') + 1
	if more && end == p.start {
		return false, ErrRemoteLogFormat
	}
	events := 0
	for i := p.start; i < end; {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		next := i + bytes.IndexByte(p.data[i:end], '\n') + 1
		position := banCursor(kind, p.base, p.data[:next])
		var rec *event.Record
		var stage string
		var err error
		// If setup happened mid-line, discard the remainder of that line.
		if i == 0 || p.data[i-1] == '\n' {
			rec, stage, err = r.parse(kind, p.data[i:next-1], position)
			if err != nil {
				return false, err
			}
		}
		if rec != nil || next == end {
			if err := emit(position, rec); err != nil {
				return false, err
			}
			if stage == "ResponseStarted" {
				r.rememberStart(rec.ID)
			}
			events++
			if events >= 128 && next < end {
				return true, nil
			}
		}
		i = next
	}
	if more {
		return true, nil
	}
	if archive {
		if end != len(p.data) {
			return false, ErrRemoteLogGap
		}
		if err := emit(banCursor(kind, 0, nil), nil); err != nil {
			return false, err
		}
		return true, nil
	}
	return false, nil
}
