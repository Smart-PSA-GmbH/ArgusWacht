// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package remote

import (
	"bytes"
	"context"
	"errors"
	"time"

	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/source"
)

var (
	errJournalEmpty  = errors.New("SSH-Anmeldung erfolgreich. Das Systemjournal liefert keine Einträge. Leserechte des Dienstkontos und vorhandene Journaldaten prüfen.")
	errJournalFormat = errors.New("SSH-Anmeldung erfolgreich. Die Ausgabe von journalctl enthält keine gültige JSON-Leseposition. Version und zusätzliche Shell-Ausgaben prüfen.")
	errJournalBinary = errors.New("SSH-Anmeldung erfolgreich. /usr/bin/journalctl wurde nicht gefunden oder ist für das Dienstkonto nicht ausführbar.")
	errJournalQuery  = errors.New("SSH-Anmeldung erfolgreich. journalctl konnte das Systemjournal nicht abfragen. Leserechte und Unterstützung von --output-fields prüfen.")
)

// Check validates the saved SSH identity and read permission with one
// bookmark query. No cursor advances and no event enters the monitor.
func Check(ctx context.Context, t control.Target) error {
	ctx, cancel := context.WithTimeout(ctx, 16*time.Second)
	defer cancel()
	client, err := Dial(ctx, t)
	if err != nil {
		return err
	}
	defer client.Close()
	return checkLogAccess(ctx, t.Platform, client.Execute)
}

func checkLogAccess(ctx context.Context, platform string, execute func(context.Context, string) ([]byte, error)) error {
	var queryErr error
	query := func(ctx context.Context, command string) ([]byte, error) {
		out, err := execute(ctx, command)
		if platform == "linux" {
			switch {
			case errors.Is(err, errJournalBinary):
				queryErr = errJournalBinary
			case err != nil:
				queryErr = errJournalQuery
			case len(bytes.TrimSpace(out)) == 0:
				queryErr = errJournalEmpty
			default:
				queryErr = errJournalFormat
			}
		}
		return out, err
	}
	_, err := source.PollRemote(ctx, platform, "", func(string, *event.Record) error { return nil }, query)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return errors.Join(errCommand, queryErr)
	}
	return nil
}

// Status messages are fixed strings. Remote output and transport diagnostics
// must not be copied to the dashboard or used as outgoing messages.
func AccessError(err error) string {
	for _, cause := range []error{errJournalEmpty, errJournalFormat, errJournalBinary, errJournalQuery} {
		if errors.Is(err, cause) {
			return cause.Error()
		}
	}
	switch {
	case errors.Is(err, errPassword):
		return "SSH-Passwortanmeldung fehlgeschlagen. Dienstkonto, Passwort und Anmeldeverfahren prüfen."
	case errors.Is(err, errHostKey):
		return "Der SSH-Hostschlüssel hat sich geändert. Serveridentität prüfen."
	case errors.Is(err, errKeyRejected), errors.Is(err, errKeyUnavailable), errors.Is(err, errKeyPartial):
		return err.Error()
	case errors.Is(err, errAddress), errors.Is(err, errPublicAddress), errors.Is(err, errPublicApproval):
		return err.Error()
	case errors.Is(err, errCommand):
		return "SSH-Anmeldung erfolgreich, aber das Systemprotokoll ist nicht lesbar. Leserechte prüfen."
	case errors.Is(err, context.DeadlineExceeded):
		return "Zeitüberschreitung beim SSH-Zugriff."
	default:
		return "SSH-Verbindung fehlgeschlagen. Adresse, Port, Hostschlüssel und Dienstkonto prüfen."
	}
}
