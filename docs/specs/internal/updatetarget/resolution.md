# Dependency update target resolution

Future evidence adapters can use this internal resolver to identify declared Go module version changes in a pull request (PR).

## Input and validation

Pass the repository as `owner/repo`, a positive PR number, the full 40-character base and head commit SHAs, and the changed dependency files.
The repository identifier uses the [same name rules as CLI issue references](../command/validation.md).
Each file has a unique repository-relative path and two byte slices with the contents from those commits.
The resolver returns an error and no result for invalid repository, PR, SHA, or path input, including duplicate paths.

### Snapshot retrieval

The caller discovers changed paths and retrieves regular file contents at the exact SHAs used for the comparison.
For a PR diff, use the comparison merge base as `BaseSHA` and the proposed commit as `HeadSHA`.
The current base branch tip may differ from the merge base.
The caller verifies that discovery and both snapshots use the same comparison.

| State | Caller and resolver responsibilities |
| --- | --- |
| File present | Pass non-nil bytes, including a non-nil empty slice for a zero-byte file. |
| File absent at the revision | Record confirmed absence for that path and SHA. Pass nil for that side of a known supported manifest. |
| Retrieval failed | Record the failure by path and SHA. Keep the known supported manifest in the input with nil on the failed side. |
| Invalid manifest | Pass the retrieved bytes. The resolver reports a limitation for the invalid side. A zero-byte `go.mod` is invalid. |
| Unsupported manifest | If supplied, the resolver reports `unsupported_manifest` from the path. Its contents are optional. |

The resolver uses nil to report `base_missing_manifest` or `head_missing_manifest`.
The caller keeps the distinction between confirmed absence and retrieval failure because the same limitation covers both.
The resolver compares byte slices so the caller can track retrieval details without passing them into the comparison.

## Behavior

The resolver compares `require` declarations in each `go.mod` by exact module path.
It supports direct and indirect requirements, canonical Go versions including pseudo-versions, and version changes that keep the same module path.
It processes nested manifests independently and reports results in file and package order.
A directness-only edit or an unchanged version with an unchanged replacement produces no target.

## Output and failures

Each result carries the PR, both SHAs, and the source file.
A `resolved` target has a Go module path and both declared versions.
An `unresolved` target gives a reason and includes versions only where the parser observed them.
Added and removed requirements appear separately, including major updates that change the module path.
If a replacement applies to either version, the resolver reports an unresolved target when the declared version or its applicable replacement changes.
An applicable local replacement allows a valid import path without a domain name. Other dependencies in that file remain eligible for resolution.
Go's manifest parser checks local replacement paths using the host operating system's rules.
For example, a replacement directory with Windows path separators can make the manifest invalid on Linux.
A malformed replacement source path or an empty destination makes the manifest invalid.
A versioned replacement destination must have a valid Go module path and a matching major version.
A change to the replacement directives also produces a file-level limitation, even when no declared dependency matches a changed directive.
The resolver leaves a whole file unresolved when either snapshot is missing, the parser rejects its contents, or both snapshots declare different main module paths.
Duplicate requirements or replacement keys leave that file unresolved. Other supplied files can still produce targets.
A supplied manifest with another basename produces an unsupported-manifest result.
An empty file list or a valid comparison without target changes returns an empty target list (`"targets": []`).
The caller uses the discovery result to distinguish no supported manifests from incomplete or failed discovery.
A failed discovery must be reported as incomplete coverage even if it yields no files.
A successful comparison with no target changes requires complete discovery and usable snapshots for the supported files being compared.
Keep resolved targets from usable files alongside limitations for other files.
Report coverage gaps even when some targets resolve. An empty target list carries no vulnerability assessment.

## Scope and provenance

The module path identifies the declared Go package ecosystem entry. The current input contains no distribution metadata.
This comparison covers declarations in the supplied files. Toolchain changes, `go.sum`, workspace overrides, exclusions, vendoring, and transitive version selection are outside this scope.
The result leaves effective versions selected by Minimal Version Selection, runtime usage, function reachability, and exploitability unassessed.
The resolver reads bytes in memory and performs no file access, network requests, package installation, or code execution.
Callers control where results are stored or shared. Treat paths, module identities, and other values from PR inputs as untrusted data when rendering or publishing results.
The internal result can be serialized for development and testing. Existing CLI outputs keep their current contracts.

Future evidence collectors can look up the current and proposed declared versions of each resolved target independently.
Use the [evidence guidance](../../../dependency-review.md#evidence-for-vulnerability-reports) for source provenance and assessment outcomes.

## Implementation and test evidence

- [Resolver](../../../../internal/updatetarget/resolve.go)
- [Offline regression tests](../../../../internal/updatetarget/resolve_test.go)
- [Dependency review evidence guidance](../../../dependency-review.md)
