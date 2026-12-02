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

package config

import (
	"testing"

	"github.com/vdaas/vald/internal/strings"
	"sigs.k8s.io/yaml"
)

func hasUnsafeConfigRef(cfg *GlobalConfig) bool {
	fields := []string{cfg.Version, cfg.TZ}
	if cfg.Logging != nil {
		fields = append(fields, cfg.Logging.Logger, cfg.Logging.Level, cfg.Logging.Format)
	}
	for _, v := range fields {
		// Prevent fuzzer inputs from opening host files/FIFOs (e.g. file:///dev/stdin) or expanding env vars via Bind(), including _NAME_ refs.
		if strings.Contains(v, "://") || strings.Contains(v, "$") || checkPrefixAndSuffix(v, envSymbol, envSymbol) {
			return true
		}
	}
	return false
}

func TestHasUnsafeConfigRef(t *testing.T) {
	t.Parallel()
	tests := []struct {
		cfg  *GlobalConfig
		name string
		want bool
	}{
		{
			name: "rejects file scheme in Version",
			cfg:  &GlobalConfig{Version: "file:///dev/stdin"},
			want: true,
		},
		{
			name: "rejects dollar env var in TZ",
			cfg:  &GlobalConfig{TZ: "$VAR"},
			want: true,
		},
		{
			name: "rejects braced dollar env var in TZ",
			cfg:  &GlobalConfig{TZ: "${VAR}"},
			want: true,
		},
		{
			name: "rejects underscore env ref in Version",
			cfg:  &GlobalConfig{Version: "_NAME_"},
			want: true,
		},
		{
			name: "rejects underscore env ref in Logging.Level",
			cfg:  &GlobalConfig{Logging: &Logging{Level: "_LOG_LEVEL_"}},
			want: true,
		},
		{
			name: "rejects single underscore matching prefix and suffix",
			cfg:  &GlobalConfig{Version: "_"},
			want: true,
		},
		{
			name: "allows safe config values",
			cfg: &GlobalConfig{
				Version: "v1.8.1",
				TZ:      "America/New_York",
				Logging: &Logging{Logger: "zap", Level: "debug", Format: "ltsv"},
			},
			want: false,
		},
		{
			name: "allows internal underscore in Version",
			cfg:  &GlobalConfig{Version: "my_version"},
			want: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := hasUnsafeConfigRef(tc.cfg); got != tc.want {
				t.Errorf("hasUnsafeConfigRef(%+v) = %v, want %v", tc.cfg, got, tc.want)
			}
		})
	}
}

func FuzzYAMLConfigUnmarshal(f *testing.F) {
	f.Add([]byte("version: v1.8.1\ntime_zone: UTC\nlogging:\n  level: info\n  format: raw\n"))
	f.Add([]byte("version: _VALD_VERSION_\n"))
	f.Add([]byte("{}"))
	f.Add([]byte(":::\n\t["))

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 64*1024 {
			return
		}
		var cfg GlobalConfig
		if err := yaml.Unmarshal(data, &cfg); err == nil && !hasUnsafeConfigRef(&cfg) {
			_ = cfg.Bind()
		}
	})
}
