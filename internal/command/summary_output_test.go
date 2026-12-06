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

	var report, diagnostic bytes.Buffer
	if code := runWithClient(nil, []string{"summary"}, strings.NewReader(input), &report, &diagnostic); code != 0 {
		t.Fatalf("render baseline: %s", &diagnostic)
	}

	for _, tc := range []struct {
		name, input, wantError string
		existing               string
		unsetDestination       bool
	}{
		{name: "empty file", input: input},
		{name: "invalid JSON", input: "{", existing: "unchanged", wantError: "decode Dashboard JSON"},
		{name: "missing destination", input: input, wantError: "GITHUB_STEP_SUMMARY is not set", unsetDestination: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "summary.md")
			existing := []byte(tc.existing)
			if err := os.WriteFile(path, existing, 0o600); err != nil {
				t.Fatal(err)
			}
			destination := path
			if tc.unsetDestination {
				destination = ""
			}
			t.Setenv("GITHUB_STEP_SUMMARY", destination)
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
			want := existing
			if tc.wantError == "" {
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
