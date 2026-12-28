// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"feuerwache.local/monitor/internal/updates"
)

const releaseVersionEnv = "ARGUSWACHT_RELEASE_VERSION"

// The signing process must be able to validate the plan without invoking Git.
// A stable VERSION is always exact. An RC sets the series and its lower bound.
func allowedVersion(base, v string) bool {
	series, _, rc := strings.Cut(base, "-rc.")
	return v == base || rc && strings.HasPrefix(v, series+"-rc.") && updates.CanUpgrade(base, v)
}

func packageVersion(serverAssets bool) (string, error) {
	base, err := version()
	if err != nil || !serverAssets {
		return base, err
	}
	v, ok := os.LookupEnv(releaseVersionEnv)
	if !ok {
		return base, nil
	}
	if !allowedVersion(base, v) {
		return "", fmt.Errorf("invalid %s for VERSION %s", releaseVersionEnv, base)
	}
	return v, nil
}

func gitOutput(args ...string) (string, error) {
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return strings.TrimSpace(string(out)), nil
}

func nextVersion(base, latest string) (string, error) {
	if latest == "" || latest != base && updates.CanUpgrade(latest, base) {
		return base, nil
	}
	series, number, rc := strings.Cut(latest, "-rc.")
	if !rc || !allowedVersion(base, latest) {
		return "", fmt.Errorf("release %s already exists, advance VERSION before publishing %s", latest, base)
	}
	n, _ := new(big.Int).SetString(number, 10) // ValidVersion checked by caller.
	v := series + "-rc." + n.Add(n, big.NewInt(1)).String()
	if !updates.ValidVersion(v) {
		return "", errors.New("next RC exceeds the version length limit")
	}
	return v, nil
}

// Keep build numbers strictly increasing along main, including when two
// commits have the same timestamp. A retry computes the same number.
func clientBuildNumber(history string) (int64, error) {
	var build int64
	for _, raw := range strings.Fields(history) {
		stamp, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || stamp <= 0 {
			return 0, errors.New("invalid commit timestamp")
		}
		build = max(stamp, build+1)
	}
	if build == 0 || build > 253402300799 {
		return 0, errors.New("invalid client build number")
	}
	return build, nil
}

func planRelease(out io.Writer) error {
	base, err := version()
	if err != nil {
		return err
	}
	shallow, err := gitOutput("rev-parse", "--is-shallow-repository")
	if err != nil || shallow != "false" {
		return errors.New("release planning requires full Git history and tags")
	}
	head, err := gitOutput("rev-parse", "--verify", "HEAD")
	if err != nil || head != os.Getenv("GITHUB_SHA") {
		return errors.New("release checkout differs from GITHUB_SHA")
	}
	atHead, err := gitOutput("tag", "--points-at", "HEAD")
	if err != nil {
		return err
	}
	var v string
	for _, tag := range strings.Fields(atHead) {
		if allowedVersion(base, tag) {
			if v != "" {
				return errors.New("multiple release tags for HEAD")
			}
			v = tag
		}
	}
	existing := v != ""
	if !existing {
		tags, err := gitOutput("tag", "--list", "v*")
		if err != nil {
			return err
		}
		var latest string
		for _, tag := range strings.Fields(tags) {
			if updates.ValidVersion(tag) && (latest == "" || updates.CanUpgrade(latest, tag)) {
				latest = tag
			}
		}
		if latest != "" {
			if _, err := gitOutput("merge-base", "--is-ancestor", "refs/tags/"+latest, "HEAD"); err != nil {
				return fmt.Errorf("HEAD does not include %s, refusing to release an older revision", latest)
			}
		}
		v, err = nextVersion(base, latest)
		if err != nil {
			return err
		}
	}
	history, err := gitOutput("log", "--first-parent", "--reverse", "--format=%ct", "HEAD")
	if err != nil {
		return err
	}
	build, err := clientBuildNumber(history)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "version=%s\nexisting=%t\nclient_build=%d\n", v, existing, build)
	return err
}
