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
	"testing"
	"time"

	"github.com/vdaas/vald/internal/errors"
	"github.com/vdaas/vald/internal/sync/atomic"
	"github.com/vdaas/vald/internal/sync/errgroup"
	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

const (
	otelTotalRequests = "e2e_total_requests"
	otelTotalErrors   = "e2e_total_errors"
	otelLatencyP50    = "e2e_latency_p50"
	otelLatencyP90    = "e2e_latency_p90"
	otelLatencyP99    = "e2e_latency_p99"
	otelLatencyMax    = "e2e_latency_max"
	otelLatencyMin    = "e2e_latency_min"
	otelQueueWaitP50  = "e2e_queue_wait_p50"
	otelQueueWaitP90  = "e2e_queue_wait_p90"
	otelQueueWaitP99  = "e2e_queue_wait_p99"
	otelQueueWaitMax  = "e2e_queue_wait_max"
)

// snapshotCollector overrides GlobalSnapshot of the embedded Collector to inject arbitrary snapshots.
type snapshotCollector struct {
	Collector
	snap *GlobalSnapshot
}

func (s *snapshotCollector) GlobalSnapshot() *GlobalSnapshot {
	return s.snap
}

// nanDigest is a TDigest whose quantiles are not finite.
type nanDigest struct {
	TDigest
}

func (nanDigest) Quantile(float64) float64 {
	return math.NaN()
}

func (nanDigest) ForEachCentroid(f func(float64, float64) bool) {
	f(0, 1)
}

// collectOTEL registers NewOTELMetrics(c) on an SDK meter and returns the collected gauge values,
// the collected counter values as exact int64 values, and the metric descriptors per instrument name.
func collectOTEL(
	ctx context.Context, t *testing.T, c Collector,
) (map[string]float64, map[string]int64, map[string]metricdata.Metrics, error) {
	t.Helper()
	reader := metric.NewManualReader()
	mp := metric.NewMeterProvider(metric.WithReader(reader))
	defer func() {
		if err := mp.Shutdown(ctx); err != nil {
			t.Errorf("failed to shutdown meter provider: %v", err)
		}
	}()

	if err := NewOTELMetrics(c).Register(mp.Meter("test")); err != nil {
		return nil, nil, nil, err
	}
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(ctx, &rm); err != nil {
		return nil, nil, nil, err
	}
	return otelMetricData(&rm)
}

// otelMetricData extracts the collected gauge values, exact counter values and metric descriptors
// from rm.
func otelMetricData(
	rm *metricdata.ResourceMetrics,
) (map[string]float64, map[string]int64, map[string]metricdata.Metrics, error) {
	vals := make(map[string]float64)
	counters := make(map[string]int64)
	ms := make(map[string]metricdata.Metrics)
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			ms[m.Name] = m
			switch d := m.Data.(type) {
			case metricdata.Sum[int64]:
				if len(d.DataPoints) != 1 {
					return nil, nil, nil, errors.Errorf("%s: got %d data points, want 1", m.Name, len(d.DataPoints))
				}
				counters[m.Name] = d.DataPoints[0].Value
			case metricdata.Gauge[float64]:
				if len(d.DataPoints) != 1 {
					return nil, nil, nil, errors.Errorf("%s: got %d data points, want 1", m.Name, len(d.DataPoints))
				}
				vals[m.Name] = d.DataPoints[0].Value
			default:
				return nil, nil, nil, errors.Errorf("%s: unexpected data type %T", m.Name, m.Data)
			}
		}
	}
	return vals, counters, ms, nil
}

func newRecordedCollector(
	ctx context.Context, t *testing.T, total, errs int, latency, queueWait time.Duration,
) Collector {
	t.Helper()
	c, err := NewCollector()
	if err != nil {
		t.Fatal(err)
	}
	for i := range total {
		rr := &RequestResult{
			Latency:   latency,
			QueueWait: queueWait,
		}
		if i < errs {
			rr.Err = errors.New("e2e test error")
		}
		c.Record(ctx, uint64(i), rr)
	}
	return c
}

// otelWant is the expected outcome of registering an OTEL adapter.
type otelWant struct {
	// vals are the expected gauge values; counters are the expected counter values, compared exactly.
	vals     map[string]float64
	counters map[string]int64
	// names that must be reported; nil means allNames.
	names []string
}

type otelCase struct {
	collector func(context.Context, *testing.T) Collector
	name      string
	want      otelWant
}

// runOTELCases registers the adapter of every case on an SDK meter and compares the collected instruments.
func runOTELCases(t *testing.T, tests []otelCase) {
	t.Helper()
	const eps = 1e-6
	allNames := []string{
		otelTotalRequests, otelTotalErrors,
		otelLatencyP50, otelLatencyP90, otelLatencyP99, otelLatencyMax, otelLatencyMin,
		otelQueueWaitP50, otelQueueWaitP90, otelQueueWaitP99, otelQueueWaitMax,
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()

			vals, counters, _, err := collectOTEL(ctx, t, tc.collector(ctx, t))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			names := tc.want.names
			if names == nil {
				names = allNames
			}
			if len(vals)+len(counters) != len(names) {
				t.Errorf("got %d instruments %v %v, want %d %v", len(vals)+len(counters), counters, vals, len(names), names)
			}
			for _, n := range names {
				_, isGauge := vals[n]
				_, isCounter := counters[n]
				if !isGauge && !isCounter {
					t.Errorf("instrument %q is not reported", n)
				}
			}
			for n, w := range tc.want.counters {
				got, ok := counters[n]
				if !ok {
					t.Errorf("counter %q is not reported", n)
					continue
				}
				if got != w {
					t.Errorf("%s: got %d, want %d", n, got, w)
				}
			}
			for n, w := range tc.want.vals {
				got, ok := vals[n]
				if !ok {
					t.Errorf("instrument %q is not reported", n)
					continue
				}
				if math.IsNaN(got) || math.Abs(got-w) > eps*math.Max(1, math.Abs(w)) {
					t.Errorf("%s: got %v, want %v", n, got, w)
				}
			}
		})
	}
}

func TestOTELMetrics_Register(t *testing.T) {
	t.Parallel()

	tests := []otelCase{
		{
			name: "total requests and errors match the recorded counts",
			collector: func(ctx context.Context, t *testing.T) Collector {
				t.Helper()
				return newRecordedCollector(ctx, t, 10, 3, 5*time.Millisecond, time.Millisecond)
			},
			want: otelWant{counters: map[string]int64{
				otelTotalRequests: 10,
				otelTotalErrors:   3,
			}},
		},
		{
			name: "latency and queue wait are converted from nanoseconds to milliseconds",
			collector: func(ctx context.Context, t *testing.T) Collector {
				t.Helper()
				return newRecordedCollector(ctx, t, 5, 0, 50*time.Millisecond, 2*time.Millisecond)
			},
			want: otelWant{vals: map[string]float64{
				otelLatencyP50:   50,
				otelLatencyP90:   50,
				otelLatencyP99:   50,
				otelLatencyMax:   50,
				otelLatencyMin:   50,
				otelQueueWaitP50: 2,
				otelQueueWaitP90: 2,
				otelQueueWaitP99: 2,
				otelQueueWaitMax: 2,
			}},
		},
		{
			name: "extrema are the recorded min/max even when the t-digest merges samples into one centroid",
			collector: func(ctx context.Context, t *testing.T) Collector {
				t.Helper()
				c, err := NewCollector(
					WithLatencyTDigest(WithTDigestCompression(1), WithTDigestNumShards(1)),
					WithQueueWaitTDigest(WithTDigestCompression(1), WithTDigestNumShards(1)),
				)
				if err != nil {
					t.Fatal(err)
				}
				c.Record(ctx, 0, &RequestResult{Latency: time.Millisecond, QueueWait: time.Millisecond})
				c.Record(ctx, 1, &RequestResult{Latency: 3 * time.Millisecond, QueueWait: 3 * time.Millisecond})
				return c
			},
			want: otelWant{vals: map[string]float64{
				otelLatencyMin:   1,
				otelLatencyMax:   3,
				otelQueueWaitMax: 3,
			}},
		},
		{
			name: "a single recorded sample is reported for every latency and queue wait value",
			collector: func(ctx context.Context, t *testing.T) Collector {
				t.Helper()
				return newRecordedCollector(ctx, t, 1, 0, 7*time.Millisecond, 3*time.Millisecond)
			},
			want: otelWant{vals: map[string]float64{
				otelLatencyP50:   7,
				otelLatencyP90:   7,
				otelLatencyP99:   7,
				otelLatencyMax:   7,
				otelLatencyMin:   7,
				otelQueueWaitP50: 3,
				otelQueueWaitP90: 3,
				otelQueueWaitP99: 3,
				otelQueueWaitMax: 3,
			}},
		},
		{
			name: "uint64 counters above MaxInt64 are clamped to MaxInt64",
			collector: func(context.Context, *testing.T) Collector {
				return &snapshotCollector{snap: &GlobalSnapshot{Total: math.MaxUint64, Errors: math.MaxInt64 + 1}}
			},
			want: otelWant{
				names: []string{otelTotalRequests, otelTotalErrors},
				counters: map[string]int64{
					otelTotalRequests: math.MaxInt64,
					otelTotalErrors:   math.MaxInt64,
				},
			},
		},
		{
			name: "uint64 counters at MaxInt64 are preserved",
			collector: func(context.Context, *testing.T) Collector {
				return &snapshotCollector{snap: &GlobalSnapshot{Total: math.MaxInt64, Errors: 1}}
			},
			want: otelWant{
				names: []string{otelTotalRequests, otelTotalErrors},
				counters: map[string]int64{
					otelTotalRequests: math.MaxInt64,
					otelTotalErrors:   1,
				},
			},
		},
	}

	runOTELCases(t, tests)
}

func TestOTELMetrics_RegisterEdgeCases(t *testing.T) {
	t.Parallel()

	tests := []otelCase{
		{
			name: "latency quantiles fall back to the histogram mean for a single sample with an empty t-digest",
			collector: func(_ context.Context, t *testing.T) Collector {
				t.Helper()
				td, err := NewTDigest()
				if err != nil {
					t.Fatal(err)
				}
				return &snapshotCollector{snap: &GlobalSnapshot{
					Total:          1,
					LatPercentiles: td,
					Latencies:      &HistogramSnapshot{Total: 1, Mean: 4e6, Min: 4e6, Max: 4e6},
				}}
			},
			want: otelWant{
				names: []string{
					otelTotalRequests, otelTotalErrors,
					otelLatencyP50, otelLatencyP90, otelLatencyP99, otelLatencyMax, otelLatencyMin,
				},
				vals: map[string]float64{
					otelLatencyP50: 4,
					otelLatencyP99: 4,
					otelLatencyMax: 4,
					otelLatencyMin: 4,
				},
			},
		},
		{
			name: "queue wait quantiles fall back to the histogram mean for a single sample with an empty t-digest",
			collector: func(_ context.Context, t *testing.T) Collector {
				t.Helper()
				td, err := NewTDigest()
				if err != nil {
					t.Fatal(err)
				}
				return &snapshotCollector{snap: &GlobalSnapshot{
					Total:         1,
					QWPercentiles: td,
					QueueWaits:    &HistogramSnapshot{Total: 1, Mean: 4e6, Min: 4e6, Max: 4e6},
				}}
			},
			want: otelWant{
				names: []string{
					otelTotalRequests, otelTotalErrors,
					otelQueueWaitP50, otelQueueWaitP90, otelQueueWaitP99, otelQueueWaitMax,
				},
				counters: map[string]int64{
					otelTotalRequests: 1,
					otelTotalErrors:   0,
				},
				vals: map[string]float64{
					otelQueueWaitP50: 4,
					otelQueueWaitP90: 4,
					otelQueueWaitP99: 4,
					otelQueueWaitMax: 4,
				},
			},
		},
		{
			name: "empty queue-wait t-digest with multiple samples omits quantiles instead of reporting 0 ms",
			collector: func(_ context.Context, t *testing.T) Collector {
				t.Helper()
				td, err := NewTDigest()
				if err != nil {
					t.Fatal(err)
				}
				return &snapshotCollector{snap: &GlobalSnapshot{
					Total:         2,
					QWPercentiles: td,
					QueueWaits:    &HistogramSnapshot{Total: 2, Mean: 4e6, Min: 1e6, Max: 7e6},
				}}
			},
			want: otelWant{
				names: []string{otelTotalRequests, otelTotalErrors, otelQueueWaitMax},
				counters: map[string]int64{
					otelTotalRequests: 2,
					otelTotalErrors:   0,
				},
				vals: map[string]float64{otelQueueWaitMax: 7},
			},
		},
		{
			name: "non-finite t-digest quantiles are not reported while the finite histogram max still is",
			collector: func(context.Context, *testing.T) Collector {
				return &snapshotCollector{snap: &GlobalSnapshot{
					Total:         1,
					QWPercentiles: nanDigest{},
					QueueWaits:    &HistogramSnapshot{Total: 1, Mean: math.NaN(), Max: 2e6},
				}}
			},
			want: otelWant{
				names:    []string{otelTotalRequests, otelTotalErrors, otelQueueWaitMax},
				counters: map[string]int64{otelTotalRequests: 1},
				vals:     map[string]float64{otelQueueWaitMax: 2},
			},
		},
		{
			name: "non-finite histogram extrema are not reported",
			collector: func(context.Context, *testing.T) Collector {
				return &snapshotCollector{snap: &GlobalSnapshot{
					Total:      1,
					Latencies:  &HistogramSnapshot{Total: 1, Mean: math.NaN(), Min: math.Inf(1), Max: math.NaN()},
					QueueWaits: &HistogramSnapshot{Total: 1, Mean: math.NaN(), Min: math.Inf(1), Max: math.Inf(-1)},
				}}
			},
			want: otelWant{
				names:    []string{otelTotalRequests, otelTotalErrors},
				counters: map[string]int64{otelTotalRequests: 1},
			},
		},
		{
			name: "histograms without samples are not reported even with finite extrema",
			collector: func(_ context.Context, t *testing.T) Collector {
				t.Helper()
				td, err := NewTDigest()
				if err != nil {
					t.Fatal(err)
				}
				return &snapshotCollector{snap: &GlobalSnapshot{
					LatPercentiles: td,
					QWPercentiles:  td,
					Latencies:      &HistogramSnapshot{Total: 0, Min: 1e6, Max: 2e6, Mean: 1e6},
					QueueWaits:     &HistogramSnapshot{Total: 0, Min: 1e6, Max: 2e6},
				}}
			},
			want: otelWant{
				names:    []string{otelTotalRequests, otelTotalErrors},
				counters: map[string]int64{otelTotalRequests: 0, otelTotalErrors: 0},
			},
		},
		{
			name: "empty collector reports zero counters and no gauges, as a zero gauge is indistinguishable from a real 0 ms",
			collector: func(_ context.Context, t *testing.T) Collector {
				t.Helper()
				c, err := NewCollector()
				if err != nil {
					t.Fatal(err)
				}
				return c
			},
			want: otelWant{
				names: []string{otelTotalRequests, otelTotalErrors},
				counters: map[string]int64{
					otelTotalRequests: 0,
					otelTotalErrors:   0,
				},
			},
		},
		{
			name: "nil percentiles only report the counters",
			collector: func(context.Context, *testing.T) Collector {
				return &snapshotCollector{snap: &GlobalSnapshot{Total: 7, Errors: 2}}
			},
			want: otelWant{
				names: []string{otelTotalRequests, otelTotalErrors},
				counters: map[string]int64{
					otelTotalRequests: 7,
					otelTotalErrors:   2,
				},
			},
		},
		{
			name: "nil snapshot reports nothing",
			collector: func(context.Context, *testing.T) Collector {
				return &snapshotCollector{}
			},
			want: otelWant{names: []string{}},
		},
	}

	runOTELCases(t, tests)
}

func TestOTELMetrics_Instruments(t *testing.T) {
	t.Parallel()

	c := newRecordedCollector(t.Context(), t, 3, 1, time.Millisecond, time.Millisecond)
	_, _, ms, err := collectOTEL(t.Context(), t, c)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name        string
		description string
		unit        string
		monotonic   bool
	}{
		{name: otelTotalRequests, description: "Total number of requests", unit: "1", monotonic: true},
		{name: otelTotalErrors, description: "Total number of errors", unit: "1", monotonic: true},
		{name: otelLatencyP50, description: "Latency P50", unit: "ms"},
		{name: otelLatencyP90, description: "Latency P90", unit: "ms"},
		{name: otelLatencyP99, description: "Latency P99", unit: "ms"},
		{name: otelLatencyMax, description: "Latency Max", unit: "ms"},
		{name: otelLatencyMin, description: "Latency Min", unit: "ms"},
		{name: otelQueueWaitP50, description: "Queue Wait P50", unit: "ms"},
		{name: otelQueueWaitP90, description: "Queue Wait P90", unit: "ms"},
		{name: otelQueueWaitP99, description: "Queue Wait P99", unit: "ms"},
		{name: otelQueueWaitMax, description: "Queue Wait Max", unit: "ms"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, ok := ms[tc.name]
			if !ok {
				t.Fatalf("instrument %q is not reported", tc.name)
			}
			if m.Description != tc.description {
				t.Errorf("description: got %q, want %q", m.Description, tc.description)
			}
			if m.Unit != tc.unit {
				t.Errorf("unit: got %q, want %q", m.Unit, tc.unit)
			}
			if tc.monotonic {
				sum, ok := m.Data.(metricdata.Sum[int64])
				if !ok {
					t.Fatalf("data: got %T, want metricdata.Sum[int64]", m.Data)
				}
				if !sum.IsMonotonic {
					t.Error("counter must be monotonic")
				}
				return
			}
			if _, ok := m.Data.(metricdata.Gauge[float64]); !ok {
				t.Errorf("data: got %T, want metricdata.Gauge[float64]", m.Data)
			}
		})
	}

	if _, ok := ms["e2e_queue_wait_min"]; ok {
		t.Error("e2e_queue_wait_min must not be exported")
	}
}

// otelInt64Sum returns the value of the single data point of the int64 counter name in rm.
func otelInt64Sum(rm *metricdata.ResourceMetrics, name string) (int64, error) {
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != name {
				continue
			}
			d, ok := m.Data.(metricdata.Sum[int64])
			if !ok {
				return 0, errors.Errorf("%s: unexpected data type %T", name, m.Data)
			}
			if len(d.DataPoints) != 1 {
				return 0, errors.Errorf("%s: got %d data points, want 1", name, len(d.DataPoints))
			}
			return d.DataPoints[0].Value, nil
		}
	}
	return 0, errors.Errorf("instrument %q is not reported", name)
}

// TestOTELMetrics_ConcurrentCollect runs under -race: the reader collects continuously while samples are
// recorded into the shared collector and strategy collectors are merged into it.
func TestOTELMetrics_ConcurrentCollect(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		recordWorkers   int
		recordsPerWork  int
		mergeWorkers    int
		recordsPerMerge int
	}{
		{name: "record only", recordWorkers: 4, recordsPerWork: 200},
		{name: "merge only", mergeWorkers: 4, recordsPerMerge: 200},
		{name: "record and merge", recordWorkers: 4, recordsPerWork: 200, mergeWorkers: 4, recordsPerMerge: 200},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()

			global, err := NewCollector()
			if err != nil {
				t.Fatal(err)
			}
			reader := metric.NewManualReader()
			mp := metric.NewMeterProvider(metric.WithReader(reader))
			defer func() {
				if serr := mp.Shutdown(ctx); serr != nil {
					t.Errorf("failed to shutdown meter provider: %v", serr)
				}
			}()
			if err = NewOTELMetrics(global).Register(mp.Meter("test")); err != nil {
				t.Fatal(err)
			}

			done := make(chan struct{})
			collectEG, _ := errgroup.New(ctx)
			collectEG.Go(func() error {
				var crm metricdata.ResourceMetrics
				for {
					select {
					case <-done:
						return nil
					default:
					}
					if cerr := reader.Collect(ctx, &crm); cerr != nil {
						return cerr
					}
				}
			})

			workEG, _ := errgroup.New(ctx)
			for range tc.recordWorkers {
				workEG.Go(func() error {
					for i := range tc.recordsPerWork {
						global.Record(ctx, uint64(i), &RequestResult{
							Latency:   time.Millisecond,
							QueueWait: time.Microsecond,
						})
					}
					return nil
				})
			}
			for range tc.mergeWorkers {
				workEG.Go(func() error {
					src, nerr := NewCollector()
					if nerr != nil {
						return nerr
					}
					for i := range tc.recordsPerMerge {
						src.Record(ctx, uint64(i), &RequestResult{
							Latency:   2 * time.Millisecond,
							QueueWait: time.Microsecond,
						})
					}
					return src.MergeInto(global)
				})
			}
			werr := workEG.Wait()
			close(done)
			if cerr := collectEG.Wait(); cerr != nil {
				t.Fatalf("concurrent collect failed: %v", cerr)
			}
			if werr != nil {
				t.Fatalf("record/merge failed: %v", werr)
			}

			var rm metricdata.ResourceMetrics
			if err = reader.Collect(ctx, &rm); err != nil {
				t.Fatal(err)
			}
			got, err := otelInt64Sum(&rm, otelTotalRequests)
			if err != nil {
				t.Fatal(err)
			}
			want := int64(tc.recordWorkers*tc.recordsPerWork + tc.mergeWorkers*tc.recordsPerMerge)
			if got != want {
				t.Errorf("%s after MergeInto: got %d, want %d", otelTotalRequests, got, want)
			}
		})
	}
}

// TestOTELMetrics_Register_NilCollector ensures a nil collector is rejected at registration instead of
// panicking inside the first collection callback.
func TestOTELMetrics_Register_NilCollector(t *testing.T) {
	t.Parallel()
	mp := metric.NewMeterProvider()
	defer func() {
		if err := mp.Shutdown(t.Context()); err != nil {
			t.Errorf("failed to shutdown meter provider: %v", err)
		}
	}()

	err := NewOTELMetrics(nil).Register(mp.Meter("test"))
	if !errors.Is(err, errors.ErrInvalidConfig) {
		t.Fatalf("Register() error = %v, want ErrInvalidConfig", err)
	}
}

// countingCollector counts GlobalSnapshot calls and forwards the snapshot stamp of the collector it wraps.
type countingCollector struct {
	Collector
	inner *collector
	calls atomic.Int32
}

func (c *countingCollector) GlobalSnapshot() *GlobalSnapshot {
	c.calls.Add(1)
	return c.Collector.GlobalSnapshot()
}

func (c *countingCollector) snapshotStamp() snapshotStamp {
	return c.inner.snapshotStamp()
}

// TestOTELMetrics_SnapshotReuse ensures the snapshot is rebuilt only when the collector changed
// between collections, and that a change is exported by the next collection.
func TestOTELMetrics_SnapshotReuse(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	c := newRecordedCollector(ctx, t, 4, 1, 5*time.Millisecond, time.Millisecond)
	inner, ok := c.(*collector)
	if !ok {
		t.Fatalf("NewCollector() returned %T, want *collector", c)
	}
	cc := &countingCollector{Collector: c, inner: inner}

	reader := metric.NewManualReader()
	mp := metric.NewMeterProvider(metric.WithReader(reader))
	defer func() {
		if err := mp.Shutdown(ctx); err != nil {
			t.Errorf("failed to shutdown meter provider: %v", err)
		}
	}()
	if err := NewOTELMetrics(cc).Register(mp.Meter("test")); err != nil {
		t.Fatal(err)
	}

	total := func() int64 {
		t.Helper()
		var rm metricdata.ResourceMetrics
		if err := reader.Collect(ctx, &rm); err != nil {
			t.Fatal(err)
		}
		got, err := otelInt64Sum(&rm, otelTotalRequests)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	for range 3 {
		if got := total(); got != 4 {
			t.Fatalf("%s = %d, want 4", otelTotalRequests, got)
		}
	}
	if got := cc.calls.Load(); got != 1 {
		t.Errorf("GlobalSnapshot called %d times for 3 collections of an unchanged collector, want 1", got)
	}

	c.Record(ctx, 4, &RequestResult{Latency: 5 * time.Millisecond, QueueWait: time.Millisecond})
	if got := total(); got != 5 {
		t.Fatalf("%s after Record = %d, want 5", otelTotalRequests, got)
	}
	if got := cc.calls.Load(); got != 2 {
		t.Errorf("GlobalSnapshot called %d times after one change, want 2", got)
	}
}

// interleavingHistogram runs collect before forwarding the first Record call, so a collection can
// observe a collector while Record is between updating the counters and the histograms/digests.
type interleavingHistogram struct {
	Histogram
	collect func()
	calls   atomic.Int32
}

func (h *interleavingHistogram) Record(val float64) {
	if h.calls.Add(1) == 1 {
		h.collect()
	}
	h.Histogram.Record(val)
}

// TestOTELMetrics_SnapshotInterleavedWithRecord ensures a collection that runs while Record is still
// updating the histograms/digests cannot leave an incomplete snapshot cached under the completed
// record's stamp.
func TestOTELMetrics_SnapshotInterleavedWithRecord(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	c, err := NewCollector()
	if err != nil {
		t.Fatal(err)
	}
	inner, ok := c.(*collector)
	if !ok {
		t.Fatalf("NewCollector() returned %T, want *collector", c)
	}

	reader := metric.NewManualReader()
	mp := metric.NewMeterProvider(metric.WithReader(reader))
	defer func() {
		if err := mp.Shutdown(ctx); err != nil {
			t.Errorf("failed to shutdown meter provider: %v", err)
		}
	}()
	if err := NewOTELMetrics(c).Register(mp.Meter("test")); err != nil {
		t.Fatal(err)
	}
	collect := func() (map[string]float64, map[string]int64) {
		t.Helper()
		var rm metricdata.ResourceMetrics
		if err := reader.Collect(ctx, &rm); err != nil {
			t.Fatal(err)
		}
		vals, counters, _, err := otelMetricData(&rm)
		if err != nil {
			t.Fatal(err)
		}
		return vals, counters
	}

	// Prime the snapshot cache before recording so the interleaved collection is a cache candidate.
	if _, counters := collect(); counters[otelTotalRequests] != 0 {
		t.Fatalf("%s before Record = %d, want 0", otelTotalRequests, counters[otelTotalRequests])
	}

	var interleaved bool
	inner.latencies = &interleavingHistogram{
		Histogram: inner.latencies,
		collect: func() {
			interleaved = true
			collect()
		},
	}

	c.Record(ctx, 0, &RequestResult{Latency: 5 * time.Millisecond, QueueWait: 2 * time.Millisecond})
	if !interleaved {
		t.Fatal("a collection was not interleaved during Record")
	}

	vals, counters := collect()
	if got := counters[otelTotalRequests]; got != 1 {
		t.Errorf("%s = %d, want 1", otelTotalRequests, got)
	}
	wantVals := map[string]float64{
		otelLatencyP50:   5,
		otelLatencyP90:   5,
		otelLatencyP99:   5,
		otelLatencyMax:   5,
		otelLatencyMin:   5,
		otelQueueWaitP50: 2,
		otelQueueWaitP90: 2,
		otelQueueWaitP99: 2,
		otelQueueWaitMax: 2,
	}
	for name, want := range wantVals {
		got, ok := vals[name]
		if !ok {
			t.Errorf("instrument %q is not reported", name)
			continue
		}
		if math.Abs(got-want) > 1e-6 {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
}

// NOT IMPLEMENTED BELOW
