// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"feuerwache.local/monitor/internal/event"
)

// DockerStream consumes trusted JSON Lines from docker events --format '{{json .}}'.
// The producer owns replay. No Docker API credentials or socket are needed here.
func DockerStream(r io.Reader) func(context.Context, string, func(string, *event.Record) error) error {
	return func(ctx context.Context, cursor string, emit func(string, *event.Record) error) error {
		if cursor != "" || r == nil {
			return errors.New("ungültige Eingabe oder Leseposition für Docker-Ereignisse")
		}
		if closer, ok := r.(io.ReadCloser); ok {
			stop := context.AfterFunc(ctx, func() { closer.Close() })
			defer stop()
		}
		scanner := bufio.NewScanner(r)
		scanner.Buffer(make([]byte, 8192), 1<<20)
		for line := 1; ctx.Err() == nil && scanner.Scan(); line++ {
			if err := ctx.Err(); err != nil {
				return err
			}
			record, ok := dockerEvent(scanner.Bytes())
			if !ok {
				return fmt.Errorf("ungültiges Docker-Ereignis in Zeile %d", line)
			}
			if record != nil {
				if err := emit("", record); err != nil {
					return err
				}
			}
		}
		if ctx.Err() == nil && scanner.Err() != nil {
			return errors.New("Docker-Ereignisse nicht lesbar oder Zeile zu lang")
		}
		return ctx.Err()
	}
}

func dockerEvent(line []byte) (*event.Record, bool) {
	var msg struct {
		Type, Action string
		Actor        struct {
			ID         string
			Attributes map[string]json.RawMessage
		}
		Time     int64 `json:"time"`
		TimeNano int64 `json:"timeNano"`
	}
	if !utf8.Valid(line) || json.Unmarshal(line, &msg) != nil || msg.Type == "" {
		return nil, false
	}
	if msg.Type != "container" {
		return nil, true
	}
	if msg.Action == "" {
		return nil, false
	}
	// Docker can append the complete command to exec events. Keep only the
	// operation, including in the replay key. Clone to release the suffix.
	action, _, suffix := strings.Cut(msg.Action, ":")
	if suffix {
		switch action {
		case "exec_create", "exec_start", "exec_die":
			action = strings.Clone(action)
		default:
			return nil, true
		}
	}
	if !event.ValidDockerAction(action) {
		return nil, true
	}
	var scope string
	// Docker labels are case sensitive. An unrelated "Name" label must not
	// override the engine's exact "name" attribute.
	if name, ok := msg.Actor.Attributes["name"]; ok && json.Unmarshal(name, &scope) != nil {
		return nil, false
	}
	if scope == "" {
		scope = msg.Actor.ID
	}
	if !event.ValidDocker(action, scope) || msg.Time < 0 || msg.TimeNano < 0 || (msg.Time == 0 && msg.TimeNano == 0) {
		return nil, false
	}
	when := time.Unix(msg.Time, 0).UTC()
	if msg.TimeNano > 0 {
		when = time.Unix(0, msg.TimeNano).UTC()
	}
	if when.Year() < 1970 || when.Year() > 9999 {
		return nil, false
	}
	// The actor is the container, not the authenticated account. Success
	// means the event occurred, independent of the process exit code.
	key, _ := json.Marshal([]any{when, msg.Actor.ID, scope, action})
	return &event.Record{
		ID: fmt.Sprintf("docker-%x", sha256.Sum256(key)), Time: when,
		Service: "docker", Action: action, Scope: scope, Success: true,
	}, true
}
