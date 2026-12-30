// view_pr_detail_test.go - The merge, close and adopt keys, the stale marker and the second location of the pull request detail
package tuireview

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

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
		pr := review.PullRequest{ItemHead: resolve.ItemHead{ID: c.repo + "#commit:abcdef012345@gitmsg/review", Repository: protocol.RepoID(c.repo)}, State: review.PRStateOpen, Base: c.base, Head: "#branch:feature"}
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
	v.pr = &review.PullRequest{ItemHead: resolve.ItemHead{Repository: ws.RepoURL}, State: review.PRStateOpen, Head: "#branch:feature", HeadTip: "aaa111222333"}
	v.observation = &review.PRObservation{HeadExists: true, HeadTip: "bbb222333444"}
	if got := v.tipStaleMarker("head", v.pr.HeadTip); !strings.Contains(got, "updated to #bbb222333444") {
		t.Errorf("marker = %q, want the updated marker", got)
	}
}

// TestPRViews_personKey: the "m" key of the list, the me mark of the pull request and feedback cards and the version of a review in the detail find a person in another case of the email.
func TestPRViews_personKey(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const user = "bob@example.com"
	mine := resolve.Author{Email: "Bob@Example.COM"}
	if got, want := mineAfterTheKey(t, "Form-Test@Example.COM"); len(got) != 1 || got[0] != want {
		t.Errorf("pull requests after the mine key = %v, want the 1 %s of the user", got, want)
	}
	if !prToCardWithOptions(review.PullRequest{ItemHead: resolve.ItemHead{Author: mine}}, prToCardOptions{UserEmail: user}).Header.IsMe {
		t.Error("pull request card has no me mark")
	}
	if !feedbackToCard(review.Feedback{ItemHead: resolve.ItemHead{Author: mine}}, user, false, false, nil).Header.IsMe {
		t.Error("feedback card has no me mark")
	}
	v := newPRDetailView(t.TempDir())
	v.SetSize(120, 80)
	v.ws = gitmsg.Workspace{Email: "dave@example.com"}
	v.pr = &review.PullRequest{ItemHead: resolve.ItemHead{ID: "#commit:aaa000000001"}, State: review.PRStateOpen}
	v.reviews = []review.Feedback{{ItemHead: resolve.ItemHead{ID: "#commit:fb0000000001", Author: mine}, Content: "Looks good"}}
	v.versionReviews = []review.VersionAwareReview{{ReviewerEmail: "BOB@example.com", Stale: true, ReviewedLabel: "v1"}}
	v.buildSections()
	if got := v.sectionList.View(); !strings.Contains(got, "reviewed v1 [stale]") {
		t.Errorf("detail = %q, want the version of the review of the same person", got)
	}
}

// TestPRDetail_secondPullRequestOfAnotherRepository: a pull request of a repository that is not local shows no "commits behind" row of the pull request before.
func TestPRDetail_secondPullRequestOfAnotherRepository(t *testing.T) {
	dir := formTestRepo(t, "https://forge.example/team/app.git")
	ws := gitmsg.ReadWorkspace(dir)
	first := review.PullRequest{ItemHead: resolve.ItemHead{ID: string(ws.RepoURL) + "#commit:abcdef012345@gitmsg/review", Repository: ws.RepoURL}, State: review.PRStateOpen, Base: "#branch:main", Head: "#branch:feature"}
	second := review.PullRequest{ItemHead: resolve.ItemHead{ID: "https://forge.example/other/app#commit:fedcba543210@gitmsg/review", Repository: "https://forge.example/other/app"}, State: review.PRStateOpen, Base: "#branch:main", Head: "#branch:feature"}
	v := newPRDetailView(dir)
	v.SetSize(120, 40)
	state := &tuicore.State{Width: 120, Height: 40, Registry: tuicore.NewRegistry(), Router: tuicore.NewRouter(tuicore.LocReviewPRDetail(first.ID))}
	v.Activate(state)
	v.Update(prDetailLoadedMsg{ws: ws, pr: &first}, state)
	v.Update(prDetailDiffMsg{prID: first.ID, behindCount: 3}, state)
	if got := v.Render(state); !strings.Contains(got, "3 commits behind") {
		t.Fatalf("render of the first = %q, want its behind row", got)
	}
	state.Router.Replace(tuicore.LocReviewPRDetail(second.ID))
	v.Activate(state)
	v.Update(prDetailLoadedMsg{ws: ws, pr: &second}, state)
	if got := v.Render(state); strings.Contains(got, "commits behind") {
		t.Errorf("render of the second = %q, want no behind row", got)
	}
}

// TestSuggestionPreview_endBeforeTheLine: a feedback whose new-line-end is less than its new-line renders its suggestion with no panic.
func TestSuggestionPreview_endBeforeTheLine(t *testing.T) {
	file := strings.Repeat("line\n", 12)
	v := &prDetailView{pr: &review.PullRequest{}, diffCtx: review.DiffContext{Head: "head"}, fileContents: map[string]string{feedbackFileKey("head", "a.go"): file}}
	r := review.Feedback{File: "a.go", NewLine: 10, NewLineEnd: 5, Suggestion: true, Content: "```suggestion\nnew line\n```"}
	var lines []string
	func() {
		defer func() {
			if p := recover(); p != nil {
				t.Fatalf("renderSuggestionPreview panicked: %v", p)
			}
		}()
		lines = v.renderSuggestionPreview(r, 80, "", "")
	}()
	if removed := strings.Count(ansi.Strip(strings.Join(lines, "\n")), "- line"); removed != 1 {
		t.Errorf("suggestion preview = %q, want the one line of new-line as the removed line", lines)
	}
}

// bindingKey gives the key of the binding of a label in a list of bindings or choices, "" when none has the label.
func bindingKey[T tuicore.Binding | tuicore.Choice](items []T, label string) string {
	for _, item := range items {
		switch b := any(item).(type) {
		case tuicore.Binding:
			if b.Label == label {
				return b.Key
			}
		case tuicore.Choice:
			if b.Label == label {
				return b.Key
			}
		}
	}
	return ""
}

// TestPRDetailTexts_nameTheKeysOfTheBindings: the stale marker names the keys of the actions menu and its update tips, and the suggestion preview names the key of the apply suggestion binding.
func TestPRDetailTexts_nameTheKeysOfTheBindings(t *testing.T) {
	testutil.OpenTempCache(t, "")
	dir := formTestRepo(t, "https://forge.example/team/app.git")
	ws := gitmsg.ReadWorkspace(dir)
	v := newPRDetailView(dir)
	v.ws = ws
	v.pr = &review.PullRequest{ItemHead: resolve.ItemHead{Repository: ws.RepoURL}, State: review.PRStateOpen, Head: "#branch:feature", HeadTip: "aaa111222333"}
	v.observation = &review.PRObservation{HeadExists: true, HeadTip: "bbb222333444"}
	actions, update := bindingKey(v.Bindings(), "actions"), bindingKey(v.buildActionChoices(), "update tips")
	if want := "press " + actions + ", then " + update; actions == "" || update == "" || !strings.Contains(v.tipStaleMarker("head", v.pr.HeadTip), want) {
		t.Errorf("marker = %q, want %q", v.tipStaleMarker("head", v.pr.HeadTip), want)
	}
	state := &tuicore.State{Width: 100, Height: 40, Registry: tuicore.NewRegistry()}
	v.Update(tea.KeyPressMsg{Code: rune(actions[0]), Text: actions}, state)
	if cmd := v.Update(tea.KeyPressMsg{Code: rune(update[0]), Text: update}, state); cmd == nil || v.choice.IsActive() {
		t.Errorf("%s then %s gives no command, want the update of the tips", actions, update)
	}
	v.pr = &review.PullRequest{ItemHead: resolve.ItemHead{Repository: "https://forge.example/other/app"}, State: review.PRStateOpen, Head: "#branch:feature", HeadTip: "aaa111222333"}
	if got := v.tipStaleMarker("head", v.pr.HeadTip); !strings.Contains(got, "updated to #bbb222333444") || strings.Contains(got, "press") {
		t.Errorf("marker of a pull request of another repository = %q, want the new tip with no key", got)
	}
	v.diffCtx, v.fileContents = review.DiffContext{Head: "head"}, map[string]string{feedbackFileKey("head", "a.go"): "line\n"}
	apply := bindingKey(v.Bindings(), "apply suggestion")
	r := review.Feedback{File: "a.go", NewLine: 1, Suggestion: true, Content: "```suggestion\nnew line\n```"}
	if got, want := ansi.Strip(strings.Join(v.renderSuggestionPreview(r, 80, "", ""), "\n")), "["+apply+"] apply suggestion"; apply == "" || !strings.Contains(got, want) {
		t.Errorf("suggestion preview = %q, want %q", got, want)
	}
}
