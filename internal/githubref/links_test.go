package githubref

import "testing"

func TestDashboardRepositoryPath(t *testing.T) {
	for _, tc := range []struct {
		repo  string
		valid bool
	}{
		{"gkzz/renodash", true},
		{"owner/repo.name", true},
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
			repo, ok := IssueRepository(base+"/issues/5", 5)
			if ok != tc.valid || (ok && repo != tc.repo) {
				t.Errorf("IssueRepository() = %q, %t, want acceptance %t", repo, ok, tc.valid)
			}
			for _, link := range []string{"../pull/12", "pull/12", "/" + tc.repo + "/pull/12", base + "/pull/12"} {
				got, number, err := ResolveDashboardPRLink(link, tc.repo)
				if (err == nil) != tc.valid || (tc.valid && (got != base+"/pull/12" || number != 12)) {
					t.Errorf("ResolveDashboardPRLink(%q, %q) = %q, %d, %v, want acceptance %t", link, tc.repo, got, number, err, tc.valid)
				}
			}
		})
	}
}
