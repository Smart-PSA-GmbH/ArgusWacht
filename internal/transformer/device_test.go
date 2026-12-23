// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package transformer

import (
	"math"
	"slices"
	"strings"
	"testing"
)

type testDevice struct{ offset float64 }

func (d testDevice) Logits(_ []float64, _ int, _ []int, ref func() []float64) []float64 {
	z := ref()
	z[0] += d.offset
	return z
}

func TestDeviceValidationAndThreshold(t *testing.T) {
	if !CheckDevice(testDevice{}) || CheckDevice(testDevice{1}) || CheckDevice(testDevice{math.NaN()}) {
		t.Fatal("broken device check")
	}
	m, _, err := Train(t.Context(), strings.NewReader("ssh.login.ok portal.open.ok ssh.login.ok\n"), 1, 42)
	if err != nil {
		t.Fatal(err)
	}
	ids := []int{1}
	cpu := m.infer(ids, 0)
	// A small perturbation changes which side of the threshold this
	// prediction falls on. Near the threshold the CPU answer must win.
	threshold := cpu[0] + 1e-8
	if got := m.WithDevice(testDevice{1e-5}, threshold).infer(ids, 0); !slices.Equal(cpu, got) {
		t.Fatal("borderline decision differed from CPU")
	}
	if got := m.WithDevice(testDevice{1e-5}, cpu[0]+.01).infer(ids, 0); slices.Equal(cpu, got) {
		t.Fatal("accelerator bypassed away from threshold")
	}
	if got := m.WithDevice(testDevice{math.NaN()}, threshold).infer(ids, 0); !slices.Equal(cpu, got) {
		t.Fatal("invalid number leaked from device")
	}
}

func BenchmarkSitePrediction(b *testing.B) {
	m, _, err := TrainSite(b.Context(), siteSample())
	if err != nil {
		b.Fatal(err)
	}
	h := strings.Fields("rdp.login.ok ssh.login.ok keycloak.login.ok javascript.dashboard_open.ok php.vehicle_read.ok")
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_, known, _ := m.Predict(h, "java.vehicle_export.ok")
		if !known {
			b.Fatal("unexpected abstention")
		}
	}
}
