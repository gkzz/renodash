package command

import (
	"bytes"
	"fmt"
	"io"
	"os"

	"github.com/gkzz/renodash/internal/adapters/githubsummary"
	"github.com/gkzz/renodash/internal/summary"
)

const githubActionsSummary = "github-actions-summary"

func executeSummary(args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 {
		return summary.RenderReview(stdin, stdout)
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, err := fmt.Fprintln(stdout, "Usage: renodash summary [--output "+githubActionsSummary+"]\n\nRead saved Dashboard JSON from standard input and write Markdown.\nThe default output is standard output. Use --output "+githubActionsSummary+" to append to GITHUB_STEP_SUMMARY.")
		return err
	}

	flags := commandFlags("summary")
	output := flags.String("output", "", "")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument: %q", flags.Arg(0))
	}
	if *output != githubActionsSummary {
		return fmt.Errorf("expected --output %s", githubActionsSummary)
	}

	var report bytes.Buffer
	if err := summary.RenderReview(stdin, &report); err != nil {
		return err
	}
	return githubsummary.AppendJobSummary(os.Getenv("GITHUB_STEP_SUMMARY"), report.Bytes())
}
