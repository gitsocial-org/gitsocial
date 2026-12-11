// view_interdiff_test.go - The interdiff view reads the versions of a pull request with the value of its load
package tuireview

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestInterdiffLoad_versionsOfTheWorkspace checks that a relative reference names the pull request of the workspace, not one of another repository with the same hash.
func TestInterdiffLoad_versionsOfTheWorkspace(t *testing.T) {
	testutil.OpenTempCache(t, "")
	workspace := formTestRepo(t, "https://forge.example/team/app.git")
	if _, err := git.ExecGit(workspace, []string{"branch", "feature"}); err != nil {
		t.Fatalf("git branch: %v", err)
	}
	pr := review.CreatePR(gitmsg.ReadWorkspace(workspace), "Add a feature", "", review.CreatePROptions{Base: "main", Head: "feature"})
	if !pr.Success {
		t.Fatalf("CreatePR = %+v", pr.Error)
	}
	ref := protocol.ParseRef(pr.Data.ID)
	const other = "https://forge.example/other/app"
	if err := cache.InsertCommits([]cache.Commit{{Hash: ref.Value, RepoURL: other, Branch: "gitmsg/review", AuthorName: "Bob", AuthorEmail: "bob@example.com", Message: "another pull request", Timestamp: time.Now()}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if err := review.InsertReviewItem(review.ReviewItem{RepoURL: other, Hash: ref.Value, Branch: "gitmsg/review", Type: "pull-request", State: "open"}); err != nil {
		t.Fatalf("InsertReviewItem: %v", err)
	}
	relative := protocol.CreateRef(protocol.RefTypeCommit, ref.Value, "", ref.Branch)
	state := &tuicore.State{Router: tuicore.NewRouter(tuicore.Location{Path: "/review/interdiff", Params: map[string]string{"prID": relative}})}
	msg, ok := newInterdiffView(workspace).Activate(state)().(interdiffLoadedMsg)
	if !ok || len(msg.versions) != 1 || msg.versions[0].RepoURL != gitmsg.ReadWorkspace(workspace).RepoURL {
		t.Errorf("load = %+v, want the one version of the pull request", msg)
	}
}

// TestInterdiff_stepsOnTheVersions checks that the interdiff starts on the last two versions when the newest row is a proposal, that [ steps to the pair before over the versions only, and that the title shows the number and the label of each version.
func TestInterdiff_stepsOnTheVersions(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const owner, fork, branch = "https://example.invalid/owner/interdiff", "https://example.invalid/fork/interdiff", "gitmsg/review"
	header := func(edit string) string {
		return `GitMsg: ext="review"; type="pull-request"; state="open"; base-tip="0e4000000000"; head-tip="0e4000000001"; ` + edit + `v="0.1.0"`
	}
	edits := `edits="#commit:a1aaaaaaaaaa@gitmsg/review"; `
	rows := []cache.Commit{
		{Hash: "a1aaaaaaaaaa", RepoURL: owner, Message: "V1\n\n" + header("")},
		{Hash: "b1bbbbbbbbbb", RepoURL: owner, Message: "V2\n\n" + header(edits)},
		{Hash: "c1cccccccccc", RepoURL: fork, Message: "P1\n\n" + header(`edits="`+owner+`#commit:a1aaaaaaaaaa@gitmsg/review"; `)},
		{Hash: "d1dddddddddd", RepoURL: owner, Message: "V3\n\n" + header(edits)},
		{Hash: "e1eeeeeeeeee", RepoURL: fork, Message: "P2\n\n" + header(`edits="`+owner+`#commit:a1aaaaaaaaaa@gitmsg/review"; `)},
	}
	for i := range rows {
		rows[i].Branch, rows[i].AuthorName, rows[i].Timestamp = branch, "A", time.Date(2026, 1, 1, i, 0, 0, 0, time.UTC)
	}
	if err := cache.InsertCommits(rows); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if _, err := cache.ReconcileVersions(); err != nil {
		t.Fatalf("ReconcileVersions: %v", err)
	}
	if err := review.InsertReviewItem(review.ReviewItem{RepoURL: owner, Hash: "a1aaaaaaaaaa", Branch: branch, Type: "pull-request", State: "open"}); err != nil {
		t.Fatalf("InsertReviewItem: %v", err)
	}
	state := &tuicore.State{Router: tuicore.NewRouter(tuicore.Location{Path: "/review/interdiff", Params: map[string]string{"prID": owner + "#commit:a1aaaaaaaaaa@" + branch}})}
	v := newInterdiffView(t.TempDir())
	v.Update(v.Activate(state)(), state)
	if got, want := v.Title(), protocol.TypeGlyph("pull-request", "")+"  Interdiff · #2 v2 → #3 current"; got != want || v.errMsg != "" {
		t.Errorf("the first title = %q, error %q, want %q and no error", got, v.errMsg, want)
	}
	v.Update(v.Update(tea.KeyPressMsg{Code: '['}, state)(), state)
	if got, want := v.Title(), protocol.TypeGlyph("pull-request", "")+"  Interdiff · #1 original → #2 v2"; got != want {
		t.Errorf("the title after [ = %q, want %q", got, want)
	}
}

// TestInterdiff_oneVersionAndAProposal checks that the interdiff of one version and one proposal says that two versions are necessary and that a proposal is not a step.
func TestInterdiff_oneVersionAndAProposal(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const owner, fork, branch = "https://example.invalid/owner/single", "https://example.invalid/fork/single", "gitmsg/review"
	header := `GitMsg: ext="review"; type="pull-request"; state="open"; base-tip="0e4100000000"; head-tip="0e4100000001"; `
	rows := []cache.Commit{
		{Hash: "a2aaaaaaaaaa", RepoURL: owner, Message: "V1\n\n" + header + `v="0.1.0"`},
		{Hash: "b2bbbbbbbbbb", RepoURL: fork, Message: "P1\n\n" + header + `edits="` + owner + `#commit:a2aaaaaaaaaa@gitmsg/review"; v="0.1.0"`},
	}
	for i := range rows {
		rows[i].Branch, rows[i].AuthorName, rows[i].Timestamp = branch, "A", time.Date(2026, 1, 1, i, 0, 0, 0, time.UTC)
	}
	if err := cache.InsertCommits(rows); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if _, err := cache.ReconcileVersions(); err != nil {
		t.Fatalf("ReconcileVersions: %v", err)
	}
	if err := review.InsertReviewItem(review.ReviewItem{RepoURL: owner, Hash: "a2aaaaaaaaaa", Branch: branch, Type: "pull-request", State: "open"}); err != nil {
		t.Fatalf("InsertReviewItem: %v", err)
	}
	state := &tuicore.State{Router: tuicore.NewRouter(tuicore.Location{Path: "/review/interdiff", Params: map[string]string{"prID": owner + "#commit:a2aaaaaaaaaa@" + branch}})}
	v := newInterdiffView(t.TempDir())
	v.Update(v.Activate(state)(), state)
	if want := "Need two versions for an interdiff: a proposal is not a step"; v.errMsg != want {
		t.Errorf("the text of one version and one proposal = %q, want %q", v.errMsg, want)
	}
}
