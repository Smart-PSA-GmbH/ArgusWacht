// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package identity

import (
	"archive/zip"
	"bytes"
	"crypto/tls"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// ImportClientZIP installs one enrollment download in a new private directory.
// The server checks its pin when the collector connects.
func ImportClientZIP(path, dir string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("Client-ZIP nicht gefunden: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() > MaxClientZIP {
		return "", errors.New("Bitte das unveränderte Client-ZIP aus der Zentrale auswählen")
	}
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("Client-ZIP nicht lesbar: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, MaxClientZIP+1))
	if err != nil {
		return "", err
	}
	return ImportClientData(data, dir)
}

const MaxClientZIP = 128 << 10

// ImportClientData validates the in-memory enrollment without writing the upload.
func ImportClientData(data []byte, dir string) (string, error) {
	files, err := readClientZIP(data)
	if err != nil {
		return "", err
	}
	now := time.Now()
	if !validServerCA(files["ca.pem"], now) {
		return "", errors.New("CA-Zertifikat der Zentrale ungültig oder abgelaufen")
	}
	cert, key := files["cert.pem"], files["key.pem"]
	if !singlePEM(cert, "CERTIFICATE") || !singlePEM(key, "PRIVATE KEY") {
		return "", errors.New("Zertifikat oder Schlüssel im Client-ZIP ungültig")
	}
	pair, err := tls.X509KeyPair(cert, key)
	if err != nil {
		return "", errors.New("Clientzertifikat und Schlüssel ungültig oder nicht zusammengehörig")
	}
	leaf := enrolledLeaf(pair.Certificate[0])
	if leaf == nil || now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
		return "", errors.New("Clientzertifikat ungültig oder abgelaufen. Bitte neues ZIP in der Zentrale erstellen")
	}

	if err := os.Mkdir(dir, 0700); err != nil {
		return "", fmt.Errorf("Neues Verzeichnis für das Clientzertifikat konnte nicht angelegt werden: %w", err)
	}
	for name, data := range files {
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			_, err = f.Write(data)
			err = errors.Join(err, f.Close())
		}
		if err != nil {
			return "", fmt.Errorf("Clientzertifikat konnte nicht gespeichert werden: %w", errors.Join(err, os.RemoveAll(dir)))
		}
	}
	return leaf.Subject.CommonName, nil
}

// Enroll encodes exactly one PEM block for each of the client files.
func singlePEM(data []byte, kind string) bool {
	b, _ := pem.Decode(data)
	return b != nil && b.Type == kind && len(b.Headers) == 0 && bytes.Equal(data, pem.EncodeToMemory(b))
}

func readClientZIP(data []byte) (map[string][]byte, error) {
	const maxFile = 32 << 10
	invalid := errors.New("Bitte das unveränderte Client-ZIP aus der Zentrale auswählen")
	if len(data) > MaxClientZIP {
		return nil, invalid
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(archive.File) != 3 {
		return nil, invalid
	}
	files := make(map[string][]byte, 3)
	for _, entry := range archive.File {
		switch entry.Name {
		case "identity/ca.pem", "identity/cert.pem", "identity/key.pem":
		default:
			return nil, invalid
		}
		name := filepath.Base(entry.Name)
		if _, exists := files[name]; exists || !entry.Mode().IsRegular() || entry.Method != zip.Store || entry.UncompressedSize64 > maxFile {
			return nil, invalid
		}
		stream, err := entry.Open()
		if err != nil {
			return nil, invalid
		}
		data, err := io.ReadAll(io.LimitReader(stream, maxFile+1))
		if errors.Join(err, stream.Close()) != nil || len(data) > maxFile {
			return nil, invalid
		}
		files[name] = data
	}
	return files, nil
}
