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
Use `--help` or `-h` alone to print usage. Other arguments cause an error.

## Behavior

The report shows the Dashboard fetch time, last update time, update candidates, and counts for bulk actions and unknown controls.
An empty `items` array shows a count of zero and “No candidates.”
A missing or null `items` field shows “Not recorded” for the count and “Candidates not recorded.” in the candidate section.
Each candidate row shows its section, action, title, checkbox state, branch, and PR reference.
Candidate references in `items[].pr_link` can use relative links, which resolve against the saved issue URL.
Candidate links follow the same rules as `get`. They must point to a positive PR number in the Dashboard repository on HTTPS GitHub.
Invalid candidate links and references marked `invalid_link` appear as escaped text.
Each PR row shows its state, draft flag, mergeability, merge state, last update time, fetch time, head commit SHA, and observed checks.
Missing Dashboard update times, checkbox states, branches, PR references, draft flags, merge observations, timestamps, and head SHAs show as “Not recorded”.
Omitted or null checks show as “Not retrieved”. An empty check list shows as “Unknown (no checks returned)”.
Check outcomes distinguish success, failure, pending, and unknown.
Other recognized outcomes have their own labels, such as “Skipped”.
The report includes the observed value when available.
When recorded, the workflow name appears before the check name.
The report links to each check’s details when its URL is valid.
If the link is unavailable, it shows the check start time when recorded.
Check results describe the saved snapshot. The report reminds readers that check results are observations and provide no merge approval.
When present, retrieval status and individual errors appear with the repository, PR number or source link, error code, attempt count, and retryable flag.

## Output and failures

The command writes Markdown to standard output and requires no network access or GitHub credentials.
An empty candidate list or a partial snapshot can produce a report successfully.
Untrusted text is escaped for Markdown. Link destinations escape ampersands to preserve URL query separators and literal character references. Invalid input fails before any Markdown is written.
Input and output errors use the normal command exit codes and diagnostics.

## Implementation and test evidence

The [command dispatcher](../../../../internal/command/run.go) passes standard input and output to the [review renderer](../../../../internal/summary/review.go).
The [command tests](../../../../internal/command/summary_test.go) cover saved results, help, escaping, and invalid input.
