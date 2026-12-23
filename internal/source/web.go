// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"bytes"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"feuerwache.local/monitor/internal/event"
)

// Only the literal, operator-configured site= prefix may identify a virtual
// host. Common and Combined have the same prefix. Never examine headers,
// forwarded addresses, referrers, user agents or fields after the byte count.
var (
	webAccessLine = regexp.MustCompile(`^(?:site=([a-z][a-z0-9_-]{0,31}) )?(\S+) \S+ \S+ \[([^\]]{26})\] "((?:[^"\\]|\\.)*)" ([1-5][0-9]{2}|000) (?:-|[0-9]+)(?: |$)`)
	webSensitive  = regexp.MustCompile(`(?:^|/)(?:\.env(?:\.[a-z0-9_-]+)?|\.git|\.svn|\.htpasswd|\.ssh|\.aws|\.\.|wp-config\.php|web-inf|etc/(?:passwd|shadow))(?:/|$)`)
	webInjection  = regexp.MustCompile(`<(?:script|iframe|svg)\b|\bjavascript\s*:|\bunion\s+(?:all\s+)?select\b|\b(?:sleep|benchmark)\s*\(\s*[0-9]`)
)

func webAction(request []byte, status string) string {
	// Request targets are transient input to a small set of categories. Only
	// constant action names leave this function, including on malformed URLs.
	if _, rest, ok := bytes.Cut(request, []byte(" ")); ok {
		target, _, _ := bytes.Cut(rest, []byte(" "))
		if decoded, err := url.QueryUnescape(string(target)); err == nil {
			value := strings.ToLower(decoded)
			if webInjection.MatchString(value) {
				return "web_injection"
			}
			path, _, _ := strings.Cut(value, "?")
			if webSensitive.MatchString(path) {
				return "web_sensitive"
			}
		}
	}
	switch status {
	case "401", "403":
		return "web_denied"
	case "404":
		return "web_missing"
	case "429":
		return "web_rate_limited"
	}
	if status[0] == '5' {
		return "web_server_error"
	}
	return "web_request"
}

func webAccess(kind string, line []byte) (event.Record, bool) {
	fields := webAccessLine.FindSubmatch(line)
	if fields == nil {
		return event.Record{}, false
	}
	at, err := time.Parse("02/Jan/2006:15:04:05 -0700", string(fields[3]))
	if err != nil || at.UTC().Year() < 1 || at.UTC().Year() > 9999 || at.IsZero() {
		return event.Record{}, false
	}
	status := string(fields[5])
	e := event.Record{Service: kind, Time: at.UTC(), Action: webAction(fields[4], status), Scope: string(fields[1]), Count: 1}
	if e.Action != "web_request" && e.Action != "web_server_error" {
		addr, err := netip.ParseAddr(string(fields[2]))
		if err != nil || addr.Zone() != "" || addr.Unmap().IsUnspecified() {
			e.Action = "web_request"
			if status[0] == '5' {
				e.Action = "web_server_error"
			}
		} else {
			e.IP = addr.Unmap().String()
		}
	}
	return e, true
}

// A notice must start with the actual daemon's own prefix. A matching phrase
// inside a request or client-supplied error detail is never a lifecycle event.
var (
	nginxErrorLine = regexp.MustCompile(`^(\d{4}/\d\d/\d\d \d\d:\d\d:\d\d) \[(emerg|alert|crit|error|notice)\] \d+#\d+: (.*)$`)
	nginxStop      = regexp.MustCompile(`^signal (?:15 \(SIGTERM\)|3 \(SIGQUIT\)) received(?: from \d+)?, (?:exiting|shutting down)$`)
	nginxUpstream  = regexp.MustCompile(`^(?:\*\d+ )?(?:upstream (?:timed out|prematurely closed connection)|no live upstreams|connect\(\) failed .* while connecting to upstream)`)

	apacheErrorLine = regexp.MustCompile(`^\[([^\]]{20,40})\] \[([a-z0-9_]*):(emerg|alert|crit|error|notice)\] \[pid \d+(?::tid [a-zA-Z0-9]+)?\] (.*)$`)
	apacheStop      = regexp.MustCompile(`^AH(?:00491|00492|00169|00170|00295|00296): caught SIG(?:TERM|WINCH), shutting down(?: gracefully)?$`)
	apacheStart     = regexp.MustCompile(`^AH(?:00489|00163|00292|00455): Apache/[^\r\n]+ configured -- resuming normal operations$`)
)

func webError(kind string, line []byte) *event.Record {
	var at time.Time
	var err error
	var action string
	switch kind {
	case "nginx":
		fields := nginxErrorLine.FindSubmatch(line)
		if fields == nil {
			return nil
		}
		at, err = time.ParseInLocation("2006/01/02 15:04:05", string(fields[1]), time.Local)
		switch string(fields[2]) {
		case "notice":
			switch string(fields[3]) {
			case "Ctrl-C pressed, exiting", "Ctrl-Break pressed, exiting", "console closing, exiting", "user logs off, exiting":
				action = "web_stopped"
			case "start worker processes":
				action = "web_started"
			default:
				if nginxStop.Match(fields[3]) {
					action = "web_stopped"
				}
			}
		case "error":
			if nginxUpstream.Match(fields[3]) {
				action = "web_server_error"
			}
		default:
			action = "web_server_error"
		}
	case "apache":
		fields := apacheErrorLine.FindSubmatch(line)
		if fields == nil {
			return nil
		}
		at, err = time.ParseInLocation("Mon Jan _2 15:04:05 2006", string(fields[1]), time.Local)
		switch string(fields[3]) {
		case "notice":
			if bytes.HasPrefix(fields[2], []byte("mpm_")) {
				if apacheStop.Match(fields[4]) || string(fields[2]) == "mpm_winnt" && string(fields[4]) == "AH00422: Parent: Received shutdown signal -- Shutting down the server." {
					action = "web_stopped"
				} else if apacheStart.Match(fields[4]) {
					action = "web_started"
				}
			}
		case "error":
			if bytes.HasPrefix(fields[2], []byte("proxy")) {
				action = "web_server_error"
			}
		default:
			action = "web_server_error"
		}
	}
	if err != nil || at.UTC().Year() < 1 || at.UTC().Year() > 9999 || at.IsZero() || action == "" {
		return nil
	}
	return &event.Record{Service: kind, Time: at.UTC(), Action: action, Count: 1}
}
