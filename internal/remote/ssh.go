// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package remote

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"feuerwache.local/monitor/internal/control"
	"golang.org/x/crypto/ssh"
)

const (
	dialTimeout    = 12 * time.Second
	commandTimeout = 30 * time.Second
	maxOutput      = 8 << 20
)

var (
	errAddress        = errors.New("Die DNS-Antwort ist für ein LAN-Ziel nicht zulässig. Private IP-Adresse eintragen oder DNS-Einträge prüfen.")
	errPublicAddress  = errors.New("Externe SSH-Ziele dürfen ausschließlich reguläre öffentliche IP-Adressen liefern. DNS und Freigabe prüfen.")
	errPublicApproval = errors.New("Dieses SSH-Ziel hat eine öffentliche Adresse. Unter „Server bearbeiten“ die Option „Öffentliches SSH-Ziel“ für diesen Server aktivieren.")
	errPort           = errors.New("SSH-Port muss zwischen 1 und 65535 liegen")
	errAccess         = errors.New("SSH-Zugang unvollständig oder ungültig")
	errHostKey        = errors.New("SSH-Hostschlüssel stimmt nicht mit der hinterlegten Identität überein")
	errKeyRejected    = errors.New("Serveridentität bestätigt. SSH-Anmeldeschlüssel abgelehnt. Dienstkonto und öffentlichen Schlüssel unter „Einrichten“ mit authorized_keys auf dem Server abgleichen.")
	errKeyUnavailable = errors.New("Serveridentität bestätigt. Der SSH-Server bietet für dieses Konto keine Schlüsselanmeldung an.")
	errKeyPartial     = errors.New("Serveridentität bestätigt. Der Anmeldeschlüssel wurde akzeptiert, aber der Server verlangt eine weitere Anmeldemethode.")
	errPassword       = errors.New("SSH-Passwortanmeldung fehlgeschlagen. SSH-Anmeldeverfahren und Zugangsdaten prüfen und Überwachung erneut einschalten.")
	errCommand        = errors.New("SSH-Protokollabfrage fehlgeschlagen")
)

type Client struct {
	conn    *ssh.Client
	onReply func()
}

// Some LAN resolvers return a private IPv4 and a global IPv6 for one host.
// In that case dial only the checked IPv4 literal, never a public fallback.
func privateEndpoint(ips []netip.Addr, port int) (string, error) {
	if len(ips) == 0 || port < 1 || port > 65535 {
		return "", errAddress
	}
	var privateV4 netip.Addr
	hasGlobalV6 := false
	for _, ip := range ips {
		if ip.Zone() != "" {
			return "", errAddress
		}
		ip = ip.Unmap()
		switch {
		case ip.IsPrivate():
			if ip.Is4() && !privateV4.IsValid() {
				privateV4 = ip
			}
		case ip.Is6() && control.PublicSSHAddress(ip):
			hasGlobalV6 = true
		default:
			return "", errAddress
		}
	}
	selected := ips[0].Unmap()
	if hasGlobalV6 {
		if !privateV4.IsValid() {
			return "", errAddress
		}
		selected = privateV4
	}
	return netip.AddrPortFrom(selected, uint16(port)).String(), nil
}

func publicEndpoint(ips []netip.Addr, port int) (string, error) {
	if port < 1 || port > 65535 {
		return "", errPort
	}
	if len(ips) == 0 {
		return "", errPublicAddress
	}
	for _, ip := range ips {
		if !control.PublicSSHAddress(ip) {
			return "", errPublicAddress
		}
	}
	return netip.AddrPortFrom(ips[0].Unmap(), uint16(port)).String(), nil
}

// A name explicitly approved for external use must never fall back to LAN.
func sshEndpoint(ips []netip.Addr, port int, public bool) (string, error) {
	if public {
		return publicEndpoint(ips, port)
	}
	addr, err := privateEndpoint(ips, port)
	if err != nil {
		if _, publicErr := publicEndpoint(ips, port); publicErr == nil {
			return "", errPublicApproval
		}
	}
	return addr, err
}

func dialSocket(ctx context.Context, address string, port int, public bool) (net.Conn, error) {
	if port < 1 || port > 65535 {
		return nil, errPort
	}
	if address == "" {
		return nil, errors.New("SSH-Ziel fehlt")
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", address)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, errors.New("SSH-Ziel konnte nicht aufgelöst werden")
	}
	addr, err := sshEndpoint(ips, port, public)
	if err != nil {
		return nil, err
	}
	socket, err := new(net.Dialer).DialContext(ctx, "tcp", addr)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("SSH-Verbindung fehlgeschlagen. Zieladresse, Port und Firewall prüfen.")
	}
	return socket, nil
}

// Identify obtains an untrusted host key for independent confirmation. The
// callback aborts key exchange before SSH can request user authentication.
func Identify(ctx context.Context, address string, port int) (string, error) {
	return identifyEndpoint(ctx, address, port, false)
}

// IdentifyPublic is only for the exact hostname and port approved at startup.
func IdentifyPublic(ctx context.Context, address string, port int) (string, error) {
	return identifyEndpoint(ctx, address, port, true)
}

func identifyEndpoint(ctx context.Context, address string, port int, public bool) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	socket, err := dialSocket(ctx, address, port, public)
	if errors.Is(err, context.DeadlineExceeded) {
		return "", errors.New("Zeitüberschreitung beim SSH-Verbindungsaufbau. DNS, Port und Firewall prüfen.")
	}
	if err != nil {
		return "", err
	}
	fp, err := identify(ctx, socket)
	if errors.Is(err, context.DeadlineExceeded) {
		return "", errors.New("Zeitüberschreitung beim Abrufen des Ed25519-Hostschlüssels. SSH-Dienst prüfen.")
	}
	return fp, err
}

type observedKey string

func (observedKey) Error() string { return "SSH-Hostschlüssel empfangen" }

func identify(ctx context.Context, socket net.Conn) (string, error) {
	defer socket.Close()
	stop := context.AfterFunc(ctx, func() { _ = socket.Close() })
	defer stop()
	_, _, _, err := ssh.NewClientConn(socket, socket.RemoteAddr().String(), &ssh.ClientConfig{
		HostKeyAlgorithms: []string{ssh.KeyAlgoED25519},
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			if key.Type() != ssh.KeyAlgoED25519 {
				return errHostKey
			}
			return observedKey(ssh.FingerprintSHA256(key))
		},
	})
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	var key observedKey
	if !errors.As(err, &key) {
		return "", errors.New("Ed25519-Hostschlüssel konnte nicht abgerufen werden")
	}
	return string(key), nil
}

func validCredentials(target control.Target) bool {
	if target.Account == "" || target.Fingerprint == "" {
		return false
	}
	if target.Password != "" {
		return target.Platform == "linux" && target.Signer == nil
	}
	return target.Signer != nil
}

func Dial(ctx context.Context, target control.Target) (*Client, error) {
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	if !validCredentials(target) {
		return nil, errAccess
	}
	socket, err := dialSocket(ctx, target.Address, target.Port, target.Public)
	if err != nil {
		return nil, err
	}
	return handshake(ctx, socket, target)
}

// handshake takes ownership of the socket. Cancellation closes the socket
// even while the server is withholding its SSH identification or host key.
func handshake(ctx context.Context, socket net.Conn, target control.Target) (*Client, error) {
	if !validCredentials(target) {
		_ = socket.Close()
		return nil, errAccess
	}
	cfg := &ssh.ClientConfig{
		User:              target.Account,
		HostKeyAlgorithms: []string{ssh.KeyAlgoED25519},
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			if key.Type() != ssh.KeyAlgoED25519 || ssh.FingerprintSHA256(key) != target.Fingerprint {
				return errHostKey
			}
			return nil
		},
	}
	attempted := false
	if target.Password != "" {
		cfg.AuthCallback = func(info *ssh.ClientAuthContext) (ssh.AuthMethod, error) {
			if attempted || !slices.Contains(info.AllowedMethods, "password") {
				return nil, errPassword
			}
			attempted = true
			return ssh.Password(target.Password), nil
		}
	} else {
		cfg.AuthCallback = func(info *ssh.ClientAuthContext) (ssh.AuthMethod, error) {
			if slices.Contains(info.PartialSuccessMethods, "publickey") {
				return nil, errKeyPartial
			}
			if slices.Contains(info.TriedMethods, "publickey") {
				return nil, errKeyRejected
			}
			if !slices.Contains(info.AllowedMethods, "publickey") {
				return nil, errKeyUnavailable
			}
			return ssh.PublicKeys(target.Signer), nil
		}
	}
	stop := context.AfterFunc(ctx, func() { _ = socket.Close() })
	conn, chans, reqs, err := ssh.NewClientConn(socket, socket.RemoteAddr().String(), cfg)
	if !stop() || ctx.Err() != nil {
		_ = socket.Close()
		if attempted {
			// A timeout after sending credentials leaves the outcome unknown.
			// Pause automatic retries just as for an explicit rejection.
			return nil, errors.Join(errPassword, ctx.Err())
		}
		return nil, ctx.Err()
	}
	if err != nil {
		for _, cause := range []error{errHostKey, errKeyRejected, errKeyUnavailable, errKeyPartial} {
			if errors.Is(err, cause) {
				return nil, cause
			}
		}
		if attempted || errors.Is(err, errPassword) {
			return nil, errPassword
		}
		return nil, errors.New("SSH-Verbindungsaufbau fehlgeschlagen, Ed25519-Hostschlüssel und Dienstkonto prüfen")
	}
	if target.Password != "" && !attempted {
		// The server accepted SSH's initial "none" request.
		_ = conn.Close()
		return nil, errPassword
	}
	return &Client{conn: ssh.NewClient(conn, chans, reqs)}, nil
}

// Execute runs one collector command without a PTY. Closing the connection
// interrupts both session creation and command execution on cancellation.
func (c *Client) Execute(ctx context.Context, command string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	session, err := c.conn.NewSession()
	// A channel acknowledgement or explicit rejection is a fresh reply from
	// the authenticated peer, even if the command cannot read its log.
	var rejected *ssh.OpenChannelError
	if c.onReply != nil && ctx.Err() == nil && (err == nil || errors.As(err, &rejected)) {
		c.onReply()
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errCommand
	}
	defer session.Close()
	stdout, err := session.StdoutPipe()
	if err != nil {
		return nil, errCommand
	}
	session.Stderr = io.Discard
	if err = session.Start(command); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errCommand
	}
	data, readErr := io.ReadAll(io.LimitReader(stdout, maxOutput+1))
	if len(data) > maxOutput {
		_ = c.Close()
		return nil, errors.New("SSH-Protokollseite überschreitet 8 MiB")
	}
	err = session.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	// A long-running command may finish well after the channel opened.
	var exit *ssh.ExitError
	completed := err == nil || errors.As(err, &exit)
	if c.onReply != nil && completed {
		c.onReply()
	}
	if err != nil || readErr != nil {
		if strings.HasPrefix(command, "/usr/bin/journalctl ") && exit != nil && (exit.ExitStatus() == 126 || exit.ExitStatus() == 127) {
			return nil, errJournalBinary
		}
		return nil, errCommand
	}
	return data, nil
}

func (c *Client) Close() error {
	if err := c.conn.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		return errors.New("SSH-Verbindung konnte nicht geschlossen werden")
	}
	return nil
}
