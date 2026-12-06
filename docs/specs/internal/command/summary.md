# Dashboard summary

Use `renodash summary` to review a saved Dashboard snapshot in Markdown.

## Input and validation

The command reads one JSON object from standard input. Use the output of `renodash get`, with or without PR metadata.
The object must contain Dashboard source metadata and an issue URL. Any included pull request (PR) must have a number and URL.
The `source.issue_url` field must use an absolute HTTP or HTTPS URL without credentials.
GitHub.com issue URLs must follow the [issue URL rules](get.md#issue-url-rules) and match `source.issue_number`.
With a valid GitHub.com issue URL, each `pull_requests[].url` can use any form allowed by the [GitHub PR link rules](pr.md#link-resolution).
Resolve relative PR URLs against the Dashboard repository and require every PR URL to match its recorded PR number.
For other issue hosts, each `pull_requests[].url` must use an absolute HTTP or HTTPS URL without credentials.
Use `--help` or `-h` alone to print usage.
Use `--output github-actions-summary` to publish the report in a GitHub Actions step.
Other output names and positional arguments cause an error.

## Behavior

The report opens with the Dashboard repository when known, the issue link, and the fetch time.
The overview shows counts for candidates, linked PRs, bulk actions, and unknown controls.
When recorded, the PR metadata retrieval status appears under these counts.
A partial status points readers to Dashboard snapshot details for retrieval errors.
Count each valid linked PR number once, including PRs whose metadata could not be retrieved.
An empty `items` array shows zero and “No update candidates”.
A missing or null `items` field shows “Not recorded” for the count and “Candidates not recorded” in the candidate section.

Candidate rows show the update title, Dashboard action, linked PR, and check counts.
The Dashboard action comes from the saved candidate.
Render inline Markdown link labels as plain title text.
Resolve candidate links using the same GitHub repository and PR number rules as `get`.
Invalid references, including those marked `invalid_link`, appear as escaped text.
Show “No linked PR” when the snapshot records no PR reference.
Show “Checks unavailable” when PR metadata or its check list is unavailable, and “No checks reported” for a retrieved empty list.
Count recognized outcomes separately, including pending, neutral, and skipped, and group unrecognized values as unknown.

Each PR section shows state, merge observations, and one row per check.
Use the check name as a link when a valid details URL is available.
Prefix the name with the workflow name when present.
Show check outcome labels with icons for success, failure, and pending.
Keep any observed value that adds information to the label in the collapsible PR metadata.
Put the draft flag, head SHA, PR timestamps, and recorded check start times in collapsible details.
Dashboard snapshot details contain the issue update time, candidate section, branch and checkbox observations, and Dashboard controls.
Show missing verification fields as “Not recorded”.
Include retrieval errors in the collapsible Dashboard snapshot details with the original identifiers and retry information.
Check results describe observations from the saved snapshot.

## Output and failures

By default, the command writes Markdown to standard output. It requires no network access or GitHub credentials.
The `github-actions-summary` output appends the rendered Markdown to the file named by `GITHUB_STEP_SUMMARY` without writing to standard output.
If the file has content, the command adds enough newlines to separate it from the report with a blank line.
The existing content, separator, and report must fit within the 1 MiB limit for the current step.
An unset or empty destination, a size over the limit, or a file error returns exit code 1 and a diagnostic on standard error.
Run one writer at a time for the step file. A write failure can leave part of the report in the file.
An empty candidate list or a partial snapshot can produce a report successfully.
Untrusted text is escaped for Markdown. Link destinations escape ampersands to preserve URL query separators and literal character references. Invalid input fails before any Markdown is written.
Input and output errors use the normal command exit codes and diagnostics.

## Implementation and test evidence

The [summary command](../../../../internal/command/summary.go) uses the [review renderer](../../../../internal/summary/review.go) for both outputs.
The [Job Summary writer](../../../../internal/adapters/githubsummary/job_summary.go) checks the size and appends the report.
The [command tests](../../../../internal/command/summary_test.go) cover saved results, help, escaping, and invalid input.
The [Job Summary output tests](../../../../internal/command/summary_output_test.go) compare file output with standard output and check that invalid input leaves the file intact.
The [writer tests](../../../../internal/adapters/githubsummary/job_summary_test.go) cover Markdown separators, the size limit, and destination errors.
