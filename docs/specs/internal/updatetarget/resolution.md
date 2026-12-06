# Dependency update target resolution

Future evidence adapters can use this internal resolver to identify declared Go module version changes in a pull request (PR).

## Input and validation

Pass the repository as `owner/repo`, a positive PR number, the full 40-character base and head commit SHAs, and the changed dependency files.
The repository identifier uses the [same name rules as CLI issue references](../command/validation.md).
Each file has a unique repository-relative path and two byte slices with the contents from those commits.
A nil slice means the snapshot is unavailable or the file is absent at that revision.
The caller discovers the changed paths and retrieves regular file contents by immutable SHA.
For a PR diff, use the merge base as the comparison base. The caller verifies that the paths and snapshots belong to the same comparison.
The resolver returns an error and no result for invalid repository, PR, SHA, or path input, including duplicate paths.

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
An empty replacement destination makes the manifest invalid.
A change to the replacement directives also produces a file-level limitation, even when no declared dependency matches a changed directive.
The resolver leaves a whole file unresolved when either snapshot is missing, the parser rejects its contents, or both snapshots declare different main module paths.
Duplicate requirements or replacement keys leave that file unresolved. Other supplied files can still produce targets.
A supplied manifest with another basename produces an unsupported-manifest result.
An empty file list or a valid comparison without target changes returns an empty target list (`"targets": []`).
Callers track file discovery separately so they can distinguish an empty comparison from a discovery failure.
If a known file lacks a snapshot, pass a nil snapshot for that revision to preserve the file-level limitation.
An empty target list describes the supplied comparison and carries no vulnerability assessment.

## Scope and provenance

The module path identifies the declared Go package ecosystem entry. The current input contains no distribution metadata.
This comparison covers declarations in the supplied files. Toolchain changes, `go.sum`, workspace overrides, exclusions, vendoring, and transitive version selection are outside this scope.
The resolver reads bytes in memory and performs no file access, network requests, package installation, or code execution.
Callers control where results are stored or shared. Treat paths, module identities, and other values from PR inputs as untrusted data when rendering or publishing results.
The internal result can be serialized for development and testing. Existing CLI outputs keep their current contracts.

## Implementation and test evidence

- [Resolver](../../../../internal/updatetarget/resolve.go)
- [Offline regression tests](../../../../internal/updatetarget/resolve_test.go)
- [Dependency review evidence guidance](../../../dependency-review.md)
