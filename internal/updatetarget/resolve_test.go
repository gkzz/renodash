package updatetarget

import (
	"os"
	"testing"

	"github.com/google/go-cmp/cmp"
)

var revisions = Revisions{
	Repository: "example/project", PullRequest: 123,
	BaseSHA: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	HeadSHA: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
}

func TestResolveGoModules(t *testing.T) {
	base := readFixture(t, "testdata/base.mod")
	head := readFixture(t, "testdata/head.mod")
	got, err := Resolve(revisions, []File{
		{Path: "nested/go.mod", Base: base, Head: base},
		{Path: "go.mod", Base: base, Head: head},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := Result{
		Repository: revisions.Repository, PullRequest: 123,
		BaseSHA: revisions.BaseSHA, HeadSHA: revisions.HeadSHA,
		Targets: []Target{
			{Ecosystem: "Go", Package: "example.com/alpha", CurrentVersion: "v1.2.0", ProposedVersion: "v1.3.0", SourceFile: "go.mod", Resolution: Resolved},
			{Ecosystem: "Go", Package: "example.com/beta", CurrentVersion: "v0.0.0-20260101000000-0123456789ab", ProposedVersion: "v0.0.0-20260201000000-abcdef012345", SourceFile: "go.mod", Resolution: Resolved},
		},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("result mismatch (-want +got):\n%s", diff)
	}
}

func readFixture(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestResolveSingleUpdateWithNestedManifest(t *testing.T) {
	const base = "require example.com/alpha v1.2.0\n"
	const head = "require example.com/alpha v1.3.0\n"
	got, err := Resolve(revisions, []File{
		{Path: "tools/go.mod", Base: goMod(base), Head: goMod(head)},
		{Path: "go.mod", Base: goMod(base), Head: goMod(head)},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []Target{
		{Ecosystem: "Go", Package: "example.com/alpha", CurrentVersion: "v1.2.0", ProposedVersion: "v1.3.0", SourceFile: "go.mod", Resolution: Resolved},
		{Ecosystem: "Go", Package: "example.com/alpha", CurrentVersion: "v1.2.0", ProposedVersion: "v1.3.0", SourceFile: "tools/go.mod", Resolution: Resolved},
	}
	if diff := cmp.Diff(want, got.Targets); diff != "" {
		t.Fatalf("targets mismatch (-want +got):\n%s", diff)
	}
}

func TestResolveWithDotlessLocalModule(t *testing.T) {
	const local = "require local v0.0.0\nreplace local v0.0.0 => ../local\n"
	got, err := Resolve(revisions, []File{{
		Path: "go.mod",
		Base: goMod(local + "require example.com/alpha v1.2.0\n"),
		Head: goMod(local + "require example.com/alpha v1.3.0\n"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	want := []Target{
		{Ecosystem: "Go", Package: "example.com/alpha", CurrentVersion: "v1.2.0", ProposedVersion: "v1.3.0", SourceFile: "go.mod", Resolution: Resolved},
	}
	if diff := cmp.Diff(want, got.Targets); diff != "" {
		t.Fatalf("targets mismatch (-want +got):\n%s", diff)
	}
}

func TestResolveUnresolvedTargets(t *testing.T) {
	const base = "require example.com/alpha v1.2.0\n"
	const head = "require example.com/alpha v1.3.0\n"
	missingBase := Target{Ecosystem: "Go", Resolution: Unresolved, Limitation: "base_missing_manifest"}
	invalidHead := Target{Ecosystem: "Go", Resolution: Unresolved, Limitation: "head_invalid_manifest"}
	tests := []struct {
		name string
		file File
		want []Target
	}{
		{
			name: "missing base and invalid head",
			file: File{Path: "go.mod", Head: goMod("require (\n")},
			want: []Target{missingBase, invalidHead},
		},
		{
			name: "empty file is invalid",
			file: File{Path: "go.mod", Base: goMod(base), Head: []byte{}},
			want: []Target{invalidHead},
		},
		{
			name: "noncanonical version",
			file: File{Path: "go.mod", Base: goMod(base), Head: goMod("require example.com/alpha v1.3\n")},
			want: []Target{invalidHead},
		},
		{
			name: "duplicate requirement",
			file: File{Path: "go.mod", Base: goMod(base), Head: goMod(base + head)},
			want: []Target{{Ecosystem: "Go", Resolution: Unresolved, Limitation: "head_duplicate_requirement"}},
		},
		{
			name: "module path change",
			file: File{Path: "go.mod", Base: goMod(base), Head: []byte("module example.org/other\n" + head)},
			want: []Target{{Ecosystem: "Go", Resolution: Unresolved, Limitation: "manifest_module_path_changed"}},
		},
		{
			name: "new major path leaves both requirements unpaired",
			file: File{Path: "go.mod", Base: goMod(base), Head: goMod("require example.com/alpha/v2 v2.0.0\n")},
			want: []Target{
				{Ecosystem: "Go", Package: "example.com/alpha", CurrentVersion: "v1.2.0", Resolution: Unresolved, Limitation: "requirement_removed"},
				{Ecosystem: "Go", Package: "example.com/alpha/v2", ProposedVersion: "v2.0.0", Resolution: Unresolved, Limitation: "requirement_added"},
			},
		},
		{
			name: "local replacement masks declared update",
			file: File{Path: "go.mod", Base: goMod(base + "replace example.com/alpha => ../local\n"), Head: goMod(head + "replace example.com/alpha => ../local\n")},
			want: []Target{{Ecosystem: "Go", Package: "example.com/alpha", CurrentVersion: "v1.2.0", ProposedVersion: "v1.3.0", Resolution: Unresolved, Limitation: "replacement_applies"}},
		},
		{
			name: "version-specific replacement changes with stable declaration",
			file: File{Path: "go.mod", Base: goMod(base), Head: goMod(base + "replace example.com/alpha v1.2.0 => example.org/fork v1.8.0\n")},
			want: []Target{
				{Ecosystem: "Go", Resolution: Unresolved, Limitation: "replace_directives_changed"},
				{Ecosystem: "Go", Package: "example.com/alpha", CurrentVersion: "v1.2.0", ProposedVersion: "v1.2.0", Resolution: Unresolved, Limitation: "replacement_applies"},
			},
		},
		{
			name: "duplicate replacement key",
			file: File{Path: "go.mod", Base: goMod(base), Head: goMod(head + "replace example.com/alpha => ../first\nreplace example.com/alpha => ../second\n")},
			want: []Target{{Ecosystem: "Go", Resolution: Unresolved, Limitation: "head_duplicate_replacement"}},
		},
		{
			name: "empty replacement path",
			file: File{Path: "go.mod", Base: goMod(base), Head: goMod(head + "replace example.com/alpha => \"\" v1.0.0\n")},
			want: []Target{invalidHead},
		},
		{
			name: "unrelated version-specific replacement",
			file: File{Path: "go.mod", Base: goMod(base + "replace example.com/alpha v1.4.0 => ../local\n"), Head: goMod(head + "replace example.com/alpha v1.4.0 => ../local\n")},
			want: []Target{{Ecosystem: "Go", Package: "example.com/alpha", CurrentVersion: "v1.2.0", ProposedVersion: "v1.3.0", Resolution: Resolved}},
		},
		{
			name: "replacement destination major mismatch",
			file: File{Path: "go.mod", Base: goMod(base), Head: goMod(head + "replace example.com/beta => example.org/fork/v2 v1.8.0\n")},
			want: []Target{invalidHead},
		},
		{
			name: "invalid versioned replacement destination path",
			file: File{Path: "go.mod", Base: goMod(base), Head: goMod(head + "replace example.com/beta => example.org/fork@bad v1.8.0\n")},
			want: []Target{invalidHead},
		},
		{
			name: "invalid replacement source path",
			file: File{Path: "go.mod", Base: goMod(base), Head: goMod(head + "replace example.com/beta@bad v1.2.0 => ../local\n")},
			want: []Target{invalidHead},
		},
		{
			name: "unsupported ecosystem",
			file: File{Path: "package.json", Base: []byte("{}"), Head: []byte("{}")},
			want: []Target{{Resolution: Unresolved, Limitation: "unsupported_manifest"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Resolve(revisions, []File{tt.file})
			if err != nil {
				t.Fatal(err)
			}
			for i := range tt.want {
				tt.want[i].SourceFile = tt.file.Path
			}
			if diff := cmp.Diff(tt.want, got.Targets); diff != "" {
				t.Fatalf("targets mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestResolveEmptyTargets(t *testing.T) {
	manifest := goMod("require example.com/alpha v1.2.0\n")
	for _, tt := range []struct {
		name  string
		files []File
	}{
		{name: "no files"},
		{name: "unchanged manifest", files: []File{{Path: "go.mod", Base: manifest, Head: manifest}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Resolve(revisions, tt.files)
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff([]Target{}, got.Targets); diff != "" {
				t.Fatalf("targets mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestResolveRetainsResultsAlongsideManifestLimitations(t *testing.T) {
	base := goMod("require example.com/alpha v1.2.0\n")
	got, err := Resolve(revisions, []File{
		{Path: "tools/go.mod", Base: base, Head: goMod("require example.com/alpha v1.3.0\nreplace example.com/beta => example.org/fork/v2 v1.8.0\n")},
		{Path: "missing/go.mod", Base: base},
		{Path: "package.json"},
		{Path: "go.mod", Base: base, Head: goMod("require example.com/alpha v1.3.0\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []Target{
		{Ecosystem: "Go", Package: "example.com/alpha", CurrentVersion: "v1.2.0", ProposedVersion: "v1.3.0", SourceFile: "go.mod", Resolution: Resolved},
		{Ecosystem: "Go", SourceFile: "missing/go.mod", Resolution: Unresolved, Limitation: "head_missing_manifest"},
		{SourceFile: "package.json", Resolution: Unresolved, Limitation: "unsupported_manifest"},
		{Ecosystem: "Go", SourceFile: "tools/go.mod", Resolution: Unresolved, Limitation: "head_invalid_manifest"},
	}
	if diff := cmp.Diff(want, got.Targets); diff != "" {
		t.Fatalf("targets mismatch (-want +got):\n%s", diff)
	}
}

func TestResolveInvalidInput(t *testing.T) {
	badRevision := revisions
	badRevision.HeadSHA = "main"
	tests := []struct {
		name      string
		revisions Revisions
		files     []File
	}{
		{name: "branch in place of SHA", revisions: badRevision},
		{name: "owner contains a space", revisions: Revisions{Repository: "owner name/project", PullRequest: 123, BaseSHA: revisions.BaseSHA, HeadSHA: revisions.HeadSHA}},
		{name: "owner starts with a space", revisions: Revisions{Repository: " owner/project", PullRequest: 123, BaseSHA: revisions.BaseSHA, HeadSHA: revisions.HeadSHA}},
		{name: "repository is a parent path", revisions: Revisions{Repository: "owner/..", PullRequest: 123, BaseSHA: revisions.BaseSHA, HeadSHA: revisions.HeadSHA}},
		{name: "PR number is zero", revisions: Revisions{Repository: revisions.Repository, BaseSHA: revisions.BaseSHA, HeadSHA: revisions.HeadSHA}},
		{name: "invalid path", revisions: revisions, files: []File{{Path: "../go.mod"}}},
		{name: "duplicate path", revisions: revisions, files: []File{{Path: "go.mod"}, {Path: "go.mod"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Resolve(tt.revisions, tt.files)
			if err == nil {
				t.Fatal("expected invalid input error")
			}
			if diff := cmp.Diff(Result{}, got); diff != "" {
				t.Fatalf("unexpected partial result (-want +got):\n%s", diff)
			}
		})
	}
}

func goMod(directives string) []byte {
	return []byte("module example.com/project\n\n" + directives)
}
