// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package remote

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/policy"
	"golang.org/x/crypto/ssh"
)

func TestSSHHostPresenceRequiresFreshReply(t *testing.T) {
	socket, target := fakeServer(t, testSigner(t), testSigner(t))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	client, err := handshake(ctx, socket, target)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	replies := 0
	client.onReply = func() { replies++ }
	if _, err := client.Execute(ctx, "unreadable"); !errors.Is(err, errCommand) || replies != 2 {
		t.Fatalf("unreadable log: err=%v replies=%d", err, replies)
	}
	if _, err := client.Execute(ctx, "read"); err != nil || replies != 4 {
		t.Fatalf("successful read: err=%v replies=%d", err, replies)
	}
	_ = client.Close()
	if _, err := client.Execute(ctx, "read"); err == nil || replies != 4 {
		t.Fatalf("disconnected session: err=%v replies=%d", err, replies)
	}
}

func TestSSHHostPresenceActiveWorkerOnly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg, err := control.Open("", nil, "", false)
		if err != nil {
			t.Fatal(err)
		}
		reg := control.Registration{
			Host:   policy.Host{Name: "gw", Platform: "linux", Allow: []policy.Grant{}},
			Method: "ssh", Address: "10.1.2.3", Port: 22, Account: "reader",
			Fingerprint: ssh.FingerprintSHA256(testSigner(t).PublicKey()),
		}
		if _, err := cfg.Configure(control.ServerChange{Revision: cfg.View().Revision, Operation: "create", Server: reg}, nil); err != nil {
			t.Fatal(err)
		}
		disable := func(keys ...string) {
			t.Helper()
			if err := cfg.Update(control.Patch{Revision: cfg.View().Revision, Disabled: &keys}); err != nil {
				t.Fatal(err)
			}
		}
		disable()
		target, ok := cfg.Targets()["gw"]
		if !ok {
			t.Fatal("missing active SSH target")
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		count := 0
		notify := func(host string, instance int, at time.Time) {
			count++
			if host != target.Name || instance != target.Generation || !at.Equal(time.Now()) {
				t.Errorf("unexpected contact %s/%d at %v", host, instance, at)
			}
		}
		reply := hostPresence(ctx, cfg, target, notify)
		reply()
		time.Sleep(4 * time.Second)
		reply()
		if count != 1 {
			t.Fatalf("unthrottled replies: %d", count)
		}
		time.Sleep(time.Second)
		reply()
		if count != 2 {
			t.Fatal("active connection did not refresh")
		}
		time.Sleep(6 * time.Second)
		stale := target
		stale.Generation++
		hostPresence(ctx, cfg, stale, notify)()
		cancel()
		reply()
		disable("gw")
		hostPresence(t.Context(), cfg, target, notify)()
		if count != 2 {
			t.Fatal("stale worker refreshed reachability")
		}
	})
}
