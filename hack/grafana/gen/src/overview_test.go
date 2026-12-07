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

package main

import (
	"testing"

	"github.com/grafana/grafana-foundation-sdk/go/dashboard"
	"github.com/vdaas/vald/internal/encoding/json"
	"github.com/vdaas/vald/internal/strings"
)

func TestAddBackoffPanelsNameFilter(t *testing.T) {
	t.Parallel()

	builder := dashboard.NewDashboardBuilder("test")
	addBackoffPanel(builder)
	addBackoffPerRPCPanel(builder)
	addBackoffNonRPCPanel(builder)
	model, err := builder.Build()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(model)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Panels []struct {
			Title   string `json:"title"`
			Targets []struct {
				Expr string `json:"expr"`
			} `json:"targets"`
		} `json:"panels"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}

	rpcMatcher := `backoff_name=~"` + backoffRPCNameRegexp + `"`
	nonRPCMatcher := `backoff_name=~"` + backoffNonRPCNameRegexp + `"`
	tests := []struct {
		title   string
		want    string
		notWant []string
	}{
		{
			title:   "Backoff Retry Count (Vald LB Gateway)",
			want:    rpcMatcher,
			notWant: []string{nonRPCMatcher, "github.com"},
		},
		{
			title:   "Backoff Retry Count / Agent Completed RPCs (Vald LB Gateway)",
			want:    rpcMatcher,
			notWant: []string{nonRPCMatcher, "github.com"},
		},
		{
			title:   "Backoff Retry Count without RPC (Vald LB Gateway)",
			want:    nonRPCMatcher,
			notWant: []string{rpcMatcher},
		},
	}
	for _, tc := range tests {
		test := tc
		t.Run(test.title, func(tt *testing.T) {
			tt.Parallel()
			found := false
			for _, p := range got.Panels {
				if p.Title != test.title {
					continue
				}
				found = true
				if len(p.Targets) != 1 {
					tt.Fatalf("panel %q expected 1 target, got %d", p.Title, len(p.Targets))
				}
				expr := p.Targets[0].Expr
				if !strings.Contains(expr, test.want) {
					tt.Errorf("panel %q expected %s in %s", p.Title, test.want, expr)
				}
				for _, nw := range test.notWant {
					if strings.Contains(expr, nw) {
						tt.Errorf("panel %q must not contain %s in %s", p.Title, nw, expr)
					}
				}
			}
			if !found {
				tt.Errorf("panel %q is not found", test.title)
			}
		})
	}
}
