// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package meshstick

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"time"
)

type transport interface {
	pin(index byte, high bool) error
	busy() (bool, error)
	exchange([]byte) ([]byte, error)
}

type radio struct {
	bus         transport
	narrow      bool
	calibration [2]byte
}

func pause(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

func (r *radio) reset() error {
	if err := r.bus.pin(pinReset, false); err != nil {
		return err
	}
	time.Sleep(time.Millisecond)
	if err := r.bus.pin(pinReset, true); err != nil {
		return err
	}
	time.Sleep(5 * time.Millisecond)
	return nil
}

func (r *radio) shutdown() {
	if r.bus.pin(pinCS, true) == nil && r.bus.pin(pinRX, false) == nil {
		_ = r.reset()
	}
}

func (r *radio) waitReady(ctx context.Context) error {
	deadline := time.Now().Add(750 * time.Millisecond)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		busy, err := r.bus.busy()
		if err != nil {
			return err
		}
		if !busy {
			return ctx.Err()
		}
		if time.Now().After(deadline) {
			return failure{RadioFault, "SX1262 bleibt belegt (BUSY)."}
		}
		if err := pause(ctx, time.Millisecond); err != nil {
			return err
		}
	}
}

// Only receiver setup, status, family identification and instantaneous RSSI.
// There are no transmit opcodes, arbitrary register writes or packet reads.
func (r *radio) command(ctx context.Context, frame ...byte) ([]byte, error) {
	if len(frame) < 2 {
		return nil, errors.New("Unvollständiger SX1262-Befehl.")
	}
	switch frame[0] {
	case 0x80, 0x8a, 0x93, 0x89, 0x98, 0x97, 0x96, 0x9d, 0x8b, 0x8c, 0x8f, 0x08, 0x02, 0x07, 0x82, 0x86, 0xc0, 0x15, 0x17, 0x11:
	case 0x1d:
		if len(frame) != 20 || frame[1] != 0x03 || frame[2] != 0x20 {
			return nil, errors.New("Ungültige SX1262-Kennung.")
		}
	default:
		return nil, errors.New("Funkbefehl im Empfangsmodus gesperrt.")
	}
	if err := r.waitReady(ctx); err != nil {
		return nil, err
	}
	data, err := r.bus.exchange(frame)
	if err != nil {
		return nil, err
	}
	if len(data) != len(frame) {
		return nil, failure{RadioFault, "Unvollständige SPI-Antwort."}
	}
	status := data[1]
	if status == 0 || status == 0xff {
		return nil, failure{RadioFault, "SX1262 antwortet nicht."}
	}
	switch status & 0x0e {
	case 0x06, 0x08, 0x0a:
		return nil, failure{RadioFault, fmt.Sprintf("SX1262 lehnt Befehl ab (Status 0x%02x).", status)}
	}
	return data, nil
}

func (r *radio) checkCalibration(ctx context.Context) error {
	reply, err := r.command(ctx, 0x17, 0, 0, 0)
	if err != nil {
		return err
	}
	if code := binary.BigEndian.Uint16(reply[2:]); code != 0 {
		return failure{RadioFault, fmt.Sprintf("SX1262-Kalibrierung fehlgeschlagen (0x%04x).", code)}
	}
	return nil
}

func (r *radio) configure(ctx context.Context) error {
	if err := r.bus.pin(pinCS, true); err != nil {
		return err
	}
	if err := r.bus.pin(pinRX, false); err != nil {
		return err
	}
	if err := r.reset(); err != nil {
		return err
	}
	deadline := time.Now().Add(time.Second)
	for {
		_, err := r.command(ctx, 0x80, 0)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			return err
		}
		if err := pause(ctx, 10*time.Millisecond); err != nil {
			return err
		}
	}
	// The SX1262 shares the SX1261 family ID at register 0x0320.
	version := [20]byte{0x1d, 0x03, 0x20}
	result, err := r.command(ctx, version[:]...)
	if err != nil {
		return err
	}
	if string(result[4:10]) != "SX1261" {
		return failure{RadioFault, "Kein unterstützter SX126x-Funkchip."}
	}
	modulation := []byte{0x8b, 0x00, 0x50, 0x00, 0x00, 0x0b, 0x00, 0x66, 0x66} // 117.3 kHz
	if r.narrow {
		modulation = []byte{0x8b, 0x03, 0x20, 0x00, 0x00, 0x15, 0x00, 0x0a, 0x3d} // 23.4 kHz
	}
	for _, frame := range [][]byte{
		{0x07, 0, 0},
		{0x97, 0x02, 0x00, 0x02, 0x80}, // 1.8 V TCXO, 10 ms startup
		{0x8f, 0, 0}, {0x8a, 0},        // GFSK
		{0x93, 0x20}, {0x08, 0, 0, 0, 0, 0, 0, 0, 0}, {0x02, 0xff, 0xff},
		{0x89, 0x7f}, {0x96, 0x01}, {0x9d, 0x01},
		modulation,
		{0x8c, 0x00, 0x20, 0x04, 0x10, 0x00, 0x01, 0xff, 0x01, 0x00},
	} {
		if _, err := r.command(ctx, frame...); err != nil {
			return err
		}
	}
	reply, err := r.command(ctx, 0x11, 0, 0)
	if err != nil {
		return err
	}
	if reply[2] != 0 {
		return failure{RadioFault, "SX1262 meldet keinen GFSK-Modus."}
	}
	if err := r.checkCalibration(ctx); err != nil {
		return err
	}
	return r.bus.pin(pinRX, true)
}

func imageCalibration(hz int64) [2]byte {
	const mhz = 1_000_000
	switch {
	case hz >= 380*mhz && hz <= 395*mhz:
		return [2]byte{0x5f, 0x63}
	case hz >= 430*mhz && hz <= 440*mhz:
		return [2]byte{0x6b, 0x6f}
	case hz >= 470*mhz && hz <= 510*mhz:
		return [2]byte{0x75, 0x81}
	case hz >= 779*mhz && hz <= 787*mhz:
		return [2]byte{0xc1, 0xc5}
	case hz >= 863*mhz && hz <= 870*mhz:
		return [2]byte{0xd7, 0xdb}
	case hz >= 902*mhz && hz <= 928*mhz:
		return [2]byte{0xe1, 0xe9}
	}
	const step = 4 * mhz
	low := byte((hz - 5*mhz) / step)
	high := byte((hz + 5*mhz + step - 1) / step)
	if low%2 == 0 {
		low--
	}
	if high%2 == 0 {
		high++
	}
	return [2]byte{low, high}
}

func (r *radio) measure(ctx context.Context, hz int64) (float64, error) {
	if _, err := r.command(ctx, 0x80, 1); err != nil { // STDBY_XOSC
		return 0, err
	}
	cal := imageCalibration(hz)
	if r.calibration != cal {
		if _, err := r.command(ctx, 0x98, cal[0], cal[1]); err != nil {
			return 0, err
		}
		if r.narrow {
			if err := r.checkCalibration(ctx); err != nil {
				return 0, err
			}
		}
		r.calibration = cal
	}
	freq := [5]byte{0x86}
	binary.BigEndian.PutUint32(freq[1:], uint32((hz<<25)/32_000_000))
	if _, err := r.command(ctx, freq[:]...); err != nil {
		return 0, err
	}
	if _, err := r.command(ctx, 0x82, 0xff, 0xff, 0xff); err != nil {
		return 0, err
	}
	if err := r.waitReady(ctx); err != nil {
		return 0, err
	}
	if err := pause(ctx, 2*time.Millisecond); err != nil {
		return 0, err
	}
	status, err := r.command(ctx, 0xc0, 0)
	if err != nil {
		return 0, err
	}
	if (status[1]>>4)&7 != 5 {
		return 0, failure{RadioFault, "SX1262 ist nicht im Empfangsmodus."}
	}
	var power float64
	for range 3 {
		data, err := r.command(ctx, 0x15, 0, 0)
		if err != nil {
			return 0, err
		}
		// Half-dB units. Average linear power before converting back to dBm.
		power += math.Pow(10, -float64(data[2])/20)
	}
	return 10 * math.Log10(power/3), nil
}

func (r *radio) scan(ctx context.Context, frequencies []int64, emit func([]float64) error) error {
	return r.scanFocused(ctx, frequencies, nil, emit)
}

func (r *radio) scanFocused(ctx context.Context, frequencies []int64, focus func() []int, emit func([]float64) error) error {
	defer r.shutdown()
	if err := r.configure(ctx); err != nil {
		return err
	}
	for {
		values := make([]float64, len(frequencies))
		var extra recheckSweep
		for i, hz := range frequencies {
			v, err := r.measure(ctx, hz)
			if err != nil {
				return err
			}
			values[i] = v
			if r.narrow && focus != nil {
				if err := extra.sample(ctx, r, frequencies, i+1, focus); err != nil {
					return err
				}
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		extra.merge(values)
		if err := emit(values); err != nil {
			return err
		}
		if err := pause(ctx, 10*time.Millisecond); err != nil {
			return err
		}
	}
}
