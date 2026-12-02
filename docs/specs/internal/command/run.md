# Command dispatch

Select a command and report its exit code. See [Markdown parsing](parse.md), [Dashboard fetching](get.md), [PR inspection](inspect-pr.md), [Dashboard summary](summary.md), and [Version output](version.md).

## Behavior

### Dispatch and help

The executable passes command-line arguments, stdin, stdout, and stderr to `command.Run`.
It uses the returned integer as the process exit code.
Command and option names are case-sensitive.

| Arguments | Behavior |
| --- | --- |
| No arguments | Fail with `expected subcommand: parse, get, pr, summary, or version (use --help for usage)` |
| `--help` or `-h` alone | Print top-level usage to stdout, including both PR reference forms |
| `parse ...` | Parse flags, then read Markdown from stdin |
| `get ...` | Delegate to the fetching command; read a target from stdin only with `--stdin` |
| `pr PR_REFERENCE` | Inspect one PR using a repository reference or GitHub PR URL |
| `pr --help` or `pr -h` | Print PR usage to stdout |
| `summary` | Render saved Dashboard JSON from stdin as Markdown |
| `summary --help` or `summary -h` | Print summary usage to stdout |
| `version` | Print build information; do not read stdin |
| `version --help` or `version -h` | Print version usage to stdout |
| Other arguments after `version` | Fail with `unexpected argument: <first argument after version>` |
| Any other first argument | Fail with `unknown subcommand: <first argument>` |

Top-level help requires exactly one argument. For example, `--help extra` fails as an unknown subcommand.
For `get` and `pr`, flags may appear before or after a reference.
A `--` ends flag processing. Unknown flags and invalid flag values cause a flag error.
An encountered `--help` or `-h` prints usage before reference validation, even with other arguments.
A flag error before help takes precedence.
Successful help writes no diagnostics and does not parse Markdown or fetch data.
A help output write error causes failure through the normal error path.

## Output and failures

### Exit codes

`Run` returns `0` when the selected command succeeds, including help and output with unsupported-control warnings.
For any returned error, it attempts to write `error: <message>` followed by a newline to stderr and returns `1`.
It does not print usage automatically after an error.
Failure to write that final diagnostic does not change the exit code or trigger another diagnostic.

## Implementation and test evidence

Implementation: [run.go](../../../../internal/command/run.go), with process exit wiring in [main.go](../../../../main.go).
Tests: `TestErrors` and `TestHelp` in [run_test.go](../../../../internal/command/run_test.go).
Command-specific tests remain beside each command implementation.
