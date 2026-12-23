// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Package gpu keeps the optional OpenCL driver in a separate process.
// Driver failures must not terminate the monitoring service.
package gpu

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode"

	"feuerwache.local/monitor/internal/gpu/opencl"
	"feuerwache.local/monitor/internal/transformer"
)

const Supported = opencl.Supported

type backend interface {
	Name() string
	Forward([]float32, int, []int32) ([]float32, error)
	Close()
}

var (
	errUnavailable = errors.New("OpenCL ist für den Dienst nicht verfügbar. Treiber und Gerätezugriff auf dem Server prüfen.")
	errNoGPU       = errors.New("Keine geeignete OpenCL-GPU für den Dienst gefunden.")
	errBuild       = errors.New("Der GPU-Treiber konnte den Rechenkern nicht laden.")
	errMismatch    = errors.New("Die GPU hat den Vergleich mit der CPU nicht bestanden.")
	errDriver      = errors.New("Der GPU-Prozess hat nicht rechtzeitig oder fehlerhaft geantwortet.")
)

func deviceName(s string) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	if len([]rune(s)) > 100 {
		s = string([]rune(s)[:100])
	}
	return strings.TrimSpace(s)
}

// Worker is invoked only by the internal stdin/stdout protocol. It receives
// neither accounts nor log text, file paths or operator-supplied kernels.
func Worker(in io.Reader, out io.Writer) error {
	dev, err := opencl.Open()
	if err != nil {
		code := "driver"
		switch {
		case errors.Is(err, opencl.ErrNoGPU):
			code = "missing"
		case errors.Is(err, opencl.ErrUnavailable):
			code = "unavailable"
		case errors.Is(err, opencl.ErrBuild):
			code = "build"
		}
		_, err = io.WriteString(out, code+"\n")
		return err
	}
	defer dev.Close()
	return serve(dev, in, out)
}

func serve(dev backend, in io.Reader, out io.Writer) error {
	if _, err := io.WriteString(out, "ok "+deviceName(dev.Name())+"\n"); err != nil {
		return err
	}
	for {
		var header [3]uint32
		if err := binary.Read(in, binary.LittleEndian, &header); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		vocab, n, size := int(header[0]), int(header[1]), int(header[2])
		if vocab < 2 || vocab > 1024 || n < 1 || n > transformer.Window || size < 0 || size > 65536 {
			return errDriver
		}
		var w []float32
		if size > 0 {
			w = make([]float32, size)
			if err := binary.Read(in, binary.LittleEndian, w); err != nil {
				return err
			}
		}
		ids := make([]int32, n)
		if err := binary.Read(in, binary.LittleEndian, ids); err != nil {
			return err
		}
		result, err := dev.Forward(w, vocab, ids)
		if err != nil || len(result) != vocab {
			return errDriver
		}
		if err := binary.Write(out, binary.LittleEndian, result); err != nil {
			return err
		}
	}
}

type process struct {
	in     io.WriteCloser
	reader *os.File
	out    *bufio.Reader
	name   string
	stop   context.CancelFunc
	exited chan struct{}
}

func (p *process) Name() string { return p.name }
func (p *process) Close() {
	p.stop()
	_ = p.in.Close()
	_ = p.reader.Close()
	// A kernel driver can be stuck even after the OS has been asked to
	// kill its process. The Wait goroutine will still reap it on exit.
	select {
	case <-p.exited:
	case <-time.After(250 * time.Millisecond):
	}
}

func (p *process) Forward(w []float32, vocab int, ids []int32) ([]float32, error) {
	header := [3]uint32{uint32(vocab), uint32(len(ids)), uint32(len(w))}
	if err := binary.Write(p.in, binary.LittleEndian, header); err != nil {
		return nil, errDriver
	}
	if len(w) > 0 {
		if err := binary.Write(p.in, binary.LittleEndian, w); err != nil {
			return nil, errDriver
		}
	}
	if err := binary.Write(p.in, binary.LittleEndian, ids); err != nil {
		return nil, errDriver
	}
	result := make([]float32, vocab)
	if err := binary.Read(p.out, binary.LittleEndian, result); err != nil {
		return nil, errDriver
	}
	return result, nil
}

func launch(ctx context.Context) (backend, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, errDriver
	}
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, exe, "_gpu-worker")
	// In particular MONITOR_ADMIN_PASSWORD never enters the driver process.
	cmd.Env = []string{}
	for _, k := range []string{"PATH", "SystemRoot", "WINDIR", "TEMP", "TMP", "TMPDIR", "HOME", "USERPROFILE", "LOCALAPPDATA", "XDG_RUNTIME_DIR", "XDG_CACHE_HOME", "LD_LIBRARY_PATH", "CUDA_VISIBLE_DEVICES", "NVIDIA_VISIBLE_DEVICES", "OCL_ICD_VENDORS"} {
		if value, ok := os.LookupEnv(k); ok {
			cmd.Env = append(cmd.Env, k+"="+value)
		}
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, errDriver
	}
	// Own the read end so that Wait cannot close it before a short-lived
	// worker's final diagnostic has been consumed.
	out, send, err := os.Pipe()
	if err != nil {
		cancel()
		in.Close()
		return nil, errDriver
	}
	cmd.Stdout = send
	if err := cmd.Start(); err != nil {
		cancel()
		in.Close()
		out.Close()
		send.Close()
		return nil, errDriver
	}
	_ = send.Close()
	p := &process{in: in, reader: out, out: bufio.NewReaderSize(out, 1024), stop: cancel, exited: make(chan struct{})}
	context.AfterFunc(ctx, func() { _ = out.Close(); _ = in.Close() })
	go func() { _ = cmd.Wait(); close(p.exited) }()
	line, err := p.out.ReadSlice('\n')
	if err == nil && strings.HasPrefix(string(line), "ok ") {
		p.name = deviceName(string(line[3:]))
		if p.name != "" {
			return p, nil
		}
	}
	p.Close()
	switch strings.TrimSpace(string(line)) {
	case "missing":
		return nil, errNoGPU
	case "unavailable":
		return nil, errUnavailable
	case "build":
		return nil, errBuild
	}
	return nil, errDriver
}
