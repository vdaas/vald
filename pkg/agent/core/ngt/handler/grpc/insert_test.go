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
package grpc

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"testing"

	"github.com/vdaas/vald/apis/grpc/v1/payload"
	"github.com/vdaas/vald/internal/config"
	"github.com/vdaas/vald/internal/core/algorithm/ngt"
	"github.com/vdaas/vald/internal/errors"
	"github.com/vdaas/vald/internal/io"
	"github.com/vdaas/vald/internal/net"
	"github.com/vdaas/vald/internal/net/grpc/codes"
	"github.com/vdaas/vald/internal/net/grpc/errdetails"
	"github.com/vdaas/vald/internal/net/grpc/status"
	"github.com/vdaas/vald/internal/strings"
	"github.com/vdaas/vald/internal/sync/errgroup"
	"github.com/vdaas/vald/internal/test/data/request"
	"github.com/vdaas/vald/internal/test/data/vector"
	"github.com/vdaas/vald/internal/test/mock"
	"github.com/vdaas/vald/pkg/agent/core/ngt/service"
)

func Test_server_Insert(t *testing.T) {
	t.Parallel()

	type args struct {
		req *payload.Insert_Request
	}
	type fields struct {
		svcCfg            *config.NGT
		name              string
		ip                string
		svcOpts           []service.Option
		streamConcurrency int
	}
	type want struct {
		wantRes *payload.Object_Location
		err     error
	}
	type test struct {
		want       want
		args       args
		checkFunc  func(want, *payload.Object_Location, error) error
		beforeFunc func(*testing.T, *server)
		afterFunc  func(args)
		name       string
		fields     fields
	}
	defaultCheckFunc := func(w want, gotRes *payload.Object_Location, err error) error {
		if !errors.Is(err, w.err) {
			return errors.Errorf("got_error: \"%#v\",\n\t\t\t\twant: \"%#v\"", err.Error(), w.err)
		}
		if !reflect.DeepEqual(gotRes, w.wantRes) {
			return errors.Errorf("got: \"%#v\",\n\t\t\t\twant: \"%#v\"", gotRes, w.wantRes)
		}
		return nil
	}

	// common variables for test
	const (
		name      = "vald-agent-ngt-1" // agent name
		id        = "uuid-1"           // insert request id
		intVecDim = 3                  // int vector dimension
		f32VecDim = 3                  // float32 vector dimension
	)
	var (
		ip     = net.LoadLocalIP()        // agent ip address
		intVec = []float32{1, 2, 3}       // int vector of the insert request
		f32Vec = []float32{1.5, 2.3, 3.6} // float32 vector of the insert request

		// default NGT configuration for test
		kvsdbCfg  = &config.KVSDB{}
		vqueueCfg = &config.VQueue{}
	)

	/*
		- Equivalence Class Testing
			- uint8, float32
				- case 1.1: Insert vector success (vector type is uint8)
				- case 1.2: Insert vector success (vector type is float32)
				- case 2.1: Insert vector with different dimension (vector type is uint8)
				- case 2.2: Insert vector with different dimension (vector type is float32)
				- case 3.1: Insert gaussian distributed vector success (vector type is uint8)
				- case 3.2: Insert gaussian distributed vector success (vector type is float32)
				- case 4.1: Insert uniform distributed vector success (vector type is uint8)
				- case 4.2: Insert uniform distributed vector success (vector type is float32)

		- Boundary Value Testing
			- uint8, float32
				- case 1.1: Insert vector with 0 value success (vector type is uint8)
				- case 1.1: Insert vector with 0 value success (vector type is float32)
				- case 2.1: Insert vector with min value success (vector type is uint8)
				- case 2.2: Insert vector with min value success (vector type is float32)
				- case 3.1: Insert vector with max value success (vector type is uint8)
				- case 3.2: Insert vector with max value success (vector type is float32)
				- case 4.1: Insert with empty UUID fail (vector type is uint8)
				- case 4.2: Insert with empty UUID fail (vector type is float32)

			- float32
				- case 5: Insert vector with NaN value fail (vector type is float32)
				- case 5.1: Insert vector with +Inf value fail (vector type is float32)
				- case 5.2: Insert vector with -Inf value fail (vector type is float32)

			- case 6: Insert nil insert request fail
				* IncompatibleDimensionSize error will be returned.
			- case 7: Insert nil vector fail
				* IncompatibleDimensionSize error will be returned.
			- case 8: Insert empty insert vector fail
				* IncompatibleDimensionSize error will be returned.

		- Decision Table Testing
			- duplicated ID, duplicated vector, duplicated ID & vector
				- case 1.1: Insert duplicated request fail when SkipStrictExistCheck is false (duplicated ID)
					* AlreadyExists error will be returned.
				- case 1.2: Insert duplicated request success when SkipStrictExistCheck is false (duplicated vector)
				- case 1.3: Insert duplicated request fail when SkipStrictExistCheck is false (duplicated ID & vector)
				- case 2.1: Insert duplicated request success when SkipStrictExistCheck is true (duplicated ID)
				- case 2.2: Insert duplicated request success when SkipStrictExistCheck is true (duplicated vector)
				- case 2.3: Insert duplicated request success when SkipStrictExistCheck is true (duplicated ID & vector)
	*/
	tests := []test{
		// Equivalence Class Testing
		func() test {
			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     id,
					Vector: intVec,
				},
			}

			return test{
				name: "Equivalence Class Testing case 1.1: Insert vector success (vector type is uint8)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    intVecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Uint8.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				want: want{
					wantRes: &payload.Object_Location{
						Name: name,
						Uuid: id,
						Ips:  []string{ip},
					},
				},
			}
		}(),
		func() test {
			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     id,
					Vector: f32Vec,
				},
			}

			return test{
				name: "Equivalence Class Testing case 1.2: Insert vector success (vector type is float32)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    f32VecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Float.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				want: want{
					wantRes: &payload.Object_Location{
						Name: name,
						Uuid: id,
						Ips:  []string{ip},
					},
				},
			}
		}(),
		func() test {
			invalidDim := intVecDim + 1
			ivec, err := vector.GenUint8Vec(vector.Gaussian, 1, invalidDim)
			if err != nil {
				t.Error(err)
			}
			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     id,
					Vector: ivec[0],
				},
			}

			return test{
				name: "Equivalence Class Testing case 2.1: Insert vector with different dimension (vector type is uint8)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    intVecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Uint8.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				want: want{
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(len(ivec), 3)
						return status.WrapWithInvalidArgument("Insert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   id,
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.Insert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
					}(),
				},
			}
		}(),
		func() test {
			invalidDim := f32VecDim + 1
			ivec, err := vector.GenF32Vec(vector.Gaussian, 1, invalidDim)
			if err != nil {
				t.Error(err)
			}
			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     id,
					Vector: ivec[0],
				},
			}

			return test{
				name: "Equivalence Class Testing case 2.2: Insert vector with different dimension (vector type is float32)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    f32VecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Float.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				want: want{
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(len(ivec), 3)
						return status.WrapWithInvalidArgument("Insert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   id,
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.Insert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
					}(),
				},
			}
		}(),
		func() test {
			ivec, err := vector.GenUint8Vec(vector.Gaussian, 1, intVecDim)
			if err != nil {
				t.Error(err)
			}

			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     id,
					Vector: ivec[0],
				},
			}

			return test{
				name: "Equivalence Class Testing case 3.1: Insert gaussian distributed vector success (vector type is uint8)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    intVecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Uint8.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				want: want{
					wantRes: &payload.Object_Location{
						Name: name,
						Uuid: id,
						Ips:  []string{ip},
					},
				},
			}
		}(),
		func() test {
			ivec, err := vector.GenF32Vec(vector.Gaussian, 1, f32VecDim)
			if err != nil {
				t.Error(err)
			}

			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     id,
					Vector: ivec[0],
				},
			}

			return test{
				name: "Equivalence Class Testing case 3.2: Insert gaussian distributed vector success (vector type is float32)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    f32VecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Float.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				want: want{
					wantRes: &payload.Object_Location{
						Name: name,
						Uuid: id,
						Ips:  []string{ip},
					},
				},
			}
		}(),
		func() test {
			ivec, err := vector.GenUint8Vec(vector.Uniform, 1, intVecDim)
			if err != nil {
				t.Error(err)
			}

			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     id,
					Vector: ivec[0],
				},
			}

			return test{
				name: "Equivalence Class Testing case 4.1: Insert uniform distributed vector success (vector type is uint8)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    intVecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Uint8.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				want: want{
					wantRes: &payload.Object_Location{
						Name: name,
						Uuid: id,
						Ips:  []string{ip},
					},
				},
			}
		}(),
		func() test {
			ivec, err := vector.GenF32Vec(vector.Uniform, 1, f32VecDim)
			if err != nil {
				t.Error(err)
			}

			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     id,
					Vector: ivec[0],
				},
			}

			return test{
				name: "Equivalence Class Testing case 4.2: Insert uniform distributed vector success (vector type is float32)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    f32VecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Float.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				want: want{
					wantRes: &payload.Object_Location{
						Name: name,
						Uuid: id,
						Ips:  []string{ip},
					},
				},
			}
		}(),

		// Boundary Value Testing
		func() test {
			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     id,
					Vector: vector.GenSameValueVec(intVecDim, 0),
				},
			}

			return test{
				name: "Boundary Value Testing case 1.1: Insert vector with 0 value success (vector type is uint8)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    intVecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Uint8.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				want: want{
					wantRes: &payload.Object_Location{
						Name: name,
						Uuid: id,
						Ips:  []string{ip},
					},
				},
			}
		}(),
		func() test {
			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     id,
					Vector: vector.GenSameValueVec(f32VecDim, 0),
				},
			}

			return test{
				name: "Boundary Value Testing case 1.2: Insert vector with 0 value success (vector type is float32)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    f32VecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Float.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				want: want{
					wantRes: &payload.Object_Location{
						Name: name,
						Uuid: id,
						Ips:  []string{ip},
					},
				},
			}
		}(),
		func() test {
			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     id,
					Vector: vector.GenSameValueVec(intVecDim, math.MinInt),
				},
			}

			return test{
				name: "Boundary Value Testing case 2.1: Insert vector with min value success (vector type is uint8)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    intVecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Uint8.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				want: want{
					wantRes: &payload.Object_Location{
						Name: name,
						Uuid: id,
						Ips:  []string{ip},
					},
				},
			}
		}(),
		func() test {
			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     id,
					Vector: vector.GenSameValueVec(f32VecDim, -math.MaxFloat32),
				},
			}

			return test{
				name: "Boundary Value Testing case 2.2: Insert vector with min value success (vector type is float32)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    f32VecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Float.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				want: want{
					wantRes: &payload.Object_Location{
						Name: name,
						Uuid: id,
						Ips:  []string{ip},
					},
				},
			}
		}(),
		func() test {
			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     id,
					Vector: vector.GenSameValueVec(intVecDim, math.MaxInt),
				},
			}

			return test{
				name: "Boundary Value Testing case 3.1: Insert vector with max value success (vector type is uint8)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    intVecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Uint8.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				want: want{
					wantRes: &payload.Object_Location{
						Name: name,
						Uuid: id,
						Ips:  []string{ip},
					},
				},
			}
		}(),
		func() test {
			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     id,
					Vector: vector.GenSameValueVec(f32VecDim, math.MaxFloat32),
				},
			}

			return test{
				name: "Boundary Value Testing case 3.2: Insert vector with max value success (vector type is float32)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    f32VecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Float.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				want: want{
					wantRes: &payload.Object_Location{
						Name: name,
						Uuid: id,
						Ips:  []string{ip},
					},
				},
			}
		}(),
		func() test {
			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     "",
					Vector: intVec,
				},
			}

			return test{
				name: "Boundary Value Testing case 4.1: Insert with empty UUID fail (vector type is uint8)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    intVecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Uint8.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				want: want{
					err: func() error {
						err := errors.ErrUUIDNotFound(0)
						err = status.WrapWithInvalidArgument(fmt.Sprintf("Insert API invalid id: \"%s\" or vector: %v was given", req.GetVector().GetId(), req.GetVector().GetVector()), err,
							&errdetails.RequestInfo{
								RequestId:   req.GetVector().GetId(),
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "uuid",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.Insert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),
		func() test {
			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     "",
					Vector: f32Vec,
				},
			}

			return test{
				name: "Boundary Value Testing case 4.2: Insert with empty UUID fail (vector type is float32)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    f32VecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Float.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				want: want{
					err: func() error {
						err := errors.ErrUUIDNotFound(0)
						err = status.WrapWithInvalidArgument(fmt.Sprintf("Insert API invalid id: \"%s\" or vector: %v was given", req.GetVector().GetId(), req.GetVector().GetVector()), err,
							&errdetails.RequestInfo{
								RequestId:   req.GetVector().GetId(),
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "uuid",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.Insert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),
		func() test {
			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     "",
					Vector: f32Vec,
				},
			}

			return test{
				name: "Boundary Value Testing case 4.2: Insert with empty UUID fail (vector type is float32)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    f32VecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Float.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				want: want{
					err: func() error {
						err := errors.ErrUUIDNotFound(0)
						err = status.WrapWithInvalidArgument(fmt.Sprintf("Insert API invalid id: \"%s\" or vector: %v was given", req.GetVector().GetId(), req.GetVector().GetVector()), err,
							&errdetails.RequestInfo{
								RequestId:   req.GetVector().GetId(),
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "uuid",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.Insert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),
		func() test {
			nan := float32(math.NaN())
			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     id,
					Vector: vector.GenSameValueVec(f32VecDim, nan),
				},
			}

			return test{
				name: "Boundary Value Testing case 5: Insert vector with NaN value fail (vector type is float32)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    f32VecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Float.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				want: want{
					err: func() error {
						err := errors.ErrNaNOrInfVector
						return status.WrapWithInvalidArgument("Insert API vector with NaN or Inf value detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   id,
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       vectorField,
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.Insert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
					}(),
				},
			}
		}(),
		func() test {
			bad := float32(math.Inf(+1.0))
			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     id,
					Vector: vector.GenSameValueVec(f32VecDim, bad),
				},
			}

			return test{
				name: "Boundary Value Testing case 5.1: Insert vector with +Inf value fail (vector type is float32)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    f32VecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Float.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				want: want{
					err: func() error {
						err := errors.ErrNaNOrInfVector
						return status.WrapWithInvalidArgument("Insert API vector with NaN or Inf value detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   id,
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       vectorField,
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.Insert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
					}(),
				},
			}
		}(),
		func() test {
			bad := float32(math.Inf(-1.0))
			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     id,
					Vector: vector.GenSameValueVec(f32VecDim, bad),
				},
			}

			return test{
				name: "Boundary Value Testing case 5.2: Insert vector with -Inf value fail (vector type is float32)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    f32VecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Float.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				want: want{
					err: func() error {
						err := errors.ErrNaNOrInfVector
						return status.WrapWithInvalidArgument("Insert API vector with NaN or Inf value detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   id,
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       vectorField,
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.Insert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
					}(),
				},
			}
		}(),
		func() test {
			return test{
				name: "Boundary Value Testing case 6: Insert nil insert request fail",
				args: args{
					req: nil,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    f32VecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Float.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				want: want{
					// IncompatibleDimensionSize error will be returned
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(0, 3)
						return status.WrapWithInvalidArgument("Insert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   "",
								ServingData: errdetails.Serialize(nil),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.Insert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
					}(),
				},
			}
		}(),
		func() test {
			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     id,
					Vector: nil,
				},
			}

			return test{
				name: "Boundary Value Testing case 7: Insert nil vector fail",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    f32VecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Float.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				want: want{
					// IncompatibleDimensionSize error will be returned
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(0, 3)
						return status.WrapWithInvalidArgument("Insert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   id,
								ServingData: errdetails.Serialize(nil),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.Insert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
					}(),
				},
			}
		}(),
		func() test {
			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     id,
					Vector: []float32{},
				},
			}

			return test{
				name: "Boundary Value Testing case 8: Insert empty insert vector fail",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    f32VecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Float.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				want: want{
					// IncompatibleDimensionSize error will be returned
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(0, 3)
						return status.WrapWithInvalidArgument("Insert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   id,
								ServingData: errdetails.Serialize(nil),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.Insert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
					}(),
				},
			}
		}(),

		// Decision Table Testing
		func() test {
			bVecs, err := vector.GenUint8Vec(vector.Gaussian, 1, intVecDim) // used in beforeFunc
			if err != nil {
				t.Error(err)
			}

			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     id,
					Vector: intVec,
				},
				Config: &payload.Insert_Config{
					SkipStrictExistCheck: false,
				},
			}

			return test{
				name: "Decision Table Testing case 1.1: Insert duplicated request fail when SkipStrictExistCheck is false (duplicated ID)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    intVecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Uint8.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				beforeFunc: func(t *testing.T, s *server) {
					t.Helper()
					s.ngt.Insert(id, bVecs[0])
				},
				want: want{
					err: status.WrapWithAlreadyExists(fmt.Sprintf("Insert API uuid %s already exists", id), errors.ErrUUIDAlreadyExists(id),
						&errdetails.RequestInfo{
							RequestId:   req.GetVector().GetId(),
							ServingData: errdetails.Serialize(req),
						},
						&errdetails.ResourceInfo{
							ResourceType: ngtResourceType + "/ngt.Insert",
							ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
						}),
				},
			}
		}(),
		func() test {
			bID := "uuid-2" // use in beforeFunc

			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     id,
					Vector: intVec,
				},
				Config: &payload.Insert_Config{
					SkipStrictExistCheck: false,
				},
			}

			return test{
				name: "Decision Table Testing case 1.2: Insert duplicated request success when SkipStrictExistCheck is false (duplicated vector)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    intVecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Uint8.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				beforeFunc: func(t *testing.T, s *server) {
					t.Helper()
					s.ngt.Insert(bID, intVec)
				},
				want: want{
					wantRes: &payload.Object_Location{
						Name: name,
						Uuid: id,
						Ips:  []string{ip},
					},
				},
			}
		}(),
		func() test {
			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     id,
					Vector: intVec,
				},
				Config: &payload.Insert_Config{
					SkipStrictExistCheck: false,
				},
			}

			return test{
				name: "Decision Table Testing case 1.3: Insert duplicated request fail when SkipStrictExistCheck is false (duplicated ID & vector)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    intVecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Uint8.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				beforeFunc: func(t *testing.T, s *server) {
					t.Helper()
					s.ngt.Insert(id, intVec)
				},
				want: want{
					err: status.WrapWithAlreadyExists(fmt.Sprintf("Insert API uuid %s already exists", id), errors.ErrUUIDAlreadyExists(id),
						&errdetails.RequestInfo{
							RequestId:   req.GetVector().GetId(),
							ServingData: errdetails.Serialize(req),
						},
						&errdetails.ResourceInfo{
							ResourceType: ngtResourceType + "/ngt.Insert",
							ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
						}),
				},
			}
		}(),
		func() test {
			bVec, err := vector.GenUint8Vec(vector.Gaussian, 1, intVecDim) // use in beforeFunc
			if err != nil {
				t.Error(err)
			}

			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     id,
					Vector: intVec,
				},
				Config: &payload.Insert_Config{
					SkipStrictExistCheck: true,
				},
			}

			return test{
				name: "Decision Table Testing case 2.1: Insert duplicated request success when SkipStrictExistCheck is true (duplicated ID)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    intVecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Uint8.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				beforeFunc: func(t *testing.T, s *server) {
					t.Helper()
					s.ngt.Insert(id, bVec[0])
				},
				want: want{
					wantRes: &payload.Object_Location{
						Name: name,
						Uuid: id,
						Ips:  []string{ip},
					},
				},
			}
		}(),
		func() test {
			bID := "uuid-2" // use in beforeFunc

			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     id,
					Vector: intVec,
				},
				Config: &payload.Insert_Config{
					SkipStrictExistCheck: true,
				},
			}

			return test{
				name: "Decision Table Testing case 2.2: Insert duplicated request success when SkipStrictExistCheck is true (duplicated vector)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    intVecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Uint8.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				beforeFunc: func(t *testing.T, s *server) {
					t.Helper()
					s.ngt.Insert(bID, intVec)
				},
				want: want{
					wantRes: &payload.Object_Location{
						Name: name,
						Uuid: id,
						Ips:  []string{ip},
					},
				},
			}
		}(),
		func() test {
			req := &payload.Insert_Request{
				Vector: &payload.Object_Vector{
					Id:     id,
					Vector: intVec,
				},
				Config: &payload.Insert_Config{
					SkipStrictExistCheck: true,
				},
			}

			return test{
				name: "Decision Table Testing case 2.3: Insert duplicated request success when SkipStrictExistCheck is true (duplicated ID & vector)",
				args: args{
					req: req,
				},
				fields: fields{
					name: name,
					ip:   ip,
					svcCfg: &config.NGT{
						Dimension:    intVecDim,
						DistanceType: ngt.Angle.String(),
						ObjectType:   ngt.Uint8.String(),
						KVSDB:        kvsdbCfg,
						VQueue:       vqueueCfg,
					},
					svcOpts: []service.Option{
						service.WithEnableInMemoryMode(true),
					},
				},
				beforeFunc: func(t *testing.T, s *server) {
					t.Helper()
					s.ngt.Insert(id, intVec)
				},
				want: want{
					wantRes: &payload.Object_Location{
						Name: name,
						Uuid: id,
						Ips:  []string{ip},
					},
				},
			}
		}(),
	}

	for _, tc := range tests {
		test := tc
		t.Run(test.name, func(tt *testing.T) {
			tt.Parallel()

			ctx := tt.Context()

			if test.afterFunc != nil {
				defer test.afterFunc(test.args)
			}
			checkFunc := test.checkFunc
			if test.checkFunc == nil {
				checkFunc = defaultCheckFunc
			}

			eg, _ := errgroup.New(ctx)
			ngt, err := service.New(test.fields.svcCfg, append(test.fields.svcOpts, service.WithErrGroup(eg))...)
			if err != nil {
				tt.Errorf("failed to init ngt service, error = %v", err)
			}

			s := &server{
				name:              test.fields.name,
				ip:                test.fields.ip,
				ngt:               ngt,
				eg:                eg,
				streamConcurrency: test.fields.streamConcurrency,
			}
			if test.beforeFunc != nil {
				test.beforeFunc(tt, s)
			}

			gotRes, err := s.Insert(ctx, test.args.req)
			if err := checkFunc(test.want, gotRes, err); err != nil {
				tt.Errorf("error = %v", err)
			}
		})
	}
}

func Test_server_StreamInsert(t *testing.T) {
	t.Parallel()
	type args struct {
		insertReqs []*payload.Insert_Request
	}
	type fields struct {
		srvOpts []Option
		ngtCfg  *config.NGT
		ngtOpts []service.Option
	}
	type want struct {
		rpcResp []*payload.Object_StreamLocation
		errCode codes.Code
	}
	type test struct {
		checkFunc  func(want, []*payload.Object_StreamLocation, error) error
		beforeFunc func(*testing.T, context.Context, args, Server)
		afterFunc  func(args)
		name       string
		fields     fields
		args       args
		want       want
	}

	const (
		name      = "vald-agent-ngt-1" // agent name
		intVecDim = 3                  // int vector dimension
		f32VecDim = 3                  // float32 vector dimension
		maxVecDim = 1 << 18            // reference value for testing, this value is temporary
		uuid      = "uuid-1"           // default uuid
	)

	var (
		// default NGT configuration for test
		defaultIntSvcCfg = &config.NGT{
			Dimension:    intVecDim,
			DistanceType: ngt.Angle.String(),
			ObjectType:   ngt.Uint8.String(),
			KVSDB:        &config.KVSDB{},
			VQueue:       &config.VQueue{},
		}
		defaultF32SvcCfg = &config.NGT{
			Dimension:    f32VecDim,
			DistanceType: ngt.Angle.String(),
			ObjectType:   ngt.Float.String(),
			KVSDB:        &config.KVSDB{},
			VQueue:       &config.VQueue{},
		}

		ip = net.LoadLocalIP() // agent ip address

		skipStrictExistCheckCfg = &payload.Insert_Config{
			SkipStrictExistCheck: true,
		}
		strictExistCheckCfg = &payload.Insert_Config{
			SkipStrictExistCheck: false,
		}
	)

	genObjectStreamLoc := func(code codes.Code) *payload.Object_StreamLocation {
		return &payload.Object_StreamLocation{
			Payload: &payload.Object_StreamLocation_Status{
				Status: status.New(code, "").Proto(),
			},
		}
	}
	defaultCheckFunc := func(w want, rpcResp []*payload.Object_StreamLocation, err error) error {
		if err != nil {
			st, ok := status.FromError(err)
			if !ok {
				return errors.Errorf("got error cannot convert to Status: \"%#v\"", err)
			}
			if st.Code() != w.errCode {
				return errors.Errorf("got code: \"%#v\",\n\t\t\t\twant code: \"%#v\"", st.Code(), w.errCode)
			}
		}

		// since the insert order is not guaranteed, check only the error count on the response
		sm := make(map[int32]int) // want status map
		for _, r := range w.rpcResp {
			sm[r.GetStatus().GetCode()] = sm[r.GetStatus().GetCode()] + 1
		}
		gsm := make(map[int32]int) // got status map
		for _, r := range rpcResp {
			gsm[r.GetStatus().GetCode()] = gsm[r.GetStatus().GetCode()] + 1
		}

		if !reflect.DeepEqual(sm, gsm) {
			return errors.Errorf("status count is not correct, got: %v, want: %v", gsm, sm)
		}

		return nil
	}

	/*
		- Equivalence Class Testing
			- float32
				- case 1.1: Success to StreamInsert 1 vector
				- case 1.2: Success to StreamInsert 100 vector
				- case 1.3: Success to StreamInsert 0 vector
				- case 2.1: Fail to StreamInsert 1 vector with different dimension
				- case 3.1: Fail to StreamInsert 100 vector with 1 vector with different dimension
				- case 3.2: Fail to StreamInsert 100 vector with 50 vector with different dimension
				- case 3.3: Fail to StreamInsert 100 vector with all vector with different dimension
			- uint8
				- case 4.1: Success to StreamInsert 1 vector
		- Boundary Value Testing
			- case 1.1: Success to StreamInsert with 0 value vector (vector type is uint8)
			- case 1.2: Success to StreamInsert with 0 value vector (vector type is float32)
			- case 2.1: Success to StreamInsert with min value vector (vector type is uint8)
			- case 2.2: Success to StreamInsert with min value vector (vector type is float32)
			- case 3.1: Success to StreamInsert with max value vector (vector type is uint8)
			- case 3.2: Success to StreamInsert with max value vector (vector type is float32)

			- float32 (with 100 insert request in a single StreamInsert connection)
				- case 4.1: Fail to StreamInsert with NaN value (vector type is float32)
				- case 4.2: Fail to StreamInsert with +Inf value (vector type is float32)
				- case 4.3: Fail to StreamInsert with -Inf value (vector type is float32)
				- case 4.4: Success to StreamInsert with -0 value (vector type is float32)
			- others  (with 100 insert request in a single StreamInsert connection)
				- case 5.1: Fail to StreamInsert with nil insert request
				- case 6.1: Fail to StreamInsert with nil vector
				- case 7.1: Fail to StreamInsert with empty insert vector
				- case 8.1: Fail to StreamInsert with empty UUID
				- case 9.1: Fail to StreamInsert with maximum dimension
		- Decision Table Testing (float32)
			- duplicated ID (with 100 insert request in a single StreamInsert connection)
				- case 1.1: Fail to StreamInsert with duplicated ID when SkipStrictExistCheck is false
				- case 1.2: Fail to StreamInsert with duplicated ID when SkipStrictExistCheck is true
			- duplicated vector (with 100 insert request in a single StreamInsert connection)
				- case 2.1: Success to StreamInsert with duplicated vector when SkipStrictExistCheck is false
				- case 2.2: Success to StreamInsert with duplicated vector when SkipStrictExistCheck is true
			- duplicated ID & duplicated vector (with 100 insert request in a single StreamInsert connection)
				- case 3.1: Fail to StreamInsert with duplicated ID & vector when SkipStrictExistCheck is false
				- case 3.2: Fail to StreamInsert with duplicated ID & vector when SkipStrictExistCheck is true

			// existed in NGT test cases
			- existed ID (with 100 insert request in a single StreamInsert connection)
				- case 4.1: Fail to StreamInsert with existed ID when SkipStrictExistCheck is false
				- case 4.2: Success to StreamInsert with existed ID when SkipStrictExistCheck is true
			- existed vector (with 100 insert request in a single StreamInsert connection)
				- case 5.1: Success to StreamInsert with existed vector when SkipStrictExistCheck is false
				- case 5.2: Success to StreamInsert with existed vector when SkipStrictExistCheck is true
			- existed ID & existed vector (with 100 insert request in a single StreamInsert connection)
				- case 6.1: Fail to StreamInsert with existed ID & vector when SkipStrictExistCheck is false
				- case 6.2: Success to StreamInsert with existed ID & vector when SkipStrictExistCheck is true
	*/
	tests := []test{
		func() test {
			insertCnt := 1
			reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, f32VecDim, nil)
			if err != nil {
				t.Fatal(err)
			}

			return test{
				name: "Equivalence Class Testing case 1.1: Success to StreamInsert 1 vector",
				args: args{
					insertReqs: reqs.Requests,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				want: want{
					rpcResp: request.GenObjectStreamLocation(insertCnt, name, ip),
				},
			}
		}(),
		func() test {
			insertCnt := 100
			reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, f32VecDim, nil)
			if err != nil {
				t.Fatal(err)
			}

			return test{
				name: "Equivalence Class Testing case 1.2: Success to StreamInsert 100 vector",
				args: args{
					insertReqs: reqs.Requests,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				want: want{
					rpcResp: request.GenObjectStreamLocation(insertCnt, name, ip),
				},
			}
		}(),
		func() test {
			return test{
				name: "Equivalence Class Testing case 1.3: Success to StreamInsert 0 vector",
				args: args{
					insertReqs: nil,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				want: want{
					rpcResp: []*payload.Object_StreamLocation{},
				},
			}
		}(),
		func() test {
			insertCnt := 1
			invalidDim := f32VecDim + 1
			reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, invalidDim, nil)
			if err != nil {
				t.Fatal(err)
			}

			return test{
				name: "Equivalence Class Testing case 2.1: Fail to StreamInsert 1 vector with different dimension",
				args: args{
					insertReqs: reqs.Requests,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				want: want{
					errCode: codes.InvalidArgument,
					rpcResp: []*payload.Object_StreamLocation{genObjectStreamLoc(codes.InvalidArgument)},
				},
			}
		}(),
		func() test {
			insertCnt := 100
			reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, f32VecDim, nil)
			if err != nil {
				t.Fatal(err)
			}

			invalidDim := f32VecDim + 1
			invalidVecs, err := vector.GenF32Vec(vector.Gaussian, 1, invalidDim)
			if err != nil {
				t.Fatal(err)
			}
			reqs.Requests[0].Vector.Vector = invalidVecs[0]

			return test{
				name: "Equivalence Class Testing case 3.1: Fail to StreamInsert 100 vector with 1 vector with different dimension",
				args: args{
					insertReqs: reqs.Requests,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				want: want{
					errCode: codes.InvalidArgument,
					rpcResp: func() []*payload.Object_StreamLocation {
						l := request.GenObjectStreamLocation(insertCnt, name, ip)
						l[0] = genObjectStreamLoc(codes.InvalidArgument)
						return l
					}(),
				},
			}
		}(),
		func() test {
			insertCnt := 100
			reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, f32VecDim, nil)
			if err != nil {
				t.Fatal(err)
			}

			invalidInsertCnt := 50
			invalidDim := f32VecDim + 1
			invalidReqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, invalidInsertCnt, invalidDim, nil)
			if err != nil {
				t.Fatal(err)
			}

			for i := range invalidInsertCnt {
				reqs.Requests[i] = invalidReqs.Requests[i]
			}

			return test{
				name: "Equivalence Class Testing case 3.2: Fail to StreamInsert 100 vector with 50 vector with different dimension",
				args: args{
					insertReqs: reqs.Requests,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				want: want{
					errCode: codes.InvalidArgument,
					rpcResp: func() []*payload.Object_StreamLocation {
						l := request.GenObjectStreamLocation(insertCnt, name, ip)

						for i := range 50 {
							l[i] = genObjectStreamLoc(codes.InvalidArgument)
						}

						return l
					}(),
				},
			}
		}(),
		func() test {
			insertCnt := 100
			invalidDim := f32VecDim + 1
			reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, invalidDim, nil)
			if err != nil {
				t.Fatal(err)
			}

			return test{
				name: "Equivalence Class Testing case 3.3: Fail to StreamInsert 100 vector with all vector with different dimension",
				args: args{
					insertReqs: reqs.Requests,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				want: want{
					errCode: codes.InvalidArgument,
					rpcResp: func() []*payload.Object_StreamLocation {
						l := make([]*payload.Object_StreamLocation, insertCnt)

						for i := range insertCnt {
							l[i] = genObjectStreamLoc(codes.InvalidArgument)
						}

						return l
					}(),
				},
			}
		}(),
		func() test {
			insertCnt := 1
			reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, intVecDim, nil)
			if err != nil {
				t.Fatal(err)
			}

			return test{
				name: "Equivalence Class Testing case 4.1: Success to StreamInsert 1 vector",
				args: args{
					insertReqs: reqs.Requests,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultIntSvcCfg,
				},
				want: want{
					rpcResp: request.GenObjectStreamLocation(insertCnt, name, ip),
				},
			}
		}(),
		func() test {
			reqs := []*payload.Insert_Request{
				{
					Vector: &payload.Object_Vector{
						Id:     uuid,
						Vector: vector.GenSameValueVec(intVecDim, 0),
					},
				},
			}

			return test{
				name: "Boundary Value Testing case 1.1: Success to StreamInsert with 0 value vector (vector type is uint8)",
				args: args{
					insertReqs: reqs,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultIntSvcCfg,
				},
				want: want{
					rpcResp: request.GenObjectStreamLocation(1, name, ip),
				},
			}
		}(),
		func() test {
			reqs := []*payload.Insert_Request{
				{
					Vector: &payload.Object_Vector{
						Id:     uuid,
						Vector: vector.GenSameValueVec(f32VecDim, 0),
					},
				},
			}

			return test{
				name: "Boundary Value Testing case 1.2: Success to StreamInsert with 0 value vector (vector type is float32)",
				args: args{
					insertReqs: reqs,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				want: want{
					rpcResp: request.GenObjectStreamLocation(1, name, ip),
				},
			}
		}(),
		func() test {
			reqs := []*payload.Insert_Request{
				{
					Vector: &payload.Object_Vector{
						Id:     uuid,
						Vector: vector.GenSameValueVec(intVecDim, math.MinInt),
					},
				},
			}

			return test{
				name: "Boundary Value Testing case 2.1: Success to StreamInsert with min value vector (vector type is uint8)",
				args: args{
					insertReqs: reqs,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultIntSvcCfg,
				},
				want: want{
					rpcResp: request.GenObjectStreamLocation(1, name, ip),
				},
			}
		}(),
		func() test {
			reqs := []*payload.Insert_Request{
				{
					Vector: &payload.Object_Vector{
						Id:     uuid,
						Vector: vector.GenSameValueVec(f32VecDim, -math.MaxFloat32),
					},
				},
			}

			return test{
				name: "Boundary Value Testing case 2.2: Success to StreamInsert with min value vector (vector type is float32)",
				args: args{
					insertReqs: reqs,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				want: want{
					rpcResp: request.GenObjectStreamLocation(1, name, ip),
				},
			}
		}(),
		func() test {
			reqs := []*payload.Insert_Request{
				{
					Vector: &payload.Object_Vector{
						Id:     uuid,
						Vector: vector.GenSameValueVec(intVecDim, math.MaxUint8),
					},
				},
			}

			return test{
				name: "Boundary Value Testing case 3.1: Success to StreamInsert with max value vector (vector type is uint8)",
				args: args{
					insertReqs: reqs,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultIntSvcCfg,
				},
				want: want{
					rpcResp: request.GenObjectStreamLocation(1, name, ip),
				},
			}
		}(),
		func() test {
			reqs := []*payload.Insert_Request{
				{
					Vector: &payload.Object_Vector{
						Id:     uuid,
						Vector: vector.GenSameValueVec(intVecDim, math.MaxFloat32),
					},
				},
			}

			return test{
				name: "Boundary Value Testing case 3.2: Success to StreamInsert with max value vector (vector type is float32)",
				args: args{
					insertReqs: reqs,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				want: want{
					rpcResp: request.GenObjectStreamLocation(1, name, ip),
				},
			}
		}(),
		func() test {
			insertCnt := 100
			reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, f32VecDim, nil)
			if err != nil {
				t.Fatal(err)
			}
			reqs.Requests[0].Vector.Vector = vector.GenSameValueVec(intVecDim, float32(math.NaN()))

			return test{
				name: "Boundary Value Testing case 4.1: Fail to StreamInsert with NaN value (vector type is float32)",
				args: args{
					insertReqs: reqs.Requests,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				want: want{
					errCode: codes.InvalidArgument,
					rpcResp: func() []*payload.Object_StreamLocation {
						l := request.GenObjectStreamLocation(insertCnt, name, ip)
						l[0] = genObjectStreamLoc(codes.InvalidArgument)
						return l
					}(),
				},
			}
		}(),
		func() test {
			insertCnt := 100
			reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, f32VecDim, nil)
			if err != nil {
				t.Fatal(err)
			}
			reqs.Requests[0].Vector.Vector = vector.GenSameValueVec(intVecDim, float32(math.Inf(+1.0)))

			return test{
				name: "Boundary Value Testing case 4.2: Fail to StreamInsert with +Inf value (vector type is float32)",
				args: args{
					insertReqs: reqs.Requests,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				want: want{
					errCode: codes.InvalidArgument,
					rpcResp: func() []*payload.Object_StreamLocation {
						l := request.GenObjectStreamLocation(insertCnt, name, ip)
						l[0] = genObjectStreamLoc(codes.InvalidArgument)
						return l
					}(),
				},
			}
		}(),
		func() test {
			insertCnt := 100
			reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, f32VecDim, nil)
			if err != nil {
				t.Fatal(err)
			}
			reqs.Requests[0].Vector.Vector = vector.GenSameValueVec(intVecDim, float32(math.Inf(-1.0)))

			return test{
				name: "Boundary Value Testing case 4.3: Fail to StreamInsert with -Inf value (vector type is float32)",
				args: args{
					insertReqs: reqs.Requests,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				want: want{
					errCode: codes.InvalidArgument,
					rpcResp: func() []*payload.Object_StreamLocation {
						l := request.GenObjectStreamLocation(insertCnt, name, ip)
						l[0] = genObjectStreamLoc(codes.InvalidArgument)
						return l
					}(),
				},
			}
		}(),
		func() test {
			insertCnt := 100
			reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, f32VecDim, nil)
			if err != nil {
				t.Fatal(err)
			}
			reqs.Requests[0].Vector.Vector = vector.GenSameValueVec(intVecDim, float32(math.Copysign(0, -1.0)))

			return test{
				name: "Boundary Value Testing case 4.4: Success to StreamInsert with -0 value (vector type is float32)",
				args: args{
					insertReqs: reqs.Requests,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				want: want{
					rpcResp: request.GenObjectStreamLocation(insertCnt, name, ip),
				},
			}
		}(),
		func() test {
			insertCnt := 100
			reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, f32VecDim, nil)
			if err != nil {
				t.Fatal(err)
			}
			reqs.Requests[0] = nil

			return test{
				name: "Boundary Value Testing case 5.1: Fail to StreamInsert with nil insert request",
				args: args{
					insertReqs: reqs.Requests,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				want: want{
					errCode: codes.InvalidArgument,
					rpcResp: func() []*payload.Object_StreamLocation {
						l := request.GenObjectStreamLocation(insertCnt, name, ip)
						l[0] = genObjectStreamLoc(codes.InvalidArgument)
						return l
					}(),
				},
			}
		}(),
		func() test {
			insertCnt := 100
			reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, f32VecDim, nil)
			if err != nil {
				t.Fatal(err)
			}
			reqs.Requests[0].Vector.Vector = nil

			return test{
				name: "Boundary Value Testing case 6.1: Fail to StreamInsert with nil vector",
				args: args{
					insertReqs: reqs.Requests,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				want: want{
					errCode: codes.InvalidArgument,
					rpcResp: func() []*payload.Object_StreamLocation {
						l := request.GenObjectStreamLocation(insertCnt, name, ip)
						l[0] = genObjectStreamLoc(codes.InvalidArgument)
						return l
					}(),
				},
			}
		}(),
		func() test {
			insertCnt := 100
			reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, f32VecDim, nil)
			if err != nil {
				t.Fatal(err)
			}
			reqs.Requests[0].Vector.Vector = []float32{}

			return test{
				name: "Boundary Value Testing case 7.1: Fail to StreamInsert with empty insert vector",
				args: args{
					insertReqs: reqs.Requests,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				want: want{
					errCode: codes.InvalidArgument,
					rpcResp: func() []*payload.Object_StreamLocation {
						l := request.GenObjectStreamLocation(insertCnt, name, ip)
						l[0] = genObjectStreamLoc(codes.InvalidArgument)
						return l
					}(),
				},
			}
		}(),
		func() test {
			insertCnt := 100
			reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, f32VecDim, nil)
			if err != nil {
				t.Fatal(err)
			}
			reqs.Requests[0].Vector.Id = ""

			return test{
				name: "Boundary Value Testing case 8.1: Fail to StreamInsert with empty UUID",
				args: args{
					insertReqs: reqs.Requests,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				want: want{
					errCode: codes.InvalidArgument,
					rpcResp: func() []*payload.Object_StreamLocation {
						l := request.GenObjectStreamLocation(insertCnt, name, ip)
						l[0] = genObjectStreamLoc(codes.InvalidArgument)
						return l
					}(),
				},
			}
		}(),
		func() test {
			insertCnt := 100
			reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, f32VecDim, nil)
			if err != nil {
				t.Fatal(err)
			}
			reqs.Requests[0].Vector.Vector = make([]float32, maxVecDim)

			return test{
				name: "Boundary Value Testing case 9.1: Fail to StreamInsert with maximum dimension",
				args: args{
					insertReqs: reqs.Requests,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				want: want{
					errCode: codes.InvalidArgument,
					rpcResp: func() []*payload.Object_StreamLocation {
						l := request.GenObjectStreamLocation(insertCnt, name, ip)
						l[0] = genObjectStreamLoc(codes.InvalidArgument)
						return l
					}(),
				},
			}
		}(),
		// TODO: pending to fix vqueue pushinsert implementation
		/*
			func() test {
				insertCnt := 1000
				reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, f32VecDim, strictExistCheckCfg)
				if err != nil {
					t.Fatal(err)
				}
				reqs.Requests[0].Vector.Id = reqs.Requests[1].Vector.Id

				return test{
					name: "Decision Table Testing case 1.1: Fail to StreamInsert with duplicated ID when SkipStrictExistCheck is false",
					args: args{
						insertReqs: reqs.Requests,
					},
					fields: fields{
						srvOpts: []Option{
							WithName(name),
							WithIP(ip),
						},
						ngtCfg: defaultF32SvcCfg,
					},
					want: want{
						errCode: codes.AlreadyExists,
						rpcResp: func() []*payload.Object_StreamLocation {
							l := request.GenObjectStreamLocation(insertCnt, name, ip)
							l[0] = genObjectStreamLoc(codes.AlreadyExists)
							return l
						}(),
					},
				}
			}(),
		*/
		/*
			func() test {
				insertCnt := 1000
				reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, f32VecDim, skipStrictExistCheckCfg)
				if err != nil {
					t.Fatal(err)
				}
				reqs.Requests[0].Vector.Id = reqs.Requests[1].Vector.Id

				return test{
					name: "Decision Table Testing case 1.2: Fail to StreamInsert with duplicated ID when SkipStrictExistCheck is true",
					args: args{
						insertReqs: reqs.Requests,
					},
					fields: fields{
						srvOpts: []Option{
							WithName(name),
							WithIP(ip),
						},
						ngtCfg: defaultF32SvcCfg,
					},
					want: want{
						errCode: codes.AlreadyExists,
						rpcResp: func() []*payload.Object_StreamLocation {
							l := request.GenObjectStreamLocation(insertCnt, name, ip)
							l[0] = genObjectStreamLoc(codes.AlreadyExists)
							return l
						}(),
					},
				}
			}(),
		*/
		func() test {
			insertCnt := 100
			reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, f32VecDim, strictExistCheckCfg)
			if err != nil {
				t.Fatal(err)
			}
			reqs.Requests[0].Vector.Vector = reqs.Requests[1].Vector.Vector

			return test{
				name: "Decision Table Testing case 2.1: Success to StreamInsert with duplicated vector when SkipStrictExistCheck is false",
				args: args{
					insertReqs: reqs.Requests,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				want: want{
					rpcResp: request.GenObjectStreamLocation(insertCnt, name, ip),
				},
			}
		}(),
		func() test {
			insertCnt := 100
			reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, f32VecDim, skipStrictExistCheckCfg)
			if err != nil {
				t.Fatal(err)
			}
			reqs.Requests[0].Vector.Vector = reqs.Requests[1].Vector.Vector

			return test{
				name: "Decision Table Testing case 2.2: Success to StreamInsert with duplicated vector when SkipStrictExistCheck is true",
				args: args{
					insertReqs: reqs.Requests,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				want: want{
					rpcResp: request.GenObjectStreamLocation(insertCnt, name, ip),
				},
			}
		}(),
		// TODO: pending to fix vqueue pushinsert implementation
		/*
			func() test {
				insertCnt := 1000
				reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, f32VecDim, strictExistCheckCfg)
				if err != nil {
					t.Fatal(err)
				}
				reqs.Requests[0].Vector.Id = reqs.Requests[1].Vector.Id
				reqs.Requests[0].Vector.Vector = reqs.Requests[1].Vector.Vector

				return test{
					name: "Decision Table Testing case 3.1: Fail to StreamInsert with duplicated ID & vector when SkipStrictExistCheck is false",
					args: args{
						insertReqs: reqs.Requests,
					},
					fields: fields{
						srvOpts: []Option{
							WithName(name),
							WithIP(ip),
						},
						ngtCfg: defaultF32SvcCfg,
					},
					want: want{
						errCode: codes.AlreadyExists,
						rpcResp: func() []*payload.Object_StreamLocation {
							l := request.GenObjectStreamLocation(insertCnt, name, ip)
							l[0] = genObjectStreamLoc(codes.AlreadyExists)
							return l
						}(),
					},
				}
			}(),
		*/
		/*
			func() test {
				insertCnt := 1000
				reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, f32VecDim, skipStrictExistCheckCfg)
				if err != nil {
					t.Fatal(err)
				}
				reqs.Requests[0].Vector.Id = reqs.Requests[1].Vector.Id
				reqs.Requests[0].Vector.Vector = reqs.Requests[1].Vector.Vector

				return test{
					name: "Decision Table Testing case 3.2: Fail to StreamInsert with duplicated ID & vector when SkipStrictExistCheck is true",
					args: args{
						insertReqs: reqs.Requests,
					},
					fields: fields{
						srvOpts: []Option{
							WithName(name),
							WithIP(ip),
						},
						ngtCfg: defaultF32SvcCfg,
					},
					want: want{
						errCode: codes.AlreadyExists,
						rpcResp: func() []*payload.Object_StreamLocation {
							l := request.GenObjectStreamLocation(insertCnt, name, ip)
							l[0] = genObjectStreamLoc(codes.AlreadyExists)
							return l
						}(),
					},
				}
			}(),
		*/
		func() test {
			insertCnt := 100
			reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, f32VecDim, strictExistCheckCfg)
			if err != nil {
				t.Fatal(err)
			}

			return test{
				name: "Decision Table Testing case 4.1: Fail to StreamInsert with existed ID when SkipStrictExistCheck is false",
				args: args{
					insertReqs: reqs.Requests,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				beforeFunc: func(t *testing.T, ctx context.Context, a args, s Server) {
					t.Helper()
					iv, err := vector.GenF32Vec(vector.Gaussian, 1, f32VecDim)
					if err != nil {
						t.Fatal(err)
					}
					ir := &payload.Insert_Request{
						Vector: &payload.Object_Vector{
							Id:     reqs.Requests[0].Vector.Id,
							Vector: iv[0],
						},
					}
					if _, err := s.Insert(ctx, ir); err != nil {
						t.Fatal(err)
					}
					if _, err := s.CreateIndex(ctx, &payload.Control_CreateIndexRequest{
						PoolSize: 1,
					}); err != nil {
						t.Fatal(err)
					}
				},
				want: want{
					errCode: codes.AlreadyExists,
					rpcResp: func() []*payload.Object_StreamLocation {
						l := request.GenObjectStreamLocation(insertCnt, name, ip)
						l[0] = genObjectStreamLoc(codes.AlreadyExists)
						return l
					}(),
				},
			}
		}(),
		func() test {
			insertCnt := 100
			reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, f32VecDim, skipStrictExistCheckCfg)
			if err != nil {
				t.Fatal(err)
			}

			return test{
				name: "Decision Table Testing case 4.2: Success to StreamInsert with existed ID when SkipStrictExistCheck is true",
				args: args{
					insertReqs: reqs.Requests,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				beforeFunc: func(t *testing.T, ctx context.Context, a args, s Server) {
					t.Helper()
					iv, err := vector.GenF32Vec(vector.Gaussian, 1, f32VecDim)
					if err != nil {
						t.Fatal(err)
					}
					ir := &payload.Insert_Request{
						Vector: &payload.Object_Vector{
							Id:     reqs.Requests[0].Vector.Id,
							Vector: iv[0],
						},
					}
					if _, err := s.Insert(ctx, ir); err != nil {
						t.Fatal(err)
					}
					if _, err := s.CreateIndex(ctx, &payload.Control_CreateIndexRequest{
						PoolSize: 1,
					}); err != nil {
						t.Fatal(err)
					}
				},
				want: want{
					rpcResp: request.GenObjectStreamLocation(insertCnt, name, ip),
				},
			}
		}(),
		func() test {
			insertCnt := 100
			reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, f32VecDim, strictExistCheckCfg)
			if err != nil {
				t.Fatal(err)
			}

			return test{
				name: "Decision Table Testing case 5.1: Success to StreamInsert with existed vector when SkipStrictExistCheck is false",
				args: args{
					insertReqs: reqs.Requests,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				beforeFunc: func(t *testing.T, ctx context.Context, a args, s Server) {
					t.Helper()
					ir := &payload.Insert_Request{
						Vector: &payload.Object_Vector{
							Id:     "non-exists-id",
							Vector: reqs.Requests[0].Vector.Vector,
						},
					}
					if _, err := s.Insert(ctx, ir); err != nil {
						t.Fatal(err)
					}
					if _, err := s.CreateIndex(ctx, &payload.Control_CreateIndexRequest{
						PoolSize: 1,
					}); err != nil {
						t.Fatal(err)
					}
				},
				want: want{
					rpcResp: request.GenObjectStreamLocation(insertCnt, name, ip),
				},
			}
		}(),
		func() test {
			insertCnt := 100
			reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, f32VecDim, skipStrictExistCheckCfg)
			if err != nil {
				t.Fatal(err)
			}

			return test{
				name: "Decision Table Testing case 5.2: Success to StreamInsert with existed vector when SkipStrictExistCheck is true",
				args: args{
					insertReqs: reqs.Requests,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				beforeFunc: func(t *testing.T, ctx context.Context, a args, s Server) {
					t.Helper()
					ir := &payload.Insert_Request{
						Vector: &payload.Object_Vector{
							Id:     "non-exists-id",
							Vector: reqs.Requests[0].Vector.Vector,
						},
					}
					if _, err := s.Insert(ctx, ir); err != nil {
						t.Fatal(err)
					}
					if _, err := s.CreateIndex(ctx, &payload.Control_CreateIndexRequest{
						PoolSize: 1,
					}); err != nil {
						t.Fatal(err)
					}
				},
				want: want{
					rpcResp: request.GenObjectStreamLocation(insertCnt, name, ip),
				},
			}
		}(),
		func() test {
			insertCnt := 100
			reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, f32VecDim, strictExistCheckCfg)
			if err != nil {
				t.Fatal(err)
			}

			return test{
				name: "Decision Table Testing case 6.1: Fail to StreamInsert with existed ID & vector when SkipStrictExistCheck is false",
				args: args{
					insertReqs: reqs.Requests,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				beforeFunc: func(t *testing.T, ctx context.Context, a args, s Server) {
					t.Helper()
					ir := &payload.Insert_Request{
						Vector: &payload.Object_Vector{
							Id:     reqs.Requests[0].Vector.Id,
							Vector: reqs.Requests[0].Vector.Vector,
						},
					}
					if _, err := s.Insert(ctx, ir); err != nil {
						t.Fatal(err)
					}
					if _, err := s.CreateIndex(ctx, &payload.Control_CreateIndexRequest{
						PoolSize: 1,
					}); err != nil {
						t.Fatal(err)
					}
				},
				want: want{
					errCode: codes.AlreadyExists,
					rpcResp: func() []*payload.Object_StreamLocation {
						l := request.GenObjectStreamLocation(insertCnt, name, ip)
						l[0] = genObjectStreamLoc(codes.AlreadyExists)
						return l
					}(),
				},
			}
		}(),
		func() test {
			insertCnt := 100
			reqs, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertCnt, f32VecDim, skipStrictExistCheckCfg)
			if err != nil {
				t.Fatal(err)
			}

			return test{
				name: "Decision Table Testing case 6.2: Success to StreamInsert with existed ID & vector when SkipStrictExistCheck is true",
				args: args{
					insertReqs: reqs.Requests,
				},
				fields: fields{
					srvOpts: []Option{
						WithName(name),
						WithIP(ip),
					},
					ngtCfg: defaultF32SvcCfg,
				},
				beforeFunc: func(t *testing.T, ctx context.Context, a args, s Server) {
					t.Helper()
					ir := &payload.Insert_Request{
						Vector: &payload.Object_Vector{
							Id:     reqs.Requests[0].Vector.Id,
							Vector: reqs.Requests[0].Vector.Vector,
						},
					}
					if _, err := s.Insert(ctx, ir); err != nil {
						t.Fatal(err)
					}
					if _, err := s.CreateIndex(ctx, &payload.Control_CreateIndexRequest{
						PoolSize: 1,
					}); err != nil {
						t.Fatal(err)
					}
				},
				want: want{
					rpcResp: request.GenObjectStreamLocation(insertCnt, name, ip),
				},
			}
		}(),
	}

	for _, tc := range tests {
		test := tc
		t.Run(test.name, func(tt *testing.T) {
			tt.Parallel()

			ctx := tt.Context()

			eg, _ := errgroup.New(ctx)
			ngt, err := service.New(test.fields.ngtCfg,
				append(test.fields.ngtOpts, service.WithErrGroup(eg))...,
			)
			if err != nil {
				tt.Fatal(err)
			}

			recvIdx := 0
			rpcResp := make([]*payload.Object_StreamLocation, 0)
			insertReqs := test.args.insertReqs
			stream := &mock.StreamInsertServerMock{
				ServerStream: &mock.ServerStreamMock{
					ContextFunc: func() context.Context {
						return ctx
					},
					RecvMsgFunc: func(i any) error {
						if recvIdx >= len(insertReqs) {
							return io.EOF
						}

						obj := i.(*payload.Insert_Request)
						if insertReqs[recvIdx] != nil {
							obj.Vector = insertReqs[recvIdx].Vector
							obj.Config = insertReqs[recvIdx].Config
						}
						recvIdx++

						return nil
					},
					SendMsgFunc: func(i any) error {
						rpcResp = append(rpcResp, i.(*payload.Object_StreamLocation))
						return nil
					},
				},
			}

			s, err := New(append(test.fields.srvOpts, WithNGT(ngt), WithErrGroup(eg))...)
			if err != nil {
				t.Errorf("failed to init service, err: %v", err)
			}

			if test.beforeFunc != nil {
				test.beforeFunc(tt, ctx, test.args, s)
			}
			if test.afterFunc != nil {
				defer test.afterFunc(test.args)
			}
			checkFunc := test.checkFunc
			if test.checkFunc == nil {
				checkFunc = defaultCheckFunc
			}

			err = s.StreamInsert(stream)
			if err := checkFunc(test.want, rpcResp, err); err != nil {
				tt.Errorf("error = %v", err)
			}
		})
	}
}

func Test_server_MultiInsert(t *testing.T) {
	t.Parallel()

	type args struct {
		reqs *payload.Insert_MultiRequest
	}
	type fields struct {
		svcCfg            *config.NGT
		name              string
		ip                string
		svcOpts           []service.Option
		streamConcurrency int
	}
	type want struct {
		wantRes *payload.Object_Locations
		err     error
	}
	type test struct {
		want       want
		args       args
		checkFunc  func(want, *payload.Object_Locations, error) error
		beforeFunc func(*testing.T, context.Context, *server)
		afterFunc  func(args)
		name       string
		fields     fields
	}

	// common variables for test
	const (
		name      = "vald-agent-ngt-1" // agent name
		id        = "uuid-1"           // insert request id
		intVecDim = 3                  // int vector dimension
		f32VecDim = 3                  // float32 vector dimension
		maxVecDim = 1 << 18            // reference value for testing, this value is temporary
	)
	var (
		ip = net.LoadLocalIP() // agent ip address

		// default NGT configuration for test
		defaultIntSvcCfg = &config.NGT{
			Dimension:    intVecDim,
			DistanceType: ngt.Angle.String(),
			ObjectType:   ngt.Uint8.String(),
			KVSDB:        &config.KVSDB{},
			VQueue:       &config.VQueue{},
		}
		defaultF32SvcCfg = &config.NGT{
			Dimension:    f32VecDim,
			DistanceType: ngt.Angle.String(),
			ObjectType:   ngt.Float.String(),
			KVSDB:        &config.KVSDB{},
			VQueue:       &config.VQueue{},
		}
		defaultSvcOpts = []service.Option{
			service.WithEnableInMemoryMode(true),
		}
	)

	genAlreadyExistsJoinedErr := func(uuids []string, req *payload.Insert_MultiRequest, name, ip string) error {
		var joindErr error
		for _, uuid := range uuids {
			errors.Join(joindErr, errors.ErrUUIDAlreadyExists(uuid))
		}
		return status.WrapWithAlreadyExists(fmt.Sprintf("MultiInsert API uuids %v already exists", uuids),
			joindErr,
			&errdetails.RequestInfo{
				RequestId:   strings.Join(uuids, ", "),
				ServingData: errdetails.Serialize(req),
			},
			&errdetails.ResourceInfo{
				ResourceType: ngtResourceType + "/ngt.MultiInsert",
				ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
			})
	}

	defaultCheckFunc := func(w want, gotRes *payload.Object_Locations, err error) error {
		if !errors.Is(err, w.err) {
			return errors.Errorf("got_error: \"%v\",\n\t\t\t\twant: \"%v\"", err, w.err)
		}
		if !reflect.DeepEqual(gotRes, w.wantRes) {
			return errors.Errorf("got: \"%#v\",\n\t\t\t\twant: \"%#v\"", gotRes, w.wantRes)
		}
		return nil
	}

	/*
		- Equivalence Class Testing
			- uint8, float32
				- case 1.1: Success to MultiInsert 1 vector (vector type is uint8)
				- case 1.2: Success to MultiInsert 1 vector (vector type is float32)
				- case 1.3: Success to MultiInsert 100 vector (vector type is uint8)
				- case 1.4: Success to MultiInsert 100 vector (vector type is float32)
				- case 1.5: Success to MultiInsert 0 vector (vector type is uint8)
				- case 1.6: Success to MultiInsert 0 vector (vector type is float32)
				- case 2.1: Fail to MultiInsert 1 vector with different dimension (vector type is uint8)
				- case 2.2: Fail to MultiInsert 1 vector with different dimension (vector type is float32)
				- case 3.1: Fail to MultiInsert 100 vector with 1 vector with different dimension (vector type is uint8)
				- case 3.2: Fail to MultiInsert 100 vector with 1 vector with different dimension (vector type is float32)
				- case 3.3: Fail to MultiInsert 100 vector with 50 vector with different dimension (vector type is uint8)
				- case 3.4: Fail to MultiInsert 100 vector with 50 vector with different dimension (vector type is float32)
				- case 3.5: Fail to MultiInsert 100 vector with all vector with different dimension (vector type is uint8)
				- case 3.6: Fail to MultiInsert 100 vector with all vector with different dimension (vector type is float32)

		- Boundary Value Testing
			- uint8, float32 (with 100 insert request in a single MultiInsert request)
				- case 1.1: Success to MultiInsert with 0 value vector (vector type is uint8)
				- case 1.2: Success to MultiInsert with 0 value vector (vector type is float32)
				- case 2.1: Success to MultiInsert with min value vector (vector type is uint8)
				- case 2.2: Success to MultiInsert with min value vector (vector type is float32)
				- case 3.1: Success to MultiInsert with max value vector (vector type is uint8)
				- case 3.2: Success to MultiInsert with max value vector (vector type is float32)
				- case 4.1: Fail to MultiInsert with 1 request with empty UUID (vector type is uint8)
				- case 4.2: Fail to MultiInsert with 1 request with empty UUID (vector type is float32)
				- case 4.3: Fail to MultiInsert with 50 request with empty UUID (vector type is uint8)
				- case 4.4: Fail to MultiInsert with 50 request with empty UUID (vector type is float32)
				- case 4.5: Fail to MultiInsert with all request with empty UUID (vector type is uint8)
				- case 4.6: Fail to MultiInsert with all request with empty UUID (vector type is float32)
				- case 5.1: Fail to MultiInsert with 1 vector with maximum dimension (vector type is uint8)
				- case 5.2: Fail to MultiInsert with 1 vector with maximum dimension (vector type is float32)
				- case 5.3: Fail to MultiInsert with 50 vector with maximum dimension (vector type is uint8)
				- case 5.4: Fail to MultiInsert with 50 vector with maximum dimension (vector type is float32)
				- case 5.5: Fail to MultiInsert with all vector with maximum dimension (vector type is uint8)
				- case 5.6: Fail to MultiInsert with all vector with maximum dimension (vector type is float32)

			- float32 (with 100 insert request in a single MultiInsert request)
				- case 6.1: Fail to MultiInsert with NaN value (vector type is float32)
				- case 6.2: Fail to MultiInsert with +Inf value (vector type is float32)
				- case 6.3: Fail to MultiInsert with -Inf value (vector type is float32)
				- case 6.4: Success to MultiInsert with -0 value (vector type is float32)

			- others  (with 100 insert request in a single MultiInsert request)
				- case 7.1: Fail to MultiInsert with 1 vector with nil insert request
				- case 7.2: Fail to MultiInsert with 50 vector with nil insert request
				- case 7.3: Fail to MultiInsert with all vector with nil insert request
				- case 8.1: Fail to MultiInsert with 1 vector with nil vector
				- case 8.2: Fail to MultiInsert with 50 vector with nil vector
				- case 8.3: Fail to MultiInsert with all vector with nil vector
				- case 9.1: Fail to MultiInsert with 1 vector with empty insert vector
				- case 9.2: Fail to MultiInsert with 50 vector with empty insert vector
				- case 9.3: Fail to MultiInsert with all vector with empty insert vector

		- Decision Table Testing
			- duplicated ID (with 100 insert request in a single MultiInsert request)
				- case 1.1: Success to MultiInsert with 2 duplicated ID when SkipStrictExistCheck is false
				- case 1.2: Success to MultiInsert with all duplicated ID when SkipStrictExistCheck is false
				- case 1.3: Success to MultiInsert with 2 duplicated ID when SkipStrictExistCheck is true
				- case 1.4: Success to MultiInsert with all duplicated ID when SkipStrictExistCheck is true
			- duplicated vector (with 100 insert request in a single MultiInsert request)
				- case 2.1: Success to MultiInsert with 2 duplicated vector when SkipStrictExistCheck is false
				- case 2.2: Success to MultiInsert with all duplicated vector when SkipStrictExistCheck is false
				- case 2.3: Success to MultiInsert with 2 duplicated vector when SkipStrictExistCheck is true
				- case 2.4: Success to MultiInsert with all duplicated vector when SkipStrictExistCheck is true
			- duplicated ID & duplicated vector (with 100 insert request in a single MultiInsert request)
				- case 3.1: Success to MultiInsert with 2 duplicated ID & vector when SkipStrictExistCheck is false
				- case 3.2: Success to MultiInsert with all duplicated ID & vector when SkipStrictExistCheck is false
				- case 3.3: Success to MultiInsert with 2 duplicated ID & vector when SkipStrictExistCheck is true
				- case 3.4: Success to MultiInsert with all duplicated ID & vector when SkipStrictExistCheck is true

			// existed in NGT test cases
			- existed ID (with 100 insert request in a single MultiInsert request)
				- case 4.1: Fail to MultiInsert with 2 existed ID when SkipStrictExistCheck is false
				- case 4.2: Fail to MultiInsert with all existed ID when SkipStrictExistCheck is false
				- case 4.3: Fail to MultiInsert with 2 existed ID when SkipStrictExistCheck is true
				- case 4.4: Fail to MultiInsert with all existed ID when SkipStrictExistCheck is true
			- existed vector (with 100 insert request in a single MultiInsert request)
				- case 5.1: Success to MultiInsert with 2 existed vector when SkipStrictExistCheck is false
				- case 5.2: Success to MultiInsert with all existed vector when SkipStrictExistCheck is false
				- case 5.3: Success to MultiInsert with 2 existed vector when SkipStrictExistCheck is true
				- case 5.4: Success to MultiInsert with all existed vector when SkipStrictExistCheck is true
			- existed ID & existed vector (with 100 insert request in a single MultiInsert request)
				- case 6.1: Fail to MultiInsert with 2 existed ID & vector when SkipStrictExistCheck is false
				- case 6.2: Fail to MultiInsert with all existed ID & vector when SkipStrictExistCheck is false
				- case 6.3: Fail to MultiInsert with 2 existed ID & vector when SkipStrictExistCheck is true
				- case 6.4: Fail to MultiInsert with all existed ID & vector when SkipStrictExistCheck is true

	*/
	tests := []test{
		func() test {
			insertNum := 1
			req, err := request.GenMultiInsertReq(request.Uint8, vector.Gaussian, insertNum, intVecDim, nil)
			if err != nil {
				t.Error(err)
			}

			return test{
				name: "Equivalence Class Testing case 1.1: Success to MultiInsert 1 vector (vector type is uint8)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultIntSvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					wantRes: request.GenObjectLocations(insertNum, name, ip),
				},
			}
		}(),
		func() test {
			insertNum := 1
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}

			return test{
				name: "Equivalence Class Testing case 1.2: Success to MultiInsert 1 vector (vector type is float32)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultF32SvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					wantRes: request.GenObjectLocations(insertNum, name, ip),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Uint8, vector.Gaussian, insertNum, intVecDim, nil)
			if err != nil {
				t.Error(err)
			}

			return test{
				name: "Equivalence Class Testing case 1.3: Success to MultiInsert 100 vector (vector type is uint8)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultIntSvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					wantRes: request.GenObjectLocations(insertNum, name, ip),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}

			return test{
				name: "Equivalence Class Testing case 1.4: Success to MultiInsert 100 vector (vector type is float32)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultF32SvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					wantRes: request.GenObjectLocations(insertNum, name, ip),
				},
			}
		}(),
		{
			name: "Equivalence Class Testing case 1.5: Success to MultiInsert 0 vector (vector type is uint8)",
			args: args{
				reqs: &payload.Insert_MultiRequest{
					Requests: []*payload.Insert_Request{},
				},
			},
			fields: fields{
				name:              name,
				ip:                ip,
				svcCfg:            defaultIntSvcCfg,
				svcOpts:           defaultSvcOpts,
				streamConcurrency: 0,
			},
			want: want{
				wantRes: nil,
			},
		},
		{
			name: "Equivalence Class Testing case 1.6: Success to MultiInsert 0 vector (vector type is float32)",
			args: args{
				reqs: &payload.Insert_MultiRequest{
					Requests: []*payload.Insert_Request{},
				},
			},
			fields: fields{
				name:              name,
				ip:                ip,
				svcCfg:            defaultF32SvcCfg,
				svcOpts:           defaultSvcOpts,
				streamConcurrency: 0,
			},
			want: want{
				wantRes: nil,
			},
		},
		func() test {
			insertNum := 1
			req, err := request.GenMultiInsertReq(request.Uint8, vector.Gaussian, insertNum, intVecDim+1, nil)
			if err != nil {
				t.Error(err)
			}

			return test{
				name: "Equivalence Class Testing case 2.1: Fail to MultiInsert 1 vector with different dimension (vector type is uint8)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultIntSvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(len(req.Requests[0].Vector.Vector), intVecDim)
						err = status.WrapWithInvalidArgument("MultiInsert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   req.Requests[0].Vector.Id,
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),
		func() test {
			insertNum := 1
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim+1, nil)
			if err != nil {
				t.Error(err)
			}

			return test{
				name: "Equivalence Class Testing case 2.2: Fail to MultiInsert 1 vector with different dimension (vector type is float32)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(len(req.Requests[0].Vector.Vector), intVecDim)
						err = status.WrapWithInvalidArgument("MultiInsert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   req.Requests[0].Vector.Id,
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Uint8, vector.Gaussian, insertNum, intVecDim, nil)
			if err != nil {
				t.Error(err)
			}

			invalidVecs, err := vector.GenUint8Vec(vector.Gaussian, 1, intVecDim+1)
			if err != nil {
				t.Error(err)
			}
			req.Requests[0].Vector.Vector = invalidVecs[0]

			return test{
				name: "Equivalence Class Testing case 3.1: Fail to MultiInsert 100 vector with 1 vector with different dimension (vector type is uint8)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultIntSvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(len(req.Requests[0].Vector.Vector), intVecDim)
						err = status.WrapWithInvalidArgument("MultiInsert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   req.Requests[0].Vector.Id,
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}

			invalidVecs, err := vector.GenF32Vec(vector.Gaussian, 1, f32VecDim+1)
			if err != nil {
				t.Error(err)
			}
			req.Requests[0].Vector.Vector = invalidVecs[0]

			return test{
				name: "Equivalence Class Testing case 3.2: Fail to MultiInsert 100 vector with 1 vector with different dimension (vector type is float32)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(len(req.Requests[0].Vector.Vector), intVecDim)
						err = status.WrapWithInvalidArgument("MultiInsert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   req.Requests[0].Vector.Id,
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),

		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Uint8, vector.Gaussian, insertNum, intVecDim, nil)
			if err != nil {
				t.Error(err)
			}

			invalidCnt := len(req.Requests) / 2
			invalidVec, err := vector.GenUint8Vec(vector.Gaussian, invalidCnt, intVecDim+1)
			if err != nil {
				t.Error(err)
			}
			for i := range invalidCnt {
				req.Requests[i].Vector.Vector = invalidVec[i]
			}

			return test{
				name: "Equivalence Class Testing case 3.3: Fail to MultiInsert 100 vector with 50 vector with different dimension (vector type is uint8)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultIntSvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(len(req.Requests[0].Vector.Vector), intVecDim)
						err = status.WrapWithInvalidArgument("MultiInsert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   req.Requests[0].Vector.Id,
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}

			invalidCnt := len(req.Requests) / 2
			invalidVec, err := vector.GenF32Vec(vector.Gaussian, invalidCnt, f32VecDim+1)
			if err != nil {
				t.Error(err)
			}
			for i := range invalidCnt {
				req.Requests[i].Vector.Vector = invalidVec[i]
			}

			return test{
				name: "Equivalence Class Testing case 3.4: Fail to MultiInsert 100 vector with 50 vector with different dimension (vector type is float32)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(len(req.Requests[0].Vector.Vector), intVecDim)
						err = status.WrapWithInvalidArgument("MultiInsert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   req.Requests[0].Vector.Id,
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim+1, nil)
			if err != nil {
				t.Error(err)
			}

			return test{
				name: "Equivalence Class Testing case 3.5: Fail to MultiInsert 100 vector with all vector with different dimension (vector type is uint8)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(len(req.Requests[0].Vector.Vector), intVecDim)
						err = status.WrapWithInvalidArgument("MultiInsert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   req.Requests[0].Vector.Id,
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim+1, nil)
			if err != nil {
				t.Error(err)
			}

			return test{
				name: "Equivalence Class Testing case 3.6: Fail to MultiInsert 100 vector with all vector with different dimension (vector type is float32)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(len(req.Requests[0].Vector.Vector), intVecDim)
						err = status.WrapWithInvalidArgument("MultiInsert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   req.Requests[0].Vector.Id,
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),
		func() test {
			insertNum := 100
			return test{
				name: "Boundary Value Testing case 1.1: Success to MultiInsert with 0 value vector (vector type is uint8)",
				args: args{
					reqs: request.GenSameVecMultiInsertReq(insertNum, vector.GenSameValueVec(intVecDim, 0), nil),
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultIntSvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					wantRes: request.GenObjectLocations(insertNum, name, ip),
				},
			}
		}(),
		func() test {
			insertNum := 100
			return test{
				name: "Boundary Value Testing case 1.2: Success to MultiInsert with 0 value vector (vector type is float32)",
				args: args{
					reqs: request.GenSameVecMultiInsertReq(insertNum, vector.GenSameValueVec(f32VecDim, 0), nil),
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultF32SvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					wantRes: request.GenObjectLocations(insertNum, name, ip),
				},
			}
		}(),
		func() test {
			insertNum := 100
			return test{
				name: "Boundary Value Testing case 2.1: Success to MultiInsert with min value vector (vector type is uint8)",
				args: args{
					reqs: request.GenSameVecMultiInsertReq(insertNum, vector.GenSameValueVec(intVecDim, math.MinInt), nil),
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultIntSvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					wantRes: request.GenObjectLocations(insertNum, name, ip),
				},
			}
		}(),
		func() test {
			insertNum := 100
			return test{
				name: "Boundary Value Testing case 2.2: Success to MultiInsert with min value vector (vector type is float32)",
				args: args{
					reqs: request.GenSameVecMultiInsertReq(insertNum, vector.GenSameValueVec(f32VecDim, -math.MaxFloat32), nil),
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultF32SvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					wantRes: request.GenObjectLocations(insertNum, name, ip),
				},
			}
		}(),
		func() test {
			insertNum := 100
			return test{
				name: "Boundary Value Testing case 3.1: Success to MultiInsert with max value vector (vector type is uint8)",
				args: args{
					reqs: request.GenSameVecMultiInsertReq(insertNum, vector.GenSameValueVec(intVecDim, math.MaxUint8), nil),
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultIntSvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					wantRes: request.GenObjectLocations(insertNum, name, ip),
				},
			}
		}(),
		func() test {
			insertNum := 100
			return test{
				name: "Boundary Value Testing case 3.2: Success to MultiInsert with max value vector (vector type is float32)",
				args: args{
					reqs: request.GenSameVecMultiInsertReq(insertNum, vector.GenSameValueVec(f32VecDim, math.MaxFloat32), nil),
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultF32SvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					wantRes: request.GenObjectLocations(insertNum, name, ip),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Uint8, vector.Gaussian, insertNum, intVecDim, nil)
			if err != nil {
				t.Error(err)
			}
			req.Requests[0].Vector.Id = ""

			uuids := make([]string, 0, len(req.Requests))
			for _, r := range req.Requests {
				uuids = append(uuids, r.Vector.Id)
			}

			return test{
				name: "Boundary Value Testing case 4.1: Fail to MultiInsert with 1 request with empty UUID (vector type is uint8)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultIntSvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					err: status.WrapWithInvalidArgument(fmt.Sprintf("MultiInsert API invalid uuids \"%v\" detected", uuids), errors.ErrUUIDNotFound(0),
						&errdetails.RequestInfo{
							RequestId:   strings.Join(uuids, ", "),
							ServingData: errdetails.Serialize(req),
						},
						&errdetails.BadRequest{
							FieldViolations: []*errdetails.BadRequestFieldViolation{
								{
									Field:       "uuid",
									Description: errors.ErrUUIDNotFound(0).Error(),
								},
							},
						},
						&errdetails.ResourceInfo{
							ResourceType: ngtResourceType + "/ngt.MultiInsert",
							ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
						}),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}
			req.Requests[0].Vector.Id = ""

			uuids := make([]string, 0, len(req.Requests))
			for _, r := range req.Requests {
				uuids = append(uuids, r.Vector.Id)
			}

			return test{
				name: "Boundary Value Testing case 4.2: Fail to MultiInsert with 1 request with empty UUID (vector type is float32)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultF32SvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					err: status.WrapWithInvalidArgument(fmt.Sprintf("MultiInsert API invalid uuids \"%v\" detected", uuids), errors.ErrUUIDNotFound(0),
						&errdetails.RequestInfo{
							RequestId:   strings.Join(uuids, ", "),
							ServingData: errdetails.Serialize(req),
						},
						&errdetails.BadRequest{
							FieldViolations: []*errdetails.BadRequestFieldViolation{
								{
									Field:       "uuid",
									Description: errors.ErrUUIDNotFound(0).Error(),
								},
							},
						},
						&errdetails.ResourceInfo{
							ResourceType: ngtResourceType + "/ngt.MultiInsert",
							ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
						}),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Uint8, vector.Gaussian, insertNum, intVecDim, nil)
			if err != nil {
				t.Error(err)
			}
			for i := 0; i < len(req.Requests)/2; i++ {
				req.Requests[i].Vector.Id = ""
			}

			uuids := make([]string, 0, len(req.Requests))
			for _, r := range req.Requests {
				uuids = append(uuids, r.Vector.Id)
			}

			return test{
				name: "Boundary Value Testing case 4.3: Fail to MultiInsert with 50 request with empty UUID (vector type is uint8)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultIntSvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					err: status.WrapWithInvalidArgument(fmt.Sprintf("MultiInsert API invalid uuids \"%v\" detected", uuids), errors.ErrUUIDNotFound(0),
						&errdetails.RequestInfo{
							RequestId:   strings.Join(uuids, ", "),
							ServingData: errdetails.Serialize(req),
						},
						&errdetails.BadRequest{
							FieldViolations: []*errdetails.BadRequestFieldViolation{
								{
									Field:       "uuid",
									Description: errors.ErrUUIDNotFound(0).Error(),
								},
							},
						},
						&errdetails.ResourceInfo{
							ResourceType: ngtResourceType + "/ngt.MultiInsert",
							ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
						}),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Uint8, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}
			for i := 0; i < len(req.Requests)/2; i++ {
				req.Requests[i].Vector.Id = ""
			}

			uuids := make([]string, 0, len(req.Requests))
			for _, r := range req.Requests {
				uuids = append(uuids, r.Vector.Id)
			}

			return test{
				name: "Boundary Value Testing case 4.4: Fail to MultiInsert with 50 request with empty UUID (vector type is float32)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultF32SvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					err: status.WrapWithInvalidArgument(fmt.Sprintf("MultiInsert API invalid uuids \"%v\" detected", uuids), errors.ErrUUIDNotFound(0),
						&errdetails.RequestInfo{
							RequestId:   strings.Join(uuids, ", "),
							ServingData: errdetails.Serialize(req),
						},
						&errdetails.BadRequest{
							FieldViolations: []*errdetails.BadRequestFieldViolation{
								{
									Field:       "uuid",
									Description: errors.ErrUUIDNotFound(0).Error(),
								},
							},
						},
						&errdetails.ResourceInfo{
							ResourceType: ngtResourceType + "/ngt.MultiInsert",
							ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
						}),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Uint8, vector.Gaussian, insertNum, intVecDim, nil)
			if err != nil {
				t.Error(err)
			}
			for i := 0; i < len(req.Requests); i++ {
				req.Requests[i].Vector.Id = ""
			}

			uuids := make([]string, 0, len(req.Requests))
			for _, r := range req.Requests {
				uuids = append(uuids, r.Vector.Id)
			}

			return test{
				name: "Boundary Value Testing case 4.5: Fail to MultiInsert with all request with empty UUID (vector type is uint8)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultIntSvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					err: status.WrapWithInvalidArgument(fmt.Sprintf("MultiInsert API invalid uuids \"%v\" detected", uuids), errors.ErrUUIDNotFound(0),
						&errdetails.RequestInfo{
							RequestId:   strings.Join(uuids, ", "),
							ServingData: errdetails.Serialize(req),
						},
						&errdetails.BadRequest{
							FieldViolations: []*errdetails.BadRequestFieldViolation{
								{
									Field:       "uuid",
									Description: errors.ErrUUIDNotFound(0).Error(),
								},
							},
						},
						&errdetails.ResourceInfo{
							ResourceType: ngtResourceType + "/ngt.MultiInsert",
							ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
						}),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Uint8, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}
			for i := 0; i < len(req.Requests); i++ {
				req.Requests[i].Vector.Id = ""
			}

			uuids := make([]string, 0, len(req.Requests))
			for _, r := range req.Requests {
				uuids = append(uuids, r.Vector.Id)
			}

			return test{
				name: "Boundary Value Testing case 4.6: Fail to MultiInsert with all request with empty UUID (vector type is float32)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultF32SvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					err: status.WrapWithInvalidArgument(fmt.Sprintf("MultiInsert API invalid uuids \"%v\" detected", uuids), errors.ErrUUIDNotFound(0),
						&errdetails.RequestInfo{
							RequestId:   strings.Join(uuids, ", "),
							ServingData: errdetails.Serialize(req),
						},
						&errdetails.BadRequest{
							FieldViolations: []*errdetails.BadRequestFieldViolation{
								{
									Field:       "uuid",
									Description: errors.ErrUUIDNotFound(0).Error(),
								},
							},
						},
						&errdetails.ResourceInfo{
							ResourceType: ngtResourceType + "/ngt.MultiInsert",
							ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
						}),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Uint8, vector.Gaussian, insertNum, intVecDim, nil)
			if err != nil {
				t.Error(err)
			}
			req.Requests[0].Vector.Vector = make([]float32, maxVecDim)

			return test{
				name: "Boundary Value Testing case 5.1: Fail to MultiInsert with 1 vector with maximum dimension (vector type is uint8)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultIntSvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(len(req.Requests[0].Vector.Vector), intVecDim)
						err = status.WrapWithInvalidArgument("MultiInsert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   req.Requests[0].Vector.Id,
								ServingData: errdetails.Serialize(req.Requests[0]),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Uint8, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}
			req.Requests[0].Vector.Vector = make([]float32, maxVecDim)

			return test{
				name: "Boundary Value Testing case 5.1: Fail to MultiInsert with 1 vector with maximum dimension (vector type is float32)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultF32SvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(len(req.Requests[0].Vector.Vector), intVecDim)
						err = status.WrapWithInvalidArgument("MultiInsert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   req.Requests[0].Vector.Id,
								ServingData: errdetails.Serialize(req.Requests[0]),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Uint8, vector.Gaussian, insertNum, intVecDim, nil)
			if err != nil {
				t.Error(err)
			}
			for i := 0; i < len(req.Requests)/2; i++ {
				req.Requests[i].Vector.Vector = make([]float32, maxVecDim)
			}

			return test{
				name: "Boundary Value Testing case 5.3: Fail to MultiInsert with 50 vector with maximum dimension (vector type is uint8)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultIntSvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(len(req.Requests[0].Vector.Vector), intVecDim)
						err = status.WrapWithInvalidArgument("MultiInsert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   req.Requests[0].Vector.Id,
								ServingData: errdetails.Serialize(req.Requests[0]),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Uint8, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}
			for i := 0; i < len(req.Requests)/2; i++ {
				req.Requests[i].Vector.Vector = make([]float32, maxVecDim)
			}

			return test{
				name: "Boundary Value Testing case 5.4: Fail to MultiInsert with 50 vector with maximum dimension (vector type is float32)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultF32SvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(len(req.Requests[0].Vector.Vector), intVecDim)
						err = status.WrapWithInvalidArgument("MultiInsert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   req.Requests[0].Vector.Id,
								ServingData: errdetails.Serialize(req.Requests[0]),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req := request.GenSameVecMultiInsertReq(insertNum, make([]float32, maxVecDim), nil)

			return test{
				name: "Boundary Value Testing case 5.5: Fail to MultiInsert with all vector with maximum dimension (vector type is uint8)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultIntSvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(len(req.Requests[0].Vector.Vector), intVecDim)
						err = status.WrapWithInvalidArgument("MultiInsert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   req.Requests[0].Vector.Id,
								ServingData: errdetails.Serialize(req.Requests[0]),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req := request.GenSameVecMultiInsertReq(insertNum, make([]float32, maxVecDim), nil)

			return test{
				name: "Boundary Value Testing case 5.6: Fail to MultiInsert with all vector with maximum dimension (vector type is float32)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultF32SvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(len(req.Requests[0].Vector.Vector), intVecDim)
						err = status.WrapWithInvalidArgument("MultiInsert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   req.Requests[0].Vector.Id,
								ServingData: errdetails.Serialize(req.Requests[0]),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req := request.GenSameVecMultiInsertReq(insertNum, vector.GenSameValueVec(f32VecDim, float32(math.NaN())), nil)
			return test{
				name: "Boundary Value Testing case 6.1: Fail to MultiInsert with NaN value (vector type is float32)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultF32SvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					err: func() error {
						err := errors.ErrNaNOrInfVector
						return status.WrapWithInvalidArgument("MultiInsert API vector with NaN or Inf value detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   req.Requests[0].Vector.Id,
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       vectorField,
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
					}(),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req := request.GenSameVecMultiInsertReq(insertNum, vector.GenSameValueVec(f32VecDim, float32(math.Inf(+1.0))), nil)
			return test{
				name: "Boundary Value Testing case 6.2: Fail to MultiInsert with +Inf value (vector type is float32)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultF32SvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					err: func() error {
						err := errors.ErrNaNOrInfVector
						return status.WrapWithInvalidArgument("MultiInsert API vector with NaN or Inf value detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   req.Requests[0].Vector.Id,
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       vectorField,
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
					}(),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req := request.GenSameVecMultiInsertReq(insertNum, vector.GenSameValueVec(f32VecDim, float32(math.Inf(-1.0))), nil)
			return test{
				name: "Boundary Value Testing case 6.3: Fail to MultiInsert with -Inf value (vector type is float32)",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultF32SvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					err: func() error {
						err := errors.ErrNaNOrInfVector
						return status.WrapWithInvalidArgument("MultiInsert API vector with NaN or Inf value detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   req.Requests[0].Vector.Id,
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       vectorField,
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
					}(),
				},
			}
		}(),
		func() test {
			insertNum := 100
			return test{
				name: "Boundary Value Testing case 6.4: Success to MultiInsert with -0 value (vector type is float32)",
				args: args{
					reqs: request.GenSameVecMultiInsertReq(insertNum, vector.GenSameValueVec(f32VecDim, float32(math.Copysign(0, -1.0))), nil),
				},
				fields: fields{
					name:              name,
					ip:                ip,
					svcCfg:            defaultF32SvcCfg,
					svcOpts:           defaultSvcOpts,
					streamConcurrency: 0,
				},
				want: want{
					wantRes: request.GenObjectLocations(insertNum, name, ip),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}
			vid := req.Requests[0].Vector.Id
			req.Requests[0] = nil

			return test{
				name: "Boundary Value Testing case 7.1: Fail to MultiInsert with 1 vector with nil insert request",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(0, intVecDim)
						err = status.WrapWithInvalidArgument("MultiInsert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   vid,
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}
			vid := req.Requests[0].Vector.Id
			for i := 0; i < len(req.Requests)/2; i++ {
				req.Requests[i] = nil
			}

			return test{
				name: "Boundary Value Testing case 7.2: Fail to MultiInsert with 50 vector with nil insert request",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(0, intVecDim)
						err = status.WrapWithInvalidArgument("MultiInsert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   vid,
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}
			vid := req.Requests[0].Vector.Id
			for i := 0; i < len(req.Requests); i++ {
				req.Requests[i] = nil
			}

			return test{
				name: "Boundary Value Testing case 7.3: Fail to MultiInsert with all vector with nil insert request",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(0, intVecDim)
						err = status.WrapWithInvalidArgument("MultiInsert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   vid,
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}
			vid := req.Requests[0].Vector.Id
			req.Requests[0].Vector.Vector = nil

			return test{
				name: "Boundary Value Testing case 8.1: Fail to MultiInsert with 1 vector with nil vector",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(0, intVecDim)
						err = status.WrapWithInvalidArgument("MultiInsert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   vid,
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}
			vid := req.Requests[0].Vector.Id
			for i := 0; i < len(req.Requests)/2; i++ {
				req.Requests[i].Vector.Vector = nil
			}

			return test{
				name: "Boundary Value Testing case 8.2: Fail to MultiInsert with 50 vector with nil vector",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(0, intVecDim)
						err = status.WrapWithInvalidArgument("MultiInsert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   vid,
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}
			vid := req.Requests[0].Vector.Id
			for i := 0; i < len(req.Requests); i++ {
				req.Requests[i].Vector.Vector = nil
			}

			return test{
				name: "Boundary Value Testing case 8.3: Fail to MultiInsert with all vector with nil vector",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(0, intVecDim)
						err = status.WrapWithInvalidArgument("MultiInsert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   vid,
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}
			vid := req.Requests[0].Vector.Id
			req.Requests[0].Vector.Vector = []float32{}

			return test{
				name: "Boundary Value Testing case 9.1: Fail to MultiInsert with 1 vector with empty insert vector",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(0, intVecDim)
						err = status.WrapWithInvalidArgument("MultiInsert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   vid,
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}
			vid := req.Requests[0].Vector.Id
			for i := 0; i < len(req.Requests)/2; i++ {
				req.Requests[i].Vector.Vector = []float32{}
			}

			return test{
				name: "Boundary Value Testing case 9.2: Fail to MultiInsert with 50 vector with empty insert vector",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(0, intVecDim)
						err = status.WrapWithInvalidArgument("MultiInsert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   vid,
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}
			vid := req.Requests[0].Vector.Id
			for i := 0; i < len(req.Requests); i++ {
				req.Requests[i].Vector.Vector = []float32{}
			}

			return test{
				name: "Boundary Value Testing case 9.3: Fail to MultiInsert with all vector with empty insert vector",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					err: func() error {
						err := errors.ErrIncompatibleDimensionSize(0, intVecDim)
						err = status.WrapWithInvalidArgument("MultiInsert API Incompatible Dimension Size detected",
							err,
							&errdetails.RequestInfo{
								RequestId:   vid,
								ServingData: errdetails.Serialize(req),
							},
							&errdetails.BadRequest{
								FieldViolations: []*errdetails.BadRequestFieldViolation{
									{
										Field:       "vector dimension size",
										Description: err.Error(),
									},
								},
							},
							&errdetails.ResourceInfo{
								ResourceType: ngtResourceType + "/ngt.MultiInsert",
								ResourceName: fmt.Sprintf("%s: %s(%s)", apiName, name, ip),
							})
						return err
					}(),
				},
			}
		}(),
		func() test {
			insertNum := 100
			cfg := &payload.Insert_Config{
				SkipStrictExistCheck: false,
			}

			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, cfg)
			if err != nil {
				t.Error(err)
			}
			req.Requests[0].Vector.Id = req.Requests[1].Vector.Id

			// set want
			w := request.GenObjectLocations(insertNum, name, ip)
			w.Locations[0].Uuid = req.Requests[0].Vector.Id

			return test{
				name: "Decision Table Testing case 1.1: Success to MultiInsert with 2 duplicated ID when SkipStrictExistCheck is false",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					wantRes: w,
				},
			}
		}(),
		func() test {
			insertNum := 100
			cfg := &payload.Insert_Config{
				SkipStrictExistCheck: false,
			}

			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, cfg)
			if err != nil {
				t.Error(err)
			}
			for i := 1; i < len(req.Requests); i++ {
				req.Requests[i].Vector.Id = req.Requests[0].Vector.Id
			}

			// set want
			w := request.GenObjectLocations(insertNum, name, ip)
			for _, l := range w.Locations {
				l.Uuid = req.Requests[0].Vector.Id
			}

			return test{
				name: "Decision Table Testing case 1.2: Success to MultiInsert with all duplicated ID when SkipStrictExistCheck is false",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					wantRes: w,
				},
			}
		}(),
		func() test {
			insertNum := 100
			cfg := &payload.Insert_Config{
				SkipStrictExistCheck: true,
			}

			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, cfg)
			if err != nil {
				t.Error(err)
			}
			req.Requests[0].Vector.Id = req.Requests[1].Vector.Id

			// set want
			w := request.GenObjectLocations(insertNum, name, ip)
			w.Locations[0].Uuid = req.Requests[0].Vector.Id
			// w.Locations[1].Uuid = dupID

			return test{
				name: "Decision Table Testing case 1.3: Success to MultiInsert with 2 duplicated ID when SkipStrictExistCheck is true",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					wantRes: w,
				},
			}
		}(),
		func() test {
			insertNum := 100
			cfg := &payload.Insert_Config{
				SkipStrictExistCheck: true,
			}

			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, cfg)
			if err != nil {
				t.Error(err)
			}
			for i := 1; i < len(req.Requests); i++ {
				req.Requests[i].Vector.Id = req.Requests[0].Vector.Id
			}

			// set want
			w := request.GenObjectLocations(insertNum, name, ip)
			for _, l := range w.Locations {
				l.Uuid = req.Requests[0].Vector.Id
			}

			return test{
				name: "Decision Table Testing case 1.4: Success to MultiInsert with all duplicated ID when SkipStrictExistCheck is true",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					wantRes: w,
				},
			}
		}(),
		func() test {
			insertNum := 100
			cfg := &payload.Insert_Config{
				SkipStrictExistCheck: false,
			}

			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, cfg)
			if err != nil {
				t.Error(err)
			}
			req.Requests[0].Vector.Vector = req.Requests[1].Vector.Vector

			return test{
				name: "Decision Table Testing case 2.1: Success to MultiInsert with 2 duplicated vector when SkipStrictExistCheck is false",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					wantRes: request.GenObjectLocations(insertNum, name, ip),
				},
			}
		}(),
		func() test {
			insertNum := 100
			cfg := &payload.Insert_Config{
				SkipStrictExistCheck: false,
			}

			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, cfg)
			if err != nil {
				t.Error(err)
			}
			for i := 1; i < len(req.Requests); i++ {
				req.Requests[i].Vector.Vector = req.Requests[0].Vector.Vector
			}

			return test{
				name: "Decision Table Testing case 2.2: Success to MultiInsert with all duplicated vector when SkipStrictExistCheck is false",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					wantRes: request.GenObjectLocations(insertNum, name, ip),
				},
			}
		}(),
		func() test {
			insertNum := 100
			cfg := &payload.Insert_Config{
				SkipStrictExistCheck: true,
			}

			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, cfg)
			if err != nil {
				t.Error(err)
			}
			req.Requests[0].Vector.Vector = req.Requests[1].Vector.Vector

			return test{
				name: "Decision Table Testing case 2.3: Success to MultiInsert with 2 duplicated vector when SkipStrictExistCheck is true",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					wantRes: request.GenObjectLocations(insertNum, name, ip),
				},
			}
		}(),
		func() test {
			insertNum := 100
			cfg := &payload.Insert_Config{
				SkipStrictExistCheck: true,
			}

			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, cfg)
			if err != nil {
				t.Error(err)
			}
			for i := 1; i < len(req.Requests); i++ {
				req.Requests[i].Vector.Vector = req.Requests[0].Vector.Vector
			}

			return test{
				name: "Decision Table Testing case 2.4: Success to MultiInsert with all duplicated vector when SkipStrictExistCheck is true",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					wantRes: request.GenObjectLocations(insertNum, name, ip),
				},
			}
		}(),
		func() test {
			insertNum := 100
			cfg := &payload.Insert_Config{
				SkipStrictExistCheck: false,
			}
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, cfg)
			if err != nil {
				t.Error(err)
			}
			req.Requests[0].Vector.Vector = req.Requests[1].Vector.Vector
			req.Requests[0].Vector.Id = req.Requests[1].Vector.Id

			// set want
			w := request.GenObjectLocations(insertNum, name, ip)
			w.Locations[0].Uuid = req.Requests[0].Vector.Id

			return test{
				name: "Decision Table Testing case 3.1: Success to MultiInsert with 2 duplicated ID & vector when SkipStrictExistCheck is false",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					wantRes: w,
				},
			}
		}(),
		func() test {
			insertNum := 100
			cfg := &payload.Insert_Config{
				SkipStrictExistCheck: false,
			}

			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, cfg)
			if err != nil {
				t.Error(err)
			}
			for i := 1; i < len(req.Requests); i++ {
				req.Requests[i].Vector.Id = req.Requests[0].Vector.Id
				req.Requests[i].Vector.Vector = req.Requests[0].Vector.Vector
			}

			// set want
			w := request.GenObjectLocations(insertNum, name, ip)
			for _, l := range w.Locations {
				l.Uuid = req.Requests[0].Vector.Id
			}

			return test{
				name: "Decision Table Testing case 3.2: Success to MultiInsert with all duplicated ID & vector when SkipStrictExistCheck is false",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					wantRes: w,
				},
			}
		}(),
		func() test {
			insertNum := 100
			cfg := &payload.Insert_Config{
				SkipStrictExistCheck: true,
			}

			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, cfg)
			if err != nil {
				t.Error(err)
			}
			req.Requests[0].Vector.Vector = req.Requests[1].Vector.Vector
			req.Requests[0].Vector.Id = req.Requests[1].Vector.Id

			// set want
			w := request.GenObjectLocations(insertNum, name, ip)
			w.Locations[0].Uuid = req.Requests[0].Vector.Id

			return test{
				name: "Decision Table Testing case 3.3: Success to MultiInsert with 2 duplicated ID & vector when SkipStrictExistCheck is true",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					wantRes: w,
				},
			}
		}(),
		func() test {
			insertNum := 100
			cfg := &payload.Insert_Config{
				SkipStrictExistCheck: true,
			}

			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, cfg)
			if err != nil {
				t.Error(err)
			}
			for i := 1; i < len(req.Requests); i++ {
				req.Requests[i].Vector.Id = req.Requests[0].Vector.Id
				req.Requests[i].Vector.Vector = req.Requests[0].Vector.Vector
			}

			// set want
			w := request.GenObjectLocations(insertNum, name, ip)
			for _, l := range w.Locations {
				l.Uuid = req.Requests[0].Vector.Id
			}

			return test{
				name: "Decision Table Testing case 3.4: Success to MultiInsert with all duplicated ID & vector when SkipStrictExistCheck is true",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				want: want{
					wantRes: w,
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}

			return test{
				name: "Decision Table Testing case 4.1: Fail to MultiInsert with 2 existed ID when SkipStrictExistCheck is false",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				beforeFunc: func(t *testing.T, ctx context.Context, s *server) {
					t.Helper()
					vecs, err := vector.GenF32Vec(vector.Gaussian, 2, f32VecDim)
					if err != nil {
						t.Error(err)
					}
					for i := range 2 {
						ir := &payload.Insert_Request{
							Vector: &payload.Object_Vector{
								Id:     req.Requests[i].Vector.Id,
								Vector: vecs[i],
							},
							Config: &payload.Insert_Config{
								SkipStrictExistCheck: false,
							},
						}
						if _, err := s.Insert(ctx, ir); err != nil {
							t.Fatal(err)
						}
					}

					if _, err := s.CreateIndex(ctx, &payload.Control_CreateIndexRequest{
						PoolSize: 2,
					}); err != nil {
						t.Fatal(err)
					}
				},
				want: want{
					err: genAlreadyExistsJoinedErr([]string{req.Requests[0].Vector.Id, req.Requests[1].Vector.Id}, req, name, ip),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}

			ids := make([]string, 0, len(req.Requests))
			for _, r := range req.Requests {
				ids = append(ids, r.Vector.Id)
			}
			wantErr := genAlreadyExistsJoinedErr(ids, req, name, ip)

			return test{
				name: "Decision Table Testing case 4.2: Fail to MultiInsert with all existed ID when SkipStrictExistCheck is false",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				beforeFunc: func(t *testing.T, ctx context.Context, s *server) {
					t.Helper()
					vecs, err := vector.GenF32Vec(vector.Gaussian, insertNum, f32VecDim)
					if err != nil {
						t.Error(err)
					}
					for i, r := range req.Requests {
						ir := &payload.Insert_Request{
							Vector: &payload.Object_Vector{
								Id:     r.Vector.Id,
								Vector: vecs[i],
							},
							Config: &payload.Insert_Config{
								SkipStrictExistCheck: false,
							},
						}
						if _, err := s.Insert(ctx, ir); err != nil {
							t.Fatal(err)
						}
					}
					if _, err := s.CreateIndex(ctx, &payload.Control_CreateIndexRequest{
						PoolSize: uint32(len(req.Requests)),
					}); err != nil {
						t.Fatal(err)
					}
				},
				want: want{
					err: wantErr,
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}

			return test{
				name: "Decision Table Testing case 4.3: Fail to MultiInsert with 2 existed ID when SkipStrictExistCheck is true",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				beforeFunc: func(t *testing.T, ctx context.Context, s *server) {
					t.Helper()
					vecs, err := vector.GenF32Vec(vector.Gaussian, 2, f32VecDim)
					if err != nil {
						t.Error(err)
					}
					for i := range 2 {
						ir := &payload.Insert_Request{
							Vector: &payload.Object_Vector{
								Id:     req.Requests[i].Vector.Id,
								Vector: vecs[i],
							},
							Config: &payload.Insert_Config{
								SkipStrictExistCheck: true,
							},
						}
						if _, err := s.Insert(ctx, ir); err != nil {
							t.Fatal(err)
						}
					}

					if _, err := s.CreateIndex(ctx, &payload.Control_CreateIndexRequest{
						PoolSize: 2,
					}); err != nil {
						t.Fatal(err)
					}
				},
				want: want{
					err: genAlreadyExistsJoinedErr([]string{req.Requests[0].Vector.Id, req.Requests[1].Vector.Id}, req, name, ip),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}

			ids := make([]string, 0, len(req.Requests))
			for _, r := range req.Requests {
				ids = append(ids, r.Vector.Id)
			}
			wantErr := genAlreadyExistsJoinedErr(ids, req, name, ip)

			return test{
				name: "Decision Table Testing case 4.4: Fail to MultiInsert with all existed ID when SkipStrictExistCheck is true",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				beforeFunc: func(t *testing.T, ctx context.Context, s *server) {
					t.Helper()
					vecs, err := vector.GenF32Vec(vector.Gaussian, insertNum, f32VecDim)
					if err != nil {
						t.Error(err)
					}
					for i, r := range req.Requests {
						ir := &payload.Insert_Request{
							Vector: &payload.Object_Vector{
								Id:     r.Vector.Id,
								Vector: vecs[i],
							},
							Config: &payload.Insert_Config{
								SkipStrictExistCheck: true,
							},
						}
						if _, err := s.Insert(ctx, ir); err != nil {
							t.Fatal(err)
						}
					}
					if _, err := s.CreateIndex(ctx, &payload.Control_CreateIndexRequest{
						PoolSize: uint32(len(req.Requests)),
					}); err != nil {
						t.Fatal(err)
					}
				},
				want: want{
					err: wantErr,
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}

			return test{
				name: "Decision Table Testing case 5.1: Success to MultiInsert with 2 existed vector when SkipStrictExistCheck is false",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				beforeFunc: func(t *testing.T, ctx context.Context, s *server) {
					t.Helper()
					// insert same request with different ID
					for i := range 2 {
						ir := &payload.Insert_Request{
							Vector: &payload.Object_Vector{
								Id:     fmt.Sprintf("nonexistid%d", i),
								Vector: req.Requests[i].Vector.Vector,
							},
							Config: &payload.Insert_Config{
								SkipStrictExistCheck: false,
							},
						}
						if _, err := s.Insert(ctx, ir); err != nil {
							t.Fatal(err)
						}
					}
					if _, err := s.CreateIndex(ctx, &payload.Control_CreateIndexRequest{
						PoolSize: uint32(len(req.Requests)),
					}); err != nil {
						t.Fatal(err)
					}
				},
				want: want{
					wantRes: request.GenObjectLocations(100, name, ip),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}

			return test{
				name: "Decision Table Testing case 5.2: Success to MultiInsert with all existed vector when SkipStrictExistCheck is false",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				beforeFunc: func(t *testing.T, ctx context.Context, s *server) {
					t.Helper()
					// insert same request with different ID
					for i := range req.Requests {
						ir := &payload.Insert_Request{
							Vector: &payload.Object_Vector{
								Id:     fmt.Sprintf("nonexistid%d", i),
								Vector: req.Requests[i].Vector.Vector,
							},
							Config: &payload.Insert_Config{
								SkipStrictExistCheck: false,
							},
						}
						if _, err := s.Insert(ctx, ir); err != nil {
							t.Fatal(err)
						}
					}
					if _, err := s.CreateIndex(ctx, &payload.Control_CreateIndexRequest{
						PoolSize: uint32(len(req.Requests)),
					}); err != nil {
						t.Fatal(err)
					}
				},
				want: want{
					wantRes: request.GenObjectLocations(insertNum, name, ip),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}

			return test{
				name: "Decision Table Testing case 5.3: Success to MultiInsert with 2 existed vector when SkipStrictExistCheck is true",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				beforeFunc: func(t *testing.T, ctx context.Context, s *server) {
					t.Helper()
					// insert same request with different ID
					for i := range 2 {
						ir := &payload.Insert_Request{
							Vector: &payload.Object_Vector{
								Id:     fmt.Sprintf("nonexistid%d", i),
								Vector: req.Requests[i].Vector.Vector,
							},
							Config: &payload.Insert_Config{
								SkipStrictExistCheck: true,
							},
						}
						if _, err := s.Insert(ctx, ir); err != nil {
							t.Fatal(err)
						}
					}
					if _, err := s.CreateIndex(ctx, &payload.Control_CreateIndexRequest{
						PoolSize: uint32(len(req.Requests)),
					}); err != nil {
						t.Fatal(err)
					}
				},
				want: want{
					wantRes: request.GenObjectLocations(insertNum, name, ip),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}

			return test{
				name: "Decision Table Testing case 5.4: Success to MultiInsert with all existed vector when SkipStrictExistCheck is true",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				beforeFunc: func(t *testing.T, ctx context.Context, s *server) {
					t.Helper()
					// insert same request with different ID
					for i := range req.Requests {
						ir := &payload.Insert_Request{
							Vector: &payload.Object_Vector{
								Id:     fmt.Sprintf("nonexistid%d", i),
								Vector: req.Requests[i].Vector.Vector,
							},
							Config: &payload.Insert_Config{
								SkipStrictExistCheck: true,
							},
						}
						if _, err := s.Insert(ctx, ir); err != nil {
							t.Fatal(err)
						}
					}
					if _, err := s.CreateIndex(ctx, &payload.Control_CreateIndexRequest{
						PoolSize: uint32(len(req.Requests)),
					}); err != nil {
						t.Fatal(err)
					}
				},
				want: want{
					wantRes: request.GenObjectLocations(insertNum, name, ip),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}

			return test{
				name: "Decision Table Testing case 6.1: Fail to MultiInsert with 2 existed ID & vector when SkipStrictExistCheck is false",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				beforeFunc: func(t *testing.T, ctx context.Context, s *server) {
					t.Helper()
					for i := range 2 {
						ir := &payload.Insert_Request{
							Vector: req.Requests[i].Vector,
							Config: &payload.Insert_Config{
								SkipStrictExistCheck: false,
							},
						}
						if _, err := s.Insert(ctx, ir); err != nil {
							t.Fatal(err)
						}
					}

					if _, err := s.CreateIndex(ctx, &payload.Control_CreateIndexRequest{
						PoolSize: 2,
					}); err != nil {
						t.Fatal(err)
					}
				},
				want: want{
					err: genAlreadyExistsJoinedErr([]string{req.Requests[0].Vector.Id, req.Requests[1].Vector.Id}, req, name, ip),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}

			ids := make([]string, 0, len(req.Requests))
			for _, r := range req.Requests {
				ids = append(ids, r.Vector.Id)
			}
			wantErr := genAlreadyExistsJoinedErr(ids, req, name, ip)

			return test{
				name: "Decision Table Testingcase 6.2: Fail to MultiInsert with all existed ID & vector when SkipStrictExistCheck is false",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				beforeFunc: func(t *testing.T, ctx context.Context, s *server) {
					t.Helper()
					for _, r := range req.Requests {
						ir := &payload.Insert_Request{
							Vector: r.Vector,
							Config: &payload.Insert_Config{
								SkipStrictExistCheck: false,
							},
						}
						if _, err := s.Insert(ctx, ir); err != nil {
							t.Fatal(err)
						}
					}
					if _, err := s.CreateIndex(ctx, &payload.Control_CreateIndexRequest{
						PoolSize: uint32(len(req.Requests)),
					}); err != nil {
						t.Fatal(err)
					}
				},
				want: want{
					err: wantErr,
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}

			return test{
				name: "Decision Table Testing case 6.3: Fail to MultiInsert with 2 existed ID & vector when SkipStrictExistCheck is true",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				beforeFunc: func(t *testing.T, ctx context.Context, s *server) {
					t.Helper()
					for i := range 2 {
						ir := &payload.Insert_Request{
							Vector: req.Requests[i].Vector,
							Config: &payload.Insert_Config{
								SkipStrictExistCheck: true,
							},
						}
						if _, err := s.Insert(ctx, ir); err != nil {
							t.Fatal(err)
						}
					}

					if _, err := s.CreateIndex(ctx, &payload.Control_CreateIndexRequest{
						PoolSize: 2,
					}); err != nil {
						t.Fatal(err)
					}
				},
				want: want{
					err: genAlreadyExistsJoinedErr([]string{req.Requests[0].Vector.Id, req.Requests[1].Vector.Id}, req, name, ip),
				},
			}
		}(),
		func() test {
			insertNum := 100
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, nil)
			if err != nil {
				t.Error(err)
			}

			ids := make([]string, 0, len(req.Requests))
			for _, r := range req.Requests {
				ids = append(ids, r.Vector.Id)
			}
			wantErr := genAlreadyExistsJoinedErr(ids, req, name, ip)

			return test{
				name: "Decision Table Testing case 6.4: Fail to MultiInsert with all existed ID & vector when SkipStrictExistCheck is true",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				beforeFunc: func(t *testing.T, ctx context.Context, s *server) {
					t.Helper()
					for _, r := range req.Requests {
						ir := &payload.Insert_Request{
							Vector: r.Vector,
							Config: &payload.Insert_Config{
								SkipStrictExistCheck: true,
							},
						}
						if _, err := s.Insert(ctx, ir); err != nil {
							t.Fatal(err)
						}
					}
					if _, err := s.CreateIndex(ctx, &payload.Control_CreateIndexRequest{
						PoolSize: uint32(len(req.Requests)),
					}); err != nil {
						t.Fatal(err)
					}
				},
				want: want{
					err: wantErr,
				},
			}
		}(),
		func() test {
			insertNum := 10
			req, err := request.GenMultiInsertReq(request.Float, vector.Gaussian, insertNum, f32VecDim, &payload.Insert_Config{
				SkipStrictExistCheck: true,
			})
			if err != nil {
				t.Error(err)
			}

			return test{
				name: "Decision Table Testing case 6.5: Success to MultiInsert with existed ID when req SkipStrictExistCheck is true",
				args: args{
					reqs: req,
				},
				fields: fields{
					name:    name,
					ip:      ip,
					svcCfg:  defaultF32SvcCfg,
					svcOpts: defaultSvcOpts,
				},
				beforeFunc: func(t *testing.T, ctx context.Context, s *server) {
					t.Helper()
					for i := range 2 {
						ir := &payload.Insert_Request{
							Vector: req.Requests[i].Vector,
						}
						if _, err := s.Insert(ctx, ir); err != nil {
							t.Fatal(err)
						}
					}
					if _, err := s.CreateIndex(ctx, &payload.Control_CreateIndexRequest{
						PoolSize: 2,
					}); err != nil {
						t.Fatal(err)
					}
				},
				want: want{
					wantRes: request.GenObjectLocations(insertNum, name, ip),
				},
			}
		}(),
	}

	for _, tc := range tests {
		test := tc
		t.Run(test.name, func(tt *testing.T) {
			tt.Parallel()

			ctx := tt.Context()

			if test.afterFunc != nil {
				defer test.afterFunc(test.args)
			}
			checkFunc := test.checkFunc
			if test.checkFunc == nil {
				checkFunc = defaultCheckFunc
			}

			eg, _ := errgroup.New(ctx)
			ngt, err := service.New(test.fields.svcCfg, append(test.fields.svcOpts, service.WithErrGroup(eg))...)
			if err != nil {
				tt.Errorf("failed to init ngt service, error = %v", err)
			}

			s := &server{
				name:              test.fields.name,
				ip:                test.fields.ip,
				ngt:               ngt,
				eg:                eg,
				streamConcurrency: test.fields.streamConcurrency,
			}

			if test.beforeFunc != nil {
				test.beforeFunc(tt, ctx, s)
			}

			gotRes, err := s.MultiInsert(ctx, test.args.reqs)
			if err := checkFunc(test.want, gotRes, err); err != nil {
				tt.Errorf(
					"error = %v, dim = %d, len(reqs) = %d, len(reqs[0]) = %d",
					err,
					test.fields.svcCfg.Dimension,
					len(test.args.reqs.GetRequests()),
					len(test.args.reqs.GetRequests()[0].GetVector().GetVector()),
				)
			}
		})
	}
}

func Test_server_MultiInsert_MixedSkipStrictExistCheck(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	cfg := &config.NGT{
		Dimension:          4,
		DistanceType:       ngt.L2.String(),
		ObjectType:         ngt.Float.String(),
		CreationEdgeSize:   20,
		SearchEdgeSize:     10,
		EnableInMemoryMode: true,
		KVSDB:              &config.KVSDB{Concurrency: 1},
		VQueue: &config.VQueue{
			InsertBufferPoolSize: 100,
			DeleteBufferPoolSize: 100,
		},
	}
	eg, _ := errgroup.New(ctx)
	svc, err := service.New(cfg.Bind(), service.WithErrGroup(eg))
	if err != nil {
		t.Fatalf("service.New() error = %v", err)
	}
	t.Cleanup(func() {
		if cerr := svc.Close(context.WithoutCancel(ctx)); cerr != nil {
			t.Errorf("svc.Close() error = %v", cerr)
		}
	})
	s, err := New(WithErrGroup(eg), WithNGT(svc))
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	t.Run("mixed batch shares timestamp when unset and last entry wins on duplicate uuid", func(t *testing.T) {
		locs, merr := s.MultiInsert(ctx, &payload.Insert_MultiRequest{
			Requests: []*payload.Insert_Request{
				{
					Vector: &payload.Object_Vector{Id: "u-strict", Vector: []float32{1, 0, 0, 0}},
					Config: &payload.Insert_Config{SkipStrictExistCheck: false},
				},
				{
					Vector: &payload.Object_Vector{Id: "u-dup", Vector: []float32{2, 0, 0, 0}},
					Config: &payload.Insert_Config{SkipStrictExistCheck: false},
				},
				{
					Vector: &payload.Object_Vector{Id: "u-skip", Vector: []float32{3, 0, 0, 0}},
					Config: &payload.Insert_Config{SkipStrictExistCheck: true},
				},
				{
					Vector: &payload.Object_Vector{Id: "u-dup", Vector: []float32{4, 0, 0, 0}},
					Config: &payload.Insert_Config{SkipStrictExistCheck: true},
				},
			},
		})
		if merr != nil {
			t.Fatalf("MultiInsert() error = %v", merr)
		}
		if len(locs.GetLocations()) != 4 {
			t.Fatalf("locations = %d, want 4", len(locs.GetLocations()))
		}
		tsStrict, err1 := svc.GetTimestamp("u-strict")
		tsSkip, err2 := svc.GetTimestamp("u-skip")
		if err1 != nil || err2 != nil || tsStrict == 0 || tsStrict != tsSkip {
			t.Fatalf("timestamps = (%d/%v, %d/%v), want non-zero equal timestamp", tsStrict, err1, tsSkip, err2)
		}
		dupVec, _, derr := svc.GetObject("u-dup")
		if derr != nil || len(dupVec) != 4 || dupVec[0] != 4 {
			t.Fatalf("u-dup vector = (%v, %v), want [4 0 0 0]", dupVec, derr)
		}
	})

	t.Run("mixed batch skips skipMap when strictInsert fails", func(t *testing.T) {
		_, merr := s.MultiInsert(ctx, &payload.Insert_MultiRequest{
			Requests: []*payload.Insert_Request{
				{
					// u-strict already exists from subtest above, so strictInsert must fail.
					Vector: &payload.Object_Vector{Id: "u-strict", Vector: []float32{5, 0, 0, 0}},
					Config: &payload.Insert_Config{SkipStrictExistCheck: false},
				},
				{
					Vector: &payload.Object_Vector{Id: "u-skip-not-inserted", Vector: []float32{6, 0, 0, 0}},
					Config: &payload.Insert_Config{SkipStrictExistCheck: true},
				},
			},
		})
		if merr == nil {
			t.Fatal("expected error for existing strict UUID")
		}
		if _, _, oerr := svc.GetObject("u-skip-not-inserted"); !errors.Is(oerr, errors.ErrObjectIDNotFound("u-skip-not-inserted")) {
			t.Fatalf("GetObject(u-skip-not-inserted) = %v, want ErrObjectIDNotFound when strict half failed", oerr)
		}
	})
}

// NOT IMPLEMENTED BELOW
