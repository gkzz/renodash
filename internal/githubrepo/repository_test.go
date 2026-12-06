package githubrepo

import (
	"strings"
	"testing"
)

func TestValidFullName(t *testing.T) {
	tests := []struct {
		name     string
		fullName string
		want     bool
	}{
		{"normal name", "gkzz/renodash", true},
		{"dot in repository", "owner/repo.name", true},
		{"underscore in owner", "owner_name/repo", true},
		{"max repository length", "owner/" + strings.Repeat("a", 100), true},
		{"repository too long", "owner/" + strings.Repeat("a", 101), false},
		{"dot segment", "owner/.", false},
		{"parent segment", "owner/..", false},
		{"extra segment", "owner/repo/extra", false},
		{"escaped separator", "owner/repo%2Fother", false},
		{"empty repository", "owner/", false},
		{"empty owner", "/repo", false},
		{"missing separator", "repo", false},
		{"dot in owner", "owner.name/repo", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ValidFullName(tt.fullName); got != tt.want {
				t.Errorf("ValidFullName(%q) = %t, want %t", tt.fullName, got, tt.want)
			}
		})
	}
}
