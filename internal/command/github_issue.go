package command

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

func (c *githubHTTPClient) FetchIssue(ctx context.Context, repo string, number int) ([]byte, error) {
	token, err := c.credentials(ctx)
	if err != nil {
		return nil, err
	}

	endpoint := fmt.Sprintf("https://api.github.com/repos/%s/issues/%d", repo, number)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("create GitHub issue request")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "renodash")

	data, _, err := c.readResponse(ctx, req, "GitHub issue request failed")
	var failure *requestError
	if errors.As(err, &failure) {
		switch failure.code {
		case "authentication":
			failure.message = githubAuthError
		case "not_found_or_inaccessible":
			failure.message = "issue not found or inaccessible"
		}
	}
	return data, err
}
