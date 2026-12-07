// Copyright (C) 2019-2026 vdaas.org vald team <vald@vdaas.org>
//
// Licensed under the Apache License, Version 2.0 (the "License");
// You may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	https://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package metrics

import (
	"context"
	"math"
	"time"

	"go.opentelemetry.io/otel/metric"

	obsmetrics "github.com/vdaas/vald/internal/observability/metrics"
)

const (
	quantileP50 = 0.5
	quantileP90 = 0.9
)

// counterSpec describes a cumulative counter exported from GlobalSnapshot.
type counterSpec struct {
	get  func(*GlobalSnapshot) uint64
	name string
	desc string
}

// quantileSpec describes a latency-like gauge exported as a t-digest quantile in milliseconds.
type quantileSpec struct {
	name string
	desc string
	q    float64
}

// quantileGauge is a registered quantileSpec.
type quantileGauge struct {
	gauge metric.Float64ObservableGauge
	q     float64
}

//nolint:gochecknoglobals // immutable metric definition tables, effectively consts
var (
	counterSpecs = []counterSpec{
		{name: "e2e_total_requests", desc: "Total number of requests", get: func(s *GlobalSnapshot) uint64 { return s.Total }},
		{name: "e2e_total_errors", desc: "Total number of errors", get: func(s *GlobalSnapshot) uint64 { return s.Errors }},
	}

	latencySpecs = []quantileSpec{
		{name: "e2e_latency_p50", desc: "Latency P50", q: quantileP50},
		{name: "e2e_latency_p90", desc: "Latency P90", q: quantileP90},
		{name: "e2e_latency_p99", desc: "Latency P99", q: quantileP99},
		{name: "e2e_latency_max", desc: "Latency Max", q: 1.0},
		{name: "e2e_latency_min", desc: "Latency Min", q: 0.0},
	}

	// queueWaitSpecs has no min entry: e2e_queue_wait_min is deliberately not exported (asserted by TestOTELMetrics_Instruments).
	queueWaitSpecs = []quantileSpec{
		{name: "e2e_queue_wait_p50", desc: "Queue Wait P50", q: quantileP50},
		{name: "e2e_queue_wait_p90", desc: "Queue Wait P90", q: quantileP90},
		{name: "e2e_queue_wait_p99", desc: "Queue Wait P99", q: quantileP99},
		{name: "e2e_queue_wait_max", desc: "Queue Wait Max", q: 1.0},
	}
)

type otelMetrics struct {
	collector Collector
}

// NewOTELMetrics returns a Metric that exports the GlobalSnapshot of c as OTLP instruments.
// The snapshot is read from the Collector on each collection, but strategy collectors are merged
// into the shared Collector only when a strategy finishes (MergeInto), so exported values are
// updated at strategy boundaries, not per request.
func NewOTELMetrics(c Collector) obsmetrics.Metric {
	return &otelMetrics{
		collector: c,
	}
}

func (o *otelMetrics) View() ([]obsmetrics.View, error) {
	return nil, nil
}

func (o *otelMetrics) Register(m obsmetrics.Meter) error {
	observables := make([]metric.Observable, 0, len(counterSpecs)+len(latencySpecs)+len(queueWaitSpecs))

	counters := make([]metric.Int64ObservableCounter, 0, len(counterSpecs))
	for _, s := range counterSpecs {
		c, err := m.Int64ObservableCounter(
			s.name,
			obsmetrics.WithDescription(s.desc),
			obsmetrics.WithUnit(obsmetrics.Dimensionless),
		)
		if err != nil {
			return err
		}
		counters = append(counters, c)
		observables = append(observables, c)
	}

	register := func(specs []quantileSpec) ([]quantileGauge, error) {
		gs := make([]quantileGauge, 0, len(specs))
		for _, s := range specs {
			g, err := m.Float64ObservableGauge(
				s.name,
				obsmetrics.WithDescription(s.desc),
				obsmetrics.WithUnit(obsmetrics.Milliseconds),
			)
			if err != nil {
				return nil, err
			}
			gs = append(gs, quantileGauge{gauge: g, q: s.q})
			observables = append(observables, g)
		}
		return gs, nil
	}
	latency, err := register(latencySpecs)
	if err != nil {
		return err
	}
	queueWait, err := register(queueWaitSpecs)
	if err != nil {
		return err
	}

	_, err = m.RegisterCallback(func(_ context.Context, obs metric.Observer) error {
		snap := o.collector.GlobalSnapshot()
		if snap == nil {
			return nil
		}

		for i, s := range counterSpecs {
			obs.ObserveInt64(counters[i], safeInt64(s.get(snap)))
		}
		observeQuantiles(obs, snap.LatPercentiles, latency)
		observeQuantiles(obs, snap.QWPercentiles, queueWait)
		return nil
	}, observables...)

	return err
}

func observeQuantiles(obs metric.Observer, td TDigest, gs []quantileGauge) {
	if td == nil {
		return
	}
	for _, g := range gs {
		obs.ObserveFloat64(g.gauge, nsToMs(td.Quantile(g.q)))
	}
}

func safeInt64(v uint64) int64 {
	if v > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(v)
}

func nsToMs(ns float64) float64 {
	return ns / float64(time.Millisecond)
}
