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
	"regexp"
	"testing"

	"github.com/grafana/grafana-foundation-sdk/go/dashboard"
	"github.com/vdaas/vald/internal/encoding/json"
)

func TestBackoffPanelsSplitRPCAndNonRPCNames(t *testing.T) {
	t.Parallel()

	model, err := func() (dashboard.Dashboard, error) {
		builder := dashboard.NewDashboardBuilder("test")
		addBackoffPanel(builder)
		addBackoffPerRPCPanel(builder)
		addBackoffNonRPCPanel(builder)
		return builder.Build()
	}()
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

	// backoff_name values as internal/backoff records them: RPC backoffs carry the gRPC method,
	// the others the caller function trimmed by internal/info, a bare target address or the fallback.
	names := []struct {
		name string
		rpc  bool
	}{
		{name: "vald.v1.Search/Search/10.0.0.1:8081", rpc: true},
		{name: "discoverer.v1.Discoverer/Nodes", rpc: true},
		{name: "backoff.resolveBackoffName", rpc: false},
		{name: "10.0.0.1:8081", rpc: false},
		{name: "unknown backoff", rpc: false},
	}
	matcher := regexp.MustCompile(`backoff_name(=~|!~)"([^"]*)"`)

	tests := []struct {
		title string
		rpc   bool
	}{
		{title: "Backoff Retry Count (Vald LB Gateway)", rpc: true},
		{title: "Backoff Retry Count / Agent Completed RPCs (Vald LB Gateway)", rpc: true},
		{title: "Backoff Retry Count (Non-RPC) (Vald LB Gateway)", rpc: false},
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
					tt.Fatalf("panel %q expected 1 target, got %+v", p.Title, p.Targets)
				}
				m := matcher.FindStringSubmatch(p.Targets[0].Expr)
				if m == nil {
					tt.Fatalf("panel %q has no backoff_name matcher in %s", p.Title, p.Targets[0].Expr)
				}
				// Prometheus anchors label regexps at both ends.
				re := regexp.MustCompile("^(?s:" + m[2] + ")$")
				for _, n := range names {
					selected := re.MatchString(n.name) == (m[1] == "=~")
					if want := n.rpc == test.rpc; selected != want {
						tt.Errorf("panel %q: backoff_name%s%q selects %q = %v, want %v", p.Title, m[1], m[2], n.name, selected, want)
					}
				}
			}
			if !found {
				tt.Errorf("panel %q is not found", test.title)
			}
		})
	}
}
