// view_pr_detail_test.go - The merge, close and adopt keys of the pull request detail
package tuireview

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestPRDetailKeys_targetOfTheWorkspace: merge and adopt act on a pull request of the workspace or a registered fork that is for the workspace, as the list reads it; close also acts on the own pull request for another repository.
func TestPRDetailKeys_targetOfTheWorkspace(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-b", "main"}, {"remote", "add", "origin", "https://forge.example/team/app.git"}} {
		if _, err := git.ExecGit(dir, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	const fork, stranger = "https://forge.example/fork/app", "https://forge.example/other/app"
	if err := gitmsg.AddFork(dir, fork); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	ws := gitmsg.ResolveRepoURL(dir)
	cases := []struct {
		name, repo, base         string
		merge, closes, adoptable bool
	}{
		{"a registered fork for the workspace", fork, ws + "#branch:main", true, true, true},
		{"a registered fork for itself", fork, "#branch:main", false, false, false},
		{"a repository that is not registered", stranger, ws + "#branch:main", false, false, false},
		{"the own pull request for the fork", ws, fork + "#branch:main", false, true, false},
		{"the own pull request for the workspace", ws, "#branch:main", true, true, false},
	}
	press := func(pr review.PullRequest, key rune) *prDetailView {
		v := newPRDetailView(dir)
		state := &tuicore.State{}
		v.Update(prDetailLoadedMsg{pr: &pr}, state)
		v.Update(tea.KeyPressMsg{Code: key, Text: string(key)}, state)
		return v
	}
	for _, c := range cases {
		pr := review.PullRequest{ID: c.repo + "#commit:abcdef012345@gitmsg/review", Repository: c.repo, State: review.PRStateOpen, Base: c.base, Head: "#branch:feature"}
		if got := press(pr, 'M').choice.IsActive(); got != c.merge {
			t.Errorf("%s: merge key = %v, want %v", c.name, got, c.merge)
		}
		if got := press(pr, 'C').confirm.IsActive(); got != c.closes {
			t.Errorf("%s: close key = %v, want %v", c.name, got, c.closes)
		}
		if got := press(pr, 'A').confirm.IsActive(); got != c.adoptable {
			t.Errorf("%s: adopt key = %v, want %v", c.name, got, c.adoptable)
		}
	}
}
