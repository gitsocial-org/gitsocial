// view_pr_detail_test.go - The merge, close and adopt keys and the stale marker of the pull request detail
package tuireview

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestPRDetailKeys_targetOfTheWorkspace: merge and adopt act on a pull request of the workspace or a registered fork that is for the workspace, as the list reads it; close also acts on the own pull request for another repository.
func TestPRDetailKeys_targetOfTheWorkspace(t *testing.T) {
	dir := formTestRepo(t, "https://forge.example/team/app.git")
	const fork, stranger = "https://forge.example/fork/app", "https://forge.example/other/app"
	if err := gitmsg.AddFork(dir, fork); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	ws := gitmsg.ReadWorkspace(dir).RepoURL
	cases := []struct {
		name, repo, base         string
		merge, closes, adoptable bool
	}{
		{"a registered fork for the workspace", fork, string(ws + "#branch:main"), true, true, true},
		{"a registered fork for itself", fork, "#branch:main", false, false, false},
		{"a repository that is not registered", stranger, string(ws + "#branch:main"), false, false, false},
		{"the own pull request for the fork", string(ws), fork + "#branch:main", false, true, false},
		{"the own pull request for the workspace", string(ws), "#branch:main", true, true, false},
	}
	loaded := gitmsg.ReadWorkspace(dir)
	press := func(pr review.PullRequest, key rune) *prDetailView {
		v := newPRDetailView(dir)
		state := &tuicore.State{}
		v.Update(prDetailLoadedMsg{ws: loaded, pr: &pr}, state)
		if len(v.ws.Forks) != 1 || v.ws.Forks[0] != fork {
			t.Fatalf("forks of the detail = %v, want the fork of the load", v.ws.Forks)
		}
		v.Update(tea.KeyPressMsg{Code: key, Text: string(key)}, state)
		return v
	}
	for _, c := range cases {
		pr := review.PullRequest{ID: c.repo + "#commit:abcdef012345@gitmsg/review", Repository: protocol.RepoID(c.repo), State: review.PRStateOpen, Base: c.base, Head: "#branch:feature"}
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

// TestPRDetailStaleMarker_headOfTheWorkspace: a head of the workspace whose tip is not ahead of its remote has the updated marker, not the push marker.
func TestPRDetailStaleMarker_headOfTheWorkspace(t *testing.T) {
	testutil.OpenTempCache(t, "")
	dir := formTestRepo(t, "https://forge.example/team/app.git")
	ws := gitmsg.ReadWorkspace(dir)
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO review_branch_observations (repo_url, branch, tip, branch_exists, observed_at) VALUES (?, ?, ?, 1, ?)`, ws.RepoURL, "feature", "bbb222333444", "2025-10-21T12:00:00Z")
		return err
	}); err != nil {
		t.Fatalf("insert observation: %v", err)
	}
	v := newPRDetailView(dir)
	v.ws = ws
	v.pr = &review.PullRequest{Repository: ws.RepoURL, State: review.PRStateOpen, Head: "#branch:feature", HeadTip: "aaa111222333"}
	v.observation = &review.PRObservation{HeadExists: true, HeadTip: "bbb222333444"}
	if got := v.tipStaleMarker("head", v.pr.HeadTip); !strings.Contains(got, "updated to #bbb222333444") {
		t.Errorf("marker = %q, want the updated marker", got)
	}
}

// TestPRViews_personKey: the "m" key of the list, the me mark of the pull request and feedback cards and the version of a review in the detail find a person in another case of the email.
func TestPRViews_personKey(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const user = "bob@example.com"
	mine, other := resolve.Author{Email: "Bob@Example.COM"}, resolve.Author{Email: "carol@example.com"}
	state := &tuicore.State{Width: 100, Height: 40, Registry: tuicore.NewRegistry()}
	list := newPRsView(t.TempDir())
	list.SetSize(100, 40)
	list.Update(prsLoadedMsg{ws: gitmsg.Workspace{Email: user}, prs: []review.PullRequest{{ID: "#commit:aaa000000001", Author: mine}, {ID: "#commit:aaa000000002", Author: other}}}, state)
	list.Update(tea.KeyPressMsg{Code: 'm', Text: "m"}, state)
	if got := len(list.cardList.Items()); got != 1 {
		t.Errorf("pull requests after the mine key = %d, want the 1 of the user", got)
	}
	if !prToCardWithOptions(review.PullRequest{Author: mine}, prToCardOptions{UserEmail: user}).Header.IsMe {
		t.Error("pull request card has no me mark")
	}
	if !feedbackToCard(review.Feedback{Author: mine}, user, false, false, nil).Header.IsMe {
		t.Error("feedback card has no me mark")
	}
	v := newPRDetailView(t.TempDir())
	v.SetSize(120, 80)
	v.ws = gitmsg.Workspace{Email: "dave@example.com"}
	v.pr = &review.PullRequest{ID: "#commit:aaa000000001", State: review.PRStateOpen}
	v.reviews = []review.Feedback{{ID: "#commit:fb0000000001", Author: mine, Content: "Looks good"}}
	v.versionReviews = []review.VersionAwareReview{{ReviewerEmail: "BOB@example.com", Stale: true, ReviewedLabel: "v1"}}
	v.buildSections()
	if got := v.sectionList.View(); !strings.Contains(got, "reviewed v1 [stale]") {
		t.Errorf("detail = %q, want the version of the review of the same person", got)
	}
}
