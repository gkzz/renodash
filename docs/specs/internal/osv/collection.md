# OSV evidence collection

The internal OSV adapter gathers advisory observations for declared Go module
versions in an [update target result](../updatetarget/resolution.md).

## Integration choice

| Approach | Trade-off |
| --- | --- |
| Direct HTTP | An HTTPS request to the public query endpoint supports a single package and version and returns full advisory metadata. The adapter owns pagination and response checks. |
| OSV Go bindings | The public bindings provide generated gRPC and Protobuf types. They add dependencies and still require a caller to handle pagination and partial results. |
| OSV-Scanner | The scanner accepts manifests and other project inputs. Its scanning workflow is broader than querying versions that the resolver has already identified. |

The adapter uses [POST /v1/query](https://google.github.io/osv.dev/post-v1-query/)
with Go's standard HTTP client. It adds no module or license dependencies.
[Batch queries](https://google.github.io/osv.dev/post-v1-querybatch/)
return advisory IDs and modification times and would require detail requests.

See the [Go bindings](https://pkg.go.dev/osv.dev/bindings/go/api),
[OSV-Scanner](https://github.com/google/osv-scanner), and
[Issue #80](https://github.com/gkzz/renodash/issues/80).

## Input and requests

`osv.Collect` takes a context and an `updatetarget.Result`.
It keeps the comparison SHAs, repository, PR number, and original targets.
It uses the resolver's package identity and does not read manifests itself.

For each resolved Go target, it checks both declared versions independently.
It sends the exact case-sensitive module path, ecosystem `Go`, and declared version.
It preserves the leading `v`, pseudo-version and prerelease suffixes, and
`+incompatible`. It rejects noncanonical versions and incompatible module paths
before querying. It relies on OSV's matching rules for version applicability.

Unresolved targets keep their resolution limitation. Unresolved targets and
unsupported ecosystems generate no requests. An invalid package and version
pair produces an unknown assessment for that side without a request.

Queries for the same package and version share an observation within one
collection. Targets remain in input order, each with its manifest path.
Advisories within each observation are ordered by OSV ID.

## Replies and partial results

The adapter follows page tokens, including tokens from pages with no advisory
records. It follows at most 16 pages, reads at most 4 MiB per page, and rejects
repeated tokens. A request can take at most 25 seconds and a paginated lookup
at most 60 seconds. The caller's context can set a shorter deadline.

An empty JSON object is a valid result with no matches.
Malformed responses and invalid records leave coverage incomplete.
Responses with duplicate top-level fields leave coverage incomplete.
Active records must identify the queried package and have a valid OSV advisory ID.
The adapter keeps the ID, OSV advisory URL, aliases, and modification time
when present. It excludes withdrawn records, which
[OSV normally filters](https://google.github.io/osv.dev/faq/#how-does-osvdev-handle-withdrawn-records)
from query results.

| Assessment | Meaning |
| --- | --- |
| `Affected` | OSV returned an active match for the query. A later page or another record may still fail. |
| `NoMatchInCheckedSources` | Every page completed and no active match was found. |
| `Unknown` | The adapter skipped the assessment or could not establish a match or a completed no-match result. |

An observation records its original version, whether the lookup completed,
and its limitation if it did not. Attempted lookups record a UTC observation
time. Known matches remain visible alongside limitations.

| Collection status | Meaning for supplied targets |
| --- | --- |
| `complete` | Every side completed, or the input contained no targets. |
| `partial` | At least one side did not complete, and at least one observation reports a match or a completed no-match. |
| `failed` | At least one side did not complete, and all observations are unknown. |

Skipped sides count as incomplete.

An empty target list carries no vulnerability assessment. The caller tracks
PR discovery and snapshot retrieval coverage. A completed OSV lookup does not
establish effective dependency versions, runtime use, reachability,
exploitability, or merge readiness.

## Information sent to OSV

Requests contain only the ecosystem, module name, version, and any continuation
token. Repository identity, PR number, SHAs, paths, source contents, and
GitHub credentials stay out of the request. The client follows no redirects
and includes no response body or package details in failure codes.

Module names and versions can be sensitive. The caller decides which identities
can be shared before invoking the adapter. Existing CLI commands do not invoke
it. Snapshot retrieval, CLI integration, and report rendering are separate work.
