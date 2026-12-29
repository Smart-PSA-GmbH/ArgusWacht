// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package meshstick

import (
	"errors"
	"math/bits"
	"time"
)

const (
	writeEP  = 0x02
	readEP   = 0x82
	pinCS    = 0
	pinRX    = 1
	pinReset = 2
	pinBusy  = 4
)

type ch341 struct {
	bulk func(byte, []byte, uint32) (int, error)
	pins byte
}

func (b *ch341) out(data []byte) error {
	n, err := b.bulk(writeEP, data, 500)
	if err != nil {
		return err
	}
	if n != len(data) {
		return errors.New("Unvollständige USB-Übertragung.")
	}
	return nil
}

func (b *ch341) read(data []byte) error {
	deadline := time.Now().Add(600 * time.Millisecond)
	for len(data) > 0 {
		ms := time.Until(deadline).Milliseconds()
		if ms <= 0 {
			return failure{Timeout, "Zeitüberschreitung bei USB-Antwort."}
		}
		n, err := b.bulk(readEP, data, uint32(min(ms, 500)))
		if err != nil {
			return err
		}
		if n <= 0 || n > len(data) {
			return errors.New("Ungültige USB-Antwort.")
		}
		data = data[n:]
	}
	return nil
}

func (b *ch341) pin(index byte, high bool) error {
	if high {
		b.pins |= 1 << index
	} else {
		b.pins &^= 1 << index
	}
	// CH341 UIO: D0, D1, D2, D3 and D5 are outputs. D4 is BUSY.
	return b.out([]byte{0xab, 0x80 | b.pins, 0x40 | 0x2f, 0x20})
}

func (b *ch341) busy() (bool, error) {
	if err := b.out([]byte{0xa0}); err != nil {
		return false, err
	}
	var data [6]byte
	err := b.read(data[:])
	return data[0]&(1<<pinBusy) != 0, err
}

func (b *ch341) exchange(request []byte) (response []byte, err error) {
	// All supported commands fit one 32-byte USB frame including SPI opcode.
	if len(request) == 0 || len(request) > 31 {
		return nil, errors.New("Ungültige SPI-Länge.")
	}
	buf := make([]byte, len(request)+1)
	buf[0] = 0xa8
	for i, v := range request {
		buf[i+1] = bits.Reverse8(v)
	}
	if err = b.pin(pinCS, false); err != nil {
		return nil, err
	}
	defer func() {
		if release := b.pin(pinCS, true); err == nil {
			err = release
		}
	}()
	if err = b.out(buf); err != nil {
		return nil, err
	}
	response = buf[1:]
	if err = b.read(response); err != nil {
		return nil, err
	}
	for i, v := range response {
		response[i] = bits.Reverse8(v)
	}
	return response, nil
}
