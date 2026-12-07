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

package backoff

import (
	"context"
	"fmt"
	"path"
	"reflect"
	"testing"
	"time"

	"github.com/vdaas/vald/internal/errors"
	"github.com/vdaas/vald/internal/info"
	"github.com/vdaas/vald/internal/log"
	"github.com/vdaas/vald/internal/log/logger"
	"github.com/vdaas/vald/internal/log/nop"
	"github.com/vdaas/vald/internal/os"
	"github.com/vdaas/vald/internal/strings"
	"github.com/vdaas/vald/internal/sync"
	"github.com/vdaas/vald/internal/test/goleak"
)

const str = "success"

// recordingLogger discards everything except Errord/Debugd messages, which it
// records so a test can count them by a unique backoff name.
type recordingLogger struct {
	logger.Interface
	errors []string
	debugs []string
	mu     sync.Mutex
}

//nolint:gochecknoglobals // TestMain installs this as the process-wide log.Init logger, so tests must share the one instance to read what Do logged
var recLog = &recordingLogger{Interface: nop.New()}

func (r *recordingLogger) Errord(msg string, _ ...any) {
	r.mu.Lock()
	r.errors = append(r.errors, msg)
	r.mu.Unlock()
}

func (r *recordingLogger) Debugd(msg string, _ ...any) {
	r.mu.Lock()
	r.debugs = append(r.debugs, msg)
	r.mu.Unlock()
}

// count returns how many Errord and Debugd messages mention name.
func (r *recordingLogger) count(name string) (errs, debugs int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, m := range r.errors {
		if strings.Contains(m, "for: "+name+",") {
			errs++
		}
	}
	for _, m := range r.debugs {
		if strings.Contains(m, "for: "+name+",") {
			debugs++
		}
	}
	return errs, debugs
}

func TestMain(m *testing.M) {
	// recLog discards like the NOP logger but records Error/Debug details
	// messages so tests can assert the level Do logs at.
	log.Init(log.WithLogger(recLog))
	if err := info.Init("backoff test"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func TestNew(t *testing.T) {
	type test struct {
		want      *backoff
		checkFunc func(got, want *backoff) error
		name      string
		opts      []Option
	}

	tests := []test{
		{
			name: "returns backoff instance",
			opts: []Option{
				WithBackOffFactor(0.5),
			},
			want: &backoff{
				initialDuration:  float64(10 * time.Millisecond),
				backoffTimeLimit: 5 * time.Minute,
				maxDuration:      float64(time.Hour),
				jitterLimit:      float64(time.Minute),
				backoffFactor:    1.1,
				maxRetryCount:    50,
				errLog:           false,
				durationLimit:    float64(time.Hour) / 1.1,
			},
			checkFunc: func(got *backoff, want *backoff) error {
				got.jittedInitialDuration, want.jittedInitialDuration = 1, 1
				if !reflect.DeepEqual(got, want) {
					return errors.Errorf("not equals. want: %v, got: %v", got, want)
				}
				return nil
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := New(tt.opts...)
			if err := tt.checkFunc(got.(*backoff), tt.want); err != nil {
				t.Error(err)
			}
		})
	}
}

func Test_backoff_addJitter(t *testing.T) {
	t.Parallel()
	type args struct {
		dur float64
	}
	type fields struct {
		backoffFactor         float64
		initialDuration       float64
		jittedInitialDuration float64
		jitterLimit           float64
		durationLimit         float64
		maxDuration           float64
		maxRetryCount         int
		backoffTimeLimit      time.Duration
		errLog                bool
	}
	type want struct {
		want float64
	}
	type test struct {
		checkFunc  func(want, float64) error
		beforeFunc func(args)
		afterFunc  func(args)
		name       string
		fields     fields
		args       args
		want       want
	}
	defaultCheckFunc := func(w want, got float64) error {
		if !reflect.DeepEqual(got, w.want) {
			return errors.Errorf("got: \"%#v\",\n\t\t\t\twant: \"%#v\"", got, w.want)
		}
		return nil
	}
	tests := []test{
		func() test {
			return test{
				name: "success when dur is 0",
				args: args{
					dur: 0,
				},
				fields: fields{
					jitterLimit: 100,
				},
				want: want{},
			}
		}(),
	}

	for _, tc := range tests {
		test := tc
		t.Run(test.name, func(tt *testing.T) {
			tt.Parallel()
			defer goleak.VerifyNone(tt, goleak.IgnoreCurrent())
			if test.beforeFunc != nil {
				test.beforeFunc(test.args)
			}
			if test.afterFunc != nil {
				defer test.afterFunc(test.args)
			}
			checkFunc := test.checkFunc
			if test.checkFunc == nil {
				checkFunc = defaultCheckFunc
			}
			b := &backoff{
				backoffFactor:         test.fields.backoffFactor,
				initialDuration:       test.fields.initialDuration,
				jittedInitialDuration: test.fields.jittedInitialDuration,
				jitterLimit:           test.fields.jitterLimit,
				durationLimit:         test.fields.durationLimit,
				maxDuration:           test.fields.maxDuration,
				maxRetryCount:         test.fields.maxRetryCount,
				backoffTimeLimit:      test.fields.backoffTimeLimit,
				errLog:                test.fields.errLog,
			}

			got := b.addJitter(test.args.dur)
			if err := checkFunc(test.want, got); err != nil {
				tt.Errorf("error = %v", err)
			}
		})
	}
}

func Test_backoff_Close(t *testing.T) {
	t.Parallel()
	type fields struct{}
	type want struct{}
	type test struct {
		fields     fields
		want       want
		checkFunc  func(want) error
		beforeFunc func()
		afterFunc  func()
		name       string
	}
	defaultCheckFunc := func(w want) error {
		return nil
	}
	tests := []test{
		{
			name:   "success backoff Close",
			fields: fields{},
			want:   want{},
		},
	}

	for _, tc := range tests {
		test := tc
		t.Run(test.name, func(tt *testing.T) {
			tt.Parallel()
			defer goleak.VerifyNone(tt, goleak.IgnoreCurrent())
			if test.beforeFunc != nil {
				test.beforeFunc()
			}
			if test.afterFunc != nil {
				defer test.afterFunc()
			}
			checkFunc := test.checkFunc
			if test.checkFunc == nil {
				checkFunc = defaultCheckFunc
			}
			b := &backoff{}

			b.Close()
			if err := checkFunc(test.want); err != nil {
				tt.Errorf("error = %v", err)
			}
		})
	}
}

func Test_backoff_Do(t *testing.T) {
	t.Parallel()
	type args struct {
		ctx context.Context
		f   func(ctx context.Context) (val any, retryable bool, err error)
	}
	type fields struct {
		backoffFactor         float64
		initialDuration       float64
		jittedInitialDuration float64
		jitterLimit           float64
		durationLimit         float64
		maxDuration           float64
		maxRetryCount         int
		backoffTimeLimit      time.Duration
		errLog                bool
	}
	type want struct {
		wantRes any
		err     error
	}
	type test struct {
		want       want
		args       args
		checkFunc  func(want, any, error) error
		beforeFunc func(args)
		afterFunc  func(args)
		name       string
		fields     fields
	}
	defaultCheckFunc := func(w want, gotRes any, err error) error {
		if !errors.Is(err, w.err) {
			return errors.Errorf("got_error: \"%#v\",\n\t\t\t\twant: \"%#v\"", err, w.err)
		}
		if !reflect.DeepEqual(gotRes, w.wantRes) {
			return errors.Errorf("got: \"%#v\",\n\t\t\t\twant: \"%#v\"", gotRes, w.wantRes)
		}
		return nil
	}
	tests := []test{
		func() test {
			ctx := t.Context()
			err := errors.New("error is occurred")
			f := func(context.Context) (any, bool, error) {
				return nil, false, err
			}
			return test{
				name: "return nil response and error when function returns (nil, false, error) and not retryable",
				args: args{
					ctx: ctx,
					f:   f,
				},
				want: want{
					err: err,
				},
			}
		}(),
		func() test {
			ctx := t.Context()
			f := func(context.Context) (any, bool, error) {
				return nil, true, nil
			}
			return test{
				name: "return nil response and nil error when function returns (nil, true, nil) and not retryable",
				args: args{
					ctx: ctx,
					f:   f,
				},
				want: want{},
			}
		}(),
		func() test {
			ctx := t.Context()
			err := errors.New("errors is occurred")
			f := func(context.Context) (any, bool, error) {
				return nil, false, err
			}
			return test{
				name: "return nil response and error when function return (nil, false, error) and maxRetryCount = 0",
				args: args{
					ctx: ctx,
					f:   f,
				},
				fields: fields{
					backoffFactor:         0,
					initialDuration:       0,
					jittedInitialDuration: 0,
					jitterLimit:           0,
					durationLimit:         0,
					maxDuration:           0,
					maxRetryCount:         0,
					backoffTimeLimit:      0,
					errLog:                false,
				},
				want: want{
					wantRes: nil,
					err:     err,
				},
			}
		}(),
		func() test {
			ctx := t.Context()
			err := errors.New("errors is occurred")
			f := func(context.Context) (any, bool, error) {
				return str, true, err
			}
			return test{
				name: "return response and nil error when function return (string, true, error) and maxRetryCount = 1",
				args: args{
					ctx: ctx,
					f:   f,
				},
				fields: fields{
					backoffFactor:         0,
					initialDuration:       0,
					jittedInitialDuration: 0,
					jitterLimit:           0,
					durationLimit:         0,
					maxDuration:           0,
					maxRetryCount:         1,
					backoffTimeLimit:      10 * time.Minute,
					errLog:                false,
				},
				want: want{
					wantRes: str,
					err:     err,
				},
			}
		}(),
		func() test {
			ctx := t.Context()
			err := errors.New("errors is occurred")
			cnt := 0
			f := func(context.Context) (any, bool, error) {
				cnt++
				if cnt == 2 {
					return str, false, err
				}
				return str, true, err
			}
			return test{
				name: "return response and error when function return (string, false, error) at 2nd times and maxRetryCount = 1",
				args: args{
					ctx: ctx,
					f:   f,
				},
				fields: fields{
					backoffFactor:         0,
					initialDuration:       0,
					jittedInitialDuration: 0,
					jitterLimit:           0,
					durationLimit:         0,
					maxDuration:           0,
					maxRetryCount:         1,
					backoffTimeLimit:      10 * time.Minute,
					errLog:                false,
				},
				want: want{
					wantRes: str,
					err:     err,
				},
			}
		}(),
		func() test {
			ctx := t.Context()
			err := errors.New("errors is occurred")
			cnt := 0
			f := func(context.Context) (any, bool, error) {
				cnt++
				if cnt == 2 {
					return str, true, nil
				}
				return str, true, err
			}
			return test{
				name: "return response and nil error when function return (string, true, nil) at 2nd times and maxRetryCount = 1",
				args: args{
					ctx: ctx,
					f:   f,
				},
				fields: fields{
					backoffFactor:         0,
					initialDuration:       0,
					jittedInitialDuration: 0,
					jitterLimit:           0,
					durationLimit:         0,
					maxDuration:           0,
					maxRetryCount:         1,
					backoffTimeLimit:      10 * time.Minute,
					errLog:                false,
				},
				want: want{
					wantRes: str,
				},
			}
		}(),
		func() test {
			ctx := t.Context()
			err := errors.New("errors is occurred")
			f := func(context.Context) (any, bool, error) {
				return str, true, err
			}
			return test{
				name: "return response and error when function return (string, true, error) and maxRetryCount = 1, errLog is true",
				args: args{
					ctx: ctx,
					f:   f,
				},
				fields: fields{
					backoffFactor:         0,
					initialDuration:       0,
					jittedInitialDuration: 0,
					jitterLimit:           0,
					durationLimit:         10,
					maxDuration:           0,
					maxRetryCount:         1,
					backoffTimeLimit:      10 * time.Minute,
					errLog:                true,
				},
				want: want{
					wantRes: str,
					err:     err,
				},
			}
		}(),
		func() test {
			ctx := t.Context()
			err := errors.New("errors is occurred")
			f := func(context.Context) (any, bool, error) {
				return str, true, err
			}
			return test{
				name: "return nil response and error when function returns (string, true, error) and context will be closed due to timelimit",
				args: args{
					ctx: ctx,
					f:   f,
				},
				fields: fields{
					backoffFactor:         0,
					initialDuration:       0,
					jittedInitialDuration: 0,
					jitterLimit:           0,
					durationLimit:         0,
					maxDuration:           0,
					maxRetryCount:         1,
					backoffTimeLimit:      0,
					errLog:                true,
				},
				want: want{
					err: errors.ErrBackoffTimeout(err),
				},
			}
		}(),
		func() test {
			ctx, cancel := context.WithCancel(t.Context())
			err := errors.New("errors is occurred")
			f := func(context.Context) (any, bool, error) {
				cancel()
				return str, true, err
			}
			return test{
				name: "return nil response and error when function returns (string, true, error) and calls cancel()",
				args: args{
					ctx: ctx,
					f:   f,
				},
				fields: fields{
					backoffFactor:         0,
					initialDuration:       0,
					jittedInitialDuration: 0,
					jitterLimit:           0,
					durationLimit:         10,
					maxDuration:           0,
					maxRetryCount:         1,
					backoffTimeLimit:      100 * time.Microsecond,
					errLog:                true,
				},
				want: want{
					err: err,
				},
			}
		}(),
		func() test {
			ctx, cancel := context.WithCancel(t.Context())
			err := errors.New("errors is occurred")
			cnt := 0
			f := func(context.Context) (any, bool, error) {
				cnt++
				if cnt > 1 {
					cancel()
				}
				return str, true, err
			}
			return test{
				name: "return nil response and error when function returns (string, true, error) and calls cancel() in 2nd times",
				args: args{
					ctx: ctx,
					f:   f,
				},
				fields: fields{
					backoffFactor:         0,
					initialDuration:       0,
					jittedInitialDuration: 0,
					jitterLimit:           0,
					durationLimit:         10,
					maxDuration:           0,
					maxRetryCount:         1,
					backoffTimeLimit:      100 * time.Microsecond,
					errLog:                true,
				},
				want: want{
					err: err,
				},
			}
		}(),
		func() test {
			ctx := t.Context()
			err := errors.New("errors is occurred")
			cnt := 0
			f := func(context.Context) (any, bool, error) {
				cnt++
				if cnt > 1 {
					time.Sleep(10 * time.Millisecond)
				}
				return str, true, err
			}
			return test{
				name: "return nil response and error when function returns ends due to backoffTimeLimit",
				args: args{
					ctx: ctx,
					f:   f,
				},
				fields: fields{
					backoffFactor:         1.1,
					initialDuration:       float64(time.Millisecond * 5),
					jittedInitialDuration: 0,
					jitterLimit:           0,
					durationLimit:         10,
					maxDuration:           0,
					maxRetryCount:         1,
					backoffTimeLimit:      30 * time.Microsecond,
					errLog:                true,
				},
				want: want{
					err: errors.ErrBackoffTimeout(err),
				},
			}
		}(),
		func() test {
			ctx := t.Context()
			err := errors.New("errors is occurred")
			return test{
				name: "return response and error without waiting after the final retry",
				args: args{
					ctx: ctx,
					f: func(context.Context) (any, bool, error) {
						return str, true, err
					},
				},
				fields: fields{
					backoffFactor:         1.1,
					initialDuration:       float64(time.Hour),
					jittedInitialDuration: float64(time.Hour),
					durationLimit:         float64(time.Hour),
					maxDuration:           float64(time.Hour),
					maxRetryCount:         1,
					// a trailing wait would run into this limit and return (nil, ErrBackoffTimeout) instead of (str, err)
					backoffTimeLimit: 2 * time.Second,
				},
				want: want{
					wantRes: str,
					err:     err,
				},
			}
		}(),
	}

	for _, tc := range tests {
		test := tc
		t.Run(test.name, func(tt *testing.T) {
			tt.Parallel()
			defer goleak.VerifyNone(tt, goleak.IgnoreCurrent())
			if test.beforeFunc != nil {
				test.beforeFunc(test.args)
			}
			if test.afterFunc != nil {
				defer test.afterFunc(test.args)
			}
			checkFunc := test.checkFunc
			if test.checkFunc == nil {
				checkFunc = defaultCheckFunc
			}
			b := &backoff{
				backoffFactor:         test.fields.backoffFactor,
				initialDuration:       test.fields.initialDuration,
				jittedInitialDuration: test.fields.jittedInitialDuration,
				jitterLimit:           test.fields.jitterLimit,
				durationLimit:         test.fields.durationLimit,
				maxDuration:           test.fields.maxDuration,
				maxRetryCount:         test.fields.maxRetryCount,
				backoffTimeLimit:      test.fields.backoffTimeLimit,
				errLog:                test.fields.errLog,
			}

			gotRes, err := b.Do(test.args.ctx, test.args.f)
			if err := checkFunc(test.want, gotRes, err); err != nil {
				tt.Errorf("error = %v", err)
			}
		})
	}
}

// A quiet context demotes Do's per-attempt retryable error log from Error to
// Debug; an unmarked context keeps logging each attempt at Error.
func Test_backoff_Do_quietErrorLog(t *testing.T) {
	t.Parallel()
	const attempts = 3
	tests := []struct {
		name       string
		wantErrs   int
		wantDebugs int
		quiet      bool
	}{
		{
			name:     "unmarked context logs each retryable error at Error",
			quiet:    false,
			wantErrs: attempts,
		},
		{
			name:       "quiet context logs each retryable error at Debug",
			quiet:      true,
			wantDebugs: attempts,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			name := "Test_backoff_Do_quietErrorLog/" + tc.name
			ctx := WithBackoffName(t.Context(), name)
			if tc.quiet {
				ctx = WithQuietErrorLog(ctx)
			}
			b := New(
				WithInitialDuration("1ms"),
				WithMaximumDuration("2ms"),
				WithJitterLimit("1ms"),
				WithBackOffTimeLimit("1m"),
				WithRetryCount(attempts),
				WithEnableErrorLog(),
			)
			t.Cleanup(b.Close)
			retryErr := errors.New("transient failure")
			// recLog is process-wide and keeps its records, so a repeated run (-count, -shuffle)
			// starts from the totals of the earlier ones; count what this run adds.
			beforeErrs, beforeDebugs := recLog.count(name)
			_, err := b.Do(ctx, func(context.Context) (any, bool, error) {
				return nil, true, retryErr
			})
			if !errors.Is(err, retryErr) {
				t.Fatalf("Do() error = %v, want %v", err, retryErr)
			}
			gotErrs, gotDebugs := recLog.count(name)
			gotErrs, gotDebugs = gotErrs-beforeErrs, gotDebugs-beforeDebugs
			if gotErrs != tc.wantErrs || gotDebugs != tc.wantDebugs {
				t.Errorf("Errord/Debugd count = %d/%d, want %d/%d", gotErrs, gotDebugs, tc.wantErrs, tc.wantDebugs)
			}
		})
	}
}

func Test_backoff_RetryVoid(t *testing.T) {
	t.Parallel()

	t.Run("retries up to maxRetryCount and succeeds", func(t *testing.T) {
		t.Parallel()
		name := "Test_backoff_RetryVoid/succeeds"
		ctx := WithQuietErrorLog(WithBackoffName(t.Context(), name))
		bo := New(
			WithInitialDuration("1ms"),
			WithMaximumDuration("2ms"),
			WithJitterLimit("1ms"),
			WithBackOffTimeLimit("1s"),
			WithRetryCount(3),
			WithEnableErrorLog(),
		).(*backoff)
		t.Cleanup(bo.Close)

		firstErr := errors.New("transient-0")
		var calls int
		err := bo.RetryVoid(ctx, firstErr, func(context.Context) (bool, error) {
			calls++
			if calls < 2 {
				return true, errors.New("transient-retry")
			}
			return false, nil
		})
		if err != nil {
			t.Fatalf("RetryVoid() error = %v, want nil", err)
		}
		if calls != 2 {
			t.Fatalf("calls = %d, want 2", calls)
		}
	})

	t.Run("stops on non-retryable error", func(t *testing.T) {
		t.Parallel()
		bo := New(
			WithInitialDuration("1ms"),
			WithBackOffTimeLimit("1s"),
			WithRetryCount(5),
		).(*backoff)
		t.Cleanup(bo.Close)

		finalErr := errors.New("permanent")
		var calls int
		err := bo.RetryVoid(t.Context(), errors.New("initial"), func(context.Context) (bool, error) {
			calls++
			return false, finalErr
		})
		if !errors.Is(err, finalErr) {
			t.Fatalf("RetryVoid() error = %v, want %v", err, finalErr)
		}
		if calls != 1 {
			t.Fatalf("calls = %d, want 1", calls)
		}
	})

	t.Run("respects nested isRunning guard and maxRetryCount<=0", func(t *testing.T) {
		t.Parallel()
		bo := New(
			WithInitialDuration("1ms"),
			WithBackOffTimeLimit("1s"),
			WithRetryCount(3),
		).(*backoff)
		t.Cleanup(bo.Close)

		firstErr := errors.New("initial")
		var nestedCalls int
		err := bo.RetryVoid(t.Context(), firstErr, func(ictx context.Context) (bool, error) {
			nestedErr := bo.RetryVoid(ictx, firstErr, func(context.Context) (bool, error) {
				nestedCalls++
				return false, nil
			})
			if !errors.Is(nestedErr, firstErr) {
				t.Errorf("nested RetryVoid() error = %v, want %v", nestedErr, firstErr)
			}
			return false, nil
		})
		if err != nil {
			t.Fatalf("outer RetryVoid() error = %v", err)
		}
		if nestedCalls != 0 {
			t.Errorf("nested calls = %d, want 0", nestedCalls)
		}

		noRetry := &backoff{maxRetryCount: 0}
		t.Cleanup(noRetry.Close)
		if got := noRetry.RetryVoid(t.Context(), firstErr, func(context.Context) (bool, error) {
			t.Fatal("should not be called when maxRetryCount == 0")
			return false, nil
		}); !errors.Is(got, firstErr) {
			t.Errorf("maxRetryCount=0 RetryVoid() = %v, want %v", got, firstErr)
		}
	})

	t.Run("respects BackoffTimeLimit deadline and cancellation", func(t *testing.T) {
		t.Parallel()
		bo := New(
			WithInitialDuration("50ms"),
			WithMaximumDuration("50ms"),
			WithBackOffTimeLimit("5ms"),
			WithRetryCount(5),
		).(*backoff)
		t.Cleanup(bo.Close)

		firstErr := errors.New("still-failing")
		err := bo.RetryVoid(t.Context(), firstErr, func(context.Context) (bool, error) {
			return true, firstErr
		})
		if !errors.Is(err, errors.ErrBackoffTimeout(firstErr)) {
			t.Fatalf("RetryVoid() error = %v, want ErrBackoffTimeout(%v)", err, firstErr)
		}

		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		err = bo.RetryVoid(ctx, firstErr, func(context.Context) (bool, error) {
			t.Fatal("should not execute on canceled ctx")
			return false, nil
		})
		if !errors.Is(err, firstErr) {
			t.Fatalf("canceled RetryVoid() error = %v, want %v", err, firstErr)
		}
	})
}

// hasOwnFramePrefix reports whether name is a FuncName info.StackTrace gives to a
// frame of this package; such a name may never be returned as the caller.
func hasOwnFramePrefix(name string) bool {
	return strings.HasPrefix(name, "backoff.resolveBackoffName") ||
		strings.HasPrefix(name, "backoff.(*backoff).")
}

func Test_resolveBackoffName(t *testing.T) {
	t.Parallel()
	const callerPrefix = "backoff.Test_resolveBackoffName"
	tests := []struct {
		name       string
		ctxName    string
		want       string // exact name; empty means a caller frame with callerPrefix
		useWith    bool
		viaClosure bool
	}{
		{name: "name in ctx is returned as is", ctxName: "explicit-target", useWith: true, want: "explicit-target"},
		{name: "unset resolves to the caller"},
		{name: "Value placeholder resolves to the caller", ctxName: "Value", useWith: true},
		{name: "whitespace resolves to the caller", ctxName: "   ", useWith: true},
		{name: "empty resolves to the caller", ctxName: "", useWith: true},
		{name: "anonymous function caller", viaClosure: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			if tc.useWith {
				ctx = WithBackoffName(ctx, tc.ctxName)
			}
			var got string
			if tc.viaClosure {
				got = func() string { return resolveBackoffName(ctx) }()
			} else {
				got = resolveBackoffName(ctx)
			}
			if tc.want != "" {
				if got != tc.want {
					t.Fatalf("resolveBackoffName() = %q, want %q", got, tc.want)
				}
				return
			}
			if hasOwnFramePrefix(got) {
				t.Fatalf("resolveBackoffName() = %q, want the caller, not a frame of this package", got)
			}
			if !strings.HasPrefix(got, callerPrefix) {
				t.Fatalf("resolveBackoffName() = %q, want a caller frame with prefix %q", got, callerPrefix)
			}
		})
	}
}

func Test_isOwnFrame(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		file string
		want bool
	}{
		{name: "source of this package", file: pkgDir() + "/backoff.go", want: true},
		{name: "another source of this package", file: pkgDir() + "/option.go", want: true},
		{name: "test of this package is a caller", file: pkgDir() + "/backoff_test.go"},
		{name: "package with the same name elsewhere", file: "/x/internal/observability/metrics/backoff/backoff.go"},
		{name: "sub directory of this package", file: pkgDir() + "/sub/backoff.go"},
		{name: "empty file", file: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := isOwnFrame(pkgDir(), info.StackTrace{File: tc.file}); got != tc.want {
				t.Fatalf("isOwnFrame(%q) = %v, want %v", tc.file, got, tc.want)
			}
		})
	}
}

// Test_pkgDir checks that pkgDir is non-empty and equals the directory of the File of a
// real frame of this package's non-test sources, taken the way resolveBackoffName takes
// frames (info.Get().StackTrace) from inside a callback that production code invokes.
func Test_pkgDir(t *testing.T) {
	t.Parallel()
	tests := []struct {
		call func(bo *backoff, f func()) error
		name string
	}{
		{
			name: "frame of Do",
			call: func(bo *backoff, f func()) error {
				_, err := bo.Do(context.Background(), func(context.Context) (any, bool, error) {
					f()
					return nil, false, nil
				})
				return err
			},
		},
		{
			name: "frame of RetryVoid",
			call: func(bo *backoff, f func()) error {
				return bo.RetryVoid(context.Background(), errors.New("first"), func(context.Context) (bool, error) {
					f()
					return false, nil
				})
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			bo := New(WithInitialDuration("1ms"), WithBackOffTimeLimit("1s"), WithRetryCount(1)).(*backoff)
			t.Cleanup(bo.Close)

			dir := pkgDir()
			if dir == "" {
				t.Fatal("pkgDir() = \"\", want the directory of this package")
			}
			var st []info.StackTrace
			if err := tc.call(bo, func() { st = info.Get().StackTrace }); err != nil {
				t.Fatalf("call() error = %v, want nil", err)
			}
			var own *info.StackTrace
			for i := range st {
				if strings.HasPrefix(st[i].FuncName, "backoff.(*backoff).") && !strings.HasSuffix(st[i].File, "_test.go") {
					own = &st[i]
					break
				}
			}
			if own == nil {
				t.Fatalf("no own non-test frame in the stack trace %v", st)
			}
			if got := path.Dir(own.File); got != dir {
				t.Fatalf("path.Dir(%q) = %q, want pkgDir() = %q", own.File, got, dir)
			}
			if !isOwnFrame(dir, *own) {
				t.Fatalf("isOwnFrame(%q, %q) = false, want true", dir, own.File)
			}
		})
	}
}

func doFailingWithoutName(bo Backoff) error {
	_, err := bo.Do(context.Background(), func(context.Context) (any, bool, error) {
		return nil, true, errors.New("do-failing")
	})
	return err
}

func retryVoidFailingWithoutName(bo *backoff) error {
	return bo.RetryVoid(context.Background(), errors.New("first"), func(context.Context) (bool, error) {
		return true, errors.New("retry-failing")
	})
}

// TestMetrics_backoffNameIsCaller checks that retries without a name in ctx are
// counted per caller, not under the name of a frame of this package.
func TestMetrics_backoffNameIsCaller(t *testing.T) {
	t.Parallel()
	bo := New(
		WithInitialDuration("1ms"),
		WithBackOffTimeLimit("1s"),
		WithRetryCount(2),
	).(*backoff)
	t.Cleanup(bo.Close)

	tests := []struct {
		call func() error
		name string
		want string
	}{
		{name: "Do", call: func() error { return doFailingWithoutName(bo) }, want: "backoff.doFailingWithoutName"},
		{name: "RetryVoid", call: func() error { return retryVoidFailingWithoutName(bo) }, want: "backoff.retryVoidFailingWithoutName"},
	}
	for _, tc := range tests {
		if err := tc.call(); err == nil {
			t.Fatalf("%s: error = nil, want the last retry error", tc.name)
		}
	}
	got := Metrics(t.Context())
	for _, tc := range tests {
		if got[tc.want] <= 0 {
			t.Errorf("%s: Metrics()[%q] = %d, want > 0; Metrics() = %v", tc.name, tc.want, got[tc.want], got)
		}
	}
	for name := range got {
		if hasOwnFramePrefix(name) {
			t.Errorf("Metrics() has the key %q of a frame of this package; %v", name, got)
		}
	}
}

// NOT IMPLEMENTED BELOW
//
// func TestMetrics(t *testing.T) {
// 	type args struct {
// 		in0 context.Context
// 	}
// 	type want struct {
// 		want map[string]int64
// 	}
// 	type test struct {
// 		name       string
// 		args
// 		want
// 		checkFunc  func(want, map[string]int64) error
// 		beforeFunc func(*testing.T, args)
// 		afterFunc  func(*testing.T, args)
// 	}
// 	defaultCheckFunc := func(w want, got map[string]int64) error {
// 		if !reflect.DeepEqual(got, w.want) {
// 			return errors.Errorf("got: \"%#v\",\n\t\t\t\twant: \"%#v\"", got, w.want)
// 		}
// 		return nil
// 	}
// 	tests := []test{
// 		// TODO test cases
// 		/*
// 		   {
// 		       name: "test_case_1",
// 		       args: args {
// 		           in0:nil,
// 		       },
// 		       want: want{},
// 		       checkFunc: defaultCheckFunc,
// 		       beforeFunc: func(t *testing.T, args args) {
// 		           t.Helper()
// 		       },
// 		       afterFunc: func(t *testing.T, args args) {
// 		           t.Helper()
// 		       },
// 		   },
// 		*/
//
// 		// TODO test cases
// 		/*
// 		   func() test {
// 		       return test {
// 		           name: "test_case_2",
// 		           args: args {
// 		           in0:nil,
// 		           },
// 		           want: want{},
// 		           checkFunc: defaultCheckFunc,
// 		           beforeFunc: func(t *testing.T, args args) {
// 		               t.Helper()
// 		           },
// 		           afterFunc: func(t *testing.T, args args) {
// 		               t.Helper()
// 		           },
// 		       }
// 		   }(),
// 		*/
// 	}
//
// 	for _, tc := range tests {
// 		test := tc
// 		t.Run(test.name, func(tt *testing.T) {
// 			tt.Parallel()
// 			defer goleak.VerifyNone(tt, goleak.IgnoreCurrent())
// 			if test.beforeFunc != nil {
// 				test.beforeFunc(tt, test.args)
// 			}
// 			if test.afterFunc != nil {
// 				defer test.afterFunc(tt, test.args)
// 			}
// 			checkFunc := test.checkFunc
// 			if test.checkFunc == nil {
// 				checkFunc = defaultCheckFunc
// 			}
//
// 			got := Metrics(test.args.in0)
// 			if err := checkFunc(test.want, got); err != nil {
// 				tt.Errorf("error = %v", err)
// 			}
// 		})
// 	}
// }
