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

package trace

import (
	"context"

	"github.com/vdaas/vald/internal/sync/atomic"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
)

const (
	tracerName = "vdaas/vald"
)

var (
	enabled      atomic.Bool                  //nolint:gochecknoglobals // process-wide tracing enabled gate
	cachedTracer atomic.Pointer[trace.Tracer] //nolint:gochecknoglobals // cached tracer avoids global TracerProvider.mu contention per StartSpan

	FromContext = trace.SpanFromContext
)

type Span = trace.Span

// Enable turns span recording on. The OTLP exporter calls it once its tracer
// provider is registered, so tracing stays a no-op until one is configured.
func Enable() {
	tr := otel.Tracer(tracerName)
	cachedTracer.Store(&tr)
	enabled.Store(true)
}

// Disable turns span recording off again and drops the cached tracer, so StartSpan is a no-op until
// Enable is called. It is meant for callers that started an exporter, which enables tracing, but
// were configured without tracing.
func Disable() {
	enabled.Store(false)
	cachedTracer.Store(nil)
}

// Enabled reports whether spans are recorded, so hot paths can skip building
// span names that StartSpan would discard.
func Enabled() bool {
	return enabled.Load()
}

func StartSpan(
	ctx context.Context, name string, opts ...trace.SpanStartOption,
) (context.Context, Span) {
	if !enabled.Load() {
		return ctx, nil
	}

	return startSpan(ctx, name, opts...)
}

func startSpan(
	ctx context.Context, name string, opts ...trace.SpanStartOption,
) (context.Context, Span) {
	if p := cachedTracer.Load(); p != nil {
		return (*p).Start(ctx, name, opts...)
	}
	tr := otel.Tracer(tracerName)
	cachedTracer.Store(&tr)
	return tr.Start(ctx, name, opts...)
}

// End ends the span if it is non-nil. It folds the ubiquitous handler tail
//
//	defer func() {
//		if span != nil {
//			span.End()
//		}
//	}()
//
// into `defer trace.End(span)`. StartSpan returns a nil Span when tracing is
// disabled, so the nil guard is required; End centralizes it.
func End(s Span) {
	if s != nil {
		s.End()
	}
}
