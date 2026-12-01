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

package unit

import "testing"

func FuzzParseBytes(f *testing.F) {
	f.Add("")
	f.Add("0")
	f.Add("64Mi")
	f.Add("100G")
	f.Add("512MB")
	f.Add("-1KB")
	f.Add("99999999999999999999GB")

	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 256 {
			return
		}
		_, _ = ParseBytes(s)
	})
}
