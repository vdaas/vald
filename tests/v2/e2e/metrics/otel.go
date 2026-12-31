// Copyright (C) 2019-2027 vdaas.org vald team <vald@vdaas.org>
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

	"github.com/vdaas/vald/internal/errors"
	obsmetrics "github.com/vdaas/vald/internal/observability/metrics"
	"github.com/vdaas/vald/internal/sync"
	"go.opentelemetry.io/otel/metric"
)

// quantileP90 is defined in metrics.go together with the other percentile constants.
const quantileP50 = 0.5

// counterSpec describes a cumulative counter exported from GlobalSnapshot.
type counterSpec struct {
	get  func(*GlobalSnapshot) uint64
	name string
	desc string
}

// gaugeSpec describes a gauge exported in milliseconds. get returns the value in nanoseconds and whether
// it is available. A gauge is absent (ok == false) when its source has no samples yet (histogram Total == 0,
// e.g. before the first MergeInto) or the value is not finite: a reported 0 would be indistinguishable
// from a real 0 ms measurement.
// Latency values come from the GlobalSnapshot accessors, which implement exactly this rule; queue wait applies
// the same rule directly (queueWaitSampled, hasQWPercentiles, finiteValue). Extrema are actually
// recorded histogram min/max, not t-digest Quantile(0)/Quantile(1), which are centroid means and can differ
// once samples are merged.
type gaugeSpec struct {
	get  func(*GlobalSnapshot) (float64, bool)
	name string
	desc string
}

//nolint:gochecknoglobals // immutable metric definition tables, effectively consts
var (
	counterSpecs = []counterSpec{
		{name: "e2e_total_requests", desc: "Total number of requests", get: func(s *GlobalSnapshot) uint64 { return s.Total }},
		{name: "e2e_total_errors", desc: "Total number of errors", get: func(s *GlobalSnapshot) uint64 { return s.Errors }},
	}

	// gaugeSpecs has no queue wait min entry: the metric set of the original proposal (#3474) is kept, and
	// TestOTELMetrics_Instruments asserts that e2e_queue_wait_min is not exported.
	gaugeSpecs = []gaugeSpec{
		{name: "e2e_latency_p50", desc: "Latency P50", get: latencyQuantile(quantileP50)},
		{name: "e2e_latency_p90", desc: "Latency P90", get: latencyQuantile(quantileP90)},
		{name: "e2e_latency_p99", desc: "Latency P99", get: latencyQuantile(quantileP99)},
		{name: "e2e_latency_max", desc: "Latency Max", get: (*GlobalSnapshot).latencyMaxNS},
		{name: "e2e_latency_min", desc: "Latency Min", get: (*GlobalSnapshot).latencyMinNS},
		{name: "e2e_queue_wait_p50", desc: "Queue Wait P50", get: queueWaitQuantile(quantileP50)},
		{name: "e2e_queue_wait_p90", desc: "Queue Wait P90", get: queueWaitQuantile(quantileP90)},
		{name: "e2e_queue_wait_p99", desc: "Queue Wait P99", get: queueWaitQuantile(quantileP99)},
		{name: "e2e_queue_wait_max", desc: "Queue Wait Max", get: func(s *GlobalSnapshot) (float64, bool) {
			if !queueWaitSampled(s) {
				return 0, false
			}
			return finiteValue(s.QueueWaits.Max)
		}},
	}
)

func latencyQuantile(q float64) func(*GlobalSnapshot) (float64, bool) {
	return func(s *GlobalSnapshot) (float64, bool) {
		return s.latencyQuantileNS(q)
	}
}

// queueWaitSampled reports whether the queue wait histogram has recorded at least one sample.
func queueWaitSampled(s *GlobalSnapshot) bool {
	return s != nil && s.QueueWaits != nil && s.QueueWaits.Total > 0
}

func queueWaitQuantile(q float64) func(*GlobalSnapshot) (float64, bool) {
	return func(s *GlobalSnapshot) (float64, bool) {
		if !queueWaitSampled(s) {
			return 0, false
		}
		if s.hasQWPercentiles() {
			if v, ok := finiteValue(s.QWPercentiles.Quantile(q)); ok {
				return v, true
			}
		}
		if s.QueueWaits.Total == 1 {
			return finiteValue(s.QueueWaits.Mean)
		}
		return 0, false
	}
}

// snapshotStamp identifies the aggregated state of a collector: generation changes whenever a record
// or merge finishes, and is cheap to read compared with GlobalSnapshot.
type snapshotStamp struct {
	generation  uint64
	total       uint64
	errors      uint64
	lastUpdated int64
}

// stamper is implemented by collectors that can report a snapshotStamp. Collectors that do not
// implement it are snapshotted on every collection.
type stamper interface {
	snapshotStamp() snapshotStamp
}

type otelMetrics struct {
	collector Collector
	snap      *GlobalSnapshot
	stamp     snapshotStamp
	mu        sync.Mutex
}

// NewOTELMetrics returns a Metric that exports the GlobalSnapshot of c as OTLP instruments.
// The snapshot is read from the Collector on each collection, but strategy collectors are merged
// into the shared Collector only when a strategy finishes (MergeInto), so exported values are
// updated at strategy boundaries, not per request, so the snapshot is reused while the collector
// reports an unchanged snapshotStamp. A nil Collector is rejected by Register.
func NewOTELMetrics(c Collector) obsmetrics.Metric {
	return &otelMetrics{
		collector: c,
	}
}

// View returns no custom views: the gauges and counters use the SDK's default aggregation.
func (o *otelMetrics) View() ([]obsmetrics.View, error) {
	return nil, nil
}

// snapshot returns the GlobalSnapshot of the collector, rebuilding it only when the collector's
// stamp changed since the previous collection (cloning the t-digests and sorting the exemplars on
// every export interval is wasted work between strategy boundaries). The returned snapshot must not
// be modified.
func (o *otelMetrics) snapshot() *GlobalSnapshot {
	s, ok := o.collector.(stamper)
	if !ok {
		return o.collector.GlobalSnapshot()
	}
	// The stamp is read before the snapshot. A record in progress advances generation only after it
	// finishes, so a partial state cannot be cached under the stamp of the completed record.
	cur := s.snapshotStamp()
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.snap == nil || o.stamp != cur {
		o.snap = o.collector.GlobalSnapshot()
		o.stamp = cur
	}
	return o.snap
}

func (o *otelMetrics) Register(m obsmetrics.Meter) error {
	if o == nil || o.collector == nil {
		return errors.Wrap(errors.ErrInvalidConfig, "otel metrics require a non-nil collector")
	}

	observables := make([]metric.Observable, 0, len(counterSpecs)+len(gaugeSpecs))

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

	gauges := make([]metric.Float64ObservableGauge, 0, len(gaugeSpecs))
	for _, s := range gaugeSpecs {
		g, err := m.Float64ObservableGauge(
			s.name,
			obsmetrics.WithDescription(s.desc),
			obsmetrics.WithUnit(obsmetrics.Milliseconds),
		)
		if err != nil {
			return err
		}
		gauges = append(gauges, g)
		observables = append(observables, g)
	}

	_, err := m.RegisterCallback(func(_ context.Context, obs metric.Observer) error {
		snap := o.snapshot()
		if snap == nil {
			return nil
		}

		for i, s := range counterSpecs {
			obs.ObserveInt64(counters[i], safeInt64(s.get(snap)))
		}
		for i, s := range gaugeSpecs {
			if v, ok := s.get(snap); ok {
				obs.ObserveFloat64(gauges[i], nsToMs(v))
			}
		}
		return nil
	}, observables...)

	return err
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
