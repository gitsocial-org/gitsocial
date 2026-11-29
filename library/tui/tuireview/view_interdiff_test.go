// view_interdiff_test.go - The interdiff view reads the versions of a pull request with the value of its load
package tuireview

import (
	"testing"
	"time"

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
