// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package users

import (
	"bytes"
	"crypto/sha256"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestAppDevicePersistenceAndExpiry(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "users")
	s := openTest(t, dir, "chief", first)
	actor := login(t, s, "chief", first)
	now := time.Now().UTC().Truncate(time.Second)
	token := "mock app credential never to be stored in a file"
	hash := sha256.Sum256([]byte(token))
	device, err := s.RegisterApp(actor, "Wache 1", hash, now)
	if err != nil || !device.CreatedAt.Equal(now) || !device.ExpiresAt.Equal(now.Add(30*24*time.Hour)) {
		t.Fatal("missing device")
	}
	info, err := os.Lstat(s.devicesPath)
	if err != nil || !info.Mode().IsRegular() || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatal("device permissions")
	}
	raw, err := os.ReadFile(s.devicesPath)
	if err != nil || bytes.Contains(raw, []byte(token)) {
		t.Fatal("plaintext token")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openTest(t, dir, "", "")
	u, id, err := s.AppSession(hash, device.ExpiresAt.Add(-time.Nanosecond))
	if err != nil || u != actor || id != device.ID {
		t.Fatal("session not persisted")
	}
	if _, _, err = s.AppSession(hash, device.ExpiresAt); err != ErrCredentials {
		t.Fatal("expired session accepted")
	}
	if ok, err := s.AlarmDeviceActive(id, device.ExpiresAt.Add(-time.Nanosecond)); !ok || err != nil {
		t.Fatal("registered owner cannot receive alarms")
	}
	if ok, err := s.AlarmDeviceActive(id, device.ExpiresAt); ok || err != nil {
		t.Fatal("expired receiver retained")
	}
	if ds, err := s.AppDevices(actor, device.ExpiresAt); err != nil || len(ds) != 0 {
		t.Fatal("expired device in list")
	}
	if _, err := s.RegisterApp(actor, "Neu", sha256.Sum256([]byte("next")), device.ExpiresAt); err != nil {
		t.Fatal(err)
	}
	if ds, err := s.readDevices(); err != nil || len(ds) != 1 {
		t.Fatal("expired session retained")
	}
}

func TestAppDeviceAccountInvalidation(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "users")
	s := openTest(t, dir, "chief", first)
	other := openTest(t, dir, "", "")
	owner := login(t, s, "chief", first)
	now := time.Now().UTC()
	ownerHash := sha256.Sum256([]byte("owner"))
	if _, err := s.RegisterApp(owner, "Tablet", ownerHash, now); err != nil {
		t.Fatal(err)
	}
	create := Change{Operation: "create", Role: Viewer, Username: "shift", Password: first}
	if err := other.Apply(owner, create); err != nil {
		t.Fatal(err)
	}
	for _, change := range []Change{
		{Operation: "role", Role: Admin, Username: "shift"},
		{Operation: "reset", Username: "shift", Password: first},
		{Operation: "disable", Username: "shift"},
		{Operation: "delete", Username: "shift"},
	} {
		actor, err := s.Lookup("shift")
		if err != nil {
			t.Fatal(err)
		}
		key := sha256.Sum256([]byte(change.Operation))
		device, err := s.RegisterApp(actor, "Telefon", key, now)
		if err != nil {
			t.Fatal(err)
		}
		if ok, err := s.AlarmDeviceActive(device.ID, now); err != nil || ok != (actor.Role == Admin) {
			t.Fatal("wrong receiver permissions")
		}
		before, err := os.ReadFile(s.devicesPath)
		if err != nil {
			t.Fatal(err)
		}
		if err = other.Apply(owner, change); err != nil {
			t.Fatal(err)
		}
		if change.Operation == "disable" {
			if err = other.Apply(owner, Change{Operation: "enable", Username: "shift"}); err != nil {
				t.Fatal(err)
			}
		}
		if change.Operation == "delete" {
			if err = other.Apply(owner, create); err != nil {
				t.Fatal(err)
			}
		}
		saved, err := os.ReadFile(s.devicesPath)
		if err != nil || bytes.Contains(saved, []byte("Telefon")) {
			t.Fatal("changed account retained device on disk")
		}
		// Even an obsolete devices file restored from backup cannot override a new user version.
		if err = os.WriteFile(s.devicesPath, before, 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, err = s.AppSession(key, now); err != ErrCredentials {
			t.Error("obsolete session accepted after", change.Operation)
		}
		if ok, err := s.AlarmDeviceActive(device.ID, now); err != nil || ok {
			t.Error("obsolete receiver accepted after", change.Operation)
		}
		if _, err = s.RegisterApp(actor, "Veraltet", key, now); err != ErrCredentials {
			t.Error("obsolete invitation accepted after", change.Operation)
		}
		if err = os.WriteFile(s.devicesPath, saved, 0600); err != nil {
			t.Fatal(err)
		}
		if u, _, err := s.AppSession(ownerHash, now); err != nil || u != owner {
			t.Error("unrelated device invalidated")
		}
	}
	if err := other.ResetPassword(owner, first); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AppSession(ownerHash, now); err != ErrCredentials {
		t.Fatal("CLI reset retained app session")
	}
	if list, err := s.readDevices(); err != nil || len(list) != 0 {
		t.Fatal("last device not removed")
	}
}

func TestAppDeviceConcurrentRegistration(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "users")
	s := openTest(t, dir, "chief", first)
	other := openTest(t, dir, "", "")
	actor := login(t, s, "chief", first)
	now := time.Now()
	status := make(chan error, 8)
	for i := range cap(status) {
		go func() {
			store := []*Store{s, other}[i%2]
			_, err := store.RegisterApp(actor, "Test", sha256.Sum256([]byte{byte(i)}), now)
			status <- err
		}()
	}
	for range cap(status) {
		if err := <-status; err != nil {
			t.Fatal(err)
		}
	}
	if ds, err := s.AppDevices(actor, now); err != nil || len(ds) != cap(status) {
		t.Fatal("concurrent update lost")
	}
}

func TestAppDeviceInvalidStorage(t *testing.T) {
	for _, name := range []string{"", " ", " x", "x\r", "x\n", "x\u202e", strings.Repeat("x", 65)} {
		if ValidDeviceName(name) {
			t.Error("unsafe device name")
		}
	}
	s := openTest(t, filepath.Join(t.TempDir(), "users"), "chief", first)
	owner := login(t, s, "chief", first)
	hash := sha256.Sum256([]byte("credential"))
	now := time.Now()
	if _, err := s.RegisterApp(owner, "Station", hash, now); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(s.devicesPath, 0644); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.AppSession(hash, now); err != ErrStorage {
			t.Error("accepted public file")
		}
		if err := os.Chmod(s.devicesPath, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(s.devicesPath, []byte("null"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RegisterApp(owner, "Station", hash, now); err != ErrStorage {
		t.Fatal("silently replaced corrupt file")
	}
	if err := s.ResetPassword(owner, second); err != nil {
		t.Fatal("malformed file blocked recovery")
	}
}

func TestTokenLifetimesAndIsolation(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "users")
	store := openTest(t, dir, "chief", first)
	actor := login(t, store, "chief", first)
	now := time.Now().UTC().Truncate(time.Second)
	hash := sha256.Sum256([]byte("permanent access"))
	permanent, err := store.RegisterToken(actor, "Panel", hash, now, ReadToken, 0)
	if err != nil || !permanent.Unlimited || !permanent.ExpiresAt.IsZero() {
		t.Fatal("unlimited token not recorded")
	}
	expiredHash := sha256.Sum256([]byte("expires tomorrow"))
	short, err := store.RegisterToken(actor, "Test", expiredHash, now, WriteToken, 1)
	if err != nil || !short.ExpiresAt.Equal(now.Add(24*time.Hour)) {
		t.Fatal("wrong deadline")
	}
	if _, _, err := store.TokenSession(expiredHash, short.ExpiresAt); err != ErrCredentials {
		t.Fatal("expired token accepted")
	}
	if list, err := store.AppDevices(actor, now); err != nil || len(list) != 0 {
		t.Fatal("token listed as an app")
	}
	if err := store.RevokeApp(actor, permanent.ID); err != ErrForbidden {
		t.Fatal("cross-purpose deletion")
	}
	if _, _, err := store.AppSession(hash, now); err != ErrCredentials {
		t.Fatal("token accepted as an app credential")
	}
	fresh := openTest(t, dir, "chief", first)
	future := now.AddDate(20, 0, 0)
	if u, scope, err := fresh.TokenSession(hash, future); err != nil || u != actor || scope != ReadToken {
		t.Fatal("permanent token lost on reopening")
	}
	if items, err := fresh.Tokens(actor, future); err != nil || len(items) != 1 || items[0].ID != permanent.ID {
		t.Fatal("unexpected list")
	}
	if err := store.RevokeToken(actor, permanent.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := fresh.TokenSession(hash, future); err != ErrCredentials {
		t.Fatal("revocation not visible")
	}
	for _, bad := range []AppDevice{
		{CreatedAt: now, Scope: ReadToken},
		{CreatedAt: now, Unlimited: true},
		{CreatedAt: now, Unlimited: true, ExpiresAt: now.Add(time.Hour), Scope: ReadToken},
	} {
		if bad.validExpiry() {
			t.Fatal("bad dates accepted as unlimited")
		}
	}
}
