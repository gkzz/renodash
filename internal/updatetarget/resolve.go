// Package updatetarget resolves declared dependency changes from PR snapshots.
package updatetarget

import (
	"encoding/hex"
	"errors"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/gkzz/renodash/internal/githubrepo"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
)

type Revisions struct {
	Repository  string
	PullRequest int
	BaseSHA     string
	HeadSHA     string
}

type File struct {
	Path       string
	Base, Head []byte
}

type Resolution string

const (
	Resolved   Resolution = "resolved"
	Unresolved Resolution = "unresolved"
)

type Target struct {
	Ecosystem       string     `json:"ecosystem,omitempty"`
	Package         string     `json:"package,omitempty"`
	CurrentVersion  string     `json:"current_version,omitempty"`
	ProposedVersion string     `json:"proposed_version,omitempty"`
	SourceFile      string     `json:"source_file"`
	Resolution      Resolution `json:"resolution"`
	Limitation      string     `json:"limitation,omitempty"`
}

type Result struct {
	Repository  string   `json:"repository"`
	PullRequest int      `json:"pull_request"`
	BaseSHA     string   `json:"base_sha"`
	HeadSHA     string   `json:"head_sha"`
	Targets     []Target `json:"targets"`
}

// Resolve compares regular file snapshots from the supplied commits.
func Resolve(rev Revisions, files []File) (Result, error) {
	if !githubrepo.ValidFullName(rev.Repository) ||
		rev.PullRequest <= 0 || !validSHA(rev.BaseSHA) || !validSHA(rev.HeadSHA) {
		return Result{}, errors.New("update target resolution requires a repository, PR number, and full commit SHAs")
	}

	sorted := slices.Clone(files)
	slices.SortFunc(sorted, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	result := Result{
		Repository: rev.Repository, PullRequest: rev.PullRequest,
		BaseSHA: rev.BaseSHA, HeadSHA: rev.HeadSHA, Targets: []Target{},
	}
	for i, file := range sorted {
		if !fs.ValidPath(file.Path) || file.Path == "." || strings.Contains(file.Path, "\\") {
			return Result{}, errors.New("update target resolution requires repository-relative file paths")
		}
		if i > 0 && sorted[i-1].Path == file.Path {
			return Result{}, errors.New("duplicate file path in update target input")
		}
		result.Targets = append(result.Targets, resolveFile(file)...)
	}
	return result, nil
}

func validSHA(sha string) bool {
	if len(sha) != 40 {
		return false
	}
	_, err := hex.DecodeString(sha)
	return err == nil
}

type manifest struct {
	modulePath   string
	requires     map[string]string
	replacements map[module.Version]module.Version
}

func resolveFile(file File) []Target {
	if path.Base(file.Path) != "go.mod" {
		return []Target{{SourceFile: file.Path, Resolution: Unresolved, Limitation: "unsupported_manifest"}}
	}

	var targets []Target
	addLimitation := func(reason string) {
		targets = append(targets, Target{Ecosystem: "Go", SourceFile: file.Path, Resolution: Unresolved, Limitation: reason})
	}
	base, baseFailure := parseManifest(file.Path, file.Base)
	head, headFailure := parseManifest(file.Path, file.Head)
	if baseFailure != "" {
		addLimitation("base_" + baseFailure)
	}
	if headFailure != "" {
		addLimitation("head_" + headFailure)
	}
	if len(targets) != 0 {
		return targets
	}
	if base.modulePath != head.modulePath {
		addLimitation("manifest_module_path_changed")
		return targets
	}
	if !maps.Equal(base.replacements, head.replacements) {
		addLimitation("replace_directives_changed")
	}

	packages := make(map[string]struct{}, len(base.requires)+len(head.requires))
	for pkg := range base.requires {
		packages[pkg] = struct{}{}
	}
	for pkg := range head.requires {
		packages[pkg] = struct{}{}
	}
	for _, pkg := range slices.Sorted(maps.Keys(packages)) {
		current, proposed := base.requires[pkg], head.requires[pkg]
		baseReplacement, baseReplaced := base.replacement(pkg, current)
		headReplacement, headReplaced := head.replacement(pkg, proposed)
		if current == proposed && baseReplacement == headReplacement {
			continue
		}
		target := Target{
			Ecosystem: "Go", Package: pkg, CurrentVersion: current,
			ProposedVersion: proposed, SourceFile: file.Path, Resolution: Unresolved,
		}
		switch {
		case current == "":
			target.Limitation = "requirement_added"
		case proposed == "":
			target.Limitation = "requirement_removed"
		case baseReplaced || headReplaced:
			target.Limitation = "replacement_applies"
		default:
			target.Resolution = Resolved
		}
		targets = append(targets, target)
	}
	return targets
}

func (m manifest) replacement(pkg, version string) (module.Version, bool) {
	if exact, ok := m.replacements[module.Version{Path: pkg, Version: version}]; ok {
		return exact, true
	}
	replacement, ok := m.replacements[module.Version{Path: pkg}]
	return replacement, ok
}

func parseManifest(filename string, data []byte) (manifest, string) {
	if data == nil {
		return manifest{}, "missing_manifest"
	}
	file, err := modfile.Parse(filename, data, func(_, version string) (string, error) {
		if version == "" || module.CanonicalVersion(version) != version {
			return "", errors.New("noncanonical module version")
		}
		return version, nil
	})
	if err != nil || file.Module == nil || module.CheckImportPath(file.Module.Mod.Path) != nil {
		return manifest{}, "invalid_manifest"
	}

	parsed := manifest{
		modulePath:   file.Module.Mod.Path,
		requires:     make(map[string]string, len(file.Require)),
		replacements: make(map[module.Version]module.Version, len(file.Replace)),
	}
	for _, replacement := range file.Replace {
		if module.CheckImportPath(replacement.Old.Path) != nil || replacement.New.Path == "" {
			return manifest{}, "invalid_manifest"
		}
		if replacement.New.Version != "" && module.Check(replacement.New.Path, replacement.New.Version) != nil {
			return manifest{}, "invalid_manifest"
		}
		if _, exists := parsed.replacements[replacement.Old]; exists {
			return manifest{}, "duplicate_replacement"
		}
		parsed.replacements[replacement.Old] = replacement.New
	}
	for _, req := range file.Require {
		replacement, replaced := parsed.replacement(req.Mod.Path, req.Mod.Version)
		if replaced && replacement.Version == "" {
			// A module supplied by a local directory only needs a valid import path.
			if module.CheckImportPath(req.Mod.Path) != nil {
				return manifest{}, "invalid_manifest"
			}
		} else if module.Check(req.Mod.Path, req.Mod.Version) != nil {
			return manifest{}, "invalid_manifest"
		}
		if _, exists := parsed.requires[req.Mod.Path]; exists {
			return manifest{}, "duplicate_requirement"
		}
		parsed.requires[req.Mod.Path] = req.Mod.Version
	}
	return parsed, ""
}
