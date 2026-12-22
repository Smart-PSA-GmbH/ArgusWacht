// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"container/list"
	"context"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"feuerwache.local/monitor/internal/event"
)

const maxMQTTSessions = 4096

var (
	mqttLine        = regexp.MustCompile(`^([0-9]{1,10}): (.+)$`)
	mqttConnect     = regexp.MustCompile(`^New client connected from ([0-9a-fA-F.:]+):([0-9]{1,5}) as ([^ ]+) \(p[125], c[01], k([0-9]{1,5})(?:, u'([^']*)')?\)\.$`)
	mqttPublish     = regexp.MustCompile(`^(Received|Denied) PUBLISH from ([^ ]+) \(d[01], q[012], r[01], m([0-9]{1,5}), '([^']+)', \.\.\. \(([0-9]{1,9}) bytes\)\)$`)
	mqttSubscribe   = regexp.MustCompile(`^([^ ]+) ([012]) (.+)$`)
	mqttEmbeddedQoS = regexp.MustCompile(`(^| )[012] `)
	mqttDisconnect  = regexp.MustCompile(`^Client ([^ ]+) (disconnected(?:, not authorised| due to .+|: .+)?|closed its connection|has exceeded timeout, disconnecting|been disconnected by administrative action|already connected, closing old connection)\.$`)
)

type mqttSession struct {
	id, user, ip string
}

// Keep only a bounded set of recent connections. All bindings are local to
// this tailer invocation. A saved cursor never contains client credentials.
type mosquittoParser struct {
	clients       map[string]*list.Element
	recent        list.List
	unsubscribing bool
}

func (p *mosquittoParser) forget(id string) {
	if e := p.clients[id]; e != nil {
		p.recent.Remove(e)
		delete(p.clients, id)
	}
}

func (p *mosquittoParser) remember(rec *event.Record) {
	if p.clients == nil {
		p.clients = make(map[string]*list.Element)
	}
	p.forget(rec.ClientID)
	if len(p.clients) == maxMQTTSessions {
		p.forget(p.recent.Back().Value.(mqttSession).id)
	}
	session := mqttSession{strings.Clone(rec.ClientID), strings.Clone(rec.User), rec.IP}
	p.clients[session.id] = p.recent.PushFront(session)
}

func validMQTTClient(id string) bool {
	return id != "" && len(id) <= 256 && !strings.ContainsAny(id, "'()<>,") && strings.IndexFunc(id, unicode.IsSpace) == -1
}

func (p *mosquittoParser) connect(message string, rec *event.Record) *event.Record {
	m := mqttConnect.FindStringSubmatch(message)
	if m == nil || !validMQTTClient(m[3]) || len(m[5]) > 512 {
		return nil
	}
	ip, ipErr := netip.ParseAddr(m[1])
	port, portErr := strconv.ParseUint(m[2], 10, 16)
	_, keepaliveErr := strconv.ParseUint(m[4], 10, 16)
	if ipErr != nil || ip.Unmap().IsUnspecified() || portErr != nil || port == 0 || keepaliveErr != nil {
		return nil
	}
	rec.Action, rec.Success = "connect", true
	rec.ClientID, rec.User, rec.IP = m[3], m[5], ip.Unmap().String()
	p.remember(rec)
	return rec
}

func (p *mosquittoParser) parse(line, id string) *event.Record {
	line = strings.TrimSuffix(line, "\r")
	parts := mqttLine.FindStringSubmatch(line)
	if parts == nil {
		return nil
	}
	msg := parts[2]
	// Even an unsupported or truncated replacement must invalidate an
	// old mapping to avoid carrying permissions across connections.
	newClient := strings.HasPrefix(msg, "New client connected from ")
	if newClient || strings.HasPrefix(msg, "New bridge connected from ") {
		if _, rest, ok := strings.Cut(msg, " as "); ok {
			name, _, _ := strings.Cut(rest, " ")
			p.forget(name)
		}
	}
	// Mosquitto 2.0 uses a 1000-byte log buffer, including the terminator.
	// Refuse possible truncation rather than matching a partial topic.
	if len(line) >= 999 || !utf8.ValidString(line) || strings.IndexFunc(line, unicode.IsControl) != -1 || strings.ContainsAny(line, "\u2028\u2029") {
		return nil
	}
	seconds, _ := strconv.ParseInt(parts[1], 10, 64)
	rec := &event.Record{ID: id, Time: time.Unix(seconds, 0).UTC(), Service: "mqtt"}
	switch {
	case strings.HasPrefix(msg, "mosquitto version ") && (strings.HasSuffix(msg, " starting") || strings.HasSuffix(msg, " terminating")):
		*p = mosquittoParser{}
		return nil
	case newClient:
		return p.connect(msg, rec)
	case strings.HasPrefix(msg, "Bad socket read/write on client "):
		name, _, _ := strings.Cut(strings.TrimPrefix(msg, "Bad socket read/write on client "), ": ")
		p.forget(name)
		return nil
	case strings.HasPrefix(msg, "Received UNSUBSCRIBE from "):
		// An unsubscribe filter beginning with "0 " can otherwise look
		// identical to an approved subscription in a mixed debug log.
		p.unsubscribing = true
		return nil
	case strings.HasPrefix(msg, "Sending UNSUBACK to "), strings.HasPrefix(msg, "Received SUBSCRIBE from "):
		p.unsubscribing = false
		return nil
	}
	if m := mqttDisconnect.FindStringSubmatch(msg); m != nil {
		p.forget(m[1])
		if m[2] != "disconnected, not authorised" {
			return nil
		}
		rec.Action = "connect"
		if m[1] != "<unknown>" {
			if !validMQTTClient(m[1]) {
				return nil
			}
			rec.ClientID = m[1]
		}
		return rec
	}
	// "Client 0 ..." can also describe an error for a numeric client ID.
	if strings.HasPrefix(msg, "Client ") {
		return nil
	}
	if m := mqttPublish.FindStringSubmatch(msg); m != nil {
		_, err := strconv.ParseUint(m[3], 10, 16)
		size, _ := strconv.ParseUint(m[5], 10, 32)
		if err != nil || size > 268435455 {
			return nil
		}
		// Plugins can still deny the packet after Received PUBLISH.
		rec.Action, rec.ClientID, rec.Scope = "publish", m[2], m[4]
		rec.Observed = m[1] == "Received"
	} else if m := mqttSubscribe.FindStringSubmatch(msg); m != nil && !p.unsubscribing && !mqttEmbeddedQoS.MatchString(m[3]) {
		// A second QoS separator would make a space inside a client ID
		// indistinguishable from the start of the actual filter.
		rec.Action, rec.ClientID, rec.Scope, rec.Success = "subscribe", m[1], m[3], true
	} else {
		return nil
	}
	if !validMQTTClient(rec.ClientID) || !event.ValidMQTT(rec.Action, rec.Scope, rec.ClientID) {
		return nil
	}
	if e := p.clients[rec.ClientID]; e != nil {
		p.recent.MoveToFront(e)
		session := e.Value.(mqttSession)
		rec.User, rec.IP = session.user, session.ip
	}
	return rec
}

// MosquittoLog follows the local Mosquitto 2.x file with Unix timestamps.
// Only broker metadata is parsed. The collector never subscribes to topics.
func MosquittoLog(path string) func(context.Context, string, func(string, *event.Record) error) error {
	return func(ctx context.Context, cursor string, emit func(string, *event.Record) error) error {
		var parser mosquittoParser
		return tailLog(ctx, "mqtt", path, cursor, emit, parser.parse)
	}
}
