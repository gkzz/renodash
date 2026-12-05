package command

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestSummaryCommand(t *testing.T) {
	const source = `"source":{"issue_number":5,"issue_url":"https://github.com/gkzz/renodash/issues/5","fetched_at":"2026-12-03T00:00:00Z"}`
	const pr = `"number":12,"url":"https://github.com/gkzz/renodash/pull/12","fetched_at":"2026-12-03T00:01:00Z","head_sha":"abc123"`
	for _, tc := range []struct {
		name, input string
		args, want  []string
		fail        bool
	}{
		{name: "partial", input: `{` + source + `,"items":[{"title":"<img>\n|[] https://example.org"}],"pull_requests":[{` + pr + `,"checks":[{"name":"build","conclusion":"SUCCESS"},{"context":"external","state":"ERROR"},{"name":"test","status":"IN_PROGRESS"},{"name":"missing"},{"name":"publish","conclusion":"SKIPPED"}]}],"retrieval":{"status":"partial","errors":[{"resource":"pull_request","repository":"gkzz/renodash","number":13,"code":"timeout","attempts":2,"retryable":true}]}}`,
			want: []string{"2026-12-03T00:00:00Z", "2026-12-03T00:01:00Z", "abc123", "| build | ✅ Success |", "| external | ❌ Failure |", "| test | ⏳ Pending |", "**Check outcome value:** external · ERROR", "**Check outcome value:** test · IN&#95;PROGRESS", "| missing | Unknown |", "| publish | Skipped |", "&lt;img&gt; &#124;&#91;&#93; https&#58;", "| 1 | 0 | 0 | 0 |\n\n**PR metadata retrieval:** partial\n\nSome linked PR metadata could not be retrieved. See Dashboard snapshot details.\n\n## Update candidates", "timeout", "#13", "gkzz/renodash", "Attempts: 2 · Retryable: true"}},
		{name: "candidate evidence", input: `{` + source + `,"items":[
			{"section":"Open","action":"rebase","title":"Same update","checked":true,"branch":"renovate/go","pr_link":"../pull/12"},
			{"section":"Open","action":"rebase","title":"Same update","checked":false,"branch":"renovate/node","pr_link":"pull/13"},
			{"title":"Older snapshot"},
			{"title":"Invalid reference","checked":null,"pr_link":"javascript:alert(1)"}
		]}`, want: []string{
			"| Update | Dashboard action | PR | Checks |",
			"| Same update | rebase | [#12](https://github.com/gkzz/renodash/pull/12) | Checks unavailable |",
			"| Same update | rebase | [#13](https://github.com/gkzz/renodash/pull/13) | Checks unavailable |",
			"| Older snapshot | Not recorded | No linked PR | — |",
			"| Invalid reference | Not recorded | javascript:alert(1) | Checks unavailable |",
		}},
		{name: "invalid candidate PR path or number", input: `{` + source + `,"items":[
			{"title":"Zero","pr_link":"../pull/0"},
			{"title":"Malformed","pr_link":"https://github.com/gkzz/renodash/pull/+12"},
			{"title":"Wrong path","pr_link":"/gkzz/renodash/issues/12"}
		],"pull_requests":[],"retrieval":{"status":"partial","errors":[{"resource":"pull_request","link":"../pull/0","code":"invalid_link"}]}}`, want: []string{
			"| Zero | Not recorded | &#46;&#46;/pull/0 |",
			"| Malformed | Not recorded | https&#58;//github&#46;com/gkzz/renodash/pull/+12 |",
			"| Wrong path | Not recorded | /gkzz/renodash/issues/12 |",
			"invalid&#95;link",
		}},
		{name: "unsupported candidate PR links", input: `{` + source + `,"items":[
			{"title":"Other host","pr_link":"https://example.invalid/gkzz/renodash/pull/12"},
			{"title":"Other repo","pr_link":"/gkzz/other/pull/12"},
			{"title":"HTTP","pr_link":"http://github.com/gkzz/renodash/pull/12"},
			{"title":"Recorded invalid","pr_link":"../pull/12"}
		],"retrieval":{"status":"partial","errors":[{"resource":"pull_request","link":"../pull/12","code":"invalid_link"}]}}`, want: []string{
			"| Other host | Not recorded | https&#58;//example&#46;invalid/gkzz/renodash/pull/12 |",
			"| Other repo | Not recorded | /gkzz/other/pull/12 |",
			"| HTTP | Not recorded | http&#58;//github&#46;com/gkzz/renodash/pull/12 |",
			"| Recorded invalid | Not recorded | &#46;&#46;/pull/12 |",
		}},
		{name: "candidate without a known Dashboard repository", input: `{` + strings.Replace(source, "github.com", "example.org", 1) + `,"items":[{"title":"Relative PR","pr_link":"../pull/12"}]}`,
			want: []string{"| Relative PR | Not recorded | &#46;&#46;/pull/12 |"}},
		{name: "malformed Dashboard repository path", input: `{` + strings.Replace(source, "/gkzz/renodash/", "/owner/../", 1) + `,"items":[{"title":"Relative PR","pr_link":"../pull/12"}]}`, fail: true},
		{name: "mismatched Dashboard issue number", input: `{` + strings.Replace(source, "/issues/5", "/issues/6", 1) + `,"pull_requests":[{"number":12,"url":"https://github.com/other/repo/pull/99"}]}`, fail: true},
		{name: "GitHub issue URL with an explicit port", input: `{` + strings.Replace(source, "github.com", "GITHUB.COM:443", 1) + `}`, fail: true},
		{name: "action required check", input: `{` + source + `,"pull_requests":[{` + pr + `,"checks":[{"name":"publish","conclusion":"ACTION_REQUIRED"}]}]}`,
			want: []string{"| publish | Action required |"}},
		{name: "merge observations", input: `{` + source + `,"pull_requests":[{` + pr + `,"is_draft":false,"mergeable":"CONFLICTING","merge_state_status":"BLOCKED","updated_at":"2026-12-03T00:03:00Z"},
			{"number":13,"url":"https://github.com/gkzz/renodash/pull/13","title":"Missing draft","state":"OPEN"},
			{"number":14,"url":"https://github.com/gkzz/renodash/pull/14","title":"Null draft","state":"OPEN","is_draft":null},
			{"number":15,"url":"https://github.com/gkzz/renodash/pull/15","title":"Draft","state":"OPEN","is_draft":true}
		]}`, want: []string{
			"**Mergeable:** CONFLICTING · **Merge state:** BLOCKED", "**Draft:** false", "**Updated at:** 2026-12-03T00:03:00Z",
			"Missing draft\n\n**State:** OPEN · **Mergeable:** Not recorded · **Merge state:** Not recorded",
			"Null draft\n\n**State:** OPEN",
			"**Draft:** true",
			"Check results are observations, not merge approval.",
		}},
		{name: "invalid later PR URL", input: `{` + source + `,"pull_requests":[{` + pr + `},{"number":13,"url":"javascript:alert(1)"}]}`, fail: true},
		{name: "mismatched later PR number", input: `{` + source + `,"pull_requests":[{` + pr + `},{"number":13,"url":"https://github.com/gkzz/renodash/pull/99"}]}`, fail: true},
		{name: "mismatched PR repository", input: `{` + source + `,"pull_requests":[{"number":12,"url":"https://github.com/other/repo/pull/12"}]}`, fail: true},
		{name: "PR URL without a known Dashboard repository", input: `{` + strings.Replace(source, "github.com", "example.org", 1) + `,"pull_requests":[{` + pr + `}]}`,
			want: []string{"[#12](https://github.com/gkzz/renodash/pull/12)"}},
		{name: "relative PR URLs from get", input: `{` + source + `,"pull_requests":[
			{"number":12,"url":"../pull/12"},
			{"number":13,"url":"pull/13"},
			{"number":14,"url":"/gkzz/renodash/pull/14"}
		]}`, want: []string{
			"[#12](https://github.com/gkzz/renodash/pull/12)",
			"[#13](https://github.com/gkzz/renodash/pull/13)",
			"[#14](https://github.com/gkzz/renodash/pull/14)",
		}},
		{name: "relative PR URL without a known Dashboard repository", input: `{` + strings.Replace(source, "github.com", "example.org", 1) + `,"pull_requests":[{"number":12,"url":"../pull/12"}]}`, fail: true},
		{name: "complete retrieval", input: `{` + source + `,"items":[],"pull_requests":[],"retrieval":{"status":"complete"}}`, want: []string{
			"# Renovate Dependency Dashboard review\n\n**gkzz/renodash**\n\n[Dependency Dashboard #5](https://github.com/gkzz/renodash/issues/5) · Fetched at 2026-12-03T00:00:00Z",
			"| 0 | 0 | 0 | 0 |\n\n**PR metadata retrieval:** complete\n\n## Update candidates",
		}},
		{name: "unknown check value", input: `{` + source + `,"pull_requests":[{` + pr + `,"checks":[{"name":"future","status":"NEW_VALUE"},{"name":"lint","conclusion":"NEUTRAL"}]}]}`,
			want: []string{"| future | Unknown |", "| lint | Neutral |", "**Check outcome value:** future · NEW&#95;VALUE"}},
		{name: "empty", input: `{` + source + `,"items":[],"pull_requests":[]}`, want: []string{"| 0 | 0 | 0 | 0 |", "No update candidates", "No PR observations"}},
		{name: "null candidates", input: `{` + source + `,"items":null}`, want: []string{"| Not recorded | 0 | 0 | 0 |", "Candidates not recorded."}},
		{name: "omitted candidates", input: `{` + source + `}`, want: []string{"| Not recorded | 0 | 0 | 0 |", "Candidates not recorded."}},
		{name: "absent metadata", input: `{` + source + `,"items":[]}`, want: []string{"PR metadata was not retrieved", "**Dashboard updated at:** Not recorded"}},
		{name: "missing checks", input: `{` + source + `,"pull_requests":[{` + pr + `}]}`, want: []string{"Checks unavailable"}},
		{name: "empty checks", input: `{` + source + `,"pull_requests":[{` + pr + `,"checks":[]}]}`, want: []string{"No checks reported"}},
		{name: "distinct check runs", input: `{` + source + `,"pull_requests":[{` + pr + `,"checks":[
			{"name":"label","conclusion":"FAILURE","detailsUrl":"https://github.com/org/repo/actions/runs/1"},
			{"name":"label","conclusion":"FAILURE","detailsUrl":"https://github.com/org/repo/actions/runs/2"},
			{"context":"external","state":"SUCCESS","targetUrl":"https://example.org/check/3?q=one&copy;&x=two"},
			{"name":"fallback","status":"IN_PROGRESS","detailsUrl":"javascript:alert(1)","startedAt":"2026-12-03T00:02:00Z"}
		]}]}`, want: []string{
			"| [label](https://github.com/org/repo/actions/runs/1) | ❌ Failure |",
			"| [label](https://github.com/org/repo/actions/runs/2) | ❌ Failure |",
			"| [external](https://example.org/check/3?q=one&amp;copy;&amp;x=two) | ✅ Success |",
			"| fallback | ⏳ Pending |", "**Check start:** fallback · 2026-12-03T00:02:00Z",
		}},
		{name: "IPv6 link", input: `{"source":{"issue_number":5,"issue_url":"https://[2001:db8::5]:8443/issues/5?x=[value]","fetched_at":"2026-12-03T00:00:00Z"},"items":[]}`,
			want: []string{"[Dependency Dashboard #5](https://[2001:db8::5]:8443/issues/5?x=%5Bvalue%5D)"}},
		{name: "invalid", input: `{`, fail: true},
		{name: "trailing value", input: `{` + source + `}{}`, fail: true},
		{name: "unsafe URL", input: `{"source":{"issue_number":5,"issue_url":"javascript:alert(1)","fetched_at":"today"}}`, fail: true},
		{name: "help", args: []string{"--help"}, want: []string{"Usage: renodash summary", "--output github-actions-summary"}},
		{name: "unknown output", args: []string{"--output", "unknown"}, fail: true},
		{name: "missing output value", args: []string{"--output"}, fail: true},
		{name: "extra argument", args: []string{"file.json"}, fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, diagnostic bytes.Buffer
			code := runWithClient(nil, append([]string{"summary"}, tc.args...), strings.NewReader(tc.input), &out, &diagnostic)
			if tc.fail {
				if code != 1 || out.Len() != 0 || diagnostic.Len() == 0 {
					t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), diagnostic.String())
				}
				return
			}
			if code != 0 || diagnostic.Len() != 0 {
				t.Fatalf("code=%d stderr=%q", code, diagnostic.String())
			}
			for _, want := range tc.want {
				if !strings.Contains(out.String(), want) {
					t.Errorf("report missing %q in:\n%s", want, out.String())
				}
			}
		})
	}
}

func TestSummaryCommandWriteError(t *testing.T) {
	const input = `{"source":{"issue_number":5,"issue_url":"https://github.com/gkzz/renodash/issues/5","fetched_at":"2026-12-03T00:00:00Z"}}`
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{name: "failed write", err: errors.New("stdout failed"), want: "stdout failed"},
		{name: "short write", want: io.ErrShortWrite.Error()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var diagnostic bytes.Buffer
			code := runWithClient(nil, []string{"summary"}, strings.NewReader(input), summaryWriter{tc.err}, &diagnostic)
			if code != 1 || !strings.Contains(diagnostic.String(), "write Dashboard review: "+tc.want) {
				t.Fatalf("code=%d stderr=%q", code, diagnostic.String())
			}
		})
	}
}

type summaryWriter struct{ err error }

func (w summaryWriter) Write([]byte) (int, error) { return 0, w.err }

func TestOfflineGetToReviewSummary(t *testing.T) {
	h := newHarness(t)
	data, stderr, err := h.run(t, "", nil)
	if err != nil || stderr != "" {
		t.Fatalf("get: %v stderr=%q", err, stderr)
	}
	report, stderr, err := h.run(t, "", bytes.NewReader(data), "summary")
	if err != nil || stderr != "" {
		t.Fatalf("summary: %v stderr=%q", err, stderr)
	}
	assertContains(t, string(report),
		"**Dashboard updated at:** 2026-11-12T23:51:41Z",
		"- Branch: renovate/fixture-53",
		"[#53](https://github.com/gkzz/renodash/pull/53)",
		"Test / test",
		"| [renovate/stability-days](https://docs.renovatebot.com/key-concepts/minimum-release-age/) | ✅ Success |",
	)
}

func TestSummaryCandidateCheckCounts(t *testing.T) {
	const input = `{
		"source":{"issue_number":5,"issue_url":"https://github.com/gkzz/renodash/issues/5","fetched_at":"2026-12-03T00:00:00Z"},
		"items":[
			{"title":"Update [dependency](https://example.com)","action":"rebase","pr_link":"../pull/12"},
			{"title":"Missing metadata","pr_link":"pull/13"},
			{"title":"No checks","pr_link":"pull/14"},
			{"title":"No PR"}
		],
		"pull_requests":[
			{"number":12,"url":"pull/12","head_sha":"abc123","checks":[{"conclusion":"SUCCESS"},{"conclusion":"SUCCESS"},{"state":"ERROR"},{"status":"IN_PROGRESS"},{"conclusion":"NEUTRAL"},{"conclusion":"SKIPPED"}]},
			{"number":14,"url":"pull/14","checks":[]}
		]
	}`
	var out, diagnostic bytes.Buffer
	if code := runWithClient(nil, []string{"summary"}, strings.NewReader(input), &out, &diagnostic); code != 0 {
		t.Fatal(diagnostic.String())
	}
	assertContains(t, out.String(),
		"| 4 | 3 | 0 | 0 |",
		"| Update dependency | rebase | [#12](https://github.com/gkzz/renodash/pull/12) | 2 succeeded, 1 failed, 1 pending, 1 neutral, 1 skipped |",
		"| Checks unavailable |", "| No checks reported |", "| No linked PR | — |",
		"<summary>PR metadata</summary>", "**Head SHA:** abc123")
}
