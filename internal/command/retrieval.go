package command

import (
	"context"
	"errors"
	"fmt"
	"time"

	dashpkg "github.com/gkzz/renodash/internal/dashboard"
	"github.com/gkzz/renodash/internal/github"
)

type retrievalResult struct {
	Status string           `json:"status"`
	Errors []retrievalError `json:"errors"`
}
type retrievalError struct {
	Resource   string `json:"resource"`
	Repository string `json:"repository"`
	Number     int    `json:"number,omitempty"`
	Link       string `json:"link,omitempty"`
	Code       string `json:"code"`
	Attempts   int    `json:"attempts"`
	Retryable  bool   `json:"retryable"`
}

type retryPolicy struct {
	now func() time.Time
	github.RetryPolicy
}

func defaultRetryPolicy(now func() time.Time) retryPolicy {
	return retryPolicy{now: now, RetryPolicy: github.DefaultRetryPolicy()}
}

type prFetcher func(context.Context, string, int) ([]byte, error)

func retryPR(ctx context.Context, fetch prFetcher, repo string, number int, policy retryPolicy) ([]byte, int, error) {
	return policy.Do(ctx, func(ctx context.Context) ([]byte, error) {
		return fetchPR(ctx, fetch, repo, number)
	})
}

func collectPullRequests(ctx context.Context, fetch prFetcher, repo string, items []dashpkg.Item, partial bool, policy retryPolicy) ([]pullRequestMetadata, retrievalResult, error) {
	prs := []pullRequestMetadata{}
	retrieval := retrievalResult{Status: "complete", Errors: []retrievalError{}}
	seen := map[int]bool{}
	var rateLimited *retrievalError
	invalid := map[string]bool{}
	fail := func(e retrievalError) { retrieval.Status = "partial"; retrieval.Errors = append(retrieval.Errors, e) }
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return nil, retrieval, err
		}
		if item.PRLink == "" {
			continue
		}
		number, err := linkedPRNumber(item.PRLink, repo)
		if err != nil {
			if !partial {
				return nil, retrieval, err
			}
			if !invalid[item.PRLink] {
				fail(retrievalError{Resource: "pull_request", Repository: repo, Link: item.PRLink, Code: "invalid_link"})
				invalid[item.PRLink] = true
			}
			continue
		}
		if seen[number] {
			continue
		}
		seen[number] = true
		if rateLimited != nil {
			skipped := *rateLimited
			skipped.Number, skipped.Attempts = number, 0
			fail(skipped)
			continue
		}
		data, attempts, err := retryPR(ctx, fetch, repo, number, policy)
		if ctx.Err() != nil {
			return nil, retrieval, ctx.Err()
		}
		if errors.Is(err, context.Canceled) {
			return nil, retrieval, err
		}
		if err != nil {
			if !partial {
				return nil, retrieval, fmt.Errorf("fetch PR %s#%d: %w", repo, number, err)
			}
			code, retryable, wait := github.Classify(err)
			failure := retrievalError{Resource: "pull_request", Repository: repo, Number: number, Code: code, Attempts: attempts, Retryable: retryable}
			fail(failure)
			if code == "rate_limit" || wait > 0 {
				failure.Code = "rate_limit"
				rateLimited = &failure
			}
			continue
		}
		pr, err := decodePullRequest(data, repo, number, policy.now().UTC().Format(time.RFC3339))
		if err != nil {
			if !partial {
				return nil, retrieval, err
			}
			code := "invalid_metadata"
			if errors.Is(err, errPRDecode) {
				code = "decode_error"
			}
			fail(retrievalError{Resource: "pull_request", Repository: repo, Number: number, Code: code, Attempts: attempts})
			continue
		}
		prs = append(prs, pr)
	}
	if err := ctx.Err(); err != nil {
		return nil, retrieval, err
	}
	return prs, retrieval, nil
}
