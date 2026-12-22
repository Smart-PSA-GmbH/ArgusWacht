// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package remote

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/control"
	"golang.org/x/crypto/ssh"
)

func testSigner(t *testing.T) ssh.Signer {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

func TestPrivateEndpoints(t *testing.T) {
	private := netip.MustParseAddr("10.2.3.4")
	for _, tc := range []struct{ ip, expected string }{
		{"10.2.3.4", "10.2.3.4:2222"}, {"::ffff:192.168.3.2", "192.168.3.2:2222"}, {"fd00::7", "[fd00::7]:2222"},
	} {
		addr, err := privateEndpoint([]netip.Addr{netip.MustParseAddr(tc.ip)}, 2222)
		if err != nil || addr != tc.expected {
			t.Fatalf("%v, %v", addr, err)
		}
	}
	for _, s := range []string{"127.0.0.1", "::1", "::ffff:127.0.0.1", "0.0.0.0", "169.254.169.254", "fe80::1", "fd00::1%lo", "192.0.2.1", "2001:db8::1"} {
		if _, err := privateEndpoint([]netip.Addr{private, netip.MustParseAddr(s)}, 22); err != errAddress {
			t.Errorf("accepted mixed list containing %s", s)
		}
	}
	target := control.Target{Account: "reader", Signer: testSigner(t), Fingerprint: "unused", Address: "127.0.0.1", Port: 22}
	if c, err := Dial(context.Background(), target); c != nil || err != errAddress {
		t.Errorf("loopback: %v", err)
	}
	if fp, err := Identify(context.Background(), target.Address, target.Port); fp != "" || err != errAddress {
		t.Errorf("identification allowed loopback: %v", err)
	}
}

// A real TCP loopback pair avoids the symmetric version-exchange deadlock
// of unbuffered net.Pipe. No test server is reachable from another machine.
func localSockets(t *testing.T) (net.Conn, net.Conn) {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	client, err := net.DialTimeout("tcp4", l.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	server, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Close() })
	return client, server
}

func fakeServer(t *testing.T, host, authorized ssh.Signer) (net.Conn, control.Target) {
	t.Helper()
	client, server := localSockets(t)
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(m ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if m.User() != "reader" || !bytes.Equal(key.Marshal(), authorized.PublicKey().Marshal()) {
			return nil, errors.New("secret account")
		}
		return nil, nil
	}}
	cfg.AddHostKey(host)
	go func() {
		conn, channels, requests, err := ssh.NewServerConn(server, cfg)
		if err != nil {
			return
		}
		defer conn.Close()
		go ssh.DiscardRequests(requests)
		for pending := range channels {
			ch, reqs, err := pending.Accept()
			if err != nil {
				return
			}
			req := <-reqs
			var exec struct{ Command string }
			if req == nil || req.Type != "exec" || ssh.Unmarshal(req.Payload, &exec) != nil {
				ch.Close()
				return
			}
			req.Reply(true, nil)
			io.WriteString(ch.Stderr(), "secret diagnostic")
			var status uint32
			switch exec.Command {
			case "read":
				ch.Write([]byte{0xff, 0xfe, 'A', 0})
			case "oversized":
				buf := make([]byte, 32<<10)
				for i := 0; i <= maxOutput; i += len(buf) {
					if _, err := ch.Write(buf); err != nil {
						return
					}
				}
			case "wait":
				ssh.DiscardRequests(reqs)
				return
			default:
				io.WriteString(ch, "secret output")
				status = 1
			}
			ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status}))
			ch.Close()
		}
	}()
	return client, control.Target{Account: "reader", Signer: authorized, Fingerprint: ssh.FingerprintSHA256(host.PublicKey())}
}

func TestSSHRead(t *testing.T) {
	socket, target := fakeServer(t, testSigner(t), testSigner(t))
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	c, err := handshake(ctx, socket, target)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for range 2 {
		data, err := c.Execute(ctx, "read")
		if err != nil || !bytes.Equal(data, []byte{0xff, 0xfe, 'A', 0}) {
			t.Fatalf("unexpected result %q, %v", data, err)
		}
	}
	if data, err := c.Execute(ctx, "secret command"); err == nil || data != nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("unsanitized output: %v", err)
	}
	if data, err := c.Execute(ctx, "oversized"); err == nil || data != nil || !strings.Contains(err.Error(), "8 MiB") {
		t.Fatalf("size limit: %v", err)
	}
}

func TestSSHPinningAndAuthentication(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, kind := range []string{"wrong-key", "wrong-client", "non-ed25519"} {
		host := testSigner(t)
		if kind == "non-ed25519" {
			key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			if err != nil {
				t.Fatal(err)
			}
			host, err = ssh.NewSignerFromKey(key)
			if err != nil {
				t.Fatal(err)
			}
		}
		socket, target := fakeServer(t, host, testSigner(t))
		switch kind {
		case "wrong-key":
			target.Fingerprint = ssh.FingerprintSHA256(testSigner(t).PublicKey())
		case "wrong-client":
			target.Signer = testSigner(t)
		}
		if c, err := handshake(ctx, socket, target); c != nil || err == nil || ctx.Err() != nil || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), target.Fingerprint) {
			t.Fatalf("%s: %v", kind, err)
		}
	}
}

// Record authentication methods (including "none"), so tests can verify that
// identification and failed host verification stop before user authentication.
func passwordServer(t *testing.T, host ssh.Signer) (net.Conn, func(...string)) {
	t.Helper()
	client, server := localSockets(t)
	var methods []string
	cfg := &ssh.ServerConfig{
		AuthLogCallback: func(_ ssh.ConnMetadata, method string, _ error) {
			methods = append(methods, method)
		},
		PasswordCallback: func(m ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if m.User() != "reader" || string(pass) != "  test secret  " {
				return nil, errors.New("private account diagnostic")
			}
			return nil, nil
		},
	}
	cfg.AddHostKey(host)
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, _, _, err := ssh.NewServerConn(server, cfg)
		if err == nil {
			_ = conn.Close()
		}
	}()
	return client, func(expected ...string) {
		t.Helper()
		select {
		case <-done:
			if !slices.Equal(methods, expected) {
				t.Fatalf("SSH authentication methods %v, want %v", methods, expected)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("SSH test server still waiting for handshake")
		}
	}
}

func TestSSHIdentifyWithoutLogin(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	host := testSigner(t)
	socket, check := passwordServer(t, host)
	fp, err := identify(ctx, socket)
	if err != nil || fp != ssh.FingerprintSHA256(host.PublicKey()) {
		t.Fatalf("unexpected identification result: %v", err)
	}
	check()

	socket, _ = localSockets(t)
	short, stop := context.WithTimeout(ctx, 100*time.Millisecond)
	defer stop()
	if fp, err := identify(short, socket); fp != "" || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("identification timeout: %v", err)
	}
}

func TestSSHPassword(t *testing.T) {
	host := testSigner(t)
	for _, tc := range []struct {
		kind    string
		wantErr error
		attempt bool
	}{
		{"success", nil, true},
		{"wrong-password", errPassword, true},
		{"wrong-host", errHostKey, false},
		{"no-pin", errAccess, false},
		{"windows", errAccess, false},
		{"both-methods", errAccess, false},
		{"no-method", errAccess, false},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			target := control.Target{
				Platform: "linux", Account: "reader", Password: "  test secret  ",
				Fingerprint: ssh.FingerprintSHA256(host.PublicKey()),
			}
			switch tc.kind {
			case "wrong-password":
				target.Password = "wrong secret"
			case "wrong-host":
				target.Fingerprint = ssh.FingerprintSHA256(testSigner(t).PublicKey())
			case "no-pin":
				target.Fingerprint = ""
			case "windows":
				target.Platform = "windows"
			case "both-methods":
				target.Signer = testSigner(t)
			case "no-method":
				target.Password = ""
			}
			socket, check := passwordServer(t, host)
			client, err := handshake(ctx, socket, target)
			if client != nil {
				_ = client.Close()
			}
			if err != tc.wantErr || (client == nil) != (err != nil) {
				t.Fatalf("unexpected SSH result: %v", err)
			}
			if tc.attempt {
				check("none", "password")
			} else {
				check()
			}
		})
	}
}

func TestSSHPasswordInterruptedAfterSend(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	host := testSigner(t)
	client, server := localSockets(t)
	release := make(chan struct{})
	defer close(release)
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) {
			cancel()
			<-release
			return nil, errors.New("private account diagnostic")
		},
	}
	cfg.AddHostKey(host)
	go func() { _, _, _, _ = ssh.NewServerConn(server, cfg) }()
	target := control.Target{
		Platform: "linux", Account: "reader", Password: "test secret",
		Fingerprint: ssh.FingerprintSHA256(host.PublicKey()),
	}
	if c, err := handshake(ctx, client, target); c != nil || !errors.Is(err, errPassword) || !errors.Is(err, context.Canceled) {
		t.Fatalf("interrupted password attempt: %v", err)
	}
}

func TestSSHPasswordMethodUnavailable(t *testing.T) {
	host := testSigner(t)
	for _, allowNone := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		client, server := localSockets(t)
		cfg := &ssh.ServerConfig{
			NoClientAuth: allowNone,
			PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) {
				return nil, errors.New("unexpected public key")
			},
		}
		cfg.AddHostKey(host)
		go func() {
			conn, _, _, err := ssh.NewServerConn(server, cfg)
			if err == nil {
				_ = conn.Close()
			}
		}()
		target := control.Target{
			Platform: "linux", Account: "reader", Password: "test secret",
			Fingerprint: ssh.FingerprintSHA256(host.PublicKey()),
		}
		c, err := handshake(ctx, client, target)
		cancel()
		if c != nil || err != errPassword {
			t.Fatalf("server without password support (none=%t): %v", allowNone, err)
		}
	}
}

func TestSSHDeadline(t *testing.T) {
	socket, _ := localSockets(t)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := handshake(ctx, socket, control.Target{Account: "reader", Signer: testSigner(t), Fingerprint: "unused"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	socket, target := fakeServer(t, testSigner(t), testSigner(t))
	ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := handshake(ctx, socket, target)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel = context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	if _, err := c.Execute(ctx, "wait"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}
