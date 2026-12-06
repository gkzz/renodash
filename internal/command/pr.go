package command

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	dashpkg "github.com/gkzz/renodash/internal/dashboard"
	"github.com/gkzz/renodash/internal/githubref"
)

// Keep GitHub's check fields unchanged: CheckRun and StatusContext use different
// fields, and neither an empty list nor a pending check implies merge approval.
type pullRequestMetadata struct {
	Mergeable        string            `json:"mergeable"`
	MergeStateStatus string            `json:"merge_state_status"`
	FetchedAt        string            `json:"fetched_at"`
	Number           int               `json:"number"`
	URL              string            `json:"url"`
	State            string            `json:"state"`
	Title            string            `json:"title"`
	IsDraft          bool              `json:"is_draft"`
	HeadRefOID       string            `json:"head_sha"`
	UpdatedAt        string            `json:"updated_at"`
	Checks           []json.RawMessage `json:"checks"`
}

func linkedPRNumber(link, repo string) (int, error) {
	_, number, err := githubref.ResolveDashboardPRLink(link, repo)
	return number, err
}

func fetchPullRequests(ctx context.Context, client githubClient, repo string, items []dashpkg.Item) ([]pullRequestMetadata, error) {
	prs, _, err := collectPullRequests(ctx, client.FetchPR, repo, items, false, defaultRetryPolicy(time.Now))
	return prs, err
}

var errPRDecode = errors.New("invalid PR response JSON")

func decodePullRequest(data []byte, repo string, number int, fetchedAt string) (pullRequestMetadata, error) {
	var pr struct {
		Mergeable        string            `json:"mergeable"`
		MergeStateStatus string            `json:"mergeStateStatus"`
		Number           int               `json:"number"`
		URL              string            `json:"url"`
		State            string            `json:"state"`
		Title            string            `json:"title"`
		IsDraft          bool              `json:"isDraft"`
		HeadRefOID       string            `json:"headRefOid"`
		UpdatedAt        string            `json:"updatedAt"`
		Checks           []json.RawMessage `json:"statusCheckRollup"`
	}
	if err := json.Unmarshal(data, &pr); err != nil {
		return pullRequestMetadata{}, fmt.Errorf("decode PR %d: %w", number, errors.Join(errPRDecode, err))
	}
	urlNumber, urlErr := linkedPRNumber(pr.URL, repo)
	if pr.Number != number || urlErr != nil || urlNumber != number ||
		(pr.State != "OPEN" && pr.State != "CLOSED" && pr.State != "MERGED") ||
		pr.HeadRefOID == "" || pr.UpdatedAt == "" {
		return pullRequestMetadata{}, fmt.Errorf("PR %d JSON has missing or mismatched metadata", number)
	}
	if pr.Checks == nil {
		pr.Checks = []json.RawMessage{}
	}
	if pr.Mergeable == "" {
		pr.Mergeable = "UNKNOWN"
	}
	if pr.MergeStateStatus == "" {
		pr.MergeStateStatus = "UNKNOWN"
	}
	return pullRequestMetadata{
		Number: pr.Number, URL: pr.URL, State: pr.State, Title: pr.Title,
		IsDraft: pr.IsDraft, HeadRefOID: pr.HeadRefOID, UpdatedAt: pr.UpdatedAt,
		Checks: pr.Checks, Mergeable: pr.Mergeable, MergeStateStatus: pr.MergeStateStatus, FetchedAt: fetchedAt,
	}, nil
}

// Give each unique PR its own budget while preserving parent cancellation.
func fetchPR(parent context.Context, fetch prFetcher, repo string, number int) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	data, err := fetch(ctx, repo, number)
	if err := parent.Err(); err != nil {
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return data, nil
}
