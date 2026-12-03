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

	"github.com/gkzz/renodash/internal/github"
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
	repo, ok := github.IssueRepository(snapshot.Source.IssueURL, snapshot.Source.IssueNumber)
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

	var report bytes.Buffer
	fmt.Fprintln(&report, "## Renovate Dependency Dashboard review")
	fmt.Fprintln(&report, "\nObservations from saved Dashboard JSON.")
	fmt.Fprintf(&report, "\n- **Issue:** [#%d](%s)\n- **Dashboard fetched at:** %s\n- **Dashboard updated at:** %s\n- **Candidates:** %s\n- **Bulk actions:** %d\n- **Unknown controls:** %d\n",
		snapshot.Source.IssueNumber, issueURL, reviewText(snapshot.Source.FetchedAt),
		reviewProvenance(snapshot.Source.IssueUpdatedAt), candidateCount, len(snapshot.BulkActions), len(snapshot.UnknownControls))

	fmt.Fprintln(&report, "\n### Update candidates")
	switch {
	case snapshot.Items == nil:
		fmt.Fprintln(&report, "\nCandidates not recorded.")
	case len(snapshot.Items) == 0:
		fmt.Fprintln(&report, "\nNo candidates.")
	default:
		fmt.Fprintln(&report, "\n| Section | Action | Title | Checked | Branch | PR |\n| --- | --- | --- | --- | --- | --- |")
		invalidLinks := make(map[string]bool)
		if snapshot.Retrieval != nil {
			for _, failure := range snapshot.Retrieval.Errors {
				if failure.Code == "invalid_link" {
					invalidLinks[failure.Link] = true
				}
			}
		}
		for _, item := range snapshot.Items {
			fmt.Fprintf(&report, "| %s | %s | %s | %s | %s | %s |\n",
				reviewText(item.Section), reviewText(item.Action), reviewText(item.Title),
				reviewFlag(item.Checked), reviewProvenance(item.Branch), reviewCandidatePR(item.PRLink, repo, invalidLinks[item.PRLink]))
		}
	}
	if err := renderReviewPRs(&report, snapshot.PullRequests, repo); err != nil {
		return err
	}
	fmt.Fprintln(&report, "\nCheck results are observations, not merge approval.")
	if snapshot.Retrieval != nil {
		fmt.Fprintln(&report, "\n### PR metadata retrieval")
		fmt.Fprintf(&report, "\n- **Status:** %s\n", reviewText(snapshot.Retrieval.Status))
		if len(snapshot.Retrieval.Errors) > 0 {
			fmt.Fprintln(&report, "\n| Resource | Repository | PR | Source link | Error code | Attempts | Retryable |")
			fmt.Fprintln(&report, "| --- | --- | --- | --- | --- | --- | --- |")
			for _, failure := range snapshot.Retrieval.Errors {
				number := "—"
				if failure.Number > 0 {
					number = fmt.Sprintf("#%d", failure.Number)
				}
				fmt.Fprintf(&report, "| %s | %s | %s | %s | %s | %d | %t |\n", reviewText(failure.Resource),
					reviewText(failure.Repository), number, reviewText(failure.Link), reviewText(failure.Code), failure.Attempts, failure.Retryable)
			}
		}
	}
	if _, err := report.WriteTo(w); err != nil {
		return fmt.Errorf("write Dashboard review: %w", err)
	}
	return nil
}

func renderReviewPRs(report *bytes.Buffer, prs *[]reviewPR, repo string) error {
	fmt.Fprintln(report, "\n### Linked pull requests")
	if prs == nil {
		fmt.Fprintln(report, "\nPR metadata was not retrieved.")
		return nil
	}
	if len(*prs) == 0 {
		fmt.Fprintln(report, "\nNo PR observations.")
		return nil
	}
	fmt.Fprintln(report, "\n| PR | Title | State | Draft | Mergeable | Merge state | Updated at | Fetched at | Head SHA | Checks |")
	fmt.Fprintln(report, "| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |")
	for _, pr := range *prs {
		if pr.Number <= 0 {
			return fmt.Errorf("missing PR number")
		}
		rawURL := pr.URL
		if repo != "" {
			resolved, number, err := github.ResolveDashboardPRLink(rawURL, repo)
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
		fmt.Fprintf(report, "| [#%d](%s) | %s | %s | %s | %s | %s | %s | %s | %s | %s |\n",
			pr.Number, prURL, reviewText(pr.Title), reviewText(pr.State), reviewFlag(pr.IsDraft),
			reviewProvenance(pr.Mergeable), reviewProvenance(pr.MergeStateStatus), reviewProvenance(pr.UpdatedAt),
			reviewProvenance(pr.FetchedAt), reviewProvenance(pr.HeadSHA), reviewChecks(pr.Checks))
	}
	return nil
}

func reviewCandidatePR(raw, repo string, invalid bool) string {
	if repo == "" || invalid {
		return reviewProvenance(raw)
	}
	destination, _, err := github.ResolveDashboardPRLink(raw, repo)
	if err != nil {
		return reviewProvenance(raw)
	}
	if link, err := linkURL(destination); err == nil {
		return "[" + reviewText(raw) + "](" + link + ")"
	}
	return reviewProvenance(raw)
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

func reviewChecks(checks []reviewCheck) string {
	if checks == nil {
		return "Not retrieved"
	}
	if len(checks) == 0 {
		return "Unknown (no checks returned)"
	}
	rows := make([]string, 0, len(checks))
	for _, check := range checks {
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
		value := check.Conclusion
		if value == "" {
			value = check.State
		}
		if value == "" {
			value = check.Status
		}
		rows = append(rows, reviewText(name)+": "+reviewOutcome(value)+reviewCheckDetails(check))
	}
	return strings.Join(rows, "<br>")
}

func reviewCheckDetails(check reviewCheck) string {
	for _, raw := range []string{check.DetailsURL, check.TargetURL} {
		if raw != "" {
			if link, err := linkURL(raw); err == nil {
				return " [details](" + link + ")"
			}
		}
	}
	if check.StartedAt != "" && check.StartedAt != "0001-01-01T00:00:00Z" {
		return " (started at " + reviewText(check.StartedAt) + ")"
	}
	return ""
}

func reviewOutcome(value string) string {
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
	if value != "" {
		outcome += " (" + reviewText(value) + ")"
	}
	return outcome
}
