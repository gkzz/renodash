# GitHub client

Fetch Dashboard issues through the GitHub REST API and pull requests (PRs) through GraphQL.
See [PR transport](pr.md) for GraphQL responses, check pages, and HTTP error classification.

## Transport choice

Use Go's `net/http` to share one HTTP client across REST and GraphQL and read HTTP status codes and rate-limit headers directly. GraphQL provides the same merge fields and combined list of check runs and commit statuses as GitHub CLI. The client normalizes those results to the existing JSON format.

The prototype matched selected fields for one issue and four PRs against GitHub CLI. Its library probes found that go-gh could invoke `gh` for keyring access. The high-level GraphQL call in go-gh omitted the response headers needed for retry waits. The go-github REST client could reject a later call locally after a rate limit. Using it would also require a separate GraphQL client for PRs. See the [prototype report](https://github.com/gkzz/renodash/blob/09c314de8882c8804b120743e82574636b5a867c/docs/research/github-native-api.md) for the comparisons and timing observations.

An offline CLI integration test verified issue and PR retrieval with an environment token and no `gh` on `PATH`. The test builds the CLI with `go build -overlay` to add a test transport for a local HTTPS server. A live Dashboard fetch without `gh` returned one linked PR and ten checks. The prototype's offline tests covered 101 checks across two pages. Live pagination at that size remains unverified. See [PR #128](https://github.com/gkzz/renodash/pull/128).

## Behavior

### Issue requests

- Send a GET request to `https://api.github.com/repos/OWNER/REPO/issues/NUMBER`.
- Send `X-GitHub-Api-Version: 2022-11-28` and `User-Agent: renodash`.
- Preserve repository casing and format numbers as decimal integers.
- Use standard TLS verification, ignore proxy environment variables, and reject redirects.
- Use HTTP/1.1 over TLS to keep credentials out of Go HTTP/2 debug logs.
- Return the HTTP 200 response body. The caller checks its metadata.

### Credentials

Check context cancellation before looking up credentials.
Use the first nonempty token from `GH_TOKEN`, `GITHUB_TOKEN`, or `gh auth token --hostname github.com`.
Trim surrounding whitespace.
Resolve the token on the first fetch and reuse it for issue and PR requests.
A rejected token ends the fetch.

### Deadlines and cancellation

The caller sets time limits. The client applies the request context to HTTP requests and saved login lookup.

| Scope | Time limit |
| --- | --- |
| Each Issue attempt | 30 seconds |
| Each PR attempt, including check pages | 30 seconds |
| Dashboard and all PR attempts together | 5 minutes |

- Each request inherits parent cancellation and earlier deadlines.
- Release each request context with `defer cancel()`.
- Reject data returned after cancellation or deadline expiry, even if the client reports success.
- Return client errors to the caller, which adds fetch context using `%w`.

See [Retries and partial results](../command/retrieval.md) for retry waits, signal handling, and partial output.

### Response size

Limit each REST response body and each GraphQL page read by the client to 8 MiB after decompression.
If a body exceeds this limit, discard it and return the non-retryable `response_too_large` category.

## Output and failures

### Issue errors

| Condition | Error |
| --- | --- |
| Missing credentials or HTTP 401 | Authentication guidance |
| HTTP 404 | `issue not found or inaccessible` |
| Other HTTP status | Shared [HTTP error category](pr.md) |
| Transport or body read timeout | `timeout` |
| Other transport failure | `GitHub issue request failed` |
| Other body read failure | `decode_error` |
| Oversized body | `response_too_large` |
| Canceled or expired context | The context error |

Issue errors omit credentials, response headers, and error response bodies.

## Implementation and test evidence

The unexported `githubClient` interface in [run.go](../../../../internal/command/run.go) supports three operations.

- `FetchIssue` fetches a Dashboard issue.
- `FetchPR` fetches metadata and checks for a linked PR.
- `FetchPRWithRequiredChecks` also requests whether GitHub requires each check for the PR. The [`pr` command](../command/inspect-pr.md) uses this operation.

`Run` uses [client.go](../../../../internal/github/client.go) for the shared REST and GraphQL transport.
Both APIs use the response limits and classification in [response.go](../../../../internal/github/response.go).

- [issue_test.go](../../../../internal/github/issue_test.go) checks credentials, request headers, HTTP errors, redirects, and context behavior.
- [github_client_test.go](../../../../internal/command/github_client_test.go) checks missing credentials and verifies that canceled requests discard successful responses.
- [client_test.go](../../../../internal/github/client_test.go) checks cancellation during saved login lookup.
- [pr_test.go](../../../../internal/github/pr_test.go) checks PR transport, including required-check values and invalid API responses.
- [inspect_pr_test.go](../../../../internal/command/inspect_pr_test.go) checks the output of the `pr` command across pages and rejects results when the head or base changes.
- [offline_get_test.go](../../../../internal/command/offline_get_test.go) checks command JSON with offline Issue and PR responses, including an actual CLI run without `gh`.
