package github

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (c *Client) readResponse(ctx context.Context, req *http.Request, transportError string) ([]byte, http.Header, error) {
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if isRequestTimeout(err) {
			return nil, nil, &RequestError{Code: "timeout", Retryable: true}
		}
		return nil, nil, errors.New(transportError)
	}
	defer func() { _ = resp.Body.Close() }()
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	// Only a 403 without rate-limit headers needs its body to classify the failure.
	failure := httpFailure(resp.StatusCode, resp.Header, nil, c.now)
	// The Issues endpoint requires HTTP 200. GraphQL accepts any 2xx.
	if failure == nil && req.Method == http.MethodGet && resp.StatusCode != http.StatusOK {
		return nil, nil, &RequestError{Code: "http_error"}
	}
	if failure != nil && failure.Code != "permission_denied" {
		return nil, nil, failure
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxGitHubResponseBytes+1))
	if err := ctx.Err(); err != nil {
		if resp.StatusCode == http.StatusOK && errors.Is(err, context.DeadlineExceeded) {
			if wait, known := rateLimitWait(resp.Header, c.now()); known {
				return nil, nil, &RequestError{Code: "timeout", Retryable: true, Wait: wait}
			}
		}
		return nil, nil, err
	}
	if len(body) > maxGitHubResponseBytes {
		return nil, nil, &RequestError{Code: "response_too_large"}
	}
	if isRequestTimeout(readErr) {
		wait, _ := rateLimitWait(resp.Header, c.now())
		return nil, nil, &RequestError{Code: "timeout", Retryable: true, Wait: wait}
	}
	if readErr != nil {
		return nil, nil, &RequestError{Code: "decode_error"}
	}
	if failure != nil {
		return nil, nil, httpFailure(resp.StatusCode, resp.Header, body, c.now)
	}
	return body, resp.Header, nil
}

func httpFailure(status int, header http.Header, body []byte, now func() time.Time) *RequestError {
	if status >= 200 && status < 300 {
		return nil
	}
	if status == 401 {
		return &RequestError{Code: "authentication"}
	}
	if status == 429 || status == 403 && (header.Get("Retry-After") != "" || header.Get("X-RateLimit-Remaining") == "0" || structuredRateLimit(body)) {
		wait, known := rateLimitWait(header, now())
		return &RequestError{Code: "rate_limit", Retryable: known, Wait: wait}
	}
	if status == 403 {
		return &RequestError{Code: "permission_denied"}
	}
	if status == 404 {
		return &RequestError{Code: "not_found_or_inaccessible"}
	}
	if status >= 500 {
		return &RequestError{Code: "http_5xx", Retryable: true}
	}
	return &RequestError{Code: "http_error"}
}

// Inspect structured API errors. Messages are
// used for classification only and must not be included in returned errors.
func structuredRateLimit(body []byte) bool {
	var response struct {
		Message string `json:"message"`
		Errors  []struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	if json.Unmarshal(body, &response) != nil {
		return false
	}
	if strings.Contains(strings.ToLower(response.Message), "secondary rate limit") {
		return true
	}
	for _, e := range response.Errors {
		if e.Type == "RATE_LIMITED" || strings.Contains(strings.ToLower(e.Message), "secondary rate limit") {
			return true
		}
	}
	return false
}

func rateLimitWait(header http.Header, now time.Time) (time.Duration, bool) {
	if value := header.Get("Retry-After"); value != "" {
		if seconds, err := strconv.ParseInt(value, 10, 32); err == nil && seconds >= 0 {
			return time.Duration(seconds) * time.Second, true
		}
		if date, err := http.ParseTime(value); err == nil {
			return max(0, date.Sub(now)), true
		}
		return 0, false
	}
	if header.Get("X-RateLimit-Remaining") == "0" {
		if seconds, err := strconv.ParseInt(header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
			return max(0, time.Unix(seconds, 0).Sub(now)), true
		}
	}
	return 0, false
}
