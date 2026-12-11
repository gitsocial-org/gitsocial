// default_branch_test.go - Tests of the known default branch of a repository
package git

import (
	"testing"
)

// TestDefaultBranch_knownSteps: the rule gives the origin HEAD target when the names hold it, then main, then master, else no branch, and never a guess.
func TestDefaultBranch_knownSteps(t *testing.T) {
	t.Parallel()
	cases := []struct {
		names      []string
		originHead string
		want       string
	}{
		{nil, "", ""},
		{[]string{"main"}, "", "main"},
		{[]string{"master"}, "", "master"},
		{[]string{"master", "main"}, "", "main"},
		{[]string{"main", "trunk"}, "trunk", "trunk"},
		{[]string{"main"}, "trunk", "main"},
		{[]string{"main", "master"}, "master", "master"},
		{[]string{"alpha", "beta"}, "", ""},
		{[]string{"alpha", "beta"}, "gamma", ""},
		{[]string{"gitmsg/social", "main"}, "gitmsg/social", "gitmsg/social"},
		{[]string{"main", "release/1.x"}, "release/1.x", "release/1.x"},
		{[]string{"Main", "MAIN", "Master"}, "", ""},
		{[]string{"", "main"}, "", "main"},
	}
	for _, c := range cases {
		if got := KnownDefaultBranch(c.names, c.originHead); got != c.want {
			t.Errorf("KnownDefaultBranch(%q, %q) = %q, want %q", c.names, c.originHead, got, c.want)
		}
	}
}
