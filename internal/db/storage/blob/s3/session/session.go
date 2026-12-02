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

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	s3sdk "github.com/vdaas/vald/internal/db/storage/blob/s3/sdk/s3"
	"github.com/vdaas/vald/internal/errors"
	"github.com/vdaas/vald/internal/log"
	"github.com/vdaas/vald/internal/strings"
)

type sess struct {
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

// Session represents the interface to get AWS S3 client session.
type Session interface {
	Session() (*s3sdk.S3, error)
}

// New returns the session implementation.
func New(opts ...Option) Session {
	s := new(sess)
	for _, opt := range append(defaultOptions, opts...) {
		if err := opt(s); err != nil {
			log.Warn(errors.ErrOptionFailed(err, reflect.ValueOf(opt)))
		}
	}

	return s
}

// Session returns the configured AWS S3 client or any error occurred.
// Note: enableParamValidation, enableEndpointDiscovery, and enableEndpointHostPrefix
// have no equivalent options in AWS SDK v2 service/s3 and are preserved on the struct for option compatibility.
func (s *sess) Session() (*s3sdk.S3, error) {
	const defaultLoadOptsCap = 4
	loadOpts := make([]func(*config.LoadOptions) error, 0, defaultLoadOptsCap)
	if s.region != "" {
		loadOpts = append(loadOpts, config.WithRegion(s.region))
	}

	if s.accessKey != "" && s.secretAccessKey != "" {
		creds := credentials.NewStaticCredentialsProvider(
			s.accessKey,
			s.secretAccessKey,
			s.token,
		)
		if _, err := creds.Retrieve(context.Background()); err != nil {
			return nil, err
		}
		loadOpts = append(loadOpts, config.WithCredentialsProvider(creds))
	}

	// AWS SDK v2 RetryMaxAttempts counts total attempts (initial + retries) and treats 0 as unset;
	// v1 maxRetries counts retries (0 = 1 attempt, -1 = SDK default).
	if s.maxRetries >= 0 {
		loadOpts = append(loadOpts, config.WithRetryMaxAttempts(s.maxRetries+1))
	}

	if s.client != nil {
		loadOpts = append(loadOpts, config.WithHTTPClient(s.client))
	}

	cfg, err := config.LoadDefaultConfig(context.Background(), loadOpts...)
	if err != nil {
		return nil, err
	}

	s3Opts := func(o *awss3.Options) {
		if s.endpoint != "" {
			ep := s.endpoint
			if !strings.Contains(ep, "://") {
				if s.enableSSL {
					ep = "https://" + ep
				} else {
					ep = "http://" + ep
				}
			}
			o.BaseEndpoint = aws.String(ep)
		}
		o.UsePathStyle = s.forcePathStyle
		o.UseARNRegion = s.useARNRegion
		o.EndpointOptions.DisableHTTPS = !s.enableSSL
		if s.endpoint == "" {
			o.UseAccelerate = s.useAccelerate
			if s.useDualStack {
				o.EndpointOptions.UseDualStackEndpoint = aws.DualStackEndpointStateEnabled
			} else {
				o.EndpointOptions.UseDualStackEndpoint = aws.DualStackEndpointStateDisabled
			}
		} else {
			// SDK v2 EndpointResolverV2 rejects dual-stack or Accelerate combined with custom BaseEndpoint.
			o.UseAccelerate = false
			o.EndpointOptions.UseDualStackEndpoint = aws.DualStackEndpointStateDisabled
		}
		if !s.enable100Continue {
			o.ContinueHeaderThresholdBytes = -1
		}
		// S3-compatible backends commonly reject SDK v2's default CRC32 trailing aws-chunked uploads.
		if !s.enableContentMD5Validation || s.endpoint != "" {
			o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
			o.ResponseChecksumValidation = aws.ResponseChecksumValidationWhenRequired
		}
		if s.maxRetries >= 0 {
			o.RetryMaxAttempts = s.maxRetries + 1
		}
		if s.client != nil {
			o.HTTPClient = s.client
		}
	}

	return awss3.NewFromConfig(cfg, s3Opts), nil
}
