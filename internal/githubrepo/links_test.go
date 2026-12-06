package githubrepo

import "testing"

func TestDashboardRepositoryPath(t *testing.T) {
	for _, tc := range []struct {
		repo  string
		valid bool
	}{
		{"gkzz/renodash", true},
		{"owner/repo.name", true},
		{"owner.name/repo", true},
		{"owner/.", false},
		{"owner/..", false},
		{"../repo", false},
		{"owner/%2e%2e", false},
		{"owner/repo%2Fother", false},
		{"owner/repo%5Cother", false},
		{"owner/repo/other", false},
		{"owner/", false},
		{"/repo", false},
		{"", false},
	} {
		t.Run(tc.repo, func(t *testing.T) {
			base := "https://github.com/" + tc.repo
			repo, ok := FromIssueURL(base+"/issues/5", 5)
			if ok != tc.valid || (ok && repo != tc.repo) {
				t.Errorf("FromIssueURL() = %q, %t, want acceptance %t", repo, ok, tc.valid)
			}
			for _, link := range []string{"../pull/12", "pull/12", "/" + tc.repo + "/pull/12", base + "/pull/12"} {
				got, number, err := ResolvePRLink(link, tc.repo)
				if (err == nil) != tc.valid || (tc.valid && (got != base+"/pull/12" || number != 12)) {
					t.Errorf("ResolvePRLink(%q, %q) = %q, %d, %v, want acceptance %t", link, tc.repo, got, number, err, tc.valid)
				}
			}
		})
	}
}

func TestFromIssueURL(t *testing.T) {
	const base = "https://github.com/Owner/Repo/issues/"
	tests := []struct {
		name, url string
		number    int
		want      string
	}{
		{"preserve repository case", base + "5", 5, "Owner/Repo"},
		{"empty fragment", base + "5#", 5, "Owner/Repo"},
		{"wrong issue number", base + "6", 5, ""},
		{"HTTP", "http://github.com/Owner/Repo/issues/5", 5, ""},
		{"other host", "https://example.com/Owner/Repo/issues/5", 5, ""},
		{"user info", "https://user@github.com/Owner/Repo/issues/5", 5, ""},
		{"query", base + "5?tab=details", 5, ""},
		{"empty query", base + "5?", 5, ""},
		{"fragment", base + "5#comment", 5, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, ok := FromIssueURL(tt.url, tt.number)
			if repo != tt.want || ok != (tt.want != "") {
				t.Errorf("FromIssueURL(%q, %d) = %q, %t, want %q, %t", tt.url, tt.number, repo, ok, tt.want, tt.want != "")
			}
		})
	}
}

func TestResolvePRLink(t *testing.T) {
	const base = "https://github.com/Owner/Repo/pull/"
	if resolved, number, err := ResolvePRLink(base+"1", "owner/repo"); resolved != base+"1" || number != 1 || err != nil {
		t.Errorf("ResolvePRLink with different casing = %q, %d, %v, want %q, 1, nil", resolved, number, err, base+"1")
	}
	if resolved, number, err := ResolvePRLink(base+"1#", "Owner/Repo"); resolved != base+"1" || number != 1 || err != nil {
		t.Errorf("ResolvePRLink with empty fragment = %q, %d, %v, want %q, 1, nil", resolved, number, err, base+"1")
	}

	tests := []struct {
		name, link string
	}{
		{"other repository", "https://github.com/Owner/Other/pull/1"},
		{"HTTP", "http://github.com/Owner/Repo/pull/1"},
		{"other host", "https://example.com/Owner/Repo/pull/1"},
		{"user info", "https://user@github.com/Owner/Repo/pull/1"},
		{"query", base + "1?tab=files"},
		{"empty query", base + "1?"},
		{"fragment", base + "1#files"},
		{"zero", base + "0"},
		{"negative", base + "-1"},
		{"integer overflow", base + "9223372036854775808"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resolved, number, err := ResolvePRLink(tt.link, "owner/repo")
			if resolved != "" || number != 0 || err == nil {
				t.Errorf("ResolvePRLink(%q, %q) = %q, %d, %v, want empty URL, 0, error", tt.link, "owner/repo", resolved, number, err)
			}
		})
	}
}
