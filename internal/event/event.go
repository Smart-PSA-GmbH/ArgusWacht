// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package event

import (
	"net/netip"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Record is a normalized authentication, application or protection event.
// The receiver assigns the host from the authenticated connection.
type Record struct {
	ID           string    `json:"id"`
	Time         time.Time `json:"time"`
	Service      string    `json:"service"`
	Action       string    `json:"action,omitempty"`
	User         string    `json:"user"`
	IP           string    `json:"ip,omitempty"`
	Scope        string    `json:"scope,omitempty"`
	Device       string    `json:"device,omitempty"`
	ClientID     string    `json:"client_id,omitempty"`
	Observed     bool      `json:"observed,omitempty"`
	Success      bool      `json:"success"`
	SSHKey       string    `json:"ssh_key,omitempty"`
	Session      string    `json:"session,omitempty"`
	SSHProcess   string    `json:"ssh_process,omitempty"`
	SudoFailures int       `json:"sudo_failures,omitempty"`
	Count        int       `json:"count,omitempty"`
}

func IsWeb(service string) bool { return service == "nginx" || service == "apache" }

// A site is an operator-assigned alias, never a request target or Host header.
var webSite = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

func (e Record) ValidWeb() bool {
	if !IsWeb(e.Service) || e.User != "" || e.Device != "" || e.ClientID != "" || e.HasSSHMetadata() ||
		e.Success || e.Observed || e.Count < 1 || e.Count > 2048 || e.Scope != "" && !webSite.MatchString(e.Scope) {
		return false
	}
	switch e.Action {
	case "web_started", "web_stopped":
		return e.Count == 1 && e.IP == ""
	case "web_request", "web_server_error":
		return e.IP == ""
	case "web_denied", "web_missing", "web_sensitive", "web_injection", "web_rate_limited":
		addr, err := netip.ParseAddr(e.IP)
		return err == nil && addr.Zone() == "" && !addr.Unmap().IsUnspecified()
	}
	return false
}

var (
	sshFingerprint = regexp.MustCompile(`^SHA256:[a-zA-Z0-9+/]{43}$`)
	sshSession     = regexp.MustCompile(`^[a-f0-9]{32}:(a:[0-9]{1,10}|s:[a-zA-Z0-9_-]{1,32})$`)
	sshProcess     = regexp.MustCompile(`^[a-f0-9]{32}:[1-9][0-9]{0,9}$`)
)

func (e Record) HasSSHMetadata() bool {
	return e.SSHKey != "" || e.Session != "" || e.SSHProcess != "" || e.SudoFailures != 0
}

func (e Record) ValidSSH() bool {
	if e.Scope != "" || e.Session != "" && (!sshSession.MatchString(e.Session) || strings.HasSuffix(e.Session, ":a:4294967295")) ||
		e.SSHProcess != "" && !sshProcess.MatchString(e.SSHProcess) {
		return false
	}
	switch e.Action {
	case "", "login":
		return e.SudoFailures == 0 && (e.SSHKey == "" || e.Success && sshFingerprint.MatchString(e.SSHKey))
	case "ssh_session", "ssh_closed":
		return e.User != "" && e.Success && e.Session != "" && e.IP == "" && e.SudoFailures == 0 && e.SSHKey == ""
	case "sudo_failure":
		return e.User != "" && !e.Success && e.SudoFailures >= 1 && e.SudoFailures <= 100 && e.IP == "" && e.SSHKey == "" && e.SSHProcess == ""
	}
	return false
}

var device = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,127}$`)

func ValidDevice(name string) bool { return device.MatchString(name) }

// ValidMQTT preserves the literal topic/filter. Subscription wildcards are
// part of the requested filter, never patterns for matching a local grant.
func ValidMQTT(action, topic, clientID string) bool {
	valid := func(value string, limit int) bool {
		return utf8.ValidString(value) && len(value) <= limit && strings.IndexFunc(value, unicode.IsControl) == -1
	}
	if !valid(clientID, 256) || !valid(topic, 512) {
		return false
	}
	switch action {
	case "connect":
		return topic == ""
	case "publish":
		return topic != "" && !strings.ContainsAny(topic, "+#")
	case "subscribe":
		if topic == "" {
			return false
		}
		levels := strings.Split(topic, "/")
		for i, s := range levels {
			if strings.Contains(s, "+") && s != "+" || strings.Contains(s, "#") && (s != "#" || i != len(levels)-1) {
				return false
			}
		}
		return true
	}
	return false
}

var dockerResource = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,255}$`)
var kubeResource = regexp.MustCompile(`^[a-zA-Z0-9._:-]+/[a-zA-Z0-9._:-]+/[a-zA-Z0-9._:-]+/[a-zA-Z0-9._:-]+$`)

func ValidDocker(action, scope string) bool {
	return ValidDockerAction(action) && dockerResource.MatchString(scope)
}

func ValidDockerAction(action string) bool {
	switch action {
	case "start", "stop", "restart", "create", "destroy", "kill", "pause", "unpause", "die", "oom", "exec_create", "exec_start", "exec_die", "update", "rename":
		return true
	}
	return false
}

func ValidKubernetes(action, scope string) bool {
	switch action {
	case "create", "get", "update", "patch", "delete", "deletecollection", "list", "watch", "connect":
		return len(scope) <= 512 && kubeResource.MatchString(scope) && strings.Split(scope, "/")[1] != "-"
	}
	return false
}
