# ADR 0002. Internal package boundaries

- Status: Proposed
- Date: 2026-12-06

## Context

The `get` command and the offline summary both resolve PR links within a
Dashboard repository. The summary imported the GitHub client package to do
this. The update target resolver in [PR #147] also needs to check repository
names before inspecting manifest contents.

## Decision drivers

- Keep local parsing and rendering separate from authentication and HTTP.
- Preserve CLI inputs, JSON output, and validation at each trust boundary.
- Keep package names tied to concrete responsibilities and use existing test seams.

## Considered options

- Keep link parsing in `github`. This is easy to find, but makes the offline
  summary import a package that also handles credentials and HTTP.
- Give repository names and links separate packages. Both are used to identify
  GitHub resources, and the current implementation fits in one package.
- Extract generic layers for commands, models, and integrations. The current
  features have specific responsibilities, and most output types have only
  one owner.

## Decision

Keep the CLI entry point at the module root. Place application packages under
`internal`. Group repository name validation and issue and PR link parsing in
`githubref`. The name follows PR #147 and refers to GitHub resource identifiers.
Git branch and tag refs fall outside its scope.

Use `ValidRepository` for caller-supplied owner and repository names. For saved
or returned URLs, preserve the separate escaped-path checks and same-repository
requirements in the link parsers. These contexts accept different inputs.

Keep request construction, credentials, response handling at the API boundary,
and retry primitives in `github`. Keep the `githubClient` interface in
`command`, which consumes it and supplies fakes in tests. Command code validates
metadata against the request, coordinates collection, and owns the CLI JSON
envelopes. Dashboard parsing and summary rendering have their own packages.

## Consequences

The summary can check GitHub links with only the identifier package.
Current transport and offline tests continue to exercise their original
contracts. The link tests live beside the link parsers.

Place manifest parsing and update target resolution with the feature that uses
them. Add evidence clients when their operations are needed. Keep version
evaluation and review aggregation with the code that interprets those results.
When a workflow grows beyond command orchestration, give it a feature package
and define any required interfaces where that workflow consumes them.

## References

- [Go module layout](https://go.dev/doc/modules/layout) describes a root command
  with implementation in internal packages.
- [Go interface guidance](https://go.dev/wiki/CodeReviewComments#interfaces)
  places interfaces with their consumers.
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
