package command

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

const inspectPRUsage = "renodash pr OWNER/REPO#PR_NUMBER | https://github.com/OWNER/REPO/pull/PR_NUMBER"

func executeInspectPR(client githubClient, now func() time.Time, args []string, stdout io.Writer) error {
	args, err := parseReferenceFlags(commandFlags("pr"), args)
	if errors.Is(err, flag.ErrHelp) {
		_, err := fmt.Fprintln(stdout, "Usage: "+inspectPRUsage)
		return err
	}
	if err != nil {
		return err
	}
	if len(args) != 1 {
		return errors.New("pr requires exactly one pull request reference")
	}
	repo, number, err := parseStandalonePRRef(args[0])
	if err != nil {
		return err
	}

	signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(signals, 30*time.Second)
	defer cancel()

	data, err := client.FetchPRWithRequiredChecks(ctx, repo, number)
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("fetch PR %s#%d: %w", repo, number, err)
	}
	pr, err := decodePullRequest(data, repo, number, now().UTC().Format(time.RFC3339))
	if err != nil {
		return err
	}

	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(struct {
		pullRequestMetadata
		RequiredCheckCoverage string `json:"required_check_coverage"`
	}{pr, "unknown"})
}

func parseStandalonePRRef(ref string) (string, int, error) {
	if u, err := url.Parse(ref); err == nil && u.IsAbs() && u.Host != "" {
		repo, numberText, _ := strings.Cut(strings.TrimPrefix(u.EscapedPath(), "/"), "/pull/")
		if parsedRepo, _, err := parseIssueRef(repo + "#" + numberText); err == nil {
			if number, err := linkedPRNumber(ref, parsedRepo); err == nil {
				return parsedRepo, number, nil
			}
		}
	} else if repo, number, err := parseIssueRef(ref); err == nil {
		return repo, number, nil
	}
	return "", 0, errors.New("invalid pull request reference (see renodash pr --help)")
}
