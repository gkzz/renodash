# ADR 0002. Internal package boundaries

- Status: Accepted
- Date: 2026-12-06
- Approval: [PR #147 Notes](https://github.com/gkzz/renodash/pull/147#notes)

## Context

Before [PR #148], the offline summary imported the GitHub client package to
resolve PR links within a Dashboard repository. The update target resolver
in [PR #147] also needs to check repository names before parsing manifests.

## Decision drivers

- Keep local parsing and rendering separate from authentication and HTTP.
- Preserve CLI inputs, JSON output, and validation at each trust boundary.
- Keep package names tied to concrete responsibilities and use existing test seams.

## Considered options

- Keep link parsing in `github`. This is easy to find, but makes the offline
  summary import a package that also handles credentials and HTTP.
- Give repository names and links separate packages. Both are used to identify
  GitHub resources, and the current implementation fits in one package.
- Use `githubref`. In Git and the GitHub API, ref can mean a branch or tag reference.
- Use `ghrepo`. GitHub CLI uses this short name. The `github` prefix matches
  the existing package name in renodash and makes both packages easy to find.
- Rename `github` to `githubapi`. The current name is familiar to callers and
  the development guide identifies it as the API client.
- Group the packages under `internal/github/api` and `internal/github/repo`.
  Two flat packages are easy to find by import name. Revisit grouping when
  new GitHub packages share a clear boundary and grouping
  would make them easier to discover.
- Extract generic layers for commands, models, and integrations. The current
  features have specific responsibilities, and most output types have only
  one owner.

## Decision

Keep the CLI entry point at the module root. Place application packages under
`internal`. Group repository name validation and issue and PR link parsing in
`githubrepo`. The name identifies the common subject of these operations:
GitHub repositories and links to resources within them.

Use `ValidFullName` for caller-supplied owner and repository names. Link parsers
check escaped paths separately to reject encoded separators and dot segments
while preserving the accepted URL formats. PR links must resolve within the
specified repository.

Keep HTTP requests, credentials, API response models, and retries in `github`.
Git branch and tag management and update target resolution are outside
`githubrepo`'s scope. Keep the `githubClient` interface in
`command`, which consumes it and supplies fakes in tests. Command code validates
metadata against the request, coordinates collection, and owns the CLI JSON
envelopes. Dashboard parsing and summary rendering have their own packages.

### Adapter packages (proposed in [PR #150])

Group concrete evidence and output adapters under `internal/adapters/`.
Give each adapter its own Go package.
This directory groups adapters by responsibility. Each package can expose its
own API without a shared adapter interface or registry.

Keep evidence collection, report rendering, and output delivery as separate
responsibilities. Introduce shared abstractions when concrete implementations
show a need for them.

## Consequences

The summary can check GitHub links with only the identifier package.
Current transport and offline tests continue to exercise their original
contracts. The link tests live beside the link parsers.

Keep manifest parsing in `updatetarget`. It takes snapshots from its caller
and reuses `githubrepo` for repository names. Snapshot retrieval belongs to
the caller. See the [resolution contract](../specs/internal/updatetarget/resolution.md).
Add evidence clients when their operations are needed. Keep version
evaluation and review aggregation with the code that interprets those results.
Move a workflow into a feature package when it needs to run outside the CLI
or when coordinating two or more services requires its own failure or retry
policy. Define any required interfaces where that workflow consumes them.

## References

- [Go module layout](https://go.dev/doc/modules/layout) describes a root command
  with implementation in internal packages.
- [Go interface guidance](https://go.dev/wiki/CodeReviewComments#interfaces)
  places interfaces with their consumers.
- [Go package naming guidance](https://go.dev/blog/package-names) explains
  how package names and exported names work together.
- [GitHub's Git references API](https://docs.github.com/en/rest/git/refs)
  uses refs for Git object references, including branches and tags.
- [GitHub CLI repository identifiers](https://github.com/cli/cli/blob/trunk/internal/ghrepo/repo.go)
  provide repository parsing and an identifier interface that
  [API queries](https://github.com/cli/cli/blob/trunk/api/queries_repo.go) consume.
- [Kubernetes staged modules](https://github.com/kubernetes/kubernetes/tree/master/staging/src/k8s.io)
  illustrate how a project can give reusable APIs their own distribution boundary.
- [OpenTofu addresses](https://github.com/opentofu/opentofu/tree/main/internal/addrs)
  and [Terraform addresses](https://github.com/hashicorp/terraform/tree/main/internal/addrs)
  group identifier logic by responsibility inside the application.
- [Prometheus PromQL parser](https://github.com/prometheus/prometheus/tree/main/promql/parser)
  groups parsing and its tests with the query language.
- [PR #147] and [Issue #80](https://github.com/gkzz/renodash/issues/80)
  describe the next resolution and evidence work.

[PR #147]: https://github.com/gkzz/renodash/pull/147
[PR #148]: https://github.com/gkzz/renodash/pull/148
[PR #150]: https://github.com/gkzz/renodash/pull/150
