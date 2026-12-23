// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"time"
)

type file struct {
	name string
	data []byte
	mode os.FileMode
}

// Write a fixed file list only. A reproducible timestamp, permissions and
// owner avoid importing the build machine's metadata into each archive.
func bundle(dir, target, ext string, files []file) (err error) {
	base := filepath.Base(dir) + "-" + target
	f, err := os.Create(filepath.Join(dir, base+ext))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	stamp := time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)
	if ext == ".zip" {
		w := zip.NewWriter(f)
		defer func() { err = errors.Join(err, w.Close()) }()
		for _, file := range files {
			h := zip.FileHeader{Name: base + "/" + file.name, Method: zip.Deflate, Modified: stamp}
			h.SetMode(file.mode)
			entry, err := w.CreateHeader(&h)
			if err != nil {
				return err
			}
			if _, err := entry.Write(file.data); err != nil {
				return err
			}
		}
		return nil
	}
	g := gzip.NewWriter(f)
	w := tar.NewWriter(g)
	defer func() { err = errors.Join(err, w.Close(), g.Close()) }()
	for _, file := range files {
		h := tar.Header{Name: base + "/" + file.name, Mode: int64(file.mode), Size: int64(len(file.data)), ModTime: stamp, Format: tar.FormatUSTAR}
		if err := w.WriteHeader(&h); err != nil {
			return err
		}
		if _, err := w.Write(file.data); err != nil {
			return err
		}
	}
	return nil
}
