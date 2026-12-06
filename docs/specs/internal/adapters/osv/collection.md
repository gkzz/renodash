# OSV evidence collection

The internal OSV adapter gathers advisory observations for declared Go module
versions in an [update target result](../../updatetarget/resolution.md).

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

## Go version coverage

[OSV-Scanner issue #1754](https://github.com/google/osv-scanner/issues/1754)
describes an advisory range using repository tags that do not correspond to Go
versions for the declared module path. This data problem can also affect a direct
OSV package-version query. The
[Go vulnerability database](https://go.dev/doc/security/vuln/database#note-on-versions)
describes how reports may conservatively list all versions as affected when
mapping upstream versions to Go module versions fails.

At 15:03 UTC on December 6, 2026, a live `POST /v1/query` with ecosystem `Go`,
module `golang.org/x/text`, and version `v0.3.3-0.20191230102452-929e72ca90de`
returned eight advisory records in one page:

- `GHSA-5rcv-m4m3-hfh7`, `GHSA-69ch-w2m2-3vjp`, and `GHSA-ppp9-7jff-5vj2`
- `GO-2020-0015`, `GO-2021-0113`, `GO-2022-1059`, `GO-2026-5970`, and `GO-2026-6629`

At 15:05 UTC, a separate request to the same endpoint with only the corresponding
public commit, `929e72ca90deac4784bbe451caf10faa5b256ebe`, returned
`CVE-2020-14040`, `CVE-2020-28852`, `CVE-2021-38561`, and `CVE-2022-32149`
in one page. OSV uses commit queries for indexed Git ranges, which can cover
different records from package-version queries. See the
[OSV API query rules](https://google.github.io/osv.dev/post-v1-query/).

This observation supports retaining the exact declared package and version for
the existing query. Coverage still depends on OSV's indexed records and the
accuracy of their module identities and ranges. Treat a completed no-match as
an observation limited to that query and those sources. The adapter does not
resolve commits or infer a version from repository tags.

## Replies and partial results

The adapter follows page tokens, including tokens from pages with no advisory
records. It follows at most 16 pages, reads at most 4 MiB per page, and rejects
repeated tokens. A request can take at most 25 seconds and a paginated lookup
at most 60 seconds. The caller's context can set a shorter deadline.
Queries run sequentially. Callers should set a deadline for the entire collection
suited to their execution environment. When the context ends, the adapter
keeps completed observations and matches from earlier pages. Sides without
a cached observation or completed lookup remain incomplete. An incomplete
lookup with no matches is `Unknown`. Sides skipped after cancellation or a
deadline have no observation timestamp.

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

## Advisory counts

An advisory record has its own OSV ID and can carry aliases. An advisory
match is one active record returned for one queried module version. The same
record can match several versions, and records with different IDs can describe
the same vulnerability. A change from eight matching records to two
measures record counts. The adapter does not count unique vulnerabilities.
Before reporting that a record no longer applies, downstream comparisons must
account for incomplete lookups and limits in source coverage.

## Coverage boundaries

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
