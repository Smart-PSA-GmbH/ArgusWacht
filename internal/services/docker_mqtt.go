// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package services

import (
	"context"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// Share the same full-name check between Docker events and the host's awk
// filter. Match standalone broker names and Compose v1/v2 replicas only.
const brokerService = "(mqtt|mqtt[-_]broker|mosquitto|eclipse-mosquitto|emqx|hivemq|vernemq)"
const brokerName = "^(" + brokerService + "|([a-z0-9][a-z0-9_.-]*[-_])?" + brokerService + "[-_][1-9][0-9]*)$"

var dockerBroker = regexp.MustCompile(brokerName)

func DockerBrokerName(name string) bool {
	return dockerBroker.MatchString(strings.ToLower(name))
}

// Filter on the monitored host. The completion marker distinguishes an empty
// inventory from a failed producer even in shells without pipefail.
const (
	mqttProcesses  = "/usr/bin/ps -ww -C mosquitto -o stat=,comm=,cgroup="
	mqttContainers = "/usr/bin/docker --host unix:///var/run/docker.sock ps --filter status=running --format '{{.Image}} {{.Names}}'"
	mqttStart      = "{ /usr/bin/env -i HOME=/nonexistent PATH=/usr/bin:/bin LC_ALL=C "
	mqttFilter     = ` && printf '%s\n' '#done'; } | LC_ALL=C /usr/bin/awk '
complete || NR > 2049 || length($0) > 8192 { invalid = 1; exit }
$0 == "#done" { complete = 1; next }
`
	mqttResult = `END {
    if (invalid || !complete) exit 1
    print found ? 1 : 0
}'`
	mqttPSQuery = mqttStart + mqttProcesses + mqttFilter + `
NF == 3 && $1 ~ /^[RSD][<NLsl+]*$/ && $2 == "mosquitto" {
    n = split($3, path, /[\/,]/)
    for (i = 2; i <= n; i++) {
        if (length(path[i]) == 64 + length("docker-.scope") && path[i] ~ /^docker-[0-9a-f]+\.scope$/) found = 1
        if (path[i-1] == "docker" && length(path[i]) == 64 && path[i] ~ /^[0-9a-f]+$/) found = 1
    }
}
` + mqttResult
	mqttCLIQuery = mqttStart + mqttContainers + mqttFilter + `
NF != 2 { invalid = 1; exit }
{
    image = $1
    sub(/^.*\//, "", image)
    sub(/[:@].*$/, "", image)
    if (image ~ /^(eclipse-mosquitto|mosquitto|emqx|emqx-enterprise|hivemq|hivemq4|hivemq-ce|vernemq)$/) found = 1
    if (tolower($2) ~ /` + brokerName + `/) found = 1
}
` + mqttResult
)

// RemoteDockerMQTT uses the Docker socket only for an existing CLI reader.
// Process visibility can be restricted, so ps only supplies positive evidence.
func RemoteDockerMQTT(ctx context.Context, execute func(context.Context, string) ([]byte, error), useDockerCLI bool) (running bool, known bool) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	query := func(command string) (bool, bool) {
		if ctx.Err() != nil {
			return false, false
		}
		data, err := execute(ctx, command)
		if err != nil || ctx.Err() != nil {
			return false, false
		}
		switch string(data) {
		case "1\n":
			return true, true
		case "0\n":
			return false, true
		}
		return false, false
	}
	if useDockerCLI {
		if running, known = query(mqttCLIQuery); running {
			return true, true
		}
	}
	// A custom image and a local container name can both hide Mosquitto.
	// A failed process check alone never counts as evidence of absence.
	running, _ = query(mqttPSQuery)
	return running, running || known
}

// LocalDockerMQTT never accesses the Docker socket.
func LocalDockerMQTT(ctx context.Context) (running bool, known bool) {
	if runtime.GOOS != "linux" {
		return false, false
	}
	return RemoteDockerMQTT(ctx, func(ctx context.Context, command string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "/bin/sh", "-c", command)
		cmd.Env = []string{"LC_ALL=C"}
		cmd.WaitDelay = time.Second
		var out output
		cmd.Stdout = &out
		err := cmd.Run()
		return out.buf.Bytes(), err
	}, false)
}
