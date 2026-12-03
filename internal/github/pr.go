package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

// Fetch the same check fields as gh pr view, with explicit HTTP metadata.
// See https://github.com/cli/cli/blob/v2.97.0/api/query_builder.go.
const prQuery = `query($owner:String!,$repo:String!,$number:Int!,$cursor:String,$includeRequired:Boolean=false,$withoutWorkflowName:Boolean=false){repository(owner:$owner,name:$repo){pullRequest(number:$number){number url state title isDraft headRefOid baseRefName @include(if:$includeRequired) updatedAt mergeable mergeStateStatus commits(last:1){nodes{commit{oid statusCheckRollup{contexts(first:100,after:$cursor){nodes{__typename ... on StatusContext{context state targetUrl createdAt description isRequired(pullRequestNumber:$number) @include(if:$includeRequired)} ... on CheckRun{name checkSuite{workflowRun @skip(if:$withoutWorkflowName){workflow{name}} app @include(if:$withoutWorkflowName){slug}} status conclusion startedAt completedAt detailsUrl isRequired(pullRequestNumber:$number) @include(if:$includeRequired)}} pageInfo{hasNextPage endCursor}}}}}}}}}`

type graphQLVariables struct {
	Owner               string `json:"owner"`
	Repo                string `json:"repo"`
	Number              int    `json:"number"`
	Cursor              string `json:"cursor,omitempty"`
	IncludeRequired     bool   `json:"includeRequired,omitempty"`
	WithoutWorkflowName bool   `json:"withoutWorkflowName,omitempty"`
}

type graphQLRequest struct {
	Query     string           `json:"query"`
	Variables graphQLVariables `json:"variables"`
}

func (c *Client) fetchPRPage(ctx context.Context, token string, variables graphQLVariables) ([]byte, http.Header, error) {
	payload, err := json.Marshal(graphQLRequest{Query: prQuery, Variables: variables})
	if err != nil {
		return nil, nil, errors.New("encode GitHub PR request")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.github.com/graphql", bytes.NewReader(payload))
	if err != nil {
		return nil, nil, errors.New("create GitHub PR request")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "renodash")
	return c.readResponse(ctx, req, "GitHub PR request failed")
}

func (c *Client) FetchPR(ctx context.Context, repo string, number int) ([]byte, error) {
	return c.fetchPR(ctx, repo, number, false, false)
}

func (c *Client) FetchPRWithRequiredChecks(ctx context.Context, repo string, number int) ([]byte, error) {
	return c.fetchPR(ctx, repo, number, true, false)
}

func (c *Client) FetchPRWithoutWorkflowName(ctx context.Context, repo string, number int) ([]byte, error) {
	return c.fetchPR(ctx, repo, number, false, true)
}

func (c *Client) fetchPR(ctx context.Context, repo string, number int, includeRequired, withoutWorkflowName bool) ([]byte, error) {
	token, err := c.credentials(ctx)
	if err != nil {
		return nil, err
	}
	owner, name, _ := strings.Cut(repo, "/")
	cursor := ""
	seen := map[string]bool{}
	var first map[string]json.RawMessage
	var checks []json.RawMessage
	var baseRef string
	for {
		body, header, err := c.fetchPRPage(ctx, token, graphQLVariables{
			Owner: owner, Repo: name, Number: number, Cursor: cursor, IncludeRequired: includeRequired, WithoutWorkflowName: withoutWorkflowName,
		})
		if err != nil {
			return nil, err
		}
		var response struct {
			Errors []struct {
				Type string `json:"type"`
			} `json:"errors"`
			Data struct {
				Repository *struct {
					PullRequest map[string]json.RawMessage `json:"pullRequest"`
				} `json:"repository"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &response); err != nil {
			return nil, &RequestError{Code: "decode_error"}
		}
		if len(response.Errors) > 0 {
			code := "graphql_error"
			if structuredRateLimit(body) {
				code = "rate_limit"
			}
			wait, known := rateLimitWait(header, c.now())
			return nil, &RequestError{Code: code, Retryable: code == "rate_limit" && known, Wait: wait}
		}
		if response.Data.Repository == nil || response.Data.Repository.PullRequest == nil {
			return nil, &RequestError{Code: "not_found_or_inaccessible"}
		}
		pr := response.Data.Repository.PullRequest
		var commits struct {
			Nodes []struct {
				Commit struct {
					OID    string `json:"oid"`
					Rollup *struct {
						Contexts struct {
							Nodes    []json.RawMessage `json:"nodes"`
							PageInfo *struct {
								HasNextPage *bool  `json:"hasNextPage"`
								EndCursor   string `json:"endCursor"`
							} `json:"pageInfo"`
						} `json:"contexts"`
					} `json:"statusCheckRollup"`
				} `json:"commit"`
			} `json:"nodes"`
		}
		commitData, ok := pr["commits"]
		if !ok {
			return nil, &RequestError{Code: "invalid_metadata"}
		}
		if err := json.Unmarshal(commitData, &commits); err != nil {
			return nil, &RequestError{Code: "decode_error"}
		}
		if len(commits.Nodes) != 1 || commits.Nodes[0].Commit.OID == "" {
			return nil, &RequestError{Code: "invalid_metadata"}
		}
		if includeRequired {
			var pageBase string
			if err := json.Unmarshal(pr["baseRefName"], &pageBase); err != nil || pageBase == "" {
				return nil, &RequestError{Code: "invalid_metadata"}
			}
			if first != nil && pageBase != baseRef {
				return nil, &RequestError{Code: "base_changed"}
			}
			baseRef = pageBase
		}
		if first == nil {
			first = pr
		} else if !bytes.Equal(first["headRefOid"], pr["headRefOid"]) {
			return nil, &RequestError{Code: "head_changed"}
		}
		if cursor != "" && commits.Nodes[0].Commit.Rollup == nil {
			return nil, &RequestError{Code: "invalid_pagination"}
		}
		more, next := false, ""
		for _, node := range commits.Nodes {
			var head string
			if err := json.Unmarshal(pr["headRefOid"], &head); err != nil || node.Commit.OID != head {
				return nil, &RequestError{Code: "head_changed"}
			}
			if node.Commit.Rollup != nil {
				c := node.Commit.Rollup.Contexts
				if c.PageInfo == nil || c.PageInfo.HasNextPage == nil {
					return nil, &RequestError{Code: "invalid_pagination"}
				}
				if c.Nodes == nil {
					return nil, &RequestError{Code: "invalid_metadata"}
				}
				checks = append(checks, c.Nodes...)
				more, next = *c.PageInfo.HasNextPage, c.PageInfo.EndCursor
			}
		}
		if !more {
			break
		}
		if next == "" || seen[next] {
			return nil, &RequestError{Code: "invalid_pagination"}
		}
		seen[next] = true
		cursor = next
	}
	if checks == nil {
		checks = []json.RawMessage{}
	}
	normalized, err := normalizeChecks(checks, includeRequired, withoutWorkflowName)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(normalized)
	if err != nil {
		return nil, err
	}
	first["statusCheckRollup"] = encoded
	delete(first, "commits")
	return json.Marshal(first)
}

// Match the JSON exported by gh pr view, rather than exposing GraphQL nodes.
// See https://github.com/cli/cli/blob/v2.97.0/api/export_pr.go.
func normalizeChecks(nodes []json.RawMessage, includeRequired, withoutWorkflowName bool) ([]json.RawMessage, error) {
	checks := make([]json.RawMessage, 0, len(nodes))
	for _, node := range nodes {
		var c struct {
			Type                                 string `json:"__typename"`
			IsRequired                           *bool
			Name, Status, Conclusion, DetailsURL string
			StartedAt, CompletedAt, CreatedAt    time.Time
			Context, State, TargetURL            string
			CheckSuite                           struct {
				WorkflowRun struct{ Workflow struct{ Name string } }
				App         struct{ Slug string }
			}
		}
		if err := json.Unmarshal(node, &c); err != nil {
			return nil, &RequestError{Code: "decode_error"}
		}
		var check map[string]any
		switch c.Type {
		case "CheckRun":
			check = map[string]any{"__typename": c.Type, "name": c.Name, "status": c.Status, "conclusion": c.Conclusion, "startedAt": c.StartedAt, "completedAt": c.CompletedAt, "detailsUrl": c.DetailsURL}
			if withoutWorkflowName {
				if c.CheckSuite.App.Slug != "" {
					check["appSlug"] = c.CheckSuite.App.Slug
				}
			} else {
				check["workflowName"] = c.CheckSuite.WorkflowRun.Workflow.Name
			}
		case "StatusContext":
			check = map[string]any{"__typename": c.Type, "context": c.Context, "state": c.State, "targetUrl": c.TargetURL, "startedAt": c.CreatedAt}
		default:
			return nil, &RequestError{Code: "invalid_metadata"}
		}
		if includeRequired {
			if c.IsRequired == nil {
				return nil, &RequestError{Code: "invalid_metadata"}
			}
			check["isRequired"] = *c.IsRequired
		}
		data, err := json.Marshal(check)
		if err != nil {
			return nil, err
		}
		checks = append(checks, data)
	}
	return checks, nil
}
