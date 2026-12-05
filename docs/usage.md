# Usage

renodash parses saved Markdown or fetches and parses a GitHub issue. See the [JSON and parsing reference](specs/internal/dashboard/dashboard.md) for output fields and supported input.

## Choose a command

| Task | Command | Requirements |
| --- | --- | --- |
| Parse a saved Dashboard | `renodash parse < dashboard.md` | A local Markdown file; no network or authentication |
| Fetch and parse an issue | `renodash get OWNER/REPO#ISSUE_NUMBER` | GitHub authentication and issue read access |
| Include linked pull request (PR) states and checks | `renodash get --with-pr-metadata OWNER/REPO#ISSUE_NUMBER` | The `get` requirements plus read access to linked PR metadata and checks |
| Review saved Dashboard JSON | `renodash summary < dashboard.json` | A saved `get` result |
| Inspect one pull request | `renodash pr OWNER/REPO#PR_NUMBER` | GitHub authentication and read access to PR metadata and checks |

Replace `OWNER/REPO#ISSUE_NUMBER` with the Dashboard's repository and issue number.
These commands extract information. They do not change checkboxes, create PRs, or apply updates.

The Dashboard commands share a parser. `get` fetches the issue body first; `parse` reads it from standard input.
Both write JSON. Use `--with-pr-metadata` to include linked PR states and checks.

```mermaid
flowchart LR
    Issue[GitHub issue] --> Get[get via REST]
    Get --> Parser[Dashboard parser]
    File[Saved Markdown] --> Parse[parse via standard input]
    Parse --> Parser
    Parser --> JSON[JSON output]
    Saved[Saved get JSON] --> Summary[summary via standard input]
    Summary --> Markdown[Markdown report]
```

## Installation

To install from source, use Go 1.27 or later and run this from the repository root:

```sh
go install .
```

The binary is installed in `GOBIN`, or `GOPATH/bin` if `GOBIN` is unset. The default is usually `$HOME/go/bin`. Add the appropriate directory to your `PATH`; use `go env GOBIN GOPATH` to check the configured paths.

To install the latest release without checking out the repository:

```sh
go install github.com/gkzz/renodash@latest
renodash version
```

To install without Go, download the archive for your OS and CPU from [GitHub Releases](https://github.com/gkzz/renodash/releases), extract it, and place the binary on your `PATH`. Releases include a SHA-256 `checksums.txt` file.

## Fetch a GitHub issue

`get` needs credentials with read access to the issue and any linked PRs you request.
For interactive local use, you can sign in through your browser with GitHub CLI (`gh`).
This flow saves your login and requires no personal access token (PAT) setup.
To use a saved login, unset `GH_TOKEN` and `GITHUB_TOKEN` in your shell before signing in.

```sh
gh auth login --hostname github.com --web
gh auth status --hostname github.com
renodash get OWNER/REPO#ISSUE_NUMBER
```

You can run `get` locally or in CI without `gh` by setting `GH_TOKEN` or `GITHUB_TOKEN`.
`get` checks `GH_TOKEN`, then `GITHUB_TOKEN`, then the saved `gh` login.
Issue and linked PR requests use the same token. If GitHub rejects it, `get` does not fall back to another credential.
Both requests connect directly to `api.github.com` and ignore proxy environment variables.

The `source` object records the issue URL, fetch time, and issue update time.

Add `--with-pr-metadata` to fetch states, mergeability, and CI checks of PRs linked from the Dashboard.

```sh
renodash get --with-pr-metadata gkzz/renodash#5
```

The `pull_requests` array contains each linked PR in the same repository, in first-seen order.
PRs are fetched one at a time. Temporary failures may be retried.
Each PR includes `fetched_at`, the time its response was received.
Merge states and successful checks alone do not prove that a PR is ready to merge.

See [PR output fields](specs/internal/command/pr.md#linked-pull-request-metadata) for details.

### Keep results when a PR fails

Add `--allow-partial` to keep successful PRs and report failed requests:

```sh
renodash get --with-pr-metadata --allow-partial gkzz/renodash#5
```

| Result | `retrieval.status` | Exit code |
| --- | --- | --- |
| All linked PRs fetched, or no linked PRs | `complete` | `0` |
| Some or all PRs failed | `partial` | `0` |
| Dashboard failure, invalid input, cancellation, or command timeout | No result JSON | `1` |

Read `retrieval.errors` for failed resources and attempt counts.
Without `--allow-partial`, a final PR failure returns exit code `1` without result JSON.
Temporary Dashboard and PR failures, including response body timeouts, get up to three attempts. The five-minute limit covers Dashboard fetching, PR requests, and retry waits.
It starts after target validation. Stdin reading waits for EOF and has no time limit.

GitHub issue responses and individual PR response pages have an 8 MiB body limit.
An oversized response fails with `response_too_large`.

### Read a target from stdin

Put one reference, such as `gkzz/renodash#5`, in `target.txt`:

```sh
renodash get --with-pr-metadata --allow-partial --stdin < target.txt
```

- Plain `renodash get --stdin` also works.
- Do not supply a positional target with `--stdin`.
- The input limit is 4096 bytes, including spaces and a final newline.
- Agents should send target data through their execution tool's stdin, without building a shell command from it.

See [Retries and partial results](specs/internal/command/retrieval.md) for input rules, retry limits, and errors.

### GitHub Actions permissions

For `--with-pr-metadata`, start with these read permissions and set `GH_TOKEN` to `${{ github.token }}` in the step environment:

```yaml
permissions:
  contents: read
  issues: read
  pull-requests: read
  checks: read
  statuses: read
```

`issues` covers the Dashboard, `pull-requests` covers PR metadata, and `checks` and `statuses` cover the two kinds of CI results.
See GitHub's [workflow permissions reference](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#permissions).
A successful plain `get` does not verify access to PR checks.
The workflow token is scoped to its repository; use a token with access to the target repository for cross-repository requests.

#### Call the reusable Dashboard review

Create a workflow under `.github/workflows/` in the repository that owns the Dashboard.
Replace `RENODASH_COMMIT_SHA` with a full commit SHA that includes the reusable workflow.
Set `dashboard_issue` to your Dashboard issue number and run the workflow manually from the Actions tab.
The calling job grants the read permissions because a reusable workflow cannot increase the caller's token permissions.

```yaml
name: Review the Renovate Dashboard
on: workflow_dispatch

jobs:
  review:
    permissions:
      contents: read
      issues: read
      pull-requests: read
      checks: read
      statuses: read
    uses: gkzz/renodash/.github/workflows/dashboard-review.yml@RENODASH_COMMIT_SHA
    with:
      dashboard_issue: '5'
```

The workflow uses `--without-workflow-name`. With the permissions above, that mode retrieved Actions checks and external commit statuses in a private repository.
If individual PR requests fail, the Job Summary shows the available observations and records the retrieval errors under **Dashboard snapshot details**.
Set `require_ci_evidence: true` to check permissions with a Dashboard that has both CI result types.
This mode fails the job after publishing the summary if PR retrieval is incomplete or either CI result type is missing.

#### Review Dashboards across repositories

> [!IMPORTANT]
> Job Summaries appear in the caller repository and can contain information from private target repositories.
> When reviewing a private repository, limit access to the workflow run and its report to the intended audience.
>
> The caller selects target repositories, configures token permissions, and controls report visibility.

Set `dashboard_repository` to an `OWNER/REPO` value and pass the issue number in `dashboard_issue`.
Store a read-only credential in the caller repository's Actions secrets as `DASHBOARD_REVIEW_TOKEN`.
Give the credential access to the target repository with the read permissions listed above.
Pass the stored credential to the reusable workflow as `dashboard_token`.
When the target is the caller repository, the workflow uses the caller's `GITHUB_TOKEN`.

Create the following workflow under `.github/workflows/` in the caller repository.
Replace `RENODASH_COMMIT_SHA` with a full commit SHA that includes cross-repository support.
Replace `OWNER/REPO` and `'5'` with the target repository and its Dashboard issue number.

```yaml
name: Review an external Renovate Dashboard
on: workflow_dispatch

jobs:
  review:
    permissions:
      contents: read
      issues: read
      pull-requests: read
      checks: read
      statuses: read
    uses: gkzz/renodash/.github/workflows/dashboard-review.yml@RENODASH_COMMIT_SHA
    with:
      dashboard_repository: OWNER/REPO
      dashboard_issue: '5'
    secrets:
      dashboard_token: ${{ secrets.DASHBOARD_REVIEW_TOKEN }}
```

To review several Dashboards in one run, add `strategy.matrix.include` to the calling job.
List one repository and issue number per entry, and pass them through `with`.
Use `fail-fast: false` so a failed review leaves the other matrix jobs running.
Each job publishes its own Summary.

#### Save the Dashboard snapshot

Set `upload_snapshot: true` under `with` to save `dashboard-with-prs.json` as an artifact in the caller's workflow run.
Snapshot uploads are off by default.
The JSON includes Dashboard data and any linked PR metadata that the workflow retrieved, even when some PR requests fail.

Anyone signed in to GitHub with read access to the caller repository can download the artifact.
Before enabling uploads for a private target, confirm that the caller repository's readers may access the snapshot.
The artifact uses the caller repository's Actions retention settings.
See [GitHub's artifact access guide](https://docs.github.com/en/actions/how-tos/manage-workflow-runs/download-workflow-artifacts)
and [artifact retention settings](https://docs.github.com/en/actions/how-tos/manage-workflow-runs/remove-workflow-artifacts#setting-the-retention-period-for-an-artifact).

### Filter candidates

With `jq`, you can display just the candidates:

```bash
set -o pipefail
renodash get OWNER/REPO#ISSUE_NUMBER | jq '.items[]'
```

Run this pipeline in Bash. `pipefail` makes a fetch or parse failure produce a nonzero pipeline exit code. Dashboards change over time and may have no candidates.

## Review saved Dashboard JSON

Save a Dashboard snapshot with `get`, then turn it into a Markdown report with `summary`.

```sh
renodash get --with-pr-metadata --allow-partial 'gkzz/renodash#5' > dashboard.json
renodash summary < dashboard.json
```

Once you have the JSON file, you can run `summary` without GitHub credentials or network access.
The report includes fetch times, PR head commit SHAs, check outcomes, and any retrieval errors.
See the [summary specification](specs/internal/command/summary.md) for input requirements and check labels.

### Write to a GitHub Actions Job Summary

Run this command in a GitHub Actions step with a saved Dashboard snapshot.

```sh
renodash summary --output github-actions-summary < dashboard.json
```

This appends the report to the current step's summary without GitHub credentials or network access.
The 1 MiB limit applies to the step's existing summary, the separator, and the new report together.

## Inspect one pull request

Run `pr` to get details about a PR and check results for its current head commit.

```bash
renodash pr 'OWNER/REPO#PR_NUMBER'
```

You can also pass the GitHub PR URL. Use the same credentials as for `get`.
For each check in the results, `isRequired` shows whether GitHub requires it for that PR.
If an Actions check fails and has a `detailsUrl`, open it for more information.
Some required checks may still be waiting to report a result, so required-check coverage remains unknown.
See the [PR command specification](specs/internal/command/inspect-pr.md) for the output contract.

## Run in GitHub Actions

The [offline workflow](../.github/workflows/renodash.yml) tests the current PR's
renodash source. It runs only on pull requests when opened,
synchronized, reopened, or marked ready for review. It ignores only issue template
changes and `.github/pull_request_template.md`.

The workflow uses the same mise-locked Go version as the test workflow.
It installs the CLI and checks `parse` and the `get` error for missing credentials.
[Offline command tests](../testdata/pr-metadata/README.md#run-locally) serve Issue and linked PR fixtures over HTTP.
The workflow uses fixture tokens only. Checkout does not persist credentials,
and the workflow declares `permissions: {}`.

The Job Summary displays fixture candidates, PR states, and checks. Empty checks
are unknown, not success. PR metadata reflects fixture capture time, not current
GitHub state; `fetched_at` reflects test execution time. The workflow does not
perform live dependency review or make merge decisions. The `renodash-offline`
artifact stores the output JSON for 1 day.

For local fixture execution and summary rendering, see the [fixture instructions](../testdata/pr-metadata/README.md#run-locally).
The renderer labels input as saved snapshots, so use it only with offline fixture results.

Fixture refreshes are deliberate. Review their provenance, source URLs, capture
time, and captured versus synthetic data together. See the fixture README for
local execution and coverage limitations. Live review would require a separate
workflow that runs trusted code.

## Parse saved Markdown

`parse` reads Markdown from standard input. It needs neither a network connection nor GitHub authentication.
Run these examples from the repository root, where `testdata/renodash.md` is available:

```sh
renodash parse < testdata/renodash.md
renodash parse --format json < testdata/renodash.md
```

`--format` is optional; `json` is the only supported format. To run from source, use the following from the repository root:

```sh
go run . parse < testdata/renodash.md
```

The shell's `<` operator sends the file contents to standard input. It does not pass the filename as an argument.
The saved fixture produces five items, including a repeated PR link. Its `bulk_actions` and `unknown_controls` arrays are empty.
For example, the second entry in `items` is:

```json
{
  "action": "rebase",
  "branch": "renovate/fixture-51",
  "title": "[chore(deps): update toolchain](../pull/51)",
  "section": "Open",
  "checked": false,
  "pr_link": "../pull/51"
}
```

This is one item, not the complete output. `checked: false` records the unchecked box in the input.
`action: "rebase"` describes the Dashboard control; parsing does not perform a rebase.
The fixture is saved test data, not a report of current GitHub state.

### Output and exit codes

See [output conventions](specs/internal/dashboard/dashboard.md#output-conventions) for JSON output, diagnostics, and exit codes.

## Troubleshooting

| Symptom | What to check |
| --- | --- |
| `renodash` is not found | Check that the installation directory is on your `PATH`. |
| `get` fails to fetch the issue | Check the issue reference and the selected token’s read permissions. For a saved login, run `gh auth status`. |
| `items` is empty | Check whether the Dashboard has candidates in a [supported section](specs/internal/dashboard/dashboard.md#supported-controls-and-sections). |
| An unsupported-control warning appears | Warnings quote and escape the control. Inspect `unknown_controls` and the original body. Do not treat an unknown control as a supported action. |
| Expected `research` is missing | Check `renodash version` and the [supported title formats](specs/internal/dashboard/research.md). |

Do not use output from a failed command for research. Resolve the error reported on standard error, then rerun the command. Saved Markdown can be parsed again with `parse`.

For `get` and `pr`, pass `--help` before or after the target to print usage without fetching.
Use `--` to end flag processing. Unknown flags cause an error.

Command help is also available:

```sh
renodash --help
renodash parse --help
renodash get --help
```

## Check the version

```sh
renodash version
go run . version
```

Run `go run . version` from the repository root. The command needs no standard input, makes no network requests, and changes no files.

A release prints `renodash v0.0.6`, using its installed version.
A development build prints `renodash dev` and includes a commit suffix when a SHA is available.

See [build information](development.md#build-information) for how the version, commit SHA, and `dirty` marker are determined.
