package command

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Each test owns its callbacks; unexpected operations fail immediately.
type fakeGitHubClient struct {
	issueFn                 func(context.Context, string, int) ([]byte, error)
	prFn                    func(context.Context, string, int) ([]byte, error)
	prWithoutWorkflowNameFn func(context.Context, string, int) ([]byte, error)
}

func (f fakeGitHubClient) FetchIssue(ctx context.Context, repo string, number int) ([]byte, error) {
	return f.issueFn(ctx, repo, number)
}
func (f fakeGitHubClient) FetchPR(ctx context.Context, repo string, number int) ([]byte, error) {
	return f.prFn(ctx, repo, number)
}

func (f fakeGitHubClient) FetchPRWithoutWorkflowName(ctx context.Context, repo string, number int) ([]byte, error) {
	return f.prWithoutWorkflowNameFn(ctx, repo, number)
}

func (f fakeGitHubClient) FetchPRWithRequiredChecks(ctx context.Context, repo string, number int) ([]byte, error) {
	return f.FetchPR(ctx, repo, number)
}

// A client returning data after cancellation must not turn the request into success.
func TestFetchRejectsLateSuccess(t *testing.T) {
	for _, operation := range []string{"issue", "PR"} {
		for _, expired := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/expired=%t", operation, expired), func(t *testing.T) {
				var parent context.Context
				var cancel context.CancelFunc
				want := context.Canceled
				if expired {
					parent, cancel = context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
					want = context.DeadlineExceeded
				} else {
					parent, cancel = context.WithCancel(context.Background())
				}
				defer cancel()
				var request context.Context
				callback := func(ctx context.Context, _ string, _ int) ([]byte, error) {
					request = ctx
					cancel()
					return []byte(`{}`), nil
				}
				client := fakeGitHubClient{issueFn: callback, prFn: callback}
				fetch := fetchIssue
				if operation == "PR" {
					fetch = func(ctx context.Context, client githubClient, repo string, number int) ([]byte, error) {
						return fetchPR(ctx, client.FetchPR, repo, number)
					}
				}
				data, err := fetch(parent, client, "owner/repo", 4)
				if !errors.Is(err, want) || data != nil || request.Err() == nil {
					t.Fatalf("data=%s err=%v request=%v", data, err, request.Err())
				}
			})
		}
	}
}

func TestRunMissingIssueCredentials(t *testing.T) {
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("PATH", t.TempDir())
	var out, diagnostic bytes.Buffer
	code := Run([]string{"get", "owner/repo#4"}, strings.NewReader(""), &out, &diagnostic)
	want := "error: fetch owner/repo#4: GitHub authentication failed; set GH_TOKEN or GITHUB_TOKEN, or run gh auth login\n"
	if code != 1 || out.Len() != 0 || diagnostic.String() != want {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), diagnostic.String())
	}
}
