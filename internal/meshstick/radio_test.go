// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package meshstick

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestGoldenCH341Frames(t *testing.T) {
	for _, short := range []bool{false, true} {
		var writes [][]byte
		reads := [][]byte{{0x10, 0}, {0, 0, 0, 0}, {0x24}, {0x54}}
		b := &ch341{pins: 5, bulk: func(ep byte, data []byte, timeout uint32) (int, error) {
			if timeout == 0 || timeout > 500 {
				t.Fatalf("unbounded timeout %d", timeout)
			}
			switch ep {
			case 0x02:
				writes = append(writes, slices.Clone(data))
				return len(data), nil
			case 0x82:
				if short && len(reads) == 1 {
					return 0, nil
				}
				part := reads[0]
				reads = reads[1:]
				return copy(data, part), nil
			}
			t.Fatalf("unexpected endpoint %x", ep)
			return 0, nil
		}}
		if busy, err := b.busy(); !busy || err != nil {
			t.Fatalf("BUSY: %t %v", busy, err)
		}
		got, err := b.exchange([]byte{0x86, 0x12})
		if short != (err != nil) || !short && !bytes.Equal(got, []byte{0x24, 0x2a}) {
			t.Fatalf("SPI %x: %v", got, err)
		}
		want := [][]byte{{0xa0}, {0xab, 0x84, 0x6f, 0x20}, {0xa8, 0x61, 0x48}, {0xab, 0x85, 0x6f, 0x20}}
		if !slices.EqualFunc(writes, want, bytes.Equal) {
			t.Fatalf("wire: %x", writes)
		}
	}
}

type simulatedRadio struct {
	t                                                *testing.T
	commands                                         [][]byte
	pins                                             [][2]byte
	busyCalls                                        int
	receivedAt                                       time.Time
	replies                                          int
	shortVersion, wrongMode, calibrationError, stuck bool
	cancel                                           context.CancelFunc
}

func (s *simulatedRadio) pin(index byte, high bool) error {
	var v byte
	if high {
		v = 1
	}
	s.pins = append(s.pins, [2]byte{index, v})
	return nil
}

func (s *simulatedRadio) busy() (bool, error) {
	s.busyCalls++
	return s.stuck && !s.receivedAt.IsZero(), nil
}

func (s *simulatedRadio) exchange(frame []byte) ([]byte, error) {
	s.commands = append(s.commands, slices.Clone(frame))
	reply := make([]byte, len(frame))
	reply[1] = 0x24
	switch frame[0] {
	case 0x80:
		if len(s.commands) == 1 {
			reply[1] = 0xaa
		}
	case 0x1d:
		if !s.shortVersion {
			copy(reply[4:], "SX1261 V2D 2D02")
		}
	case 0x17:
		if s.calibrationError && s.commands[len(s.commands)-2][0] == 0x98 {
			reply[3] = 0x10
		}
	case 0x82:
		if !bytes.Equal(frame, []byte{0x82, 0xff, 0xff, 0xff}) {
			s.t.Fatalf("unexpected RX: %x", frame)
		}
		s.receivedAt = time.Now()
	case 0xc0:
		if time.Since(s.receivedAt) < 2*time.Millisecond {
			s.t.Fatal("premature status read")
		}
		if !s.wrongMode {
			reply[1] = 0x54
		}
	case 0x15:
		reply[2] = []byte{200, 202, 204}[s.replies%3]
		s.replies++
		if s.cancel != nil && s.replies == 4 {
			s.cancel()
		}
	case 0x1e, 0x0e, 0x81, 0x83, 0xd1, 0xd2:
		s.t.Fatalf("unexpected packet or TX command: %x", frame)
	}
	return reply, nil
}

func TestReceiveOnlySweeps(t *testing.T) {
	var tetra []int64
	for _, base := range []int64{380_000_000, 390_000_000} {
		for i := range int64(200) {
			tetra = append(tetra, base+12500+i*25000)
		}
	}
	for _, tc := range []struct {
		name        string
		hz          []int64
		narrow      bool
		calibration []byte
	}{
		{"EU868", []int64{863000000, 868300000, 870000000}, false, []byte{0x98, 0xd7, 0xdb}},
		{"TETRA", tetra, true, []byte{0x98, 0x5f, 0x63}},
		{"custom", []int64{150000000}, false, []byte{0x98, 0x23, 0x27}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := &simulatedRadio{t: t}
				r := radio{bus: s, narrow: tc.narrow}
				var scans [][]float64
				stop := errors.New("stop")
				err := r.scan(t.Context(), tc.hz, func(values []float64) error {
					scans = append(scans, values)
					if len(scans) == 2 {
						return stop
					}
					return nil
				})
				if err != stop || len(scans) != 2 || len(scans[0]) != len(tc.hz) || len(scans[1]) != len(tc.hz) || &scans[0][0] == &scans[1][0] {
					t.Fatalf("missing independent complete sweeps: %v", err)
				}
				avg := 10 * math.Log10((math.Pow(10, -10)+math.Pow(10, -10.1)+math.Pow(10, -10.2))/3)
				for i, hz := range tc.hz {
					if !validFrequency(hz, tc.narrow) || math.Abs(scans[0][i]-avg) > 1e-10 {
						t.Fatalf("%d: RSSI %f", hz, scans[0][i])
					}
				}
				modulation := []byte{0x8b, 0, 0x50, 0, 0, 0x0b, 0, 0x66, 0x66}
				if tc.narrow {
					modulation = []byte{0x8b, 0x03, 0x20, 0, 0, 0x15, 0, 0x0a, 0x3d}
				}
				var calibrations, points, modulations int
				for _, cmd := range s.commands {
					switch cmd[0] {
					case 0x98:
						calibrations++
						if !bytes.Equal(cmd, tc.calibration) {
							t.Fatalf("image calibration %x", cmd)
						}
					case 0x8b:
						modulations++
						if !bytes.Equal(cmd, modulation) {
							t.Fatalf("GFSK modulation %x", cmd)
						}
					case 0x86:
						hz := tc.hz[points%len(tc.hz)]
						word := uint32(float64(hz) * math.Pow(2, 25) / 32_000_000)
						if binary.BigEndian.Uint32(cmd[1:]) != word {
							t.Fatalf("frequency word %x at %d", cmd, hz)
						}
						points++
					}
				}
				if calibrations != 1 || modulations != 1 || points != len(tc.hz)*2 || s.replies != 3*points || s.busyCalls != len(s.commands)+points {
					t.Errorf("calibrations=%d modulation=%d points=%d RSSI=%d BUSY=%d", calibrations, modulations, points, s.replies, s.busyCalls)
				}
				if !slices.Equal(s.pins, [][2]byte{{0, 1}, {1, 0}, {2, 0}, {2, 1}, {1, 1}, {0, 1}, {1, 0}, {2, 0}, {2, 1}}) {
					t.Errorf("GPIO: %v", s.pins)
				}
			})
		})
	}
}

func TestNoPartialOrStaleValues(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, test := range []struct {
			sim    simulatedRadio
			reason string
		}{
			{simulatedRadio{shortVersion: true}, "SX126x"},
			{simulatedRadio{calibrationError: true}, "Kalibrierung"},
			{simulatedRadio{wrongMode: true}, "Empfangsmodus"},
			{simulatedRadio{stuck: true}, "BUSY"},
			{simulatedRadio{}, "canceled"},
		} {
			ctx, cancel := context.WithCancel(t.Context())
			s := &test.sim
			s.t = t
			if test.reason == "canceled" {
				s.cancel = cancel
			}
			r := &radio{bus: s, narrow: true}
			err := r.scan(ctx, []int64{390012500, 390037500}, func([]float64) error { t.Fatal("partial sweep"); return nil })
			cancel()
			if err == nil || !strings.Contains(err.Error(), test.reason) || s.replies > 0 && s.cancel == nil {
				t.Fatalf("%s: err=%v reads=%d", test.reason, err, s.replies)
			}
			if test.reason != "canceled" && Classify(err) != RadioFault {
				t.Fatalf("radio diagnosis lost for %v", err)
			}
			if s.pins[len(s.pins)-1] != [2]byte{2, 1} {
				t.Fatal("missing reset")
			}
		}
	})
}

func TestBlockedCommandsNeverReachUSB(t *testing.T) {
	r := new(radio)
	for _, code := range []byte{0x81, 0x83, 0xd1, 0xd2, 0x1e, 0x0e, 0x0d, 0x1d, 0xff} {
		if _, err := r.command(t.Context(), code, 0); err == nil {
			t.Errorf("accepted %x", code)
		}
	}
}
