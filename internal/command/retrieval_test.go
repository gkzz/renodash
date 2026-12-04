package command

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	dashpkg "github.com/gkzz/renodash/internal/dashboard"
	"github.com/gkzz/renodash/internal/github"
)

func TestPRRetryRecoveryAndDeduplication(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := map[int]int{}
		var previousAttempt context.Context
		client := fakeGitHubClient{prFn: func(ctx context.Context, _ string, n int) ([]byte, error) {
			deadline, ok := ctx.Deadline()
			if !ok || time.Until(deadline) != 30*time.Second || ctx.Err() != nil {
				t.Fatalf("PR %d attempt %d: deadline=%v remaining=%s err=%v", n, calls[n]+1, deadline, time.Until(deadline), ctx.Err())
			}
			if n == 33 {
				if previousAttempt != nil && (ctx == previousAttempt || previousAttempt.Err() != context.Canceled) {
					t.Fatalf("retry did not replace a canceled context: previous error=%v", previousAttempt.Err())
				}
				previousAttempt = ctx
			}
			calls[n]++
			if n == 33 && calls[n] == 1 {
				time.Sleep(time.Second)
				return nil, context.DeadlineExceeded
			}
			return []byte(fmt.Sprintf(`{"number":%d,"url":"https://github.com/owner/repo/pull/%d","state":"OPEN","headRefOid":"a","updatedAt":"time"}`, n, n)), nil
		}}
		policy := retryPolicy{now: func() time.Time { return time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC) }, RetryPolicy: github.RetryPolicy{Delay: func(int) time.Duration { return 0 }, Wait: func(context.Context, time.Duration) error { return nil }}}
		prs, retrieval, err := collectPullRequests(context.Background(), client.FetchPR, "owner/repo", []dashpkg.Item{{PRLink: "../pull/32"}, {PRLink: "../pull/33"}, {PRLink: "pull/033"}}, true, policy)
		if err != nil || len(prs) != 2 || prs[0].FetchedAt != "2026-11-04T00:00:00Z" || prs[0].Number != 32 || prs[1].Number != 33 || calls[32] != 1 || calls[33] != 2 || retrieval.Status != "complete" || len(retrieval.Errors) != 0 {
			t.Fatalf("prs=%+v retrieval=%+v calls=%v err=%v", prs, retrieval, calls, err)
		}
	})
}
func TestPartialCollectionFailures(t *testing.T) {
	for _, tc := range []struct{ name, body, code string }{
		{"fetch", "", "fetch_failed"}, {"decode", "{", "decode_error"}, {"type", `{"number":"bad"}`, "decode_error"}, {"metadata", "{}", "invalid_metadata"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := fakeGitHubClient{prFn: func(context.Context, string, int) ([]byte, error) {
				calls++
				if tc.name == "fetch" {
					return nil, errors.New("secret")
				}
				return []byte(tc.body), nil
			}}
			items := []dashpkg.Item{{PRLink: "../pull/33"}, {PRLink: "pull/033"}, {PRLink: "https://other.invalid/pull/1"}, {PRLink: "https://other.invalid/pull/1"}}
			prs, r, err := collectPullRequests(context.Background(), client.FetchPR, "owner/repo", items, true, defaultRetryPolicy(time.Now))
			if err != nil || len(prs) != 0 || prs == nil || calls != 1 || r.Status != "partial" || len(r.Errors) != 2 || r.Errors[0].Code != tc.code || r.Errors[0].Attempts != 1 || r.Errors[1].Code != "invalid_link" || r.Errors[1].Attempts != 0 || r.Errors[1].Number != 0 {
				t.Fatalf("prs=%v r=%+v calls=%d err=%v", prs, r, calls, err)
			}
			data, _ := json.Marshal(r)
			if strings.Contains(string(data), "secret") {
				t.Fatal(string(data))
			}
		})
	}
}
func TestPartialRateLimitStopsCollection(t *testing.T) {
	for _, tc := range []struct {
		name     string
		wait     time.Duration
		retry    bool
		attempts int
	}{
		{"wait exceeds budget", 10 * time.Minute, true, 1},
		{"retry limit", time.Second, true, 3},
		{"unknown wait", 0, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			calls := map[int]int{}
			client := fakeGitHubClient{prFn: func(_ context.Context, _ string, n int) ([]byte, error) {
				calls[n]++
				if n == 2 {
					return nil, &github.RequestError{Code: "rate_limit", Retryable: tc.retry, Wait: tc.wait}
				}
				return []byte(fmt.Sprintf(`{"number":%d,"url":"https://github.com/owner/repo/pull/%d","state":"OPEN","headRefOid":"a","updatedAt":"time"}`, n, n)), nil
			}}
			policy := retryPolicy{now: time.Now, RetryPolicy: github.RetryPolicy{Delay: func(int) time.Duration { return 0 }, Wait: func(context.Context, time.Duration) error { return nil }}}
			prs, r, err := collectPullRequests(ctx, client.FetchPR, "owner/repo", []dashpkg.Item{{PRLink: "pull/1"}, {PRLink: "pull/2"}, {PRLink: "pull/3"}, {PRLink: "pull/03"}, {PRLink: "pull/4"}}, true, policy)
			if err != nil || len(prs) != 1 || calls[2] != tc.attempts || calls[3] != 0 || calls[4] != 0 || r.Status != "partial" || len(r.Errors) != 3 {
				t.Fatalf("prs=%v retrieval=%+v calls=%v err=%v", prs, r, calls, err)
			}
			for i, e := range r.Errors {
				wantAttempts := 0
				if i == 0 {
					wantAttempts = tc.attempts
				}
				if e.Number != i+2 || e.Code != "rate_limit" || e.Attempts != wantAttempts || e.Retryable != tc.retry {
					t.Fatalf("error=%+v", e)
				}
			}
		})
	}
}
