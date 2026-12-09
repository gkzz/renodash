// Package osv collects OSV observations for declared Go module versions.
package osv

import (
	"context"
	"net/http"
	"time"

	"github.com/gkzz/renodash/internal/updatetarget"
	"golang.org/x/mod/module"
)

type Assessment string

const (
	Affected                Assessment = "Affected"
	NoMatchInCheckedSources Assessment = "NoMatchInCheckedSources"
	Unknown                 Assessment = "Unknown"
)

type Result struct {
	Source           string   `json:"source"`
	Repository       string   `json:"repository"`
	PullRequest      int      `json:"pull_request"`
	BaseSHA          string   `json:"base_sha"`
	HeadSHA          string   `json:"head_sha"`
	Coverage         string   `json:"coverage"`
	CollectionStatus string   `json:"collection_status"`
	Targets          []Target `json:"targets"`
}

type Target struct {
	updatetarget.Target
	Current  Observation `json:"current"`
	Proposed Observation `json:"proposed"`
}

type Observation struct {
	Version    string     `json:"version"`
	Assessment Assessment `json:"assessment"`
	CheckedAt  *time.Time `json:"checked_at,omitempty"`
	Complete   bool       `json:"complete"`
	Limitation string     `json:"limitation,omitempty"`
	Advisories []Advisory `json:"advisories"`
}

type Advisory struct {
	ID       string     `json:"id"`
	URL      string     `json:"url"`
	Aliases  []string   `json:"aliases,omitempty"`
	Modified *time.Time `json:"modified,omitempty"`
}

const endpoint = "https://api.osv.dev/v1/query"

var publicClient = client{
	endpoint: endpoint,
	http: &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	},
	timeout: 25 * time.Second,
}

// Collect explicitly sends eligible Go module names and versions to OSV.
// Callers decide whether the supplied identities may be disclosed.
// Callers should set a context deadline for the entire collection.
func Collect(ctx context.Context, input updatetarget.Result) Result {
	return collect(ctx, input, publicClient, time.Now)
}

func collect(ctx context.Context, input updatetarget.Result, source client, now func() time.Time) Result {
	out := Result{
		Source: "OSV", Repository: input.Repository, PullRequest: input.PullRequest,
		BaseSHA: input.BaseSHA, HeadSHA: input.HeadSHA,
		Coverage: "declared_go_module_versions", CollectionStatus: "complete",
		Targets: make([]Target, 0, len(input.Targets)),
	}
	cache := make(map[query]Observation)
	observe := func(target updatetarget.Target, version string) Observation {
		value := Observation{Version: version, Assessment: Unknown, Advisories: []Advisory{}}
		switch {
		case target.Resolution != updatetarget.Resolved:
			value.Limitation = "unresolved_target"
		case target.Ecosystem != "Go":
			value.Limitation = "unsupported_ecosystem"
		case module.CanonicalVersion(version) != version || module.Check(target.Package, version) != nil:
			value.Limitation = "invalid_module_version"
		default:
			key := query{Package: packageIdentity{Name: target.Package, Ecosystem: target.Ecosystem}, Version: version}
			if previous, ok := cache[key]; ok {
				return previous
			}
			if ctx.Err() != nil {
				value.Limitation = requestFailure(ctx, "request_failed")
				return value
			}
			value.Advisories, value.Limitation = source.lookup(ctx, key)
			checked := now().UTC()
			value.CheckedAt = &checked
			value.Complete = value.Limitation == ""
			switch {
			case len(value.Advisories) != 0:
				value.Assessment = Affected
			case value.Complete:
				value.Assessment = NoMatchInCheckedSources
			}
			cache[key] = value
		}
		return value
	}

	var incomplete, evidence bool
	for _, target := range input.Targets {
		current := observe(target, target.CurrentVersion)
		proposed := observe(target, target.ProposedVersion)
		out.Targets = append(out.Targets, Target{Target: target, Current: current, Proposed: proposed})
		incomplete = incomplete || !current.Complete || !proposed.Complete
		evidence = evidence || current.Assessment != Unknown || proposed.Assessment != Unknown
	}
	if incomplete {
		out.CollectionStatus = "failed"
		if evidence {
			out.CollectionStatus = "partial"
		}
	}
	return out
}
