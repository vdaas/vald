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

package session

import (
	"context"
	"net/http"
	"reflect"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	s3sdk "github.com/vdaas/vald/internal/db/storage/blob/s3/sdk/s3"
	"github.com/vdaas/vald/internal/errors"
	"github.com/vdaas/vald/internal/log"
	"github.com/vdaas/vald/internal/log/logger"
	"github.com/vdaas/vald/internal/os"
	"github.com/vdaas/vald/internal/test/goleak"
)

// Goroutine leak is detected by `fastime`, but it should be ignored in the test because it is an external package.
//
//nolint:gochecknoglobals // shared goleak ignore list for fastime background timer
var goleakIgnoreOptions = []goleak.Option{
	goleak.IgnoreTopFunction("github.com/kpango/fastime.(*fastime).StartTimerD.func1"),
}

func TestMain(m *testing.M) {
	log.Init(log.WithLoggerType(logger.NOP.String()))
	os.Exit(m.Run())
}

func TestNew(t *testing.T) {
	type args struct {
		opts []Option
	}
	type want struct {
		want Session
	}
	type test struct {
		want       want
		checkFunc  func(want, Session) error
		beforeFunc func(args)
		afterFunc  func(args)
		name       string
		args       args
	}
	defaultCheckFunc := func(w want, got Session) error {
		if !reflect.DeepEqual(got, w.want) {
			return errors.Errorf("got: \"%#v\",\n\t\t\t\twant: \"%#v\"", got, w.want)
		}
		return nil
	}
	tests := []test{
		{
			name: "return initialized session with no option",
			args: args{
				opts: nil,
			},
			want: want{
				want: &sess{
					maxRetries:                 -1,
					forcePathStyle:             false,
					useAccelerate:              false,
					useARNRegion:               false,
					useDualStack:               false,
					enableSSL:                  true,
					enableParamValidation:      true,
					enable100Continue:          true,
					enableContentMD5Validation: true,
					enableEndpointDiscovery:    false,
					enableEndpointHostPrefix:   true,
				},
			},
		},
		{
			name: "return session with option",
			args: args{
				opts: []Option{
					WithMaxRetries(5),
				},
			},
			want: want{
				want: &sess{
					maxRetries:                 5,
					forcePathStyle:             false,
					useAccelerate:              false,
					useARNRegion:               false,
					useDualStack:               false,
					enableSSL:                  true,
					enableParamValidation:      true,
					enable100Continue:          true,
					enableContentMD5Validation: true,
					enableEndpointDiscovery:    false,
					enableEndpointHostPrefix:   true,
				},
			},
		},
		{
			name: "return initialized session and logging session error when set option error",
			args: args{
				opts: []Option{
					func(s *sess) error {
						return errors.NewErrInvalidOption("dummy", "")
					},
				},
			},
			want: want{
				want: &sess{
					maxRetries:                 -1,
					forcePathStyle:             false,
					useAccelerate:              false,
					useARNRegion:               false,
					useDualStack:               false,
					enableSSL:                  true,
					enableParamValidation:      true,
					enable100Continue:          true,
					enableContentMD5Validation: true,
					enableEndpointDiscovery:    false,
					enableEndpointHostPrefix:   true,
				},
			},
		},
	}

	for _, tc := range tests {
		test := tc
		t.Run(test.name, func(tt *testing.T) {
			defer goleak.VerifyNone(tt, goleakIgnoreOptions...)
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

			got := New(test.args.opts...)
			if err := checkFunc(test.want, got); err != nil {
				tt.Errorf("error = %v", err)
			}
		})
	}
}

func Test_sess_Session(t *testing.T) {
	type fields struct {
		client                     *http.Client
		endpoint                   string
		region                     string
		accessKey                  string
		secretAccessKey            string
		token                      string
		maxRetries                 int
		useARNRegion               bool
		useAccelerate              bool
		useDualStack               bool
		enableSSL                  bool
		enableParamValidation      bool
		enable100Continue          bool
		enableContentMD5Validation bool
		enableEndpointDiscovery    bool
		enableEndpointHostPrefix   bool
		forcePathStyle             bool
	}
	type want struct {
		checkOpts func(*testing.T, awss3.Options)
		err       error
	}
	type test struct {
		want       want
		checkFunc  func(*testing.T, want, *s3sdk.S3, error) error
		beforeFunc func()
		afterFunc  func()
		name       string
		fields     fields
	}
	defaultCheckFunc := func(t *testing.T, w want, got *s3sdk.S3, err error) error {
		t.Helper()
		if !errors.Is(err, w.err) {
			return errors.Errorf("got_error: \"%#v\",\n\t\t\t\twant: \"%#v\"", err, w.err)
		}
		if w.err == nil {
			if got == nil {
				return errors.New("got *s3sdk.S3 is nil")
			}
			if w.checkOpts != nil {
				w.checkOpts(t, got.Options())
			}
		}
		return nil
	}
	const (
		testRegion        = "us-east-1"
		testHTTPSEndpoint = "https://s3.example.com"
	)
	tests := []test{
		{
			name: "set endpoint and region success with http",
			fields: fields{
				endpoint:  "127.0.0.1",
				region:    "jp",
				enableSSL: false,
			},
			want: want{
				checkOpts: func(t *testing.T, opts awss3.Options) {
					t.Helper()
					if opts.BaseEndpoint == nil || *opts.BaseEndpoint != "http://127.0.0.1" {
						t.Errorf("BaseEndpoint = %v, want http://127.0.0.1", opts.BaseEndpoint)
					}
					if opts.Region != "jp" {
						t.Errorf("Region = %q, want jp", opts.Region)
					}
					if !opts.EndpointOptions.DisableHTTPS {
						t.Error("DisableHTTPS = false, want true")
					}
				},
			},
		},
		{
			name: "set endpoint success with https when enableSSL is true",
			fields: fields{
				endpoint:  "s3.example.com",
				region:    testRegion,
				enableSSL: true,
			},
			want: want{
				checkOpts: func(t *testing.T, opts awss3.Options) {
					t.Helper()
					if opts.BaseEndpoint == nil || *opts.BaseEndpoint != testHTTPSEndpoint {
						t.Errorf("BaseEndpoint = %v, want %s", opts.BaseEndpoint, testHTTPSEndpoint)
					}
					if opts.EndpointOptions.DisableHTTPS {
						t.Error("DisableHTTPS = true, want false")
					}
				},
			},
		},
		{
			name: "disable HTTPS when enableSSL is false with empty endpoint",
			fields: fields{
				region:    testRegion,
				enableSSL: false,
			},
			want: want{
				checkOpts: func(t *testing.T, opts awss3.Options) {
					t.Helper()
					if !opts.EndpointOptions.DisableHTTPS {
						t.Error("DisableHTTPS = false, want true")
					}
				},
			},
		},
		{
			name: "disable HTTPS when enableSSL is false with explicit https endpoint",
			fields: fields{
				endpoint:  testHTTPSEndpoint,
				region:    testRegion,
				enableSSL: false,
			},
			want: want{
				checkOpts: func(t *testing.T, opts awss3.Options) {
					t.Helper()
					if opts.BaseEndpoint == nil || *opts.BaseEndpoint != testHTTPSEndpoint {
						t.Errorf("BaseEndpoint = %v, want %s", opts.BaseEndpoint, testHTTPSEndpoint)
					}
					if !opts.EndpointOptions.DisableHTTPS {
						t.Error("DisableHTTPS = false, want true")
					}
				},
			},
		},
		{
			name: "enable HTTPS when enableSSL is true with empty endpoint",
			fields: fields{
				region:    testRegion,
				enableSSL: true,
			},
			want: want{
				checkOpts: func(t *testing.T, opts awss3.Options) {
					t.Helper()
					if opts.EndpointOptions.DisableHTTPS {
						t.Error("DisableHTTPS = true, want false")
					}
				},
			},
		},
		{
			name: "set cred success",
			fields: fields{
				accessKey:       "abc",
				secretAccessKey: "def",
				token:           "tok",
			},
			want: want{
				checkOpts: func(t *testing.T, opts awss3.Options) {
					t.Helper()
					if opts.Credentials == nil {
						t.Fatal("Credentials provider is nil")
					}
					creds, err := opts.Credentials.Retrieve(context.Background())
					if err != nil {
						t.Fatalf("Credentials.Retrieve error = %v", err)
					}
					if creds.AccessKeyID != "abc" || creds.SecretAccessKey != "def" || creds.SessionToken != "tok" {
						t.Errorf("got creds = %+v", creds)
					}
				},
			},
		},
		{
			name: "set maxretries success",
			fields: fields{
				maxRetries: 999,
			},
			want: want{
				checkOpts: func(t *testing.T, opts awss3.Options) {
					t.Helper()
					if opts.RetryMaxAttempts != 1000 {
						t.Errorf("RetryMaxAttempts = %d, want 1000 (999 retries + 1 initial attempt)", opts.RetryMaxAttempts)
					}
				},
			},
		},
		{
			name: "set maxRetries zero configures 1 attempt (0 retries)",
			fields: fields{
				maxRetries: 0,
			},
			want: want{
				checkOpts: func(t *testing.T, opts awss3.Options) {
					t.Helper()
					if opts.RetryMaxAttempts != 1 {
						t.Errorf("RetryMaxAttempts = %d, want 1", opts.RetryMaxAttempts)
					}
				},
			},
		},
		{
			name: "set maxRetries -1 uses SDK default max attempts",
			fields: fields{
				maxRetries: -1,
			},
			want: want{
				checkOpts: func(t *testing.T, opts awss3.Options) {
					t.Helper()
					if opts.RetryMaxAttempts != 0 {
						t.Errorf("RetryMaxAttempts = %d, want 0 (unset, delegating to SDK default retryer)", opts.RetryMaxAttempts)
					}
					if opts.Retryer == nil {
						t.Error("Retryer is nil, want SDK default retryer")
					}
				},
			},
		},
		{
			name: "set forcepathstyle success",
			fields: fields{
				forcePathStyle: true,
			},
			want: want{
				checkOpts: func(t *testing.T, opts awss3.Options) {
					t.Helper()
					if !opts.UsePathStyle {
						t.Error("UsePathStyle = false, want true")
					}
				},
			},
		},
		{
			name: "set useAccelerate success",
			fields: fields{
				useAccelerate: true,
			},
			want: want{
				checkOpts: func(t *testing.T, opts awss3.Options) {
					t.Helper()
					if !opts.UseAccelerate {
						t.Error("UseAccelerate = false, want true")
					}
				},
			},
		},
		{
			name: "set useARNRegion success",
			fields: fields{
				useARNRegion: true,
			},
			want: want{
				checkOpts: func(t *testing.T, opts awss3.Options) {
					t.Helper()
					if !opts.UseARNRegion {
						t.Error("UseARNRegion = false, want true")
					}
				},
			},
		},
		{
			name: "set useDualStack success",
			fields: fields{
				useDualStack: true,
			},
			want: want{
				checkOpts: func(t *testing.T, opts awss3.Options) {
					t.Helper()
					if opts.EndpointOptions.UseDualStackEndpoint != aws.DualStackEndpointStateEnabled {
						t.Errorf("UseDualStackEndpoint = %v, want Enabled", opts.EndpointOptions.UseDualStackEndpoint)
					}
				},
			},
		},
		{
			name: "disable 100-continue when enable100Continue is false",
			fields: fields{
				enable100Continue: false,
			},
			want: want{
				checkOpts: func(t *testing.T, opts awss3.Options) {
					t.Helper()
					if opts.ContinueHeaderThresholdBytes != -1 {
						t.Errorf("ContinueHeaderThresholdBytes = %d, want -1", opts.ContinueHeaderThresholdBytes)
					}
				},
			},
		},
		{
			name: "disable request and response checksums when enableContentMD5Validation is false",
			fields: fields{
				enableContentMD5Validation: false,
			},
			want: want{
				checkOpts: func(t *testing.T, opts awss3.Options) {
					t.Helper()
					if opts.RequestChecksumCalculation != aws.RequestChecksumCalculationWhenRequired {
						t.Errorf("RequestChecksumCalculation = %v, want WhenRequired", opts.RequestChecksumCalculation)
					}
					if opts.ResponseChecksumValidation != aws.ResponseChecksumValidationWhenRequired {
						t.Errorf("ResponseChecksumValidation = %v, want WhenRequired", opts.ResponseChecksumValidation)
					}
				},
			},
		},
		{
			name: "custom endpoint defaults request and response checksums to WhenRequired even when enableContentMD5Validation is true",
			fields: fields{
				endpoint:                   "http://minio:9000",
				enableContentMD5Validation: true,
			},
			want: want{
				checkOpts: func(t *testing.T, opts awss3.Options) {
					t.Helper()
					if opts.RequestChecksumCalculation != aws.RequestChecksumCalculationWhenRequired {
						t.Errorf("RequestChecksumCalculation = %v, want WhenRequired", opts.RequestChecksumCalculation)
					}
					if opts.ResponseChecksumValidation != aws.ResponseChecksumValidationWhenRequired {
						t.Errorf("ResponseChecksumValidation = %v, want WhenRequired", opts.ResponseChecksumValidation)
					}
				},
			},
		},
		{
			name: "custom endpoint disables accelerate and dualstack to satisfy SDK v2 endpoint resolver",
			fields: fields{
				endpoint:      "http://minio:9000",
				useAccelerate: true,
				useDualStack:  true,
			},
			want: want{
				checkOpts: func(t *testing.T, opts awss3.Options) {
					t.Helper()
					if opts.UseAccelerate {
						t.Error("UseAccelerate = true, want false with custom endpoint")
					}
					if opts.EndpointOptions.UseDualStackEndpoint != aws.DualStackEndpointStateDisabled {
						t.Errorf("UseDualStackEndpoint = %v, want Disabled with custom endpoint", opts.EndpointOptions.UseDualStackEndpoint)
					}
				},
			},
		},
		func() test {
			c := new(http.Client)
			return test{
				name: "set httpclient success",
				fields: fields{
					client: c,
				},
				want: want{
					checkOpts: func(t *testing.T, opts awss3.Options) {
						t.Helper()
						if opts.HTTPClient != c {
							t.Errorf("HTTPClient = %p, want %p", opts.HTTPClient, c)
						}
					},
				},
			}
		}(),
	}

	for _, tc := range tests {
		test := tc
		t.Run(test.name, func(tt *testing.T) {
			defer goleak.VerifyNone(tt, goleakIgnoreOptions...)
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
			s := &sess{
				endpoint:                   test.fields.endpoint,
				region:                     test.fields.region,
				accessKey:                  test.fields.accessKey,
				secretAccessKey:            test.fields.secretAccessKey,
				token:                      test.fields.token,
				maxRetries:                 test.fields.maxRetries,
				forcePathStyle:             test.fields.forcePathStyle,
				useAccelerate:              test.fields.useAccelerate,
				useARNRegion:               test.fields.useARNRegion,
				useDualStack:               test.fields.useDualStack,
				enableSSL:                  test.fields.enableSSL,
				enableParamValidation:      test.fields.enableParamValidation,
				enable100Continue:          test.fields.enable100Continue,
				enableContentMD5Validation: test.fields.enableContentMD5Validation,
				enableEndpointDiscovery:    test.fields.enableEndpointDiscovery,
				enableEndpointHostPrefix:   test.fields.enableEndpointHostPrefix,
				client:                     test.fields.client,
			}

			got, err := s.Session()
			if e := checkFunc(tt, test.want, got, err); e != nil {
				tt.Errorf("error = %v", e)
			}
		})
	}
}

// NOT IMPLEMENTED BELOW
