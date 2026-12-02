package command

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestInspectPRCommand(t *testing.T) {
	now := func() time.Time { return time.Date(2026, 11, 4, 1, 2, 3, 0, time.FixedZone("JST", 9*3600)) }
	for _, ref := range []string{
		"Owner/Repo#4",
		"https://github.com/Owner/Repo/pull/4",
		"https://GITHUB.COM/Owner/Repo/pull/4",
	} {
		t.Run(ref, func(t *testing.T) {
			first := graphPage("abc", "abc", "next", true, `[{"__typename":"CheckRun","name":"lint","isRequired":true,"conclusion":"FAILURE","detailsUrl":"https://github.com/Owner/Repo/actions/runs/123"}]`)
			last := graphPage("abc", "abc", "", false, `[{"__typename":"StatusContext","context":"external","isRequired":false}]`)
			client, calls := prTestClient(t, first, last)
			var out, diagnostic bytes.Buffer
			if code := runWithClock(client, now, []string{"pr", ref}, failingIO{}, &out, &diagnostic); code != 0 {
				t.Fatalf("code=%d stderr=%q", code, diagnostic.String())
			}
			var result struct {
				FetchedAt string `json:"fetched_at"`
				HeadSHA   string `json:"head_sha"`
				Coverage  string `json:"required_check_coverage"`
				Checks    []struct {
					Required   json.RawMessage `json:"isRequired"`
					DetailsURL string          `json:"detailsUrl"`
				}
			}
			if err := json.Unmarshal(out.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.FetchedAt != "2026-11-03T16:02:03Z" || result.HeadSHA != "abc" || result.Coverage != "unknown" || len(result.Checks) != 2 ||
				string(result.Checks[0].Required) != "true" || string(result.Checks[1].Required) != "false" ||
				!strings.Contains(result.Checks[0].DetailsURL, "/actions/runs/123") {
				t.Fatalf("unexpected result: %s", out.String())
			}
			requests := calls()
			if len(requests) != 2 || !requests[0].Variables.IncludeRequired || !requests[1].Variables.IncludeRequired || requests[1].Variables.Cursor != "next" {
				t.Fatalf("unexpected requests: %+v", requests)
			}
		})
	}
}

func TestInspectPRRejectsInvalidInput(t *testing.T) {
	for _, ref := range []string{
		"Owner/Repo#0",
		"https://github.com/Owner/Repo/issues/4",
		"https://github.com/Owner/Repo/pull/4?query=true",
		"https://example.com/Owner/Repo/pull/4",
	} {
		var out, diagnostic bytes.Buffer
		code := runWithClient(fakeGitHubClient{}, []string{"pr", ref}, failingIO{}, &out, &diagnostic)
		if code != 1 || out.Len() != 0 || !strings.Contains(diagnostic.String(), "invalid pull request reference") {
			t.Fatalf("ref=%q code=%d stdout=%q stderr=%q", ref, code, out.String(), diagnostic.String())
		}
	}
}

func TestInspectPRRejectsChangedHead(t *testing.T) {
	first := graphPage("abc", "abc", "next", true, "[]")
	last := graphPage("def", "def", "", false, "[]")
	client, _ := prTestClient(t, first, last)
	var out, diagnostic bytes.Buffer
	code := runWithClient(client, []string{"pr", "Owner/Repo#4"}, failingIO{}, &out, &diagnostic)
	if code != 1 || out.Len() != 0 || !strings.Contains(diagnostic.String(), "head_changed") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), diagnostic.String())
	}
}

func TestInspectPRRejectsChangedBase(t *testing.T) {
	first := graphPage("abc", "abc", "next", true, "[]")
	last := strings.Replace(graphPage("abc", "abc", "", false, "[]"), `"baseRefName":"main"`, `"baseRefName":"release"`, 1)
	client, _ := prTestClient(t, first, last)
	var out, diagnostic bytes.Buffer
	code := runWithClient(client, []string{"pr", "Owner/Repo#4"}, failingIO{}, &out, &diagnostic)
	if code != 1 || out.Len() != 0 || !strings.Contains(diagnostic.String(), "base_changed") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), diagnostic.String())
	}
}
