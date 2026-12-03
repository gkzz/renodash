package command

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/gkzz/renodash/internal/github"
	"github.com/gkzz/renodash/internal/summary"
)

// githubClient provides the GitHub operations used by the CLI.
// Callers own request deadlines and response validation.
type githubClient interface {
	FetchIssue(context.Context, string, int) ([]byte, error)
	FetchPR(context.Context, string, int) ([]byte, error)
	FetchPRWithoutWorkflowName(context.Context, string, int) ([]byte, error)
	FetchPRWithRequiredChecks(context.Context, string, int) ([]byte, error)
}

func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	now := time.Now
	return runWithClock(github.NewClient(now), now, args, stdin, stdout, stderr)
}

func runWithClient(client githubClient, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return runWithClock(client, time.Now, args, stdin, stdout, stderr)
}

func runWithClock(client githubClient, now func() time.Time, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if err := execute(client, now, args, stdin, stdout, stderr); err != nil {
		// The command has already failed. Writing its diagnostic is best effort.
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	return 0
}

func execute(client githubClient, now func() time.Time, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, err := fmt.Fprintln(stdout, "Usage: renodash parse [--format json]\n       renodash get [--with-pr-metadata [--allow-partial] [--without-workflow-name]] [--stdin | OWNER/REPO#ISSUE_NUMBER]\n       "+inspectPRUsage+"\n       renodash summary\n       renodash version\n\nParse standard input or fetch and parse a GitHub issue.\nUse summary to render saved Dashboard JSON as Markdown.\nUse version to show build information.")
		return err
	}
	if len(args) == 0 {
		return errors.New("expected subcommand: parse, get, pr, summary, or version (use --help for usage)")
	}
	if args[0] == "get" {
		return executeGetInput(client, defaultRetryPolicy(now), args[1:], stdin, stdout, stderr)
	}
	if args[0] == "pr" {
		return executeInspectPR(client, now, args[1:], stdout)
	}
	if args[0] == "summary" {
		if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
			_, err := fmt.Fprintln(stdout, "Usage: renodash summary\n\nRead saved Dashboard JSON from standard input and write Markdown.")
			return err
		}
		if len(args) != 1 {
			return fmt.Errorf("unexpected argument: %q", args[1])
		}
		return summary.RenderReview(stdin, stdout)
	}
	if args[0] == "version" {
		if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
			_, err := fmt.Fprintln(stdout, "Usage: renodash version\n\nShow version and optional build information.")
			return err
		}
		if len(args) != 1 {
			return fmt.Errorf("unexpected argument: %s", args[1])
		}
		return printVersion(stdout)
	}
	if args[0] != "parse" {
		return fmt.Errorf("unknown subcommand: %s", args[0])
	}
	return executeParse(args[1:], stdin, stdout, stderr)
}

func commandFlags(name string) *flag.FlagSet {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.Usage = func() {}
	return flags
}

// Reference commands only register boolean flags. Keep their existing support
// for options after a positional reference.
func parseReferenceFlags(flags *flag.FlagSet, args []string) ([]string, error) {
	var options, positional []string
	for i, arg := range args {
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if arg != "-" && strings.HasPrefix(arg, "-") {
			options = append(options, arg)
		} else {
			positional = append(positional, arg)
		}
	}
	return positional, flags.Parse(options)
}
