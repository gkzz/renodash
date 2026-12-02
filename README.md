# renodash

[![Lint](https://github.com/gkzz/renodash/actions/workflows/lint.yml/badge.svg)](https://github.com/gkzz/renodash/actions/workflows/lint.yml)
[![Test](https://github.com/gkzz/renodash/actions/workflows/test.yml/badge.svg)](https://github.com/gkzz/renodash/actions/workflows/test.yml)

renodash extracts update candidates from Renovate's Dependency Dashboard and outputs JSON.

- Fetch a Dashboard from GitHub, or parse saved Markdown offline.
- Read update actions, branches, titles, and checkbox states.
- Get package names and versions for further research.
- Review saved Dashboard JSON in Markdown.

[Japanese](readme_ja.md)

## Installation

With Go 1.27 or later, run this from the repository root:

```sh
go install .
```

Add the installation directory to your `PATH`. Prebuilt binaries are available on [GitHub Releases](https://github.com/gkzz/renodash/releases). See the [usage guide](docs/usage.md#installation) for details.

## Quick start

[Authenticate with GitHub](docs/usage.md#fetch-a-github-issue), then fetch and parse an issue:

```sh
renodash get OWNER/REPO#ISSUE_NUMBER
```

Replace `OWNER/REPO#ISSUE_NUMBER` with your Dependency Dashboard issue.

Include states and continuous integration (CI) checks for pull requests (PRs) linked from the Dashboard:

```sh
renodash get --with-pr-metadata OWNER/REPO#ISSUE_NUMBER
```

Use `--allow-partial` to keep successful PRs when another PR fails.
Use `--stdin` to read one target from standard input. See the [usage guide](docs/usage.md#keep-results-when-a-pr-fails).

Parse a saved Dashboard Markdown file offline:

```sh
renodash parse < dashboard.md
```

Both commands output JSON with these fields:

- `items`: update candidates
- `bulk_actions`: actions for several updates
- `unknown_controls`: unsupported controls

`get` also records the issue source and timestamps in `source`. Neither command changes checkboxes, creates PRs, or applies updates.

Use [`summary` with saved Dashboard JSON](docs/usage.md#review-saved-dashboard-json) to generate a Markdown report offline.

```sh
renodash version
renodash --help
```

## Documentation

See [docs/](./docs/).

## License

[MIT License](LICENSE)

## GitHub Actions dependencies

Action versions and resolved commits are managed with Renovate and `actions.lock`.
See [the update guide](docs/actions-lock.md) for manual updates and verification.
