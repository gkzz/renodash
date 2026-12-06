package githubrepo

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// FromIssueURL returns the repository path and true for an HTTPS github.com
// issue URL whose escaped path ends in /issues/<number>. It rejects user info,
// queries, nonempty fragments, and unsafe repository path segments.
// The caller must check that number is positive and compare the returned path
// with the expected repository when required. On failure it returns "", false.
func FromIssueURL(rawURL string, number int) (string, bool) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, "github.com") || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return "", false
	}
	pathRepo, ok := strings.CutSuffix(u.EscapedPath(), fmt.Sprintf("/issues/%d", number))
	repo, hasRoot := strings.CutPrefix(pathRepo, "/")
	if !ok || !hasRoot || !validRepositoryPath(repo) {
		return "", false
	}
	return repo, true
}

// validRepositoryPath checks escaped URL segments for path safety.
// Saved and returned URLs use this check independently of full name rules.
func validRepositoryPath(repo string) bool {
	owner, name, ok := strings.Cut(repo, "/")
	return ok && validRepositorySegment(owner) && validRepositorySegment(name)
}

func validRepositorySegment(segment string) bool {
	return segment != "" && segment != "." && segment != ".." && !strings.ContainsAny(segment, "/\\%")
}

// ResolvePRLink accepts an HTTPS github.com PR URL, a root-relative path,
// or the Dashboard forms pull/N and ../pull/N. Repo must contain two safe
// URL path segments. The link must match repo case-insensitively and have
// no user info, query, or nonempty fragment.
// It returns the absolute URL and positive PR number as an int, or "", 0
// and an error if validation fails.
func ResolvePRLink(link, repo string) (string, int, error) {
	if !validRepositoryPath(repo) {
		return "", 0, fmt.Errorf("unsupported PR link %q", link)
	}
	path := link
	if strings.HasPrefix(path, "../pull/") {
		path = "/" + repo + strings.TrimPrefix(path, "..")
	} else if strings.HasPrefix(path, "pull/") {
		path = "/" + repo + "/" + path
	}
	if strings.HasPrefix(path, "/") && !strings.HasPrefix(path, "//") {
		path = "https://github.com" + path
	}
	u, err := url.Parse(path)
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, "github.com") ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", 0, fmt.Errorf("unsupported PR link %q", link)
	}
	prefix, numberText, ok := strings.Cut(u.EscapedPath(), "/pull/")
	if !ok || !strings.EqualFold(prefix, "/"+repo) || numberText == "" {
		return "", 0, fmt.Errorf("unsupported PR link %q", link)
	}
	for _, c := range numberText {
		if c < '0' || c > '9' {
			return "", 0, fmt.Errorf("invalid PR number in %q", link)
		}
	}
	number, err := strconv.Atoi(numberText)
	if err != nil || number <= 0 {
		return "", 0, fmt.Errorf("invalid PR number in %q", link)
	}
	return u.String(), number, nil
}
