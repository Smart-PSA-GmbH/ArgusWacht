// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Package updates handles signed native ArgusWacht client releases.
package updates

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"feuerwache.local/monitor/internal/policy"
)

const MaxSize = 96 << 20

type Report struct {
	Platform string `json:"platform"`
	Arch     string `json:"arch"`
	Version  string `json:"version"`
	Build    int64  `json:"build"`
	Status   string `json:"status"`
	Attempt  int64  `json:"attempt,omitempty"`
}

type Offer struct {
	Publisher []byte   `json:"publisher,omitempty"`
	Release   *Release `json:"release,omitempty"`
}

type Release struct {
	Platform  string `json:"platform"`
	Arch      string `json:"arch"`
	Version   string `json:"version"`
	Build     int64  `json:"build"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
	Signature []byte `json:"signature,omitempty"`
}

func ValidTarget(platform, arch string) bool {
	return platform == "linux" && (arch == "amd64" || arch == "arm64") || platform == "windows" && arch == "amd64"
}

var versionPattern = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-rc\.([1-9][0-9]*))?$`)

func ValidVersion(version string) bool {
	return len(version) <= 80 && versionPattern.MatchString(version)
}

// A more recent build timestamp must never make an older release eligible.
// Version components are canonical decimals without leading zeros.
func CanUpgrade(from, to string) bool {
	if !ValidVersion(from) || !ValidVersion(to) {
		return false
	}
	a, b := versionPattern.FindStringSubmatch(from), versionPattern.FindStringSubmatch(to)
	for i := 1; i < len(a); i++ {
		if a[i] == b[i] {
			continue
		}
		if i == 4 && (a[i] == "" || b[i] == "") {
			return b[i] == ""
		}
		return len(b[i]) > len(a[i]) || len(b[i]) == len(a[i]) && b[i] > a[i]
	}
	return true
}

var invalid = errors.New("Ungültiges oder nicht signiertes Client-Update")

func (r Release) payload() ([]byte, error) {
	if !ValidTarget(r.Platform, r.Arch) || !ValidVersion(r.Version) || r.Build <= 0 || r.Build > 253402300799 ||
		r.Size <= 0 || r.Size > MaxSize || len(r.SHA256) != 64 {
		return nil, invalid
	}
	digest, err := hex.DecodeString(r.SHA256)
	if err != nil || hex.EncodeToString(digest) != r.SHA256 {
		return nil, invalid
	}
	r.Signature = nil
	b, err := json.Marshal(r)
	return append([]byte("ArgusWacht client release v1\n"), b...), err
}

func digest(path string) (string, int64, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", 0, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > MaxSize {
		return "", 0, invalid
	}
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, MaxSize+1))
	if err != nil || n != info.Size() {
		return "", 0, invalid
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// SignRelease runs only on the publisher's build machine.
func SignRelease(path, platform, arch, version string, build int64, key ed25519.PrivateKey) (Release, error) {
	sum, size, err := digest(path)
	if err != nil {
		return Release{}, err
	}
	r := Release{Platform: platform, Arch: arch, Version: version, Build: build, Size: size, SHA256: sum}
	data, err := r.payload()
	if err != nil || len(key) != ed25519.PrivateKeySize {
		return Release{}, invalid
	}
	r.Signature = ed25519.Sign(key, data)
	return r, nil
}

func VerifyRelease(r Release, platform, arch string, publisher []byte) error {
	data, err := r.payload()
	if err != nil || len(publisher) != ed25519.PublicKeySize || r.Platform != platform || r.Arch != arch ||
		!ed25519.Verify(publisher, data, r.Signature) {
		return invalid
	}
	return nil
}

func VerifyBinary(path string, r Release) error {
	sum, size, err := digest(path)
	if err != nil {
		return err
	}
	if size != r.Size || sum != r.SHA256 {
		return invalid
	}
	return nil
}

func BinaryPath(dir, platform, arch string) string {
	if !ValidTarget(platform, arch) {
		return ""
	}
	return filepath.Join(dir, fmt.Sprintf("arguswacht-%s-%s", platform, arch))
}

func readSmall(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, invalid
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, invalid
	}
	return b, nil
}

func ReadPublisher(dir string) ([]byte, error) {
	data, err := readSmall(filepath.Join(dir, "publisher.pub"), ed25519.PublicKeySize)
	if err != nil {
		return nil, err
	}
	if len(data) != ed25519.PublicKeySize {
		return nil, invalid
	}
	return data, nil
}

func LoadRelease(dir, platform, arch string, publisher []byte) (Release, error) {
	if !ValidTarget(platform, arch) {
		return Release{}, invalid
	}
	b, err := readSmall(BinaryPath(dir, platform, arch)+".json", 4096)
	if err != nil {
		return Release{}, err
	}
	var r Release
	if policy.DecodeJSON(b, &r) != nil || VerifyRelease(r, platform, arch, publisher) != nil {
		return Release{}, invalid
	}
	return r, nil
}
