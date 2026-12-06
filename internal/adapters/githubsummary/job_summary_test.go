package githubsummary

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppendJobSummary(t *testing.T) {
	report := []byte("# Dashboard review\n")
	const limit = 1048576

	for _, tc := range []struct {
		name, wantError                 string
		existing, separator             string
		unset, directory, missingParent bool
	}{
		{name: "empty file"},
		{name: "no trailing newline", existing: "Previous report", separator: "\n\n"},
		{name: "one trailing newline", existing: "Previous report\n", separator: "\n"},
		{name: "existing blank line", existing: "Previous report\n\n"},
		{name: "existing CRLF blank line", existing: "Previous report\r\n\r\n"},
		{name: "append at limit", existing: strings.Repeat("x", limit-len(report)-2), separator: "\n\n"},
		{name: "reject over limit", existing: strings.Repeat("x", limit-len(report)-1), wantError: "1 MiB"},
		{name: "missing destination", unset: true, wantError: "GITHUB_STEP_SUMMARY"},
		{name: "directory destination", directory: true, wantError: "Job Summary"},
		{name: "open failure", missingParent: true, wantError: "open GitHub Job Summary"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "summary.md")
			existing := []byte(tc.existing)
			switch {
			case tc.missingParent:
				path = filepath.Join(filepath.Dir(path), "missing", "summary.md")
			case tc.directory:
				if err := os.Mkdir(path, 0o700); err != nil {
					t.Fatal(err)
				}
			case !tc.unset:
				if err := os.WriteFile(path, existing, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.unset {
				path = ""
			}
			err := AppendJobSummary(path, report)
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Errorf("error = %v, want error containing %q", err, tc.wantError)
				}
			} else if err != nil {
				t.Errorf("append job summary: %v", err)
			}
			if tc.unset || tc.directory || tc.missingParent {
				return
			}
			want := existing
			if tc.wantError == "" {
				want = append(want, tc.separator...)
				want = append(want, report...)
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("unexpected file contents: got %d bytes, want %d bytes", len(got), len(want))
			}
		})
	}
}
