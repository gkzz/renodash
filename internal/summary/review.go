package summary

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"github.com/gkzz/renodash/internal/dashboard"
	"github.com/gkzz/renodash/internal/githubref"
)

type reviewSnapshot struct {
	Source *struct {
		IssueURL       string `json:"issue_url"`
		FetchedAt      string `json:"fetched_at"`
		IssueNumber    int    `json:"issue_number"`
		IssueUpdatedAt string `json:"issue_updated_at"`
	} `json:"source"`
	Items []struct {
		Section, Action, Title, Branch string
		Checked                        *bool
		PRLink                         string `json:"pr_link"`
	}
	BulkActions     []json.RawMessage `json:"bulk_actions"`
	UnknownControls []json.RawMessage `json:"unknown_controls"`
	PullRequests    *[]reviewPR       `json:"pull_requests"`
	Retrieval       *struct {
		Status string
		Errors []struct {
			Resource, Repository, Link, Code string
			Number, Attempts                 int
			Retryable                        bool
		}
	}
}

type reviewPR struct {
	URL, State, Title string
	FetchedAt         string `json:"fetched_at"`
	HeadSHA           string `json:"head_sha"`
	Number            int
	IsDraft           *bool `json:"is_draft"`
	Mergeable         string
	MergeStateStatus  string `json:"merge_state_status"`
	UpdatedAt         string `json:"updated_at"`
	Checks            []reviewCheck
}

type reviewCheck struct {
	Name, Context, Conclusion, Status, State       string
	DetailsURL, TargetURL, StartedAt, WorkflowName string
}

// Disable automatic links, mentions, and strikethrough in user-controlled cells.
var escapeReview = markdownEscaper("://", "&#58;//", ".", "&#46;", "@", "&#64;", "#", "&#35;", "~", "&#126;")

func reviewText(value string) string {
	return escapeReview.Replace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			return ' '
		}
		return r
	}, value))
}

// RenderReview converts a saved get result to Markdown without fetching data.
func RenderReview(r io.Reader, w io.Writer) error {
	var snapshot reviewSnapshot
	decoder := json.NewDecoder(r)
	if err := decoder.Decode(&snapshot); err != nil {
		return fmt.Errorf("decode Dashboard JSON: %w", err)
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		if err == nil {
			return fmt.Errorf("expected one Dashboard JSON object")
		}
		return fmt.Errorf("decode trailing input: %w", err)
	}
	if snapshot.Source == nil || snapshot.Source.IssueNumber <= 0 || snapshot.Source.FetchedAt == "" {
		return fmt.Errorf("missing Dashboard source metadata")
	}
	issueURL, err := linkURL(snapshot.Source.IssueURL)
	if err != nil {
		return fmt.Errorf("issue URL: %w", err)
	}
	repo, ok := githubref.IssueRepository(snapshot.Source.IssueURL, snapshot.Source.IssueNumber)
	if !ok {
		// linkURL already validated the source URL.
		issue, _ := url.Parse(snapshot.Source.IssueURL)
		if strings.EqualFold(strings.TrimSuffix(issue.Hostname(), "."), "github.com") {
			return fmt.Errorf("issue URL does not identify GitHub issue %d", snapshot.Source.IssueNumber)
		}
	}
	candidateCount := "Not recorded"
	if snapshot.Items != nil {
		candidateCount = strconv.Itoa(len(snapshot.Items))
	}

	checksByPR := map[int]string{}
	var prs bytes.Buffer
	if err := renderReviewPRs(&prs, snapshot.PullRequests, repo, checksByPR); err != nil {
		return err
	}
	invalidLinks := map[string]bool{}
	if snapshot.Retrieval != nil {
		for _, failure := range snapshot.Retrieval.Errors {
			if failure.Code == "invalid_link" {
				invalidLinks[failure.Link] = true
			}
		}
	}

	linked := map[int]bool{}
	var candidates bytes.Buffer
	fmt.Fprintln(&candidates, "## Update candidates")
	switch {
	case snapshot.Items == nil:
		fmt.Fprintln(&candidates, "\nCandidates not recorded.")
	case len(snapshot.Items) == 0:
		fmt.Fprintln(&candidates, "\nNo update candidates")
	default:
		fmt.Fprintln(&candidates, "\n| Update | Dashboard action | PR | Checks |\n| --- | --- | --- | --- |")
		for _, item := range snapshot.Items {
			pr, number := reviewCandidatePR(item.PRLink, repo, invalidLinks[item.PRLink])
			checks := "Checks unavailable"
			if item.PRLink == "" {
				checks = "—"
			}
			if number > 0 {
				linked[number] = true
				if observed, ok := checksByPR[number]; ok {
					checks = observed
				}
			}
			fmt.Fprintf(&candidates, "| %s | %s | %s | %s |\n", reviewText(dashboard.PlainTitle(item.Title)),
				reviewProvenance(item.Action), pr, checks)
		}
	}

	var report bytes.Buffer
	fmt.Fprintln(&report, "# Renovate Dependency Dashboard review")
	if repo != "" {
		fmt.Fprintf(&report, "\n**%s**\n", reviewText(repo))
	}
	fmt.Fprintf(&report, "\n[Dependency Dashboard #%d](%s) · Fetched at %s\n",
		snapshot.Source.IssueNumber, issueURL, reviewText(snapshot.Source.FetchedAt))
	fmt.Fprintln(&report, "\n## Overview\n\n| Candidates | Linked PRs | Bulk actions | Unknown controls |\n| --- | --- | --- | --- |")
	fmt.Fprintf(&report, "| %s | %d | %d | %d |\n\n", candidateCount, len(linked), len(snapshot.BulkActions), len(snapshot.UnknownControls))
	if snapshot.Retrieval != nil {
		fmt.Fprintf(&report, "**PR metadata retrieval:** %s\n\n", reviewProvenance(snapshot.Retrieval.Status))
		if snapshot.Retrieval.Status == "partial" {
			fmt.Fprint(&report, "Some linked PR metadata could not be retrieved. See Dashboard snapshot details.\n\n")
		}
	}
	report.Write(candidates.Bytes())
	report.Write(prs.Bytes())
	renderDashboardDetails(&report, snapshot)
	fmt.Fprintln(&report, "\nCheck results are observations, not merge approval.")
	if _, err := report.WriteTo(w); err != nil {
		return fmt.Errorf("write Dashboard review: %w", err)
	}
	return nil
}

func renderDashboardDetails(report *bytes.Buffer, snapshot reviewSnapshot) {
	fmt.Fprint(report, "\n<details>\n<summary>Dashboard snapshot details</summary>\n\n")
	fmt.Fprintf(report, "- **Dashboard updated at:** %s\n", reviewProvenance(snapshot.Source.IssueUpdatedAt))
	if len(snapshot.Items) > 0 {
		fmt.Fprintln(report, "\n**Candidate controls**")
		for i, item := range snapshot.Items {
			fmt.Fprintf(report, "\n%d. %s\n   - Section: %s\n   - Branch: %s\n   - Checked: %s\n",
				i+1, reviewText(dashboard.PlainTitle(item.Title)), reviewProvenance(item.Section),
				reviewProvenance(item.Branch), reviewFlag(item.Checked))
		}
	}
	if len(snapshot.BulkActions) > 0 {
		fmt.Fprint(report, "\n**Bulk actions**\n\n")
		for _, raw := range snapshot.BulkActions {
			var action struct {
				Action  string
				Checked *bool
			}
			if err := json.Unmarshal(raw, &action); err == nil && action.Action != "" {
				fmt.Fprintf(report, "- %s (checked: %s)\n", reviewText(action.Action), reviewFlag(action.Checked))
			} else {
				fmt.Fprintf(report, "- %s\n", reviewText(string(raw)))
			}
		}
	}
	if len(snapshot.UnknownControls) > 0 {
		fmt.Fprint(report, "\n**Unknown controls**\n\n")
		for _, raw := range snapshot.UnknownControls {
			control := string(raw)
			_ = json.Unmarshal(raw, &control)
			fmt.Fprintf(report, "- %s\n", reviewText(control))
		}
	}
	if snapshot.Retrieval != nil && len(snapshot.Retrieval.Errors) > 0 {
		fmt.Fprintln(report, "\n**PR metadata retrieval errors**")
		for _, failure := range snapshot.Retrieval.Errors {
			number := "—"
			if failure.Number > 0 {
				number = fmt.Sprintf("#%d", failure.Number)
			}
			fmt.Fprintf(report, "\n- %s · %s · %s\n  - Source link: %s\n  - Error: %s\n  - Attempts: %d · Retryable: %t\n",
				reviewText(failure.Resource), reviewText(failure.Repository), number, reviewProvenance(failure.Link),
				reviewText(failure.Code), failure.Attempts, failure.Retryable)
		}
	}
	fmt.Fprintln(report, "\n</details>")
}

func renderReviewPRs(report *bytes.Buffer, prs *[]reviewPR, repo string, checksByPR map[int]string) error {
	fmt.Fprintln(report, "\n## Pull request details")
	if prs == nil {
		fmt.Fprintln(report, "\nPR metadata was not retrieved.")
		return nil
	}
	if len(*prs) == 0 {
		fmt.Fprintln(report, "\nNo PR observations.")
		return nil
	}
	for _, pr := range *prs {
		if pr.Number <= 0 {
			return fmt.Errorf("missing PR number")
		}
		rawURL := pr.URL
		if repo != "" {
			resolved, number, err := githubref.ResolveDashboardPRLink(rawURL, repo)
			if err != nil {
				return fmt.Errorf("PR %d URL: %w", pr.Number, err)
			}
			if number != pr.Number {
				return fmt.Errorf("PR %d URL identifies PR %d", pr.Number, number)
			}
			rawURL = resolved
		}
		prURL, err := linkURL(rawURL)
		if err != nil {
			return fmt.Errorf("PR %d URL: %w", pr.Number, err)
		}
		checkSummary := countReviewChecks(pr.Checks)
		checksByPR[pr.Number] = checkSummary
		fmt.Fprintf(report, "\n### [#%d](%s) %s\n", pr.Number, prURL, reviewText(pr.Title))
		fmt.Fprintf(report, "\n**State:** %s · **Mergeable:** %s · **Merge state:** %s\n",
			reviewProvenance(pr.State), reviewProvenance(pr.Mergeable), reviewProvenance(pr.MergeStateStatus))
		if len(pr.Checks) == 0 {
			fmt.Fprintf(report, "\n%s\n", checkSummary)
		} else {
			fmt.Fprintln(report, "\n| Check | Result |\n| --- | --- |")
			for _, check := range pr.Checks {
				fmt.Fprintf(report, "| %s | %s |\n", check.linkedName(), reviewOutcome(check.value()))
			}
		}
		fmt.Fprint(report, "\n<details>\n<summary>PR metadata</summary>\n\n")
		fmt.Fprintf(report, "- **Draft:** %s\n- **Head SHA:** %s\n- **Updated at:** %s\n- **Fetched at:** %s\n",
			reviewFlag(pr.IsDraft), reviewProvenance(pr.HeadSHA), reviewProvenance(pr.UpdatedAt), reviewProvenance(pr.FetchedAt))
		for _, check := range pr.Checks {
			value := check.value()
			if value != "" && !strings.EqualFold(strings.ReplaceAll(value, "_", " "), outcomeLabel(value)) {
				fmt.Fprintf(report, "- **Check outcome value:** %s · %s\n", check.linkedName(), reviewText(value))
			}
			if check.StartedAt != "" && check.StartedAt != "0001-01-01T00:00:00Z" {
				fmt.Fprintf(report, "- **Check start:** %s · %s\n", check.linkedName(), reviewText(check.StartedAt))
			}
		}
		fmt.Fprintln(report, "\n</details>")
	}
	return nil
}

func reviewCandidatePR(raw, repo string, invalid bool) (string, int) {
	if raw == "" {
		return "No linked PR", 0
	}
	if repo != "" && !invalid {
		destination, number, err := githubref.ResolveDashboardPRLink(raw, repo)
		if err == nil {
			if link, err := linkURL(destination); err == nil {
				return fmt.Sprintf("[#%d](%s)", number, link), number
			}
		}
	}
	return reviewText(raw), 0
}

func reviewFlag(value *bool) string {
	if value == nil {
		return "Not recorded"
	}
	return strconv.FormatBool(*value)
}

func reviewProvenance(value string) string {
	if value == "" {
		return "Not recorded"
	}
	return reviewText(value)
}

func (check reviewCheck) value() string {
	for _, value := range []string{check.Conclusion, check.State, check.Status} {
		if value != "" {
			return value
		}
	}
	return ""
}

func (check reviewCheck) linkedName() string {
	name := check.Name
	if name == "" {
		name = check.Context
	}
	if name == "" {
		name = "Unnamed check"
	}
	if check.WorkflowName != "" {
		name = check.WorkflowName + " / " + name
	}
	name = reviewText(name)
	for _, raw := range []string{check.DetailsURL, check.TargetURL} {
		if link, err := linkURL(raw); err == nil {
			return "[" + name + "](" + link + ")"
		}
	}
	return name
}

func countReviewChecks(checks []reviewCheck) string {
	if checks == nil {
		return "Checks unavailable"
	}
	if len(checks) == 0 {
		return "No checks reported"
	}
	counts := map[string]int{}
	for _, check := range checks {
		counts[outcomeLabel(check.value())]++
	}
	var parts []string
	for _, outcome := range []struct{ label, countLabel string }{
		{"Success", "succeeded"}, {"Failure", "failed"}, {"Pending", "pending"},
		{"Action required", "action required"}, {"Cancelled", "cancelled"},
		{"Neutral", "neutral"}, {"Skipped", "skipped"}, {"Stale", "stale"}, {"Unknown", "unknown"},
	} {
		if n := counts[outcome.label]; n != 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, outcome.countLabel))
		}
	}
	return strings.Join(parts, ", ")
}

func outcomeLabel(value string) string {
	outcome := "Unknown"
	switch value {
	case "SUCCESS":
		outcome = "Success"
	case "FAILURE", "ERROR", "TIMED_OUT", "STARTUP_FAILURE":
		outcome = "Failure"
	case "ACTION_REQUIRED":
		outcome = "Action required"
	case "CANCELLED":
		outcome = "Cancelled"
	case "NEUTRAL":
		outcome = "Neutral"
	case "SKIPPED":
		outcome = "Skipped"
	case "STALE":
		outcome = "Stale"
	case "PENDING", "EXPECTED", "QUEUED", "IN_PROGRESS", "REQUESTED", "WAITING", "PENDING_DEPLOYMENT":
		outcome = "Pending"
	}
	return outcome
}

func reviewOutcome(value string) string {
	outcome := outcomeLabel(value)
	switch outcome {
	case "Success":
		return "✅ Success"
	case "Failure":
		return "❌ Failure"
	case "Pending":
		return "⏳ Pending"
	}
	return outcome
}
