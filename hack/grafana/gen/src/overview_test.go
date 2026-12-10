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
	"github.com/vdaas/vald/internal/strings"
)

func TestBackoffPanelQueries(t *testing.T) {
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

	// backoff_name values as internal/backoff records them: RPC backoffs carry the gRPC method, with or
	// without the target address, the others the caller function trimmed by internal/info, a bare target
	// address or the fallback. An empty name (Prometheus matches a missing label as empty) and malformed
	// names belong to neither, as the RPC panels would show them without an rpc label.
	names := []struct {
		name   string
		rpc    string // the "<service>/<method>" of an RPC backoff; empty for the others
		nonRPC bool   // whether the backoff is not tied to an RPC
	}{
		{name: "vald.v1.Search/Search/10.0.0.1:8081", rpc: "vald.v1.Search/Search"},
		{name: "vald.v1.Insert/Insert", rpc: "vald.v1.Insert/Insert"},
		{name: "discoverer.v1.Discoverer/Nodes", rpc: "discoverer.v1.Discoverer/Nodes"},
		{name: "backoff.resolveBackoffName", nonRPC: true},
		{name: "10.0.0.1:8081", nonRPC: true},
		{name: "unknown backoff", nonRPC: true},
		{name: ""},
		{name: "vald.v1.Search/"},
		{name: "vald.v1.Search//10.0.0.1:8081"},
		{name: "/vald.v1.Search/Search"},
	}
	matcher := regexp.MustCompile(`backoff_name(=~|!~)"([^"]*)"`)
	rpcLabel := regexp.MustCompile(`"rpc", "\$1", "backoff_name", "([^"]*)"`)
	// Prometheus anchors label regexps at both ends.
	anchored := func(re string) *regexp.Regexp {
		return regexp.MustCompile("^(?s:" + re + ")$")
	}

	tests := []struct {
		title    string
		rpc      bool
		counters []string
	}{
		{title: "Backoff Retry Count (Vald LB Gateway)", rpc: true, counters: []string{backoffRetryCount}},
		{title: "Backoff Retry Count / Agent Completed RPCs (Vald LB Gateway)", rpc: true, counters: []string{backoffRetryCount, serverCompletedRPCs}},
		{title: "Backoff Retry Count (Non-RPC) (Vald LB Gateway)", rpc: false, counters: []string{backoffRetryCount}},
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
				expr := p.Targets[0].Expr

				// Each series restarts from zero when its pod restarts, so increase has to see it before it is summed.
				for _, c := range test.counters {
					if n := strings.Count(expr, c+"{"); n == 0 || n != strings.Count(expr, "increase("+c+"{") {
						tt.Errorf("panel %q does not apply increase to each %s series before summing: %s", p.Title, c, expr)
					}
				}

				m := matcher.FindStringSubmatch(expr)
				if m == nil {
					tt.Fatalf("panel %q has no backoff_name matcher in %s", p.Title, expr)
				}
				re := anchored(m[2])
				for _, n := range names {
					selected := re.MatchString(n.name) == (m[1] == "=~")
					want := n.nonRPC
					if test.rpc {
						want = n.rpc != ""
					}
					if selected != want {
						tt.Errorf("panel %q: backoff_name%s%q selects %q = %v, want %v", p.Title, m[1], m[2], n.name, selected, want)
					}
				}
				if !test.rpc {
					continue
				}

				l := rpcLabel.FindStringSubmatch(expr)
				if l == nil {
					tt.Fatalf("panel %q does not set the rpc label from backoff_name in %s", p.Title, expr)
				}
				rpcRe := anchored(l[1])
				for _, n := range names {
					if n.rpc == "" {
						continue
					}
					var rpc string
					if sm := rpcRe.FindStringSubmatch(n.name); sm != nil {
						rpc = sm[1]
					}
					if rpc != n.rpc {
						tt.Errorf("panel %q: rpc label of %q = %q, want %q", p.Title, n.name, rpc, n.rpc)
					}
				}
			}
			if !found {
				tt.Errorf("panel %q is not found", test.title)
			}
		})
	}
}
