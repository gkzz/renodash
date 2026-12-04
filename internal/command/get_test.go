package command

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	dashpkg "github.com/gkzz/renodash/internal/dashboard"
	"github.com/gkzz/renodash/internal/github"
)

func TestGetRetriesIssueBeforeWritingJSON(t *testing.T) {
	var out, diagnostic bytes.Buffer
	calls := 0
	client := fakeGitHubClient{issueFn: func(context.Context, string, int) ([]byte, error) {
		calls++
		if out.Len() != 0 {
			t.Fatal("get wrote output before the issue was retrieved")
		}
		if calls == 1 {
			return nil, &github.RequestError{Code: "http_5xx", Retryable: true}
		}
		return []byte(`{"body":"## Open","number":4,"html_url":"https://github.com/Owner/Repo/issues/4","updated_at":"2026-11-03T12:42:39Z"}`), nil
	}}
	policy := defaultRetryPolicy(time.Now)
	policy.Wait = func(context.Context, time.Duration) error { return nil }
	err := executeGetInput(client, policy, []string{"Owner/Repo#4"}, nil, &out, &diagnostic)
	if err != nil || calls != 2 || diagnostic.Len() != 0 {
		t.Fatalf("calls=%d err=%v stderr=%q", calls, err, diagnostic.String())
	}
	var result getResult
	if err := json.Unmarshal(out.Bytes(), &result); err != nil || result.Source.IssueNumber != 4 {
		t.Fatalf("stdout=%q decode error=%v", out.String(), err)
	}
}

// TestGet checks the issue endpoint, JSON output with source metadata, and warnings for unsupported controls.
func TestGet(t *testing.T) {
	client := fakeGitHubClient{}
	now := func() time.Time { return time.Date(2026, 11, 4, 1, 2, 3, 0, time.FixedZone("JST", 9*3600)) }
	client.issueFn = func(_ context.Context, repo string, number int) ([]byte, error) {
		if repo != "gkzz/example" || number != 4 {
			t.Fatalf("repo=%q number=%d", repo, number)
		}
		return []byte(`{"body":"## Open\n- [ ] <!-- rebase-branch=renovate/a --> [Update a](../pull/33)\n- [ ] <!-- future --> Unknown\n","number":4,"html_url":"https://github.com/gkzz/example/issues/4","updated_at":"2026-11-03T12:42:39Z"}`), nil
	}
	var out, diagnostic bytes.Buffer
	if code := runWithClock(client, now, []string{"get", "gkzz/example#4"}, strings.NewReader(""), &out, &diagnostic); code != 0 {
		t.Fatalf("code=%d stderr=%q", code, diagnostic.String())
	}
	for _, want := range []string{`"repository": "gkzz/example"`, `"issue_number": 4`, `"fetched_at": "2026-11-03T16:02:03Z"`, `"issue_updated_at": "2026-11-03T12:42:39Z"`, `"pr_link": "../pull/33"`, `"bulk_actions": []`, `"unknown_controls": [`} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in %s", want, out.String())
		}
	}
	if !strings.Contains(diagnostic.String(), `warning: unsupported Renovate control: "future"`) {
		t.Fatal(diagnostic.String())
	}
}

// TestGetEscapesWarningsBeforeJSON checks that control characters in warnings are escaped and all warnings precede JSON output.
// Unsupported controls in JSON retain their original strings.
func TestGetEscapesWarningsBeforeJSON(t *testing.T) {
	client := fakeGitHubClient{}
	body := "## Open\n- [ ] <!-- future\x1b[31m --> Unknown\n- [ ] <!-- another\rcontrol --> Unknown\n"
	issue := githubIssue{Body: &body, Number: 4, HTMLURL: "https://github.com/gkzz/example/issues/4", UpdatedAt: "2026-11-03T12:42:39Z"}
	data, err := json.Marshal(issue)
	if err != nil {
		t.Fatal(err)
	}
	client.issueFn = func(context.Context, string, int) ([]byte, error) { return data, nil }
	var out, diagnostic bytes.Buffer
	var writes []string
	if err := executeGet(client, []string{"gkzz/example#4"}, recordingWriter{&out, &writes, "stdout"}, recordingWriter{&diagnostic, &writes, "stderr"}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(writes, ","); got != "stderr,stderr,stdout" {
		t.Fatalf("write order=%s", got)
	}
	want := "warning: unsupported Renovate control: \"future\\x1b[31m\"\n" +
		"warning: unsupported Renovate control: \"another\\rcontrol\"\n"
	if diagnostic.String() != want {
		t.Fatalf("stderr=%q want=%q", diagnostic.String(), want)
	}
	if strings.ContainsAny(diagnostic.String(), "\x1b\r") || strings.Count(diagnostic.String(), "\n") != 2 {
		t.Fatalf("unsafe warning output: %q", diagnostic.String())
	}
	var result getResult
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.UnknownControls) != 2 || result.UnknownControls[0] != "future\x1b[31m" || result.UnknownControls[1] != "another\rcontrol" {
		t.Fatalf("unknown_controls=%q", result.UnknownControls)
	}
}

// TestGetWarningWriteFailureLeavesStdoutEmpty checks that a warning write failure returns an error and leaves stdout empty.
func TestGetWarningWriteFailureLeavesStdoutEmpty(t *testing.T) {
	client := fakeGitHubClient{}
	client.issueFn = func(context.Context, string, int) ([]byte, error) {
		return []byte(`{"body":"## Open\n- [ ] <!-- future --> Unknown\n","number":4,"html_url":"https://github.com/gkzz/example/issues/4","updated_at":"2026-11-03T12:42:39Z"}`), nil
	}
	var out bytes.Buffer
	err := executeGet(client, []string{"gkzz/example#4"}, &out, failingWriter{})
	if err == nil || !strings.Contains(err.Error(), "write warning") || out.Len() != 0 {
		t.Fatalf("err=%v stdout=%q", err, out.String())
	}
}

// TestGetEscapesNewlineInWarning checks that newlines in unsupported controls are escaped to keep each warning on one line.
func TestGetEscapesNewlineInWarning(t *testing.T) {
	client := fakeGitHubClient{}
	oldParse := parseGetDashboard
	t.Cleanup(func() { parseGetDashboard = oldParse })
	client.issueFn = func(context.Context, string, int) ([]byte, error) {
		return []byte(`{"body":"## Open","number":4,"html_url":"https://github.com/gkzz/example/issues/4","updated_at":"2026-11-03T12:42:39Z"}`), nil
	}
	parseGetDashboard = func(io.Reader) (dashpkg.Dashboard, error) {
		return dashpkg.Dashboard{UnknownControls: []string{"first\nsecond"}}, nil
	}
	var out, diagnostic bytes.Buffer
	if err := executeGet(client, []string{"gkzz/example#4"}, &out, &diagnostic); err != nil {
		t.Fatal(err)
	}
	if got, want := diagnostic.String(), "warning: unsupported Renovate control: \"first\\nsecond\"\n"; got != want {
		t.Fatalf("stderr=%q want=%q", got, want)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

type recordingWriter struct {
	output *bytes.Buffer
	writes *[]string
	name   string
}

func (w recordingWriter) Write(p []byte) (int, error) {
	*w.writes = append(*w.writes, w.name)
	return w.output.Write(p)
}

// TestGetErrors checks that invalid references, fetch failures, invalid JSON, empty bodies,
// and mismatched metadata cause failures and leave stdout empty.
func TestGetErrors(t *testing.T) {
	client := fakeGitHubClient{}
	for _, reference := range []string{"", "owner/repo", "owner/repo#0", "owner/repo#-1", "owner/repo#1/2", "owner//repo#1", "../repo#1", "owner/repo#1#2", "owner/repo?x#1"} {
		var out, diagnostic bytes.Buffer
		if code := runWithClient(client, []string{"get", reference}, strings.NewReader(""), &out, &diagnostic); code == 0 || out.Len() != 0 {
			t.Errorf("reference=%q code=%d stdout=%q", reference, code, out.String())
		}
	}
	for _, tc := range []struct {
		name, response string
		err            error
		want           string
	}{
		{"GitHub fetch failure", "", errors.New("gh failed"), "gh failed"},
		{"bad JSON", "{", nil, "decode GitHub issue JSON"},
		{"empty body", `{"body":"  ","number":4,"html_url":"https://github.com/gkzz/example/issues/4","updated_at":"2026-11-03T12:42:39Z"}`, nil, "body is empty"},
		{"bad metadata", `{"body":"abc","number":5,"html_url":"https://github.com/gkzz/example/issues/4","updated_at":"2026-11-03T12:42:39Z"}`, nil, "mismatched metadata"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client.issueFn = func(context.Context, string, int) ([]byte, error) { return []byte(tc.response), tc.err }
			var out, diagnostic bytes.Buffer
			if code := runWithClient(client, []string{"get", "gkzz/example#4"}, strings.NewReader(""), &out, &diagnostic); code == 0 || out.Len() != 0 || !strings.Contains(diagnostic.String(), tc.want) {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), diagnostic.String())
			}
		})
	}
}

// TestGetParseError checks that Dashboard parse errors are reported and stdout stays empty.
func TestGetParseError(t *testing.T) {
	client := fakeGitHubClient{}
	oldParse := parseGetDashboard
	t.Cleanup(func() { parseGetDashboard = oldParse })
	client.issueFn = func(context.Context, string, int) ([]byte, error) {
		return []byte(`{"body":"## Open","number":4,"html_url":"https://github.com/gkzz/example/issues/4","updated_at":"2026-11-03T12:42:39Z"}`), nil
	}
	parseGetDashboard = func(_ io.Reader) (dashpkg.Dashboard, error) { return dashpkg.Dashboard{}, errors.New("parse failed") }
	var out, diagnostic bytes.Buffer
	if code := runWithClient(client, []string{"get", "gkzz/example#4"}, strings.NewReader(""), &out, &diagnostic); code == 0 || out.Len() != 0 || !strings.Contains(diagnostic.String(), "parse failed") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), diagnostic.String())
	}
}

// TestGetIssueURLCase checks that case differences between the input and fetched URL are accepted
// and the output uses the repository casing from the fetched URL.
func TestGetIssueURLCase(t *testing.T) {
	client := fakeGitHubClient{}
	client.issueFn = func(_ context.Context, repo string, number int) ([]byte, error) {
		if repo != "GKZZ/RENODASH" || number != 5 {
			t.Fatalf("repo=%q number=%d", repo, number)
		}
		return []byte(`{"body":"## Open","number":5,"html_url":"https://github.com/gkzz/renodash/issues/5","updated_at":"2026-11-03T12:42:39Z"}`), nil
	}
	var out, diagnostic bytes.Buffer
	if code := runWithClient(client, []string{"get", "GKZZ/RENODASH#5"}, strings.NewReader(""), &out, &diagnostic); code != 0 {
		t.Fatalf("code=%d stderr=%q", code, diagnostic.String())
	}
	if !strings.Contains(out.String(), `"repository": "gkzz/renodash"`) {
		t.Fatal(out.String())
	}
}

// TestMatchesIssueURL checks that an HTTPS URL points to the issue in the target repository.
// Host and repository names are case-insensitive; other destinations, queries, and extra URL components are rejected.
func TestMatchesIssueURL(t *testing.T) {
	for _, tc := range []struct {
		url  string
		want bool
	}{
		{"https://github.com/gkzz/renodash/issues/5", true},
		{"https://GITHUB.COM/GKZZ/RENODASH/issues/5", true},
		{"http://github.com/gkzz/renodash/issues/5", false},
		{"https://github.com.evil/gkzz/renodash/issues/5", false},
		{"https://github.com:443/gkzz/renodash/issues/5", false},
		{"https://github.com/gkzz/other/issues/5", false},
		{"https://github.com/gkzz/renodash/Issues/5", false},
		{"https://github.com/gkzz/renodash/issues/05", false},
		{"https://github.com/gkzz/renodash/issues/6", false},
		{"https://github.com/gkzz/renodash/issues/5?x=1", false},
		{"https://github.com/gkzz/renodash/issues/5?", false},
		{"https://user@github.com/gkzz/renodash/issues/5", false},
		{"https://github.com/gkzz/renodash/issues/5#x", false},
		{"https://github.com/gkzz/%72enodash/issues/5", false},
	} {
		if got := matchesIssueURL(tc.url, "gkzz/renodash", 5); got != tc.want {
			t.Errorf("url=%q got=%t want=%t", tc.url, got, tc.want)
		}
	}
}

// TestGetTimeoutLeavesStdoutEmpty checks that fetching has a deadline and timeouts report an error while leaving stdout empty.
func TestGetTimeoutLeavesStdoutEmpty(t *testing.T) {
	client := fakeGitHubClient{}
	client.issueFn = func(ctx context.Context, _ string, _ int) ([]byte, error) {
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) <= 29*time.Second || time.Until(deadline) > 30*time.Second {
			t.Fatal("missing 30-second deadline")
		}
		return []byte(`{"body":"partial"}`), context.DeadlineExceeded
	}
	var out, diagnostic bytes.Buffer
	if code := runWithClient(client, []string{"get", "gkzz/example#4"}, strings.NewReader(""), &out, &diagnostic); code == 0 || out.Len() != 0 || !strings.Contains(diagnostic.String(), "context deadline exceeded") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), diagnostic.String())
	}
}

func TestGetResponseValidationBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, bodyField, updatedField, url, want string
	}{
		{"missing updated_at", `"body":"## Open",`, "", "https://github.com/gkzz/example/issues/4", "GitHub issue JSON has missing or mismatched metadata"},
		{"null updated_at", `"body":"## Open",`, `,"updated_at":null`, "https://github.com/gkzz/example/issues/4", "GitHub issue JSON has missing or mismatched metadata"},
		{"empty updated_at", `"body":"## Open",`, `,"updated_at":""`, "https://github.com/gkzz/example/issues/4", "GitHub issue JSON has missing or mismatched metadata"},
		{"malformed updated_at", `"body":"## Open",`, `,"updated_at":"not-a-timestamp"`, "https://github.com/gkzz/example/issues/4", "invalid issue updated_at:"},
		{"missing body", "", `,"updated_at":"2026-11-03T12:42:39Z"`, "https://github.com/gkzz/example/issues/4", "GitHub issue body is empty"},
		{"null body", `"body":null,`, `,"updated_at":"2026-11-03T12:42:39Z"`, "https://github.com/gkzz/example/issues/4", "GitHub issue body is empty"},
		{"empty query marker", `"body":"## Open",`, `,"updated_at":"2026-11-03T12:42:39Z"`, "https://github.com/gkzz/example/issues/4?", "GitHub issue JSON has missing or mismatched metadata"},
		{"URL user information", `"body":"## Open",`, `,"updated_at":"2026-11-03T12:42:39Z"`, "https://user@github.com/gkzz/example/issues/4", "GitHub issue JSON has missing or mismatched metadata"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := fakeGitHubClient{}
			client.issueFn = func(_ context.Context, repo string, number int) ([]byte, error) {
				calls++
				if repo != "gkzz/example" || number != 4 {
					t.Fatalf("request=%s#%d, want gkzz/example#4", repo, number)
				}
				return []byte(`{` + tc.bodyField + `"number":4,"html_url":"` + tc.url + `"` + tc.updatedField + `}`), nil
			}
			client.prFn = func(context.Context, string, int) ([]byte, error) {
				t.Fatal("PR fetching must not follow invalid issue metadata or body")
				return nil, nil
			}
			var out, diagnostic bytes.Buffer
			code := runWithClient(client, []string{"get", "gkzz/example#4", "--with-pr-metadata"}, strings.NewReader(""), &out, &diagnostic)
			if code != 1 || calls != 1 || out.Len() != 0 || !strings.HasPrefix(diagnostic.String(), "error: "+tc.want) {
				t.Fatalf("code=%d calls=%d stdout=%q stderr=%q", code, calls, out.String(), diagnostic.String())
			}
		})
	}
}

type getOutputFailure struct {
	bytes.Buffer
	partial bool
	err     error
}

func (w *getOutputFailure) Write(p []byte) (int, error) {
	if w.partial {
		n, _ := w.Buffer.Write(p[:min(2, len(p))])
		return n, w.err
	}
	return 0, w.err
}

func TestGetStdoutWriteFailure(t *testing.T) {
	for _, partial := range []bool{false, true} {
		name := "before output"
		wantOutput := ""
		if partial {
			name, wantOutput = "after partial output", "{\n"
		}
		t.Run(name, func(t *testing.T) {
			client := fakeGitHubClient{}
			client.issueFn = func(context.Context, string, int) ([]byte, error) {
				return []byte(`{"body":"## Open","number":4,"html_url":"https://github.com/gkzz/example/issues/4","updated_at":"2026-11-03T12:42:39Z"}`), nil
			}
			cause := errors.New("destination failed")
			out := &getOutputFailure{partial: partial, err: cause}
			var diagnostic bytes.Buffer
			err := executeGet(client, []string{"gkzz/example#4"}, out, &diagnostic)
			if !errors.Is(err, cause) || err.Error() != "write JSON: destination failed" || out.String() != wantOutput || diagnostic.Len() != 0 {
				t.Fatalf("err=%v stdout=%q stderr=%q", err, out.String(), diagnostic.String())
			}
			out.Reset()
			code := runWithClient(client, []string{"get", "gkzz/example#4"}, strings.NewReader(""), out, &diagnostic)
			if code != 1 || out.String() != wantOutput || diagnostic.String() != "error: write JSON: destination failed\n" {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), diagnostic.String())
			}
		})
	}
}

func TestGetStdinAndPartial(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		args        []string
		success     bool
	}{
		{"partial", "gkzz/example#4\r\n", []string{"--with-pr-metadata", "--allow-partial", "--stdin"}, true},
		{"empty", " \n", []string{"--stdin"}, false},
		{"multiple", "gkzz/example#4\ngkzz/example#5", []string{"--stdin"}, false},
		{"conflict", "gkzz/example#4", []string{"--stdin", "gkzz/example#4"}, false},
		{"requires metadata", "gkzz/example#4", []string{"--stdin", "--allow-partial"}, false},
		{"oversized", "gkzz/example#4" + strings.Repeat(" ", 4097-len("gkzz/example#4")), []string{"--stdin"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := fakeGitHubClient{issueFn: func(context.Context, string, int) ([]byte, error) {
				calls++
				return []byte(`{"body":"## Open\n- [ ] <!-- rebase-branch=a --> [Update a](../pull/33)\n- [ ] <!-- rebase-branch=b --> [Update b](../pull/34)","number":4,"html_url":"https://github.com/gkzz/example/issues/4","updated_at":"2026-11-03T12:42:39Z"}`), nil
			}, prFn: func(_ context.Context, _ string, n int) ([]byte, error) {
				if n == 33 {
					return nil, errors.New("secret diagnostic")
				}
				return []byte(`{"number":34,"url":"https://github.com/gkzz/example/pull/34","state":"OPEN","headRefOid":"abc","updatedAt":"2026-11-03T12:42:39Z"}`), nil
			}}
			var out, diag bytes.Buffer
			code := runWithClient(client, append([]string{"get"}, tc.args...), strings.NewReader(tc.input), &out, &diag)
			if !tc.success {
				if code == 0 || calls != 0 || out.Len() != 0 {
					t.Fatalf("code=%d calls=%d output=%s", code, calls, &out)
				}
				return
			}
			if code != 0 {
				t.Fatalf("code=%d diagnostic=%s", code, &diag)
			}
			var result struct {
				PullRequests []struct {
					Number int `json:"number"`
				} `json:"pull_requests"`
				Retrieval struct {
					Status string `json:"status"`
					Errors []struct {
						Number, Attempts int
						Code             string
						Retryable        bool
					} `json:"errors"`
				} `json:"retrieval"`
			}
			if err := json.Unmarshal(out.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.Retrieval.Status != "partial" || len(result.Retrieval.Errors) != 1 || result.Retrieval.Errors[0].Number != 33 || result.Retrieval.Errors[0].Attempts != 1 || result.Retrieval.Errors[0].Retryable || len(result.PullRequests) != 1 || result.PullRequests[0].Number != 34 || strings.Contains(out.String(), "secret") {
				t.Fatalf("result=%s", &out)
			}
		})
	}
}

func TestGetStdinPlainAndFailures(t *testing.T) {
	for _, mode := range []string{"plain", "no PRs", "read failure", "dashboard failure", "write failure"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			client := fakeGitHubClient{issueFn: func(context.Context, string, int) ([]byte, error) {
				calls++
				if mode == "dashboard failure" {
					return nil, errors.New("issue not found or inaccessible")
				}
				return []byte(`{"body":"## Open","number":4,"html_url":"https://github.com/gkzz/example/issues/4","updated_at":"2026-11-03T12:42:39Z"}`), nil
			}}
			args := []string{"get", "--stdin"}
			if mode != "plain" {
				args = append(args, "--with-pr-metadata", "--allow-partial")
			}
			var input io.Reader = strings.NewReader(" gkzz/example#4\n")
			if mode == "plain" {
				const target = "gkzz/example#4"
				input = strings.NewReader(target + strings.Repeat(" ", 4096-len(target)))
			}
			if mode == "read failure" {
				input = errorReader{}
			}
			var out, diag bytes.Buffer
			var output io.Writer = &out
			if mode == "write failure" {
				output = failingWriter{}
			}
			code := runWithClient(client, args, input, output, &diag)
			if mode == "plain" || mode == "no PRs" {
				if code != 0 || calls != 1 {
					t.Fatalf("code=%d calls=%d diagnostic=%s", code, calls, &diag)
				}
				var result map[string]any
				if err := json.Unmarshal(out.Bytes(), &result); err != nil {
					t.Fatal(err)
				}
				if mode == "plain" {
					if _, ok := result["retrieval"]; ok {
						t.Fatal("plain get changed schema")
					}
				} else {
					r := result["retrieval"].(map[string]any)
					if r["status"] != "complete" || len(r["errors"].([]any)) != 0 {
						t.Fatalf("result=%s", &out)
					}
				}
			} else if code == 0 || out.Len() != 0 {
				t.Fatalf("code=%d output=%s", code, &out)
			}
			if mode == "dashboard failure" {
				const want = "error: fetch gkzz/example#4: issue not found or inaccessible\n"
				if code != 1 || calls != 1 || diag.String() != want {
					t.Fatalf("code=%d calls=%d stderr=%q", code, calls, diag.String())
				}
			}
			if mode == "read failure" && calls != 0 {
				t.Fatal("requested issue after stdin read error")
			}
		})
	}
}

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) { return 0, errors.New("input failed") }

func TestGetWithoutWorkflowNameRequiresPRMetadata(t *testing.T) {
	var out, diagnostic strings.Builder
	err := executeGet(fakeGitHubClient{}, []string{"--without-workflow-name", "gkzz/example#4"}, &out, &diagnostic)
	if err == nil || err.Error() != "--without-workflow-name requires --with-pr-metadata" {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestGetSelectsPRFetcher(t *testing.T) {
	for _, tc := range []struct {
		name  string
		flags []string
	}{
		{name: "default"},
		{name: "app slug", flags: []string{"--without-workflow-name"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			recordFetch := func(name string) prFetcher {
				return func(_ context.Context, repo string, number int) ([]byte, error) {
					if repo != "gkzz/example" || number != 33 {
						t.Fatalf("fetched %s#%d, want gkzz/example#33", repo, number)
					}
					calls = append(calls, name)
					return []byte(`{"number":33,"url":"https://github.com/gkzz/example/pull/33","state":"OPEN","headRefOid":"abc","updatedAt":"2026-11-03T12:42:39Z"}`), nil
				}
			}
			client := fakeGitHubClient{
				issueFn: func(context.Context, string, int) ([]byte, error) {
					return []byte(`{"body":"## Open\n- [ ] <!-- rebase-branch=a --> [Update a](../pull/33)","number":4,"html_url":"https://github.com/gkzz/example/issues/4","updated_at":"2026-11-03T12:42:39Z"}`), nil
				},
				prFn:                    recordFetch("default"),
				prWithoutWorkflowNameFn: recordFetch("app slug"),
			}
			args := append([]string{"get", "--with-pr-metadata"}, tc.flags...)
			args = append(args, "gkzz/example#4")
			var out, diagnostic bytes.Buffer
			if code := runWithClient(client, args, nil, &out, &diagnostic); code != 0 {
				t.Fatalf("code=%d diagnostic=%s", code, &diagnostic)
			}
			if len(calls) != 1 || calls[0] != tc.name {
				t.Fatalf("fetch calls=%v, want [%s]", calls, tc.name)
			}
		})
	}
}
