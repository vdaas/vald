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

package json

import (
	"bytes"
	"testing"
)

func FuzzUnmarshalAndEncode(f *testing.F) {
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"id":"vec-1","vector":[0.1,0.2,-0.3],"meta":{"ok":true}}`))
	f.Add([]byte(`[1,2,3,"a",null]`))
	f.Add([]byte(`"`))
	f.Add([]byte(`{invalid`))

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 64*1024 {
			return
		}
		var v any
		if err := Unmarshal(data, &v); err == nil {
			encoded, merr := Marshal(v)
			if merr != nil {
				t.Fatalf("Marshal failed on decoded JSON: %v", merr)
			}
			var decoded any
			if dErr := Decode(bytes.NewReader(encoded), &decoded); dErr != nil {
				t.Fatalf("Decode failed on re-marshaled JSON: %v", dErr)
			}
		}
	})
}
