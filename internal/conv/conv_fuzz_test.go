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

package conv

import (
	"bytes"
	"testing"
)

func FuzzConv(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte("hello vald"))
	f.Add([]byte("\xe6\x97\xa5\xe6\x9c\xac\xe8\xaa\x9e\xe3\x83\x86\xe3\x82\xb9\xe3\x83\x88"))
	f.Add([]byte{0xff, 0xfe, 0x00, 0x80})

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 64*1024 {
			return
		}
		s := Btoa(data)
		b := Atob(s)
		if !bytes.Equal(b, data) && (len(b) != 0 || len(data) != 0) {
			t.Fatalf("Btoa/Atob mismatch: got %x, want %x", b, data)
		}
		_, _ = Utf8ToSjis(s)
		_, _ = Utf8ToEucjp(s)
	})
}
