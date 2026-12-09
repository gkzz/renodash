# Documentation

Guides, reference material, and development plans for renodash. Start with [Usage](usage.md).

## Usage and development

- [Usage](usage.md): installation, commands, troubleshooting, and version output
- [Dependency update review](dependency-review.md): cooldown, human approval, and evidence for update decisions
- [GitHub Actions dependency updates](actions-lock.md): lockfile updates and verification
- [Writing documentation](writing.md): English guidelines and textlint checks ([Japanese](writing.ja.md))
- [Development](development.md): environment setup, tests, and build information
- [Testing strategy](testing.md): Go conventions, offline fixtures, and test helpers
- [Architecture Decision Records](adr/README.md): technical decisions, alternatives, and their rationale
- [Specification and TDD workflow](tdd.md): behavior changes and a cancellation regression test walkthrough
- [Releasing](release.md): publishing, archives, PR labels, and release notes
- [Roadmap](ROADMAP.md): current focus and direction
- [Roadmap summary (Japanese)](ROADMAP.ja.md): current focus and future direction
- [Test fixtures](../testdata/README.md): snapshot sources and derived fixtures

## Specifications

Store behavior specifications under `docs/specs/`. Describe behavioral contracts and constraints rather than individual implementation files.
Prefer corresponding directory paths and names so people and agents can find specifications, implementation, and tests and understand change impact.
For example, `docs/specs/internal/command/validation.md` describes input checks in `internal/command`.
Treat structural symmetry as a convention for discoverability, not an invariant or a strict mapping of one specification to one source file.

- Keep a cohesive contract in one specification even when its implementation spans several files or packages. Link to related specifications and source files.
- Do not create specifications for test helpers or internal details solely to match source files.
- Do not create, split, or move files solely for symmetry. Keep existing structures when specifications, implementation, and tests are already easy to find.
- When these goals conflict, put correctness first, then cohesion, then discoverability, then symmetry.

Keep usage guides, development instructions, and plans outside `specs/`.
Start with the [specification template](templates/spec-template.md) and follow the [structure guidance](writing.md#behavior-specification-structure) when writing specifications.

| Specification | Implementation |
| --- | --- |
| [Command dispatch](specs/internal/command/run.md) | `internal/command/run.go`; process exit in `main.go` |
| [Dashboard parsing and JSON fields](specs/internal/dashboard/dashboard.md) | `internal/dashboard/parser.go`, `internal/dashboard/dashboard.go` |
| [Markdown parsing command](specs/internal/command/parse.md) | `internal/command/parse.go` |
| [Research context](specs/internal/dashboard/research.md) | `internal/dashboard/research.go` |
| [Input validation](specs/internal/command/validation.md) | `internal/command/validation.go` |
| [Dashboard fetching](specs/internal/command/get.md) | `internal/command/get.go`; exit handling in `internal/command/run.go` |
| [Retries and partial results](specs/internal/command/retrieval.md) | `internal/command/retrieval.go`, `internal/github/retry.go` |
| [Linked pull requests](specs/internal/command/pr.md) | `internal/command/pr.go` |
| [Single pull request inspection](specs/internal/command/inspect-pr.md) | `internal/command/inspect_pr.go` |
| [GitHub client](specs/internal/github/client.md) | `internal/github/issue.go`, `internal/github/client.go` |
| [GitHub PR transport](specs/internal/github/pr.md) | `internal/github/pr.go` |
| [Dependency update target resolution](specs/internal/updatetarget/resolution.md) | `internal/updatetarget/resolve.go` |
| [OSV evidence collection](specs/internal/adapters/osv/collection.md) | `internal/adapters/osv/collect.go`, `internal/adapters/osv/client.go` |
| [Version and build information](specs/internal/command/version.md) | `internal/command/version.go` |
| [Dashboard summary command](specs/internal/command/summary.md) | `internal/command/summary.go`, `internal/summary/review.go`, `internal/adapters/githubsummary/job_summary.go` |
| [Offline Actions Summary](specs/internal/summary/render.md) | `internal/summary/render.go` |

## Agent-assisted development

- [Repository planning skill](../.agents/skills/repo-gardener/SKILL.md): compare Discussion notes with existing Issues and PRs, then recommend the next PR
- [Documentation writing skill](../.agents/skills/docs-writing/SKILL.md): apply the writing guides when creating, updating, or reviewing documentation
- [Specification-driven TDD skill](../.agents/skills/tdd/SKILL.md): apply the repository's specification and TDD workflow when implementing features or fixing bugs

## Agent-assisted research

- [Dashboard skill example](../examples/skills/renodash-dashboard/SKILL.md): report `get` results and their provenance

- [Weekly review skill example](../examples/skills/renodash-weekly-review/SKILL.md): review explicit Dashboard targets with partial results and per-target errors

Copy the chosen example into your agent's skill directory, keeping its folder name.
See each skill's prerequisites before use.

The root README is also available in [Japanese](../readme_ja.md).
