// home_refs_test.go - Tests of the stable and code branches of a gate string
package fetch

import (
	"strings"
	"testing"
)

// homeNames returns the names of the branches, joined by spaces.
func homeNames(branches []homeBranch) string {
	names := make([]string, 0, len(branches))
	for _, b := range branches {
		names = append(names, b.name)
	}
	return strings.Join(names, " ")
}

// TestHomeRefs_equalBeforeTheFold: on each gate string, parseHomeRefs gives the stable and code branches that it gave before it called git.KnownDefaultBranch.
func TestHomeRefs_equalBeforeTheFold(t *testing.T) {
	const tip = "1111111111111111111111111111111111111111"
	gate := func(lines ...string) string {
		for i, line := range lines {
			ref, symref, _ := strings.Cut(line, " ")
			lines[i] = ref + " " + tip + " " + symref
		}
		return strings.Join(lines, "\n")
	}
	cases := []struct {
		name, gate, stable, code string
	}{
		{"empty", "", "", ""},
		{"main only on origin", gate("refs/heads/dev", "refs/remotes/origin/HEAD refs/remotes/origin/main", "refs/remotes/origin/dev", "refs/remotes/origin/main"), "main", "dev"},
		{"local master, origin main and master", gate("refs/heads/master", "refs/remotes/origin/HEAD refs/remotes/origin/main", "refs/remotes/origin/main", "refs/remotes/origin/master"), "main", "master"},
		{"origin HEAD trunk, no local trunk", gate("refs/heads/main", "refs/remotes/origin/HEAD refs/remotes/origin/trunk", "refs/remotes/origin/main", "refs/remotes/origin/trunk"), "trunk", "main"},
		{"origin HEAD gitmsg/social, local both", gate("refs/heads/dev", "refs/heads/gitmsg/social", "refs/heads/main", "refs/remotes/origin/HEAD refs/remotes/origin/gitmsg/social", "refs/remotes/origin/dev", "refs/remotes/origin/gitmsg/social", "refs/remotes/origin/main"), "gitmsg/social", "dev main"},
		{"origin HEAD gitmsg/social, only on origin", gate("refs/heads/main", "refs/remotes/origin/HEAD refs/remotes/origin/gitmsg/social", "refs/remotes/origin/dev", "refs/remotes/origin/gitmsg/social", "refs/remotes/origin/main"), "gitmsg/social", "dev main"},
		{"origin HEAD gitmsg/social, only local", gate("refs/heads/gitmsg/social", "refs/heads/main", "refs/remotes/origin/HEAD refs/remotes/origin/gitmsg/social"), "gitmsg/social", "main"},
		{"only other names", gate("refs/heads/beta", "refs/heads/alpha"), "alpha", "beta"},
		{"only a content branch", gate("refs/heads/gitmsg/social"), "gitmsg/social", ""},
		{"dangling origin HEAD, local release", gate("refs/heads/main", "refs/heads/release", "refs/remotes/origin/HEAD refs/remotes/origin/release"), "release", "main"},
		{"origin HEAD names refs/heads/trunk", gate("refs/heads/main", "refs/heads/trunk", "refs/remotes/origin/HEAD refs/heads/trunk", "refs/remotes/origin/main", "refs/remotes/origin/trunk"), "main", "trunk"},
		{"origin HEAD a plain hash", gate("refs/heads/main", "refs/heads/trunk", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk"), "main", "trunk"},
		{"origin HEAD master, local main and master", gate("refs/heads/main", "refs/heads/master", "refs/remotes/origin/HEAD refs/remotes/origin/master"), "master", "main"},
		{"local main and master", gate("refs/heads/master", "refs/heads/main"), "main", "master"},
		{"case Main and MAIN", gate("refs/heads/MAIN", "refs/heads/Main", "refs/heads/Master"), "MAIN", "Main Master"},
		{"slash name", gate("refs/heads/main", "refs/heads/release/1.x", "refs/remotes/origin/HEAD refs/remotes/origin/release/1.x", "refs/remotes/origin/release/1.x"), "release/1.x", "main"},
		{"local branch named origin/trunk", gate("refs/heads/main", "refs/heads/origin/trunk", "refs/heads/trunk", "refs/remotes/origin/HEAD refs/remotes/origin/trunk", "refs/remotes/origin/trunk"), "trunk", "main origin/trunk"},
		{"master after another name, no main", gate("refs/heads/alpha", "refs/heads/master"), "master", "alpha"},
		{"a content branch and a later code branch", gate("refs/heads/gitmsg/social", "refs/heads/zed"), "zed gitmsg/social", ""},
		{"content branches and code", gate("refs/heads/gitmsg/social", "refs/heads/gitmsg/pm", "refs/heads/zed", "refs/heads/main", "refs/heads/feature"), "main gitmsg/pm gitmsg/social", "feature zed"},
	}
	for _, c := range cases {
		stable, code := parseHomeRefs(c.gate)
		if homeNames(stable) != c.stable || homeNames(code) != c.code {
			t.Errorf("%s: stable %q code %q, want %q and %q", c.name, homeNames(stable), homeNames(code), c.stable, c.code)
		}
	}
}
