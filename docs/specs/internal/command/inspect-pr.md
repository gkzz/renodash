# Inspect a pull request

Use the `pr` command to get check results directly from a GitHub pull request (PR).
You can run it without a Renovate Dependency Dashboard.

## Input and validation

See [dispatch and help](run.md#dispatch-and-help) for flag rules.

Pass one reference in the form `OWNER/REPO#PR_NUMBER` or `https://github.com/OWNER/REPO/pull/PR_NUMBER`.
Use a positive pull request number. GitHub.com is the only supported host.
The largest PR number the GitHub GraphQL API accepts is 2,147,483,647, the limit of its signed 32-bit `Int` type.
If renodash sends a larger number, the API rejects it.

## Behavior

The command uses the same credentials, commit checks, and rules for fetching pages as [linked PR retrieval](../github/pr.md).
For each check run or external commit status that GitHub returns, GitHub reports whether the PR requires it.
Every page must report the same base branch. If the base branch changes during pagination, the command discards the results and reports `base_changed`.

## Output and failures

The command returns one JSON object with [PR metadata](pr.md) and information about required checks.

- Each check includes `isRequired` as `true` or `false`. A missing or null value fails the fetch with `invalid_metadata`.
- `required_check_coverage` is `"unknown"` because the results may omit some required checks.

The check results apply only to the commit identified by `head_sha`.
If a test merge commit has a status, GitHub requires that commit to pass its checks.
Successful head checks alone leave merge readiness unknown. See [GitHub’s required status check guide](https://docs.github.com/en/pull-requests/how-tos/merge-and-close-pull-requests/troubleshooting-required-status-checks#conflicts-between-head-commit-and-test-merge-commit).
GitHub evaluates all applicable branch rules at merge time.
Invalid input or a failed fetch returns exit code 1 and an error message on standard error.

## Implementation and test evidence

- [PR command](../../../../internal/command/inspect_pr.go)
- [Command test](../../../../internal/command/inspect_pr_test.go)
