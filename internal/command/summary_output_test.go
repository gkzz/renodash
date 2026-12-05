package command

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSummaryJobOutput(t *testing.T) {
	const input = `{"source":{"issue_number":5,"issue_url":"https://github.com/gkzz/renodash/issues/5","fetched_at":"2026-12-03T00:00:00Z"}}`
	const limit = 1048576

	var report, diagnostic bytes.Buffer
	if code := runWithClient(nil, []string{"summary"}, strings.NewReader(input), &report, &diagnostic); code != 0 {
		t.Fatalf("render baseline: %s", &diagnostic)
	}

	for _, tc := range []struct {
		name, input, wantError          string
		existing, separator             string
		unset, directory, missingParent bool
	}{
		{name: "empty file", input: input},
		{name: "no trailing newline", input: input, existing: "Previous report", separator: "\n\n"},
		{name: "one trailing newline", input: input, existing: "Previous report\n", separator: "\n"},
		{name: "existing blank line", input: input, existing: "Previous report\n\n"},
		{name: "existing CRLF blank line", input: input, existing: "Previous report\r\n\r\n"},
		{name: "append at limit", input: input, existing: strings.Repeat("x", limit-report.Len()-2), separator: "\n\n"},
		{name: "reject over limit", input: input, existing: strings.Repeat("x", limit-report.Len()-1), wantError: "1 MiB"},
		{name: "invalid JSON", input: "{", existing: "unchanged", wantError: "decode Dashboard JSON"},
		{name: "missing destination", input: input, unset: true, wantError: "GITHUB_STEP_SUMMARY"},
		{name: "directory destination", input: input, directory: true, wantError: "Job Summary"},
		{name: "open failure", input: input, missingParent: true, wantError: "open GitHub Job Summary"},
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
				t.Setenv("GITHUB_STEP_SUMMARY", "")
			} else {
				t.Setenv("GITHUB_STEP_SUMMARY", path)
			}
			var out, diagnostic bytes.Buffer
			args := []string{"summary", "--output", "github-actions-summary"}
			code := runWithClient(nil, args, strings.NewReader(tc.input), &out, &diagnostic)
			if out.Len() != 0 {
				t.Errorf("unexpected stdout: %q", &out)
			}
			if tc.wantError != "" {
				if code != 1 || !strings.Contains(diagnostic.String(), tc.wantError) {
					t.Errorf("code=%d stderr=%q, want error containing %q", code, &diagnostic, tc.wantError)
				}
			} else if code != 0 || diagnostic.Len() != 0 {
				t.Errorf("code=%d stderr=%q, want success", code, &diagnostic)
			}
			if tc.unset || tc.directory || tc.missingParent {
				return
			}
			want := existing
			if tc.wantError == "" {
				want = append(want, tc.separator...)
				want = append(want, report.Bytes()...)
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
