// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestContainerVolumeLifecycle(t *testing.T) {
	dir := t.TempDir()
	const ip = "192.168.10.71"
	password, err := initializeContainer(dir, ip)
	if err != nil || len(password) < 16 {
		t.Fatal("initialization failed", err)
	}
	cert := filepath.Join(dir, "private", "server", "cert.pem")
	before, err := os.ReadFile(cert)
	if err != nil {
		t.Fatal(err)
	}
	again, err := initializeContainer(dir, ip)
	if err != nil || again != password {
		t.Fatal("unexpected password rotation", err)
	}
	if _, err = initializeContainer(dir, "192.168.10.72"); err == nil {
		t.Fatal("changed IP accepted")
	}
	after, err := os.ReadFile(cert)
	if err != nil || string(before) != string(after) {
		t.Fatal("certificate replaced", err)
	}
	path := filepath.Join(dir, "private", "admin-password.txt")
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err = initializeContainer(dir, ip); err == nil {
		t.Fatal("partial installation replaced")
	}
	if err = os.Mkdir(filepath.Join(dir, "state"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(filepath.Join(dir, "private"), filepath.Join(dir, "saved")); err != nil {
		t.Fatal(err)
	}
	if _, err = initializeContainer(dir, ip); err == nil {
		t.Fatal("state without private keys accepted")
	}
}
func TestContainerRequiresExplicitLANAddress(t *testing.T) {
	for _, ip := range []string{"", "localhost", "0.0.0.0", "127.0.0.1", "::1", "fc00::1", "203.0.113.1", "169.254.169.254", "10.0.0.4:9443"} {
		t.Setenv("ARGUSWACHT_LAN_IP", ip)
		if err := run(t.Context(), []string{"container"}, io.Discard); err == nil {
			t.Fatal(ip)
		}
	}
}
