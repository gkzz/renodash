package osv

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gkzz/renodash/internal/updatetarget"
)

func TestEmptyCollection(t *testing.T) {
	got := Collect(context.Background(), updatetarget.Result{Repository: "owner/repo"})
	if got.Repository != "owner/repo" || got.CollectionStatus != "complete" || got.Targets == nil || len(got.Targets) != 0 {
		t.Fatalf("unexpected empty collection: %+v", got)
	}
}

func TestCollectPreservesProvenanceAndPartialResults(t *testing.T) {
	const name = "example.org/Module/v2"
	const current = "v2.1.0-rc.1"
	const proposed = "v2.1.0-0.20260101000000-0123456789ab"
	resolved := updatetarget.Target{
		Ecosystem: "Go", Package: name, CurrentVersion: current, ProposedVersion: proposed,
		SourceFile: "go.mod", Resolution: updatetarget.Resolved,
	}
	input := updatetarget.Result{
		Repository: "owner/private", PullRequest: 123, BaseSHA: "base", HeadSHA: "head",
		Targets: []updatetarget.Target{
			resolved,
			{Ecosystem: "Go", Package: name, CurrentVersion: current, ProposedVersion: proposed, SourceFile: "nested/go.mod", Resolution: updatetarget.Resolved},
			{SourceFile: "missing/go.mod", Resolution: updatetarget.Unresolved, Limitation: "head_missing_manifest"},
			{Ecosystem: "npm", Resolution: updatetarget.Resolved},
			{Ecosystem: "Go", Package: name, CurrentVersion: "v1.2.0", ProposedVersion: "latest", Resolution: updatetarget.Resolved},
		},
	}
	clock := time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("test", 3600))
	calls := 0
	source := testClient(func(r *http.Request) (*http.Response, error) {
		calls++
		var fields map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&fields); err != nil {
			t.Fatal(err)
		}
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || len(fields) != 2 {
			t.Fatalf("unexpected request: %s %v", r.Method, fields)
		}
		var pkg packageIdentity
		var version string
		if json.Unmarshal(fields["package"], &pkg) != nil || json.Unmarshal(fields["version"], &version) != nil ||
			pkg != (packageIdentity{Name: name, Ecosystem: "Go"}) {
			t.Fatalf("unexpected query: %v", fields)
		}
		switch version {
		case current:
			return response(200, advisoryPage(name)), nil
		case proposed:
			return response(503, `{"error":"unavailable"}`), nil
		default:
			t.Fatalf("unexpected version %q", version)
			return nil, nil
		}
	})
	got := collect(context.Background(), input, source, func() time.Time { return clock })
	if calls != 2 || got.CollectionStatus != "partial" || len(got.Targets) != len(input.Targets) ||
		got.Repository != input.Repository || got.PullRequest != input.PullRequest ||
		got.BaseSHA != input.BaseSHA || got.HeadSHA != input.HeadSHA {
		t.Fatalf("unexpected collection (%d calls): %+v", calls, got)
	}
	for i, target := range got.Targets {
		if target.Target != input.Targets[i] {
			t.Fatalf("target %d provenance changed: %+v", i, target)
		}
	}
	for _, target := range got.Targets[:2] {
		if target.Current.Assessment != Affected || !target.Current.Complete || target.Current.Version != current ||
			target.Current.CheckedAt == nil || *target.Current.CheckedAt != clock.UTC() ||
			target.Proposed.Assessment != Unknown || target.Proposed.Complete || target.Proposed.Limitation != "http_status" ||
			target.Proposed.Version != proposed {
			t.Fatalf("unexpected observations: %+v", target)
		}
		a := target.Current.Advisories
		if len(a) != 1 || a[0].ID != "GO-TEST" || a[0].URL != "https://osv.dev/vulnerability/GO-TEST" ||
			len(a[0].Aliases) != 1 || a[0].Aliases[0] != "CVE-TEST" || a[0].Modified == nil {
			t.Fatalf("unexpected advisory metadata: %+v", a)
		}
	}
	want := []string{"unresolved_target", "unsupported_ecosystem", "invalid_module_version"}
	for i, target := range got.Targets[2:] {
		if target.Current.Assessment != Unknown || target.Proposed.Assessment != Unknown ||
			target.Current.Limitation != want[i] || target.Proposed.Limitation != want[i] || target.Current.CheckedAt != nil {
			t.Fatalf("unexpected skipped target: %+v", target)
		}
	}
	if _, err := json.Marshal(got); err != nil {
		t.Fatal(err)
	}
}

func TestCollectAssessmentPairs(t *testing.T) {
	for _, tt := range []struct {
		name                      string
		current, proposed         int
		wantCurrent, wantProposed Assessment
		status                    string
	}{
		{"proposed affected", 200, 201, NoMatchInCheckedSources, Affected, "complete"},
		{"both affected", 201, 201, Affected, Affected, "complete"},
		{"current fails", 500, 200, Unknown, NoMatchInCheckedSources, "partial"},
		{"both fail", 500, 500, Unknown, Unknown, "failed"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			const name = "example.org/module"
			source := testClient(func(r *http.Request) (*http.Response, error) {
				var request pageRequest
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Fatal(err)
				}
				code := tt.current
				switch request.Version {
				case "v1.2.0":
				case "v2.0.0+incompatible":
					code = tt.proposed
				default:
					t.Fatalf("unexpected version %q", request.Version)
				}
				if code == 201 {
					return response(200, advisoryPage(name)), nil
				}
				return response(code, "{}"), nil
			})
			got := collect(context.Background(), updatetarget.Result{Targets: []updatetarget.Target{{
				Ecosystem: "Go", Package: name, Resolution: updatetarget.Resolved,
				CurrentVersion: "v1.2.0", ProposedVersion: "v2.0.0+incompatible",
			}}}, source, time.Now)
			if got.CollectionStatus != tt.status || got.Targets[0].Current.Assessment != tt.wantCurrent ||
				got.Targets[0].Proposed.Assessment != tt.wantProposed {
				t.Fatalf("unexpected collection: %+v", got)
			}
		})
	}
}

func TestCollectRetainsMatchWhenPaginationFails(t *testing.T) {
	first := strings.TrimSuffix(advisoryPage(testQuery.Package.Name), "}") + `,"next_page_token":"next"}`
	source := testClient(func(r *http.Request) (*http.Response, error) {
		var req pageRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		if req.Token == "next" {
			return response(503, ""), nil
		}
		if req.Version == testQuery.Version {
			return response(200, first), nil
		}
		return response(200, `{"next_page_token":"next"}`), nil
	})
	got := collect(context.Background(), updatetarget.Result{Targets: []updatetarget.Target{{
		Ecosystem: "Go", Package: testQuery.Package.Name, Resolution: updatetarget.Resolved,
		CurrentVersion: testQuery.Version, ProposedVersion: "v1.3.0",
	}}}, source, time.Now)
	current, proposed := got.Targets[0].Current, got.Targets[0].Proposed
	if got.CollectionStatus != "partial" || current.Complete || proposed.Complete ||
		current.Limitation != "http_status" || proposed.Limitation != "http_status" ||
		current.Assessment != Affected || len(current.Advisories) != 1 || proposed.Assessment != Unknown {
		t.Fatalf("unexpected collection: %+v", got)
	}
}

func TestCollectPreservesCompletedObservationsAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	const name = "example.org/module"
	first := updatetarget.Target{
		Ecosystem: "Go", Package: name, Resolution: updatetarget.Resolved,
		CurrentVersion: "v1.0.0", ProposedVersion: "v1.1.0",
	}
	second := first
	second.SourceFile = "nested/go.mod"
	second.ProposedVersion = "v1.2.0"

	calls := 0
	source := testClient(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return response(http.StatusOK, advisoryPage(name)), nil
		}
		cancel()
		return nil, r.Context().Err()
	})
	got := collect(ctx, updatetarget.Result{Targets: []updatetarget.Target{first, second}}, source, time.Now)
	if calls != 2 || got.CollectionStatus != "partial" || len(got.Targets) != 2 {
		t.Fatalf("unexpected collection (%d calls): %+v", calls, got)
	}
	for _, target := range got.Targets {
		if current := target.Current; current.Assessment != Affected || !current.Complete || len(current.Advisories) != 1 {
			t.Fatalf("completed observation lost: %+v", current)
		}
		if proposed := target.Proposed; proposed.Assessment != Unknown || proposed.Complete || proposed.Limitation != "canceled" {
			t.Fatalf("unexpected canceled observation: %+v", proposed)
		}
	}
	if got.Targets[0].Proposed.CheckedAt == nil || got.Targets[1].Proposed.CheckedAt != nil {
		t.Fatalf("observation timestamps should distinguish attempted and skipped lookups: %+v", got.Targets)
	}
}
