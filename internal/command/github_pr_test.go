package command

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	dashpkg "github.com/gkzz/renodash/internal/dashboard"
	"github.com/gkzz/renodash/internal/github"
	"github.com/gkzz/renodash/internal/testutil"
)

type fixtureGraphQLRequest struct {
	Query     string
	Variables struct {
		Owner, Repo, Cursor string
		Number              int
		IncludeRequired     bool
	}
}

func graphPage(head, commit, cursor string, more bool, checks string) string {
	page := `{"data":{"repository":{"pullRequest":{"number":4,"baseRefName":"main","url":"https://github.com/Owner/Repo/pull/4","state":"OPEN","title":"Update","headRefOid":"` + head + `","updatedAt":"2026-11-25T00:00:00Z","commits":{"nodes":[{"commit":{"oid":"` + commit + `","statusCheckRollup":{"contexts":{"nodes":` + checks + `,"pageInfo":{"hasNextPage":` + map[bool]string{true: "true", false: "false"}[more] + `,"endCursor":"` + cursor + `"}}}}}]}}}}}`
	return "HTTP/2.0 200 OK\r\nContent-Type: application/json\r\n\r\n" + page
}

func prTestClient(t *testing.T, pages ...string) (*github.Client, func() []fixtureGraphQLRequest) {
	t.Helper()
	t.Setenv("GH_TOKEN", "fixture-token")
	var mu sync.Mutex
	var calls []fixtureGraphQLRequest
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var request fixtureGraphQLRequest
		if req.Method != http.MethodPost || req.Host != "api.github.com" || req.URL.Path != "/graphql" ||
			req.Header.Get("Authorization") != "Bearer fixture-token" ||
			req.Header.Get("Content-Type") != "application/json" ||
			json.NewDecoder(req.Body).Decode(&request) != nil || request.Query == "" {
			t.Error("unexpected GraphQL request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		calls = append(calls, request)
		index := len(calls) - 1
		mu.Unlock()
		if index >= len(pages) {
			t.Error("unexpected extra GraphQL request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		response, err := http.ReadResponse(bufio.NewReader(strings.NewReader(pages[index])), req)
		if err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer func() { _ = response.Body.Close() }()
		for key, values := range response.Header {
			w.Header()[key] = values
		}
		w.WriteHeader(response.StatusCode)
		// Some fixtures deliberately advertise a truncated error body.
		_, _ = io.Copy(w, response.Body)
	}))
	t.Cleanup(server.Close)
	testutil.RouteGitHubServer(t, server)
	return github.NewClient(time.Now), func() []fixtureGraphQLRequest {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(calls)
	}
}

func TestHTTPPRForbiddenPartialCollection(t *testing.T) {
	for _, tc := range []struct {
		name, status, body, code       string
		wantPRs, wantCalls, wantErrors int
	}{
		{"secondary limit", "403 Forbidden", `{"message":"You have exceeded a secondary rate limit. secret"}`, "rate_limit", 1, 2, 2},
		{"HTTP 200 secondary limit", "200 OK", `{"errors":[{"message":"You have exceeded a secondary rate limit. secret"}]}`, "rate_limit", 1, 2, 2},
		{"permission", "403 Forbidden", `{"message":"Resource not accessible by integration. secret"}`, "permission_denied", 2, 3, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, _ := prTestClient(t, "HTTP/2.0 "+tc.status+"\r\nX-RateLimit-Remaining: 42\r\n\r\n"+tc.body)
			calls := 0
			collector := fakeGitHubClient{prFn: func(ctx context.Context, repo string, n int) ([]byte, error) {
				calls++
				if n == 2 {
					return client.FetchPR(ctx, repo, n)
				}
				return []byte(`{"number":` + strconv.Itoa(n) + `,"url":"https://github.com/owner/repo/pull/` + strconv.Itoa(n) + `","state":"OPEN","headRefOid":"a","updatedAt":"time"}`), nil
			}}
			prs, r, err := collectPullRequests(context.Background(), collector.FetchPR, "owner/repo", []dashpkg.Item{{PRLink: "pull/1"}, {PRLink: "pull/2"}, {PRLink: "pull/3"}}, true, defaultRetryPolicy(time.Now))
			if err != nil || len(prs) != tc.wantPRs || prs[0].Number != 1 || calls != tc.wantCalls || r.Status != "partial" || len(r.Errors) != tc.wantErrors {
				t.Fatalf("prs=%+v retrieval=%+v calls=%d err=%v", prs, r, calls, err)
			}
			for i, e := range r.Errors {
				if e.Number != i+2 || e.Code != tc.code || e.Attempts != 1-i || e.Retryable {
					t.Fatalf("error=%+v", e)
				}
			}
			encoded, _ := json.Marshal(r)
			if strings.Contains(string(encoded), "secret") {
				t.Fatal(string(encoded))
			}
		})
	}
}

func TestPartialPRAfterTimeout(t *testing.T) {
	t.Setenv("GH_TOKEN", "fixture-token")
	for _, tc := range []struct {
		name     string
		wait     func() time.Duration
		attempts int
		wantSkip bool
	}{
		{"retry wait exceeds budget", func() time.Duration { return 10 * time.Minute }, 1, true},
		{"retry limit reached", func() time.Duration { return 40 * time.Second }, 3, true},
		{"ordinary timeout", func() time.Duration { return 0 }, 3, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var calls []int
				client := fakeGitHubClient{prFn: func(_ context.Context, _ string, number int) ([]byte, error) {
					calls = append(calls, number)
					if number == 5 {
						return nil, &github.RequestError{Code: "not_found_or_inaccessible"}
					}
					return nil, &github.RequestError{Code: "timeout", Retryable: true, Wait: tc.wait()}
				}}
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
				defer cancel()
				_, got, err := collectPullRequests(ctx, client.FetchPR, "Owner/Repo",
					[]dashpkg.Item{{PRLink: "pull/4"}, {PRLink: "pull/5"}}, true, defaultRetryPolicy(time.Now))
				wantSecond := retrievalError{Resource: "pull_request", Repository: "Owner/Repo", Number: 5, Code: "not_found_or_inaccessible", Attempts: 1}
				wantCalls := make([]int, tc.attempts)
				for i := range wantCalls {
					wantCalls[i] = 4
				}
				if tc.wantSkip {
					wantSecond.Code, wantSecond.Attempts, wantSecond.Retryable = "rate_limit", 0, true
				} else {
					wantCalls = append(wantCalls, 5)
				}
				wantErrors := []retrievalError{
					{Resource: "pull_request", Repository: "Owner/Repo", Number: 4, Code: "timeout", Attempts: tc.attempts, Retryable: true},
					wantSecond,
				}
				if err != nil || got.Status != "partial" || !reflect.DeepEqual(got.Errors, wantErrors) || !reflect.DeepEqual(calls, wantCalls) {
					t.Fatalf("retrieval=%+v calls=%v err=%v", got, calls, err)
				}
			})
		})
	}
}

func TestHTTPPRPartialStopsAfterExhaustedRateLimit(t *testing.T) {
	success := graphPage("a", "a", "", false, "[]")
	limited := "HTTP/1.1 429 Too Many Requests\r\nRetry-After: 5\r\nContent-Length: 100\r\n\r\ntruncated"
	client, calls := prTestClient(t, success, limited, limited, limited)
	var waits []time.Duration
	policy := defaultRetryPolicy(time.Now)
	policy.Delay = func(int) time.Duration { return 0 }
	policy.Wait = func(_ context.Context, duration time.Duration) error {
		waits = append(waits, duration)
		return nil
	}
	prs, retrieval, err := collectPullRequests(context.Background(), client.FetchPR, "Owner/Repo",
		[]dashpkg.Item{{PRLink: "pull/4"}, {PRLink: "pull/5"}, {PRLink: "pull/6"}}, true, policy)
	if err != nil || len(prs) != 1 || prs[0].Number != 4 || retrieval.Status != "partial" {
		t.Fatalf("prs=%+v retrieval=%+v err=%v", prs, retrieval, err)
	}
	want := []retrievalError{
		{Resource: "pull_request", Repository: "Owner/Repo", Code: "rate_limit", Number: 5, Attempts: 3, Retryable: true},
		{Resource: "pull_request", Repository: "Owner/Repo", Code: "rate_limit", Number: 6, Attempts: 0, Retryable: true},
	}
	if !reflect.DeepEqual(retrieval.Errors, want) || !reflect.DeepEqual(waits, []time.Duration{5 * time.Second, 5 * time.Second}) {
		t.Fatalf("errors=%+v waits=%v", retrieval.Errors, waits)
	}
	requests := calls()
	for i, number := range []int{4, 5, 5, 5} {
		if len(requests) != 4 || requests[i].Variables.Number != number {
			t.Fatalf("unexpected GraphQL calls: %+v", requests)
		}
	}
}
