package command

import (
	"errors"
	"strconv"
	"strings"

	"github.com/gkzz/renodash/internal/githubrepo"
)

func parseIssueRef(value string) (string, int, error) {
	repo, numberText, ok := strings.Cut(value, "#")
	if !ok || !githubrepo.ValidFullName(repo) || numberText == "" {
		return "", 0, errors.New("invalid issue reference: expected OWNER/REPO#ISSUE_NUMBER")
	}
	for _, c := range numberText {
		if c < '0' || c > '9' {
			return "", 0, errors.New("invalid issue reference: issue number must be a positive integer")
		}
	}
	number, err := strconv.Atoi(numberText)
	if err != nil || number <= 0 {
		return "", 0, errors.New("invalid issue reference: issue number must be a positive integer")
	}
	return repo, number, nil
}
