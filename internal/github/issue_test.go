package github

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gkzz/renodash/internal/testutil"
)

type issueRoundTripper func(*http.Request) (*http.Response, error)

func (f issueRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

// Use a local TLS server while checking the original production URL.
func useIssueServer(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	localURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(time.Now)
	client.http.Transport = issueRoundTripper(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.URL.String() != "https://api.github.com/repos/Owner/Repo/issues/4" {
			return nil, errors.New("unexpected issue endpoint")
		}
		local := req.Clone(req.Context())
		local.URL.Host = localURL.Host
		return server.Client().Transport.RoundTrip(local)
	})
	return client
}

func TestFetchIssueCredentials(t *testing.T) {
	const issue = `{"body":"## Open","number":4,"html_url":"https://github.com/Owner/Repo/issues/4","updated_at":"2026-11-03T12:42:39Z"}`
	for _, tc := range []struct {
		name, gh, github, want string
	}{
		{"GH_TOKEN first", " primary ", "secondary", "primary"},
		{"GITHUB_TOKEN fallback", " ", "secondary", "secondary"},
		{"saved gh login", "", "", "saved"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GH_TOKEN", tc.gh)
			t.Setenv("GITHUB_TOKEN", tc.github)
			t.Setenv("PATH", t.TempDir())
			if tc.name == "saved gh login" {
				testutil.InstallFakeGH(t, "auth-token", "saved\r\n")
			}
			client := useIssueServer(t, func(w http.ResponseWriter, req *http.Request) {
				if req.Header.Get("Authorization") != "Bearer "+tc.want ||
					req.Header.Get("Accept") != "application/vnd.github+json" {
					t.Error("unexpected request headers")
				}
				if _, err := fmt.Fprint(w, issue); err != nil {
					t.Error(err)
				}
			})
			if data, err := client.FetchIssue(t.Context(), "Owner/Repo", 4); string(data) != issue || err != nil {
				t.Fatalf("response=%q error=%v", data, err)
			}
			t.Setenv("GH_TOKEN", "changed")
			t.Setenv("PATH", t.TempDir())
			data, err := client.FetchIssue(context.Background(), "Owner/Repo", 4)
			if string(data) != issue || err != nil {
				t.Fatalf("response=%q error=%v", data, err)
			}
		})
	}
}

func TestFetchIssueHTTPErrors(t *testing.T) {
	t.Setenv("GH_TOKEN", "credential-marker")
	t.Setenv("GITHUB_TOKEN", "fallback-marker")
	t.Setenv("PATH", t.TempDir())
	for _, tc := range []struct {
		status int
		want   string
	}{
		{302, "GitHub request failed: http_error"},
		{401, "GitHub authentication failed; set GH_TOKEN or GITHUB_TOKEN, or run gh auth login"},
		{404, "issue not found or inaccessible"},
	} {
		t.Run(fmt.Sprint(tc.status), func(t *testing.T) {
			client := useIssueServer(t, func(w http.ResponseWriter, req *http.Request) {
				if req.Header.Get("Authorization") != "Bearer credential-marker" {
					t.Error("unexpected credential fallback")
				}
				w.Header().Set("Location", "https://example.invalid/credential-marker")
				w.WriteHeader(tc.status)
				if _, err := fmt.Fprint(w, "credential-marker raw-body-marker"); err != nil {
					t.Error(err)
				}
			})
			if data, err := client.FetchIssue(t.Context(), "Owner/Repo", 4); data != nil || err == nil || err.Error() != tc.want {
				t.Fatalf("response=%q error=%v", data, err)
			}
		})
	}
}

func TestFetchIssueTransportErrorIsSanitized(t *testing.T) {
	t.Setenv("GH_TOKEN", "credential-marker")
	c := NewClient(time.Now)
	c.http.Transport = issueRoundTripper(func(req *http.Request) (*http.Response, error) {
		return nil, errors.New(req.Header.Get("Authorization"))
	})
	_, err := c.FetchIssue(context.Background(), "Owner/Repo", 4)
	if err == nil || err.Error() != "GitHub issue request failed" {
		t.Fatalf("error=%v", err)
	}
}

func TestFetchIssueContext(t *testing.T) {
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("PATH", t.TempDir())
	c := NewClient(time.Now)
	c.http.Transport = issueRoundTripper(func(*http.Request) (*http.Response, error) {
		t.Fatal("request started after cancellation")
		return nil, nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.FetchIssue(ctx, "Owner/Repo", 4); !errors.Is(err, context.Canceled) {
		t.Fatalf("error=%v", err)
	}

	t.Setenv("GH_TOKEN", "fixture")
	t.Run("cancel during body read", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		client := useIssueServer(t, func(w http.ResponseWriter, req *http.Request) {
			if _, err := fmt.Fprint(w, "{"); err != nil {
				t.Error(err)
			}
			w.(http.Flusher).Flush()
			cancel()
			<-req.Context().Done()
		})
		data, err := client.FetchIssue(ctx, "Owner/Repo", 4)
		if data != nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("response=%q error=%v", data, err)
		}
	})
	t.Run("deadline during request", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			client := NewClient(time.Now)
			client.http.Transport = issueRoundTripper(func(req *http.Request) (*http.Response, error) {
				<-req.Context().Done()
				return nil, req.Context().Err()
			})
			data, err := client.FetchIssue(ctx, "Owner/Repo", 4)
			if data != nil || !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("response=%q error=%v", data, err)
			}
		})
	})
}

func TestGitHubResponseSize(t *testing.T) {
	const limit = 8 * 1024 * 1024
	for _, operation := range []string{"issue", "PR page"} {
		t.Run(operation, func(t *testing.T) {
			for _, size := range []int{limit, limit + 1} {
				client := NewClient(time.Now)
				client.token = "fixture"
				client.http.Transport = issueRoundTripper(func(*http.Request) (*http.Response, error) {
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(strings.Repeat("x", size)))}, nil
				})
				var data []byte
				var err error
				if operation == "issue" {
					data, err = client.FetchIssue(t.Context(), "Owner/Repo", 4)
				} else {
					data, _, err = client.fetchPRPage(t.Context(), "fixture", graphQLVariables{})
				}
				if size == limit {
					if len(data) != limit || err != nil {
						t.Fatalf("size=%d error=%v", len(data), err)
					}
					continue
				}
				code, retryable, _ := Classify(err)
				if data != nil || code != "response_too_large" || retryable {
					t.Fatalf("size=%d code=%s retryable=%t error=%v", len(data), code, retryable, err)
				}
			}
		})
	}
}

type timeoutResponseBody struct{}

func (timeoutResponseBody) Read([]byte) (int, error) {
	return 0, &net.DNSError{IsTimeout: true}
}

func TestHTTPRetryIssue(t *testing.T) {
	for _, status := range []int{403, 429, 503, 0, 200, 401, 404} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			client := NewClient(time.Now)
			client.token = "fixture"
			calls := 0
			client.http.Transport = issueRoundTripper(func(req *http.Request) (*http.Response, error) {
				calls++
				if calls > 1 {
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(
						`{"body":"## Open","number":4,"html_url":"https://github.com/Owner/Repo/issues/4","updated_at":"2026-11-03T12:42:39Z"}`))}, nil
				}
				if status == 0 {
					return nil, &net.DNSError{IsTimeout: true}
				}
				header := make(http.Header)
				if status == 200 {
					header.Set("Retry-After", "2")
					return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(timeoutResponseBody{})}, nil
				}
				if status == 429 || status == 403 {
					header.Set("Retry-After", "2")
				}
				return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader("raw-body-marker"))}, nil
			})
			var waits []time.Duration
			policy := DefaultRetryPolicy()
			policy.Delay = func(int) time.Duration { return time.Second }
			policy.Wait = func(_ context.Context, delay time.Duration) error {
				waits = append(waits, delay)
				return nil
			}
			out, _, err := policy.Do(t.Context(), func(ctx context.Context) ([]byte, error) { return client.FetchIssue(ctx, "Owner/Repo", 4) })
			if status == 401 || status == 404 {
				if calls != 1 || err == nil || len(out) != 0 || len(waits) != 0 {
					t.Fatalf("calls=%d error=%v stdout=%q waits=%v", calls, err, out, waits)
				}
				return
			}
			if calls != 2 || err != nil || len(out) == 0 {
				t.Fatalf("calls=%d error=%v stdout=%q", calls, err, out)
			}
			wantWait := time.Second
			if status == 429 || status == 403 || status == 200 {
				wantWait = 2 * time.Second
			}
			if len(waits) != 1 || waits[0] != wantWait {
				t.Fatalf("waits=%v want=[%s]", waits, wantWait)
			}
		})
	}
}

func TestFetchIssueRejectsNonOKSuccessStatus(t *testing.T) {
	client := NewClient(time.Now)
	client.token = "fixture"
	client.http.Transport = issueRoundTripper(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusCreated,
			Body:       io.NopCloser(strings.NewReader("raw-body-marker")),
		}, nil
	})
	data, err := client.FetchIssue(t.Context(), "Owner/Repo", 4)
	code, retryable, _ := Classify(err)
	if data != nil || code != "http_error" || retryable {
		t.Fatalf("bytes=%d code=%s retryable=%t", len(data), code, retryable)
	}
}
