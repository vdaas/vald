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
package s3

import (
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

type (
	// S3 is type alias for s3.Client.
	S3 = s3.Client
	// Options is type alias for s3.Options.
	Options = s3.Options
	// GetObjectInput is type alias for s3.GetObjectInput.
	GetObjectInput = s3.GetObjectInput
	// GetObjectOutput is type alias for s3.GetObjectOutput.
	GetObjectOutput = s3.GetObjectOutput
	// PutObjectInput is type alias for s3.PutObjectInput.
	PutObjectInput = s3.PutObjectInput
	// NoSuchBucketError is type alias for types.NoSuchBucket.
	NoSuchBucketError = types.NoSuchBucket
	// NoSuchKeyError is type alias for types.NoSuchKey.
	NoSuchKeyError = types.NoSuchKey
)

const (
	// ErrCodeNoSuchBucket is the error code for a missing bucket.
	ErrCodeNoSuchBucket = "NoSuchBucket"
	// ErrCodeNoSuchKey is the error code for a missing key.
	ErrCodeNoSuchKey = "NoSuchKey"
)
