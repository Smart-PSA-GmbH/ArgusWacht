// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package spectrum

import (
	"context"
	"log/slog"
	"slices"
	"sync/atomic"
	"time"

	"feuerwache.local/monitor/internal/meshstick"
)

type ExchangeFunc func(context.Context, Report) (Plan, error)
type receiver struct {
	devices           func() ([]string, error)
	scan              func(context.Context, string, []int64, bool, func() []int, func([]float64) error) error
	poll, idle, retry time.Duration
}
type reader struct {
	job     Job
	cancel  context.CancelFunc
	done    chan struct{}
	samples chan Sample
	focus   atomic.Pointer[Recheck]
}

func (w *reader) indices() []int {
	if f := w.focus.Load(); f != nil {
		return f.Indices
	}
	return nil
}

// RunReceiver owns only explicitly assigned ports. An expired or invalid plan
// stops reception instead of continuing on a previously approved USB device.
func RunReceiver(ctx context.Context, exchange ExchangeFunc, log *slog.Logger) {
	r := receiver{meshstick.Devices, meshstick.ScanFocused, time.Second, 5 * time.Second, 10 * time.Second}
	r.run(ctx, exchange, log)
}

func (r receiver) read(ctx context.Context, w *reader, log *slog.Logger) {
	defer close(w.done)
	b := w.job.grid()
	frequencies := b.Frequencies()
	for ctx.Err() == nil {
		start := time.Now()
		err := r.scan(ctx, w.job.Port, frequencies, b.narrow(), w.indices, func(levels []float64) error {
			ms := int(time.Since(start).Milliseconds())
			sample := Sample{Key: w.job.Key, Levels: slices.Clone(levels), SweepMS: ms}
			if ms > 45000 {
				sample = Sample{Key: w.job.Key, Failed: true, fault: meshstick.Timeout}
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case w.samples <- sample:
			}
			// Avoid saturating USB on a one-frequency plan. Measure sweep time
			// separately from the delay before the next scan.
			if delay := r.poll - time.Since(start); delay > 0 {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(delay):
				}
			}
			start = time.Now()
			return nil
		})
		if ctx.Err() != nil {
			return
		}
		fault := meshstick.Classify(err)
		log.Warn("Funkmessung unterbrochen", "port", w.job.Port, "reason", scanHint(fault))
		select {
		case <-ctx.Done():
			return
		case w.samples <- Sample{Key: w.job.Key, Failed: true, fault: fault}:
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(r.retry):
		}
	}
}

func (r receiver) run(ctx context.Context, exchange ExchangeFunc, log *slog.Logger) {
	active := map[string]*reader{}
	stop := func(port string) {
		w := active[port]
		w.cancel()
		<-w.done
		delete(active, port)
	}
	defer func() {
		for port := range active {
			stop(port)
		}
	}()
	var token string
	var ports []string
	var fault meshstick.Fault
	var failed, disconnected bool
	var nextDiscovery time.Time
	for ctx.Err() == nil {
		if !time.Now().Before(nextDiscovery) {
			discovered, err := r.devices()
			failed = err != nil
			fault = meshstick.Classify(err)
			ports = nil
			if !failed {
				ports = discovered[:min(maxPorts, len(discovered))]
			}
			nextDiscovery = time.Now().Add(r.idle)
		}
		report := Report{Token: token, Ports: ports, Failed: failed, fault: fault}
		for port, w := range active {
			if !slices.Contains(ports, port) {
				stop(port)
				continue
			}
			select {
			case s := <-w.samples:
				report.Samples = append(report.Samples, s)
			default:
			}
		}
		request, cancel := context.WithTimeout(ctx, 6*time.Second)
		plan, err := exchange(request, report)
		cancel()
		if ctx.Err() != nil {
			return
		}
		delay := r.poll
		if err != nil || !plan.Valid() {
			for port := range active {
				stop(port)
			}
			token = ""
			if !disconnected {
				log.Warn("Kein gültiger Messplan. Funkmessung pausiert.")
			}
			disconnected = true
			delay = r.idle
		} else {
			disconnected = false
			token = plan.Token
			for port, w := range active {
				if !slices.Contains(plan.Jobs, w.job) {
					stop(port)
				}
			}
			for _, job := range plan.Jobs {
				if !slices.Contains(ports, job.Port) {
					continue
				}
				var focus *Recheck
				for i := range plan.Rechecks {
					if plan.Rechecks[i].Key == job.Key {
						focus = &plan.Rechecks[i]
						break
					}
				}
				// Changing the selection must not reset an in-progress sweep.
				if w := active[job.Port]; w != nil {
					w.focus.Store(focus)
					continue
				}
				child, stopJob := context.WithCancel(ctx)
				w := &reader{job: job, cancel: stopJob, done: make(chan struct{}), samples: make(chan Sample, 1)}
				w.focus.Store(focus)
				active[job.Port] = w
				go r.read(child, w, log)
			}
			if len(plan.Jobs) == 0 {
				token = ""
				delay = r.idle
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}
