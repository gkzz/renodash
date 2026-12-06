// Package githubrepo handles GitHub repository identifiers and issue and pull request links.
package githubrepo

import "strings"

// ValidFullName reports whether value follows the supported owner/repo name rules.
// URL parsers check escaped path segments separately because they accept a different format.
func ValidFullName(value string) bool {
	owner, repo, ok := strings.Cut(value, "/")
	return ok && validOwner(owner) && validRepo(repo)
}

// validOwner checks a permissive format shared by user and organization owners.
// Do not apply personal-account hyphen rules to organizations or reject managed users.
func validOwner(owner string) bool {
	if owner == "" {
		return false
	}
	for _, c := range owner {
		if !(asciiAlphanumeric(c) || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func asciiAlphanumeric(c rune) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func validRepo(part string) bool {
	if part == "" || len(part) > 100 || part == "." || part == ".." {
		return false
	}
	for _, c := range part {
		if !(asciiAlphanumeric(c) || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	return true
}
