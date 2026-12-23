// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

const exampleLogMounts = `26 21 0:80 / / ro,relatime - overlay overlay rw
27 26 8:16 /logs /var/log ro,relatime - ext4 /dev/x ro
28 27 8:16 /exports /var/log/smart-psa ro,nosuid,relatime - ext4 /dev/x rw
29 27 8:16 /events /var/log/smart-psa/keycloak.jsonl rw,relatime - ext4 /dev/x rw
30 27 8:16 /web /var/log/nginx ro,relatime - ext4 /dev/x ro
31 27 8:16 /broker /var/log/mosquitto/mosquitto.log ro - ext4 /dev/x rw
32 27 8:16 /bans /var/log/fail2ban.log rw - ext4 /dev/x ro`

func TestContainerClientMountPolicy(t *testing.T) {
	mounts := logMounts(exampleLogMounts)
	for _, id := range []string{"json", "docker", "kubernetes", "mqtt", "nginx"} {
		if !mountedSource(id, mounts, func(string) bool { return true }) {
			t.Errorf("%s refused", id)
		}
	}
	for _, id := range []string{"native", "apache", "keycloak", "fail2ban", "auto", "ipban", "shell", "../../../test"} {
		if mountedSource(id, mounts, func(string) bool { return true }) {
			t.Errorf("%s allowed", id)
		}
	}
	for _, absent := range []string{"access.log", "error.log"} {
		if mountedSource("nginx", mounts, func(file string) bool { return filepath.Base(file) != absent }) {
			t.Errorf("nginx without %s accepted", absent)
		}
	}
	if mountedSource("mqtt", mounts, func(string) bool { return false }) {
		t.Error("unreadable log offered for setup")
	}
	if mountedSource("docker", logMounts(""), nil) {
		t.Error("a missing mount table must not imply consent to read logs")
	}
}

func TestContainerReadableLog(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "docker.jsonl")
	if readableLog(dir) || readableLog(file) {
		t.Fatal("only readable regular files may be offered")
	}
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if !readableLog(file) {
		t.Fatal("empty log refused")
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(file, link); err != nil {
		t.Skip(err)
	}
	if readableLog(link) {
		t.Error("symlink accepted")
	}
}

func TestContainerClientStoredConfiguration(t *testing.T) {
	valid := installation{Role: "client", Server: "zentrale.example", Sources: "mqtt,docker"}
	mounts := logMounts(exampleLogMounts)
	if err := validateContainerClient(&valid, mounts); err != nil || valid.Server != "zentrale.example:9443" {
		t.Fatalf("valid role: %#v, %v", valid, err)
	}
	for _, selection := range []string{"", "native", "native,mqtt", "auto", "docker,docker", "mqtt,keycloak", "docker,ipban"} {
		c := valid
		c.Sources = selection
		if err := validateContainerClient(&c, mounts); err == nil {
			t.Errorf("unsupported or unmounted input accepted: %s", selection)
		}
	}
	for _, c := range []installation{
		{Role: "server", Server: "zentrale.example", Web: 8788},
		{Role: "client", Server: "https://zentrale.example", Sources: "mqtt"},
		{Role: "client", Server: "zentrale.example", Sources: "mqtt", Web: 8788},
	} {
		if err := validateContainerClient(&c, mounts); err == nil {
			t.Errorf("invalid client accepted: %#v", c)
		}
	}
}

func TestContainerClientProbeLifecycle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Docker client requires a Linux container")
	}
	t.Chdir(t.TempDir())
	dir := fmt.Sprintf("probe-%d", os.Getpid())
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	check := func(want bool) {
		t.Helper()
		if err := checkContainerClient(t.Context(), dir); (err == nil) != want {
			t.Fatalf("want live=%t, err=%v", want, err)
		}
	}
	check(false)
	listener, err := net.Listen("unix", clientProbePath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	var last atomic.Pointer[time.Time]
	go serveClientProbe(listener, &last)
	check(false)
	now := time.Now()
	last.Store(&now)
	check(true)
	expired := now.Add(-time.Minute)
	last.Store(&expired)
	check(false)
	last.Store(&now)
	check(true)
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	check(false)
}
