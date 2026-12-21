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

package compress

import (
	"encoding/binary"
	"math"
	"slices"
	"testing"
)

func FuzzDecompressAndRoundTrip(f *testing.F) {
	gobC, err := NewGob()
	if err != nil {
		f.Fatalf("NewGob() failed: %v", err)
	}
	gzipC, err := NewGzip()
	if err != nil {
		f.Fatalf("NewGzip() failed: %v", err)
	}
	zstdC, err := NewZstd()
	if err != nil {
		f.Fatalf("NewZstd() failed: %v", err)
	}
	lz4C, err := NewLZ4()
	if err != nil {
		f.Fatalf("NewLZ4() failed: %v", err)
	}

	compressors := []Compressor{gobC, gzipC, zstdC, lz4C}
	seedVec := []float32{1.0, -2.5, 0.0, 3.14159}
	for _, c := range compressors {
		if b, cerr := c.CompressVector(seedVec); cerr == nil {
			f.Add(b)
		}
	}
	f.Add([]byte{})
	f.Add([]byte{0x1f, 0x8b, 0x08, 0x00})
	f.Add([]byte{0x28, 0xb5, 0x2f, 0xfd})
	f.Add([]byte{0x04, 0x22, 0x4d, 0x18})

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) == 0 || len(data) > 16*1024 {
			return
		}

		n := len(data) / 4
		if n > 0 && n <= 128 {
			vec := make([]float32, n)
			for i := range n {
				bits := binary.LittleEndian.Uint32(data[i*4 : (i+1)*4])
				val := math.Float32frombits(bits)
				if math.IsNaN(float64(val)) {
					val = 0
				}
				vec[i] = val
			}
			for _, c := range compressors {
				compressed, cerr := c.CompressVector(vec)
				if cerr != nil {
					t.Fatalf("CompressVector failed: %v", cerr)
				}
				got, derr := c.DecompressVector(compressed)
				if derr != nil {
					t.Fatalf("DecompressVector failed on valid compressed data: %v", derr)
				}
				if len(got) != len(vec) {
					t.Fatalf("roundtrip len mismatch: got %d, want %d", len(got), len(vec))
				}
				if !slices.Equal(got, vec) {
					t.Fatalf("%T roundtrip values mismatch: got %v, want %v", c, got, vec)
				}
				if len(compressed) > 1 {
					cut := len(compressed) / 2
					_, _ = c.DecompressVector(compressed[:cut])
					// Mutate trailing payload byte rather than frame header so corrupted-stream paths run without creating RLE bombs.
					corrupted := slices.Clone(compressed)
					corrupted[len(corrupted)-1] ^= 0xff
					_, _ = c.DecompressVector(corrupted)
				}
			}
		}
	})
}
