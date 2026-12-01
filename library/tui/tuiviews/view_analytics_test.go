// view_analytics_test.go - The network analytics read the followed lists under the git root
package tuiviews

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestAnalyticsNetwork_listUnderTheGitRoot opens the network analytics from a subdirectory: the list rows are under the git root, so the followed repository is in the rankings.
func TestAnalyticsNetwork_listUnderTheGitRoot(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const followed = "https://github.com/user/followed"
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := git.ExecGit(root, []string{"init", "-q"}); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := cache.InsertCommits([]cache.Commit{{Hash: "post00000001", RepoURL: followed, Branch: "main", AuthorName: "Ada", AuthorEmail: "ada@example.com", Message: "Hello", Timestamp: time.Now().UTC().Add(-time.Hour)}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if err := cache.InsertList(cache.CachedList{ID: "following", Name: "Following", GitDir: filepath.Join(root, ".git"),
		Repositories: []cache.ListRepository{{ListID: "following", RepoURL: followed, Branch: "main"}}}); err != nil {
		t.Fatalf("InsertList() error = %v", err)
	}
	view := NewAnalyticsView()
	cmd := view.Activate(&tuicore.State{Workdir: sub, Router: tuicore.NewRouter(tuicore.LocAnalytics)})
	msg, ok := cmd().(AnalyticsLoadedMsg)
	if !ok || msg.Network == nil || len(msg.Network.Repos) != 1 || msg.Network.Repos[0].URL != followed {
		t.Errorf("network analytics = %+v, want the followed repository", msg.Network)
	}
}
