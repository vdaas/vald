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

// Package metrics provides a metrics collection and aggregation system for E2E tests.
// It supports recording latencies, queue waits, error counts, and custom counters,
// aggregated both globally and in time/request-based windows (Scales).
package metrics

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/vdaas/vald/internal/errors"
	"github.com/vdaas/vald/internal/net/grpc/codes"
	"github.com/vdaas/vald/internal/net/grpc/status"
	"github.com/vdaas/vald/internal/strings"
	"github.com/vdaas/vald/internal/sync"
	"github.com/vdaas/vald/internal/sync/atomic"
)

const (
	MaxGRPCCodes = 20

	percentMultiplier = 100
	quantileP01       = 0.01
	quantileP05       = 0.05
	quantileP90       = 0.90
	quantileP99       = 0.99
)

// GetRequestResult returns a RequestResult from the pool.
// This helps reduce GC pressure by reusing objects.
func GetRequestResult() *RequestResult {
	if val := requestResultPool.Get(); val != nil {
		return val
	}
	// Should never happen if pool is correctly configured
	return new(RequestResult)
}

// PutRequestResult returns a RequestResult to the pool.
// It resets all fields to ensure no data leakage or contamination.
func PutRequestResult(rr *RequestResult) {
	if rr == nil {
		return
	}
	rr.Reset()
	requestResultPool.Put(rr)
}

// nolint:gochecknoglobals
var requestResultPool = sync.Pool[*RequestResult]{
	New: func() *RequestResult {
		return new(RequestResult)
	},
}

// RequestResult represents the result of a single request.
type RequestResult struct {
	QueuedAt  time.Time
	StartedAt time.Time
	EndedAt   time.Time
	Err       error
	RequestID string
	Msg       string
	QueueWait time.Duration
	Latency   time.Duration
	Status    codes.Code
}

// Reset resets the RequestResult to its zero value.
func (rr *RequestResult) Reset() {
	// Explicitly reset pointer and interface fields to nil to prevent memory leaks and data pollution
	rr.Err = nil
	rr.RequestID = ""
	rr.Msg = ""

	// Reset scalar fields
	rr.Status = 0
	rr.QueueWait = 0
	rr.Latency = 0

	// Reset time fields
	rr.QueuedAt = time.Time{}
	rr.StartedAt = time.Time{}
	rr.EndedAt = time.Time{}
}

// --- Counter ---

// CounterHandle provides a direct, efficient way to increment a registered counter.
// It holds a pointer to an atomic value for thread-safe updates.
type CounterHandle struct {
	value *atomic.Uint64
}

// Inc increments the counter by 1.
func (h *CounterHandle) Inc() {
	if h == nil || h.value == nil {
		return
	}
	h.value.Add(1)
}

// Add increments the counter by a given value.
func (h *CounterHandle) Add(val int64) {
	if h == nil || h.value == nil {
		return
	}
	if val < 0 {
		return // Counters do not support negative increments
	}
	h.value.Add(uint64(val))
}

// Value returns the counter's current accumulated value.
// It is safe to call on a nil handle or a handle with no underlying storage,
// both of which report 0.
func (h *CounterHandle) Value() uint64 {
	if h == nil || h.value == nil {
		return 0
	}
	return h.value.Load()
}

// --- Collector ---

// collector is the main entry point for metrics aggregation. It is thread-safe.
// It manages global metrics, per-window scales, and custom counters.
type collector struct {
	qwPercentiles         TDigest
	latPercentiles        TDigest
	queueWaits            Histogram
	exemplars             Exemplar
	latencies             Histogram
	counters              map[string]*CounterHandle
	errorCounts           *shardedErrorCounts
	scales                []Scale
	codes                 [MaxGRPCCodes]atomic.Uint64
	lastUpdated           atomic.Int64
	generation            atomic.Uint64
	id                    uint64
	startTime             atomic.Int64
	errors                atomic.Uint64
	total                 atomic.Uint64
	detailedErrorsEnabled bool
	// padding to prevent false sharing between frequently written fields (total/errors) and other fields
	_  [64]byte
	mu sync.RWMutex
}

// nolint:gochecknoglobals
var collectorIDCounter atomic.Uint64

// NewCollector creates and initializes a new Collector with the provided options.
func NewCollector(opts ...Option) (Collector, error) {
	c := &collector{
		id:          collectorIDCounter.Add(1),
		counters:    make(map[string]*CounterHandle),
		errorCounts: newShardedErrorCounts(defaultNumShards),
	}

	// Prepend default options and apply all options.
	opts = append(defaultOptions, opts...)
	for _, opt := range opts {
		if err := opt(c); err != nil {
			return nil, err
		}
	}

	return c, nil
}

// Reset resets the collector and all its components.
// It clears all recorded data but maintains the configuration and capacity.
func (c *collector) Reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.total.Store(0)
	c.errors.Store(0)
	if c.latencies != nil {
		c.latencies.Reset()
	}
	if c.queueWaits != nil {
		c.queueWaits.Reset()
	}
	if c.latPercentiles != nil {
		c.latPercentiles.Reset()
	}
	if c.qwPercentiles != nil {
		c.qwPercentiles.Reset()
	}
	if c.exemplars != nil {
		c.exemplars.Reset()
	}
	for _, h := range c.counters {
		h.value.Store(0)
	}
	if c.errorCounts != nil {
		c.errorCounts.Reset()
	}
	for i := range c.codes {
		c.codes[i].Store(0)
	}
	for _, s := range c.scales {
		s.Reset()
	}
	c.generation.Add(1)
}

// MergeInto merges this collector's metrics into the destination collector.
// It uses the internal `merge` method where the receiver is the source and the argument is the destination.
func (c *collector) MergeInto(dest Collector) error {
	if dest == nil {
		return errors.New("cannot merge into nil collector")
	}
	d, ok := dest.(*collector)
	if !ok {
		return errors.New("cannot merge incompatible collector types")
	}
	return c.merge(d)
}

// merge performs the actual merging logic.
// It acquires locks on both collectors (ordered by unique ID) to ensure safety.
func (c *collector) merge(other *collector) error {
	if c == other || other == nil {
		return nil
	}

	// To prevent deadlocks, always lock in a consistent order.
	if c.id < other.id {
		c.mu.Lock()
		other.mu.Lock()
	} else {
		other.mu.Lock()
		c.mu.Lock()
	}
	defer c.mu.Unlock()
	defer other.mu.Unlock()
	// Advance the generation while both locks are held so a collection that reads the new stamp also
	// observes the fully merged state, including when merge fails after partial mutation.
	defer other.generation.Add(1)

	other.total.Add(c.total.Load())
	other.errors.Add(c.errors.Load())

	c.mergeTimestamps(other)

	if err := c.mergeHistograms(other); err != nil {
		return err
	}
	if err := c.mergeTDigests(other); err != nil {
		return err
	}
	if err := c.mergeExemplars(other); err != nil {
		return err
	}

	c.mergeCounters(other)
	c.mergeErrorCounts(other)
	if err := c.mergeScales(other); err != nil {
		return err
	}
	c.mergeCodes(other)

	return nil
}

func (c *collector) mergeTimestamps(other *collector) {
	if t := c.startTime.Load(); t > 0 {
		for {
			curr := other.startTime.Load()
			if curr != 0 && t >= curr {
				break
			}
			if other.startTime.CompareAndSwap(curr, t) {
				break
			}
		}
	}
	if t := c.lastUpdated.Load(); t > 0 {
		for {
			curr := other.lastUpdated.Load()
			if t <= curr {
				break
			}
			if other.lastUpdated.CompareAndSwap(curr, t) {
				break
			}
		}
	}
}

func (c *collector) mergeHistograms(other *collector) error {
	if c.latencies != nil && other.latencies != nil {
		if err := other.latencies.Merge(c.latencies); err != nil {
			return err
		}
	}
	if c.queueWaits != nil && other.queueWaits != nil {
		if err := other.queueWaits.Merge(c.queueWaits); err != nil {
			return err
		}
	}
	return nil
}

func (c *collector) mergeTDigests(other *collector) error {
	if c.latPercentiles != nil && other.latPercentiles != nil {
		if err := other.latPercentiles.Merge(c.latPercentiles); err != nil {
			return err
		}
	}
	if c.qwPercentiles != nil && other.qwPercentiles != nil {
		if err := other.qwPercentiles.Merge(c.qwPercentiles); err != nil {
			return err
		}
	}
	return nil
}

func (c *collector) mergeExemplars(other *collector) error {
	if c.exemplars != nil && other.exemplars != nil {
		if err := other.exemplars.Merge(c.exemplars); err != nil {
			return err
		}
	}
	return nil
}

func (c *collector) mergeCounters(other *collector) {
	for name, h := range c.counters {
		if mh, ok := other.counters[name]; ok {
			mh.value.Add(h.value.Load())
		} else {
			other.counters[name] = &CounterHandle{
				value: new(atomic.Uint64),
			}
			other.counters[name].value.Store(h.value.Load())
		}
	}
}

func (c *collector) mergeErrorCounts(other *collector) {
	if c.errorCounts != nil && other.errorCounts != nil {
		other.errorCounts.Merge(c.errorCounts) // other is the destination, like the other merge helpers
	}
}

func (c *collector) mergeScales(other *collector) error {
	for i, s := range c.scales {
		if i < len(other.scales) {
			if err := other.scales[i].Merge(s); err != nil {
				return err
			}
		} else {
			// Clone so the destination never aliases the source's live scale:
			// a later merge into other would otherwise write into this collector.
			other.scales = append(other.scales, s.Clone())
		}
	}
	return nil
}

func (c *collector) mergeCodes(other *collector) {
	for i := range c.codes {
		other.codes[i].Add(c.codes[i].Load())
	}
}

// Record processes a single RequestResult, updating all relevant metrics.
// This method is optimized for high-throughput, low-latency execution.
// It updates global histograms, t-digests, exemplars, and all configured scales.
func (c *collector) Record(ctx context.Context, key uint64, rr *RequestResult) {
	// Update startTime (min) with check-then-CAS
	if s := rr.StartedAt.UnixNano(); s > 0 {
		for {
			curr := c.startTime.Load()
			if curr != 0 && s >= curr {
				break
			}
			if c.startTime.CompareAndSwap(curr, s) {
				break
			}
		}
	}
	// Update lastUpdated (max) with CAS loop for correctness
	if e := rr.EndedAt.UnixNano(); e > 0 {
		for {
			curr := c.lastUpdated.Load()
			if e <= curr {
				break
			}
			if c.lastUpdated.CompareAndSwap(curr, e) {
				break
			}
		}
	}

	c.total.Add(1)
	if rr.Err != nil {
		c.errors.Add(1)
		// Only track detailed errors if enabled
		if c.detailedErrorsEnabled {
			c.errorCounts.Add(rr.Err.Error(), 1)
		}
	}

	// Fallback calculation for latency/queue wait if timestamps are present but duration is missing.
	// This maintains backward compatibility for callers relying on Record to calculate these values.
	if rr.Latency == 0 && !rr.StartedAt.IsZero() && !rr.EndedAt.IsZero() {
		if rr.EndedAt.Before(rr.StartedAt) {
			rr.Latency = 0
		} else {
			rr.Latency = rr.EndedAt.Sub(rr.StartedAt)
		}
	}
	if rr.QueueWait == 0 && !rr.QueuedAt.IsZero() && !rr.StartedAt.IsZero() {
		if rr.StartedAt.Before(rr.QueuedAt) {
			rr.QueueWait = 0
		} else {
			rr.QueueWait = rr.StartedAt.Sub(rr.QueuedAt)
		}
	}

	if c.latencies != nil {
		c.latencies.Record(float64(rr.Latency.Nanoseconds()))
	}
	if c.queueWaits != nil {
		c.queueWaits.Record(float64(rr.QueueWait.Nanoseconds()))
	}
	if c.latPercentiles != nil {
		c.latPercentiles.Add(float64(rr.Latency.Nanoseconds()))
	}
	if c.qwPercentiles != nil {
		c.qwPercentiles.Add(float64(rr.QueueWait.Nanoseconds()))
	}
	if c.exemplars != nil {
		c.exemplars.Offer(rr.Latency, rr.RequestID, rr.Err, rr.Msg)
	}

	code := status.ToCode(rr.Status, rr.Err)
	if int(code) < len(c.codes) {
		c.codes[code].Add(1)
	} else {
		c.codes[codes.Unknown].Add(1) // Fallback for out-of-range codes
	}

	for _, s := range c.scales {
		s.Record(ctx, key, rr)
	}
	c.generation.Add(1)
}

// CounterHandle returns a handle for a pre-registered custom counter.
func (c *collector) CounterHandle(name string) (*CounterHandle, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if h, ok := c.counters[name]; ok {
		return h, nil
	}
	return nil, errors.New("counter not found")
}

// IncCounter increments a custom counter by a given value.
// It is a convenience wrapper and may be slightly slower than using a CounterHandle.
// For performance-critical code, use CounterHandle directly.
func (c *collector) IncCounter(name string, val int64) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if h, ok := c.counters[name]; ok {
		h.Add(val)
	}
}

// CountersSnapshot returns a snapshot of all non-zero custom counters.
func (c *collector) CountersSnapshot() map[string]int64 {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.countersSnapshotLocked()
}

func (c *collector) countersSnapshotLocked() map[string]int64 {
	var res map[string]int64
	for name, h := range c.counters {
		if v := h.Value(); v > 0 {
			if res == nil {
				res = make(map[string]int64, len(c.counters))
			}
			res[name] = clampUint64ToInt64(v)
		}
	}
	return res
}

func clampUint64ToInt64(v uint64) int64 {
	if v > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(v)
}

func saturateAddInt64(a, b int64) int64 {
	if b > 0 && a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}

// Clone returns a deep copy of the collector.
// It creates a new independent collector with copied data, suitable for snapshotting or isolation.
func (c *collector) Clone() (Collector, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	newC := &collector{
		id:                    collectorIDCounter.Add(1),
		counters:              make(map[string]*CounterHandle),
		detailedErrorsEnabled: c.detailedErrorsEnabled,
	}

	// Copy atomics
	newC.total.Store(c.total.Load())
	newC.errors.Store(c.errors.Load())
	newC.startTime.Store(c.startTime.Load())
	newC.lastUpdated.Store(c.lastUpdated.Load())
	newC.generation.Store(c.generation.Load())

	// Copy global metrics using Clone
	if c.latencies != nil {
		newC.latencies = c.latencies.Clone()
	}
	if c.queueWaits != nil {
		newC.queueWaits = c.queueWaits.Clone()
	}
	if c.latPercentiles != nil {
		newC.latPercentiles = c.latPercentiles.Clone()
	}
	if c.qwPercentiles != nil {
		newC.qwPercentiles = c.qwPercentiles.Clone()
	}
	if c.exemplars != nil {
		newC.exemplars = c.exemplars.Clone()
	}

	// Copy counters
	for name, h := range c.counters {
		newC.counters[name] = &CounterHandle{
			value: new(atomic.Uint64),
		}
		newC.counters[name].value.Store(h.value.Load())
	}

	// Copy error counts
	if c.errorCounts != nil {
		newC.errorCounts = c.errorCounts.Clone()
	}

	// Copy codes
	for i := range c.codes {
		newC.codes[i].Store(c.codes[i].Load())
	}

	// Copy scales
	if len(c.scales) > 0 {
		newC.scales = make([]Scale, len(c.scales))
		for i, s := range c.scales {
			newC.scales[i] = s.Clone()
		}
	}

	return newC, nil
}

// --- Snapshots ---

// snapshotStamp reports a value that changes whenever samples are recorded into or merged into the
// collector, without building a snapshot.
func (c *collector) snapshotStamp() snapshotStamp {
	return snapshotStamp{
		generation:  c.generation.Load(),
		total:       c.total.Load(),
		errors:      c.errors.Load(),
		lastUpdated: c.lastUpdated.Load(),
	}
}

// GlobalSnapshot returns a snapshot of all aggregated metrics since initialization.
func (c *collector) GlobalSnapshot() *GlobalSnapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	codesMap := make(map[codes.Code]uint64)
	for i := range c.codes {
		if v := c.codes[i].Load(); v > 0 {
			// Fix G115: i is index of array size MaxGRPCCodes (20), fits in uint32.
			codesMap[codes.Code(i)] = v //nolint:gosec // i is index of small array (size 20), fits in uint32
		}
	}
	var errorDetails map[string]uint64
	if c.errorCounts != nil {
		errorDetails = c.errorCounts.Snapshot()
	} else {
		errorDetails = make(map[string]uint64)
	}

	var latSnap, qwSnap *HistogramSnapshot
	var exSnap []*ExemplarItem
	var exDetails *ExemplarDetails
	if c.latencies != nil {
		latSnap = c.latencies.Snapshot()
	}
	if c.queueWaits != nil {
		qwSnap = c.queueWaits.Snapshot()
	}
	if c.exemplars != nil {
		exSnap = c.exemplars.Snapshot()
		exDetails, _ = c.exemplars.DetailedSnapshot()
		// Sort Average exemplars by distance to mean latency
		if exDetails != nil && len(exDetails.Average) > 0 && latSnap != nil && latSnap.Total > 0 {
			mean := latSnap.Mean
			slices.SortFunc(exDetails.Average, func(a, b *ExemplarItem) int {
				return cmp.Compare(
					math.Abs(float64(a.Latency)-mean),
					math.Abs(float64(b.Latency)-mean),
				)
			})
		}
	}
	var startTime, lastUpdated time.Time
	if t := c.startTime.Load(); t > 0 {
		startTime = time.Unix(0, t)
	}
	if t := c.lastUpdated.Load(); t > 0 {
		lastUpdated = time.Unix(0, t)
	}

	var latPercentiles, qwPercentiles TDigest
	if c.latPercentiles != nil {
		// Ensure we always return a merged *tdigest for consistent serialization
		if sharded, ok := c.latPercentiles.(*shardedTDigest); ok {
			latPercentiles = sharded.mergeAllShards()
		} else {
			latPercentiles = c.latPercentiles.Clone()
		}
	}
	if c.qwPercentiles != nil {
		if sharded, ok := c.qwPercentiles.(*shardedTDigest); ok {
			qwPercentiles = sharded.mergeAllShards()
		} else {
			qwPercentiles = c.qwPercentiles.Clone()
		}
	}

	snap := &GlobalSnapshot{
		Total:           c.total.Load(),
		Errors:          c.errors.Load(),
		StartTime:       startTime,
		LastUpdated:     lastUpdated,
		Latencies:       latSnap,
		QueueWaits:      qwSnap,
		LatPercentiles:  latPercentiles,
		QWPercentiles:   qwPercentiles,
		Exemplars:       exSnap,
		ExemplarDetails: exDetails,
		Codes:           codesMap,
		ErrorDetails:    errorDetails,
		CustomCounters:  c.countersSnapshotLocked(),
	}

	if snap.Latencies != nil && snap.ExemplarDetails != nil {
		snap.Latencies.EnforceExemplarConsistency(snap.ExemplarDetails)
	}

	return snap
}

// RangeScalesSnapshot returns snapshots for all configured range-based windows.
func (c *collector) RangeScalesSnapshot() map[string]*ScaleSnapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	snapshots := make(map[string]*ScaleSnapshot, len(c.scales))
	for _, s := range c.scales {
		if s.Type() == RangeScale {
			snapshots[s.Name()] = s.Snapshot()
		}
	}
	return snapshots
}

// TimeScalesSnapshot returns snapshots for all configured time-based windows.
func (c *collector) TimeScalesSnapshot() map[string]*ScaleSnapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	snapshots := make(map[string]*ScaleSnapshot, len(c.scales))
	for _, s := range c.scales {
		if s.Type() == TimeScale {
			snapshots[s.Name()] = s.Snapshot()
		}
	}
	return snapshots
}

// --- Merging ---

// MergeCollectors combines multiple collectors into a new one.
// It returns an error if the collectors have incompatible configurations.
func MergeCollectors(collectors ...Collector) (Collector, error) {
	if len(collectors) == 0 {
		return nil, errors.New("no collectors to merge")
	}
	if len(collectors) == 1 {
		return collectors[0], nil
	}

	base := collectors[0]
	merged, err := base.Clone()
	if err != nil {
		return nil, err
	}

	for _, c := range collectors[1:] {
		if err := c.MergeInto(merged); err != nil {
			return nil, err
		}
	}

	return merged, nil
}

// MergeSnapshots combines multiple snapshots into a new one.
// It returns an error if the snapshots are incompatible.
func MergeSnapshots(snapshots ...*GlobalSnapshot) (*GlobalSnapshot, error) {
	if len(snapshots) == 0 {
		return nil, errors.New("no snapshots to merge")
	}
	if len(snapshots) == 1 {
		return snapshots[0], nil
	}

	merged := &GlobalSnapshot{
		Latencies:    &HistogramSnapshot{},
		QueueWaits:   &HistogramSnapshot{},
		Codes:        make(map[codes.Code]uint64),
		ErrorDetails: make(map[string]uint64),
	}
	base := snapshots[0]
	// Start from copies of the first snapshot's digests: they keep its configured
	// compression and quantiles, and merging into the originals would modify the
	// caller's snapshot. The loop below skips merging them again for index 0.
	if base.LatPercentiles != nil {
		merged.LatPercentiles = base.LatPercentiles.Clone()
	}
	if base.QWPercentiles != nil {
		merged.QWPercentiles = base.QWPercentiles.Clone()
	}
	merged.StartTime = base.StartTime
	merged.LastUpdated = base.LastUpdated

	// Validate compatibility
	for _, s := range snapshots[1:] {
		if s.BoundsHash != base.BoundsHash {
			return nil, fmt.Errorf("incompatible snapshots: BoundsHash mismatch (expected %d, got %d)", base.BoundsHash, s.BoundsHash)
		}
		if s.SketchKind != base.SketchKind {
			return nil, fmt.Errorf("incompatible snapshots: SketchKind mismatch (expected %s, got %s)", base.SketchKind, s.SketchKind)
		}
	}

	// Merge all fields from the snapshots.
	for i, s := range snapshots {
		merged.Total += s.Total
		merged.Errors += s.Errors

		if !s.StartTime.IsZero() && (merged.StartTime.IsZero() || s.StartTime.Before(merged.StartTime)) {
			merged.StartTime = s.StartTime
		}
		if !s.LastUpdated.IsZero() && s.LastUpdated.After(merged.LastUpdated) {
			merged.LastUpdated = s.LastUpdated
		}

		if s.Latencies != nil {
			if merged.Latencies == nil {
				merged.Latencies = &HistogramSnapshot{}
			}
			if err := merged.Latencies.Merge(s.Latencies); err != nil {
				return nil, err
			}
		}
		if s.QueueWaits != nil {
			if merged.QueueWaits == nil {
				merged.QueueWaits = &HistogramSnapshot{}
			}
			if err := merged.QueueWaits.Merge(s.QueueWaits); err != nil {
				return nil, err
			}
		}
		if i > 0 && s.LatPercentiles != nil {
			if merged.LatPercentiles == nil {
				td, err := NewTDigest(defaultTDigestOpts...)
				if err != nil {
					return nil, err
				}
				merged.LatPercentiles = td
			}
			if err := merged.LatPercentiles.Merge(s.LatPercentiles); err != nil {
				return nil, err
			}
		}
		if i > 0 && s.QWPercentiles != nil {
			if merged.QWPercentiles == nil {
				td, err := NewTDigest(defaultTDigestOpts...)
				if err != nil {
					return nil, err
				}
				merged.QWPercentiles = td
			}
			if err := merged.QWPercentiles.Merge(s.QWPercentiles); err != nil {
				return nil, err
			}
		}
		for code, val := range s.Codes {
			merged.Codes[code] += val
		}
		for msg, val := range s.ErrorDetails {
			merged.ErrorDetails[msg] += val
		}
		for name, val := range s.CustomCounters {
			if val <= 0 {
				continue
			}
			if merged.CustomCounters == nil {
				merged.CustomCounters = make(map[string]int64)
			}
			merged.CustomCounters[name] = saturateAddInt64(merged.CustomCounters[name], val)
		}
	}

	return merged, nil
}

// --- Data Structures for Snapshots ---

// GlobalSnapshot contains the aggregated metrics for all requests.
type GlobalSnapshot struct {
	StartTime       time.Time             `json:"start_time"`
	LastUpdated     time.Time             `json:"last_updated"`
	LatPercentiles  TDigest               `json:"lat_percentiles"`
	QWPercentiles   TDigest               `json:"qw_percentiles"`
	Latencies       *HistogramSnapshot    `json:"latencies"`
	QueueWaits      *HistogramSnapshot    `json:"queue_waits"`
	ExemplarDetails *ExemplarDetails      `json:"exemplar_details,omitempty"`
	Codes           map[codes.Code]uint64 `json:"codes"`
	ErrorDetails    map[string]uint64     `json:"error_details,omitempty"`
	CustomCounters  map[string]int64      `json:"custom_counters,omitempty"  yaml:"custom_counters,omitempty"`
	SchemaVersion   string                `json:"schema_version"`
	SketchKind      string                `json:"sketch_kind"`
	Exemplars       []*ExemplarItem       `json:"exemplars"`
	Errors          uint64                `json:"errors"`
	Total           uint64                `json:"total"`
	BoundsHash      uint64                `json:"bounds_hash"`
	InvariantsOK    bool                  `json:"invariants_ok"`
}

// MarshalJSON implements the json.Marshaler interface.
func (s *GlobalSnapshot) MarshalJSON() ([]byte, error) {
	// Alias GlobalSnapshot to avoid recursion
	type Alias GlobalSnapshot
	return json.Marshal((*Alias)(s))
}

// UnmarshalJSON implements the json.Unmarshaler interface.
func (s *GlobalSnapshot) UnmarshalJSON(data []byte) error {
	type Alias GlobalSnapshot
	// Define a shadow struct with concrete *tdigest fields
	aux := &struct {
		LatPercentiles *tdigest `json:"lat_percentiles"`
		QWPercentiles  *tdigest `json:"qw_percentiles"`
		*Alias
	}{
		Alias: (*Alias)(s),
	}

	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}

	// Assign the concrete types to the interface fields
	if aux.LatPercentiles != nil {
		s.LatPercentiles = aux.LatPercentiles
	}
	if aux.QWPercentiles != nil {
		s.QWPercentiles = aux.QWPercentiles
	}

	return nil
}

// String implements the fmt.Stringer interface.
func (s *GlobalSnapshot) String() string {
	return NewSnapshotPresenter(s).AsString()
}

func finiteValue(v float64) (float64, bool) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

// durationSec distinguishes an unrecorded/invalid duration (ok == false, rendered as N/A)
// from a measured 0s interval where timestamps were recorded (ok == true, sec == 0).
func (s *GlobalSnapshot) durationSec() (float64, bool) {
	if s == nil || s.Total == 0 || s.StartTime.IsZero() || s.LastUpdated.IsZero() {
		return 0, false
	}
	d := s.LastUpdated.Sub(s.StartTime)
	if d < 0 {
		return 0, false
	}
	return d.Seconds(), true
}

// Duration returns the elapsed duration between StartTime and LastUpdated, or 0 if unavailable.
func (s *GlobalSnapshot) Duration() time.Duration {
	if s == nil || s.Total == 0 || s.StartTime.IsZero() || s.LastUpdated.IsZero() {
		return 0
	}
	d := s.LastUpdated.Sub(s.StartTime)
	if d <= 0 {
		return 0
	}
	return d
}

func (s *GlobalSnapshot) qps() (float64, bool) {
	sec, ok := s.durationSec()
	if !ok || sec <= 0 {
		return 0, false
	}
	return finiteValue(float64(s.Total) / sec)
}

// QPS returns requests per second for the snapshot, or 0 if total or duration is non-positive.
func (s *GlobalSnapshot) QPS() float64 {
	if v, ok := s.qps(); ok {
		return v
	}
	return 0
}

func (s *GlobalSnapshot) hasLatencies() bool {
	return s != nil && s.Latencies != nil && s.Latencies.Total > 0
}

// digestHasSamples reports whether td has at least one positive-weight centroid. An empty TDigest
// returns 0 from Quantile, so without this check it would be exported as a measured 0ns/0ms value.
func digestHasSamples(td TDigest) bool {
	if td == nil {
		return false
	}
	hasData := false
	td.ForEachCentroid(func(_, weight float64) bool {
		if weight > 0 {
			hasData = true
			return false
		}
		return true
	})
	return hasData
}

// hasLatPercentiles checks for at least one positive-weight centroid so an empty
// TDigest instance is reported as unavailable rather than a measured 0ns quantile.
func (s *GlobalSnapshot) hasLatPercentiles() bool {
	return s != nil && digestHasSamples(s.LatPercentiles)
}

// hasQWPercentiles checks for at least one positive-weight centroid so an empty
// queue-wait TDigest instance is reported as unavailable rather than a measured 0ms quantile.
func (s *GlobalSnapshot) hasQWPercentiles() bool {
	return s != nil && digestHasSamples(s.QWPercentiles)
}

func (s *GlobalSnapshot) latencyMinNS() (float64, bool) {
	if !s.hasLatencies() {
		return 0, false
	}
	return finiteValue(s.Latencies.Min)
}

// LatencyMinNS returns the minimum latency in nanoseconds, or 0 if unavailable.
func (s *GlobalSnapshot) LatencyMinNS() float64 {
	if v, ok := s.latencyMinNS(); ok {
		return v
	}
	return 0
}

func (s *GlobalSnapshot) latencyMeanNS() (float64, bool) {
	if !s.hasLatencies() {
		return 0, false
	}
	return finiteValue(s.Latencies.Mean)
}

// LatencyMeanNS returns the mean latency in nanoseconds, or 0 if unavailable.
func (s *GlobalSnapshot) LatencyMeanNS() float64 {
	if v, ok := s.latencyMeanNS(); ok {
		return v
	}
	return 0
}

func (s *GlobalSnapshot) latencyMaxNS() (float64, bool) {
	if !s.hasLatencies() {
		return 0, false
	}
	return finiteValue(s.Latencies.Max)
}

// LatencyMaxNS returns the maximum latency in nanoseconds, or 0 if unavailable.
func (s *GlobalSnapshot) LatencyMaxNS() float64 {
	if v, ok := s.latencyMaxNS(); ok {
		return v
	}
	return 0
}

// latencyQuantileNS returns the quantile estimate from LatPercentiles, falling back
// to histogram mean only for a single sample (Total == 1) when the digest is empty.
func (s *GlobalSnapshot) latencyQuantileNS(q float64) (float64, bool) {
	if s == nil {
		return 0, false
	}
	if s.hasLatPercentiles() {
		if v, ok := finiteValue(s.LatPercentiles.Quantile(q)); ok {
			return v, true
		}
	}
	if s.Total == 1 && s.hasLatencies() {
		return s.latencyMeanNS()
	}
	return 0, false
}

// LatencyQuantileNS returns the latency at quantile q in nanoseconds, or 0 if unavailable.
func (s *GlobalSnapshot) LatencyQuantileNS(q float64) float64 {
	if v, ok := s.latencyQuantileNS(q); ok {
		return v
	}
	return 0
}

func (s *GlobalSnapshot) latencyP99NS() (float64, bool) {
	return s.latencyQuantileNS(quantileP99)
}

// LatencyP99NS returns the 99th percentile latency in nanoseconds.
func (s *GlobalSnapshot) LatencyP99NS() float64 {
	return s.LatencyQuantileNS(quantileP99)
}

// ScaleSnapshot contains the aggregated metrics for a set of windows (slots).
type ScaleSnapshot struct {
	Name     string          `json:"name"`
	Slots    []*SlotSnapshot `json:"slots"`
	Width    uint64          `json:"width"`
	Capacity uint64          `json:"capacity"`
}

// MarshalJSON implements the json.Marshaler interface.
func (s *ScaleSnapshot) MarshalJSON() ([]byte, error) {
	return json.Marshal(*s)
}

// String implements the fmt.Stringer interface.
func (s *ScaleSnapshot) String() string {
	if s == nil {
		return ""
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "\n--- Scale: %s (Width: %d, Capacity: %d) ---\n", s.Name, s.Width, s.Capacity)

	totalRequests := uint64(0)
	totalErrors := uint64(0)
	for _, slot := range s.Slots {
		totalRequests += slot.Total
		totalErrors += slot.Errors
	}

	if totalRequests == 0 {
		fmt.Fprint(&sb, "No data collected in this scale.\n")
		return sb.String()
	}

	for i, slot := range s.Slots {
		if slot.Total > 0 {
			fmt.Fprintf(&sb, "\n--- Slot %d ---\n", i)
			fmt.Fprint(&sb, slot.String())
		}
	}
	return sb.String()
}

// SlotSnapshot contains the aggregated metrics for a single window.
type SlotSnapshot struct {
	Latencies   *HistogramSnapshot `json:"latencies"`
	QueueWaits  *HistogramSnapshot `json:"queue_waits"`
	Counters    []uint64           `json:"counters"`
	Exemplars   []*ExemplarItem    `json:"exemplars"`
	Total       uint64             `json:"total"`
	Errors      uint64             `json:"errors"`
	LastUpdated int64              `json:"last_updated"`
}

// String implements the fmt.Stringer interface.
func (s *SlotSnapshot) String() string {
	if s == nil || s.Total == 0 {
		return "No data collected in this slot.\n"
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "Total Requests:\t%d\n", s.Total)
	fmt.Fprintf(&sb, "Errors:\t%d (%.2f%%)\n", s.Errors, float64(s.Errors)/float64(s.Total)*percentMultiplier)
	fmt.Fprintf(&sb, "Last Updated:\t%s\n", time.Unix(0, s.LastUpdated))

	fmt.Fprint(&sb, "\nLatency:\n")
	if s.Latencies != nil {
		fmt.Fprint(&sb, s.Latencies.String())
	}

	fmt.Fprint(&sb, "\nQueue Wait:\n")
	if s.QueueWaits != nil {
		fmt.Fprint(&sb, s.QueueWaits.String())
	}

	fmt.Fprintf(&sb, "\nExemplars (Top %d slowest requests):\n", len(s.Exemplars))
	for _, ex := range s.Exemplars {
		fmt.Fprintf(&sb, "\t- RequestID:\t%s,\tLatency:\t%s\n", ex.RequestID, ex.Latency)
	}

	return sb.String()
}
