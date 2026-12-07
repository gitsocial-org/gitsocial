// view_analytics_test.go - The network analytics read the followed lists under the git root, and a failed load shows its error
package tuiviews

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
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

// TestAnalytics_failedLoadOfASecondRepository: a failed load of repository B shows its error, not the data of repository A and not "Loading analytics..." with no end.
func TestAnalytics_failedLoadOfASecondRepository(t *testing.T) {
	view := NewAnalyticsView()
	state := &tuicore.State{Width: 120, Height: 40, Registry: tuicore.NewRegistry(), Router: tuicore.NewRouter(tuicore.LocAnalyticsRepo("https://github.com/user/first"))}
	view.Activate(state)
	view.Update(AnalyticsLoadedMsg{Data: &cache.AnalyticsData{TotalCommits: 7}}, state)
	if got := view.Render(state); !strings.Contains(got, "7 total") {
		t.Fatalf("render of A = %q, want its 7 commits", got)
	}
	state.Router.Replace(tuicore.LocAnalyticsRepo("https://github.com/user/second"))
	view.Activate(state)
	view.Update(AnalyticsLoadedMsg{Err: errors.New("no analytics of the second")}, state)
	got := view.Render(state)
	if strings.Contains(got, "7 total") || strings.Contains(got, "Loading analytics") || !strings.Contains(got, "no analytics of the second") {
		t.Errorf("render of B after a failed load = %q, want its error", got)
	}
}

// TestAnalytics_daysAtTheTimeOfTheLoad renders the analytics of a fixed load time: the due days of a milestone and the last day of the sparkline count from that time.
func TestAnalytics_daysAtTheTimeOfTheLoad(t *testing.T) {
	now := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	view := NewAnalyticsView()
	state := &tuicore.State{Width: 120, Height: 60, Registry: tuicore.NewRegistry(), Router: tuicore.NewRouter(tuicore.LocAnalyticsRepo("https://github.com/user/first"))}
	view.Activate(state)
	view.Update(AnalyticsLoadedMsg{Now: now, Data: &cache.AnalyticsData{
		TotalCommits:  3,
		CommitsPerDay: []cache.DayStat{{Date: "2025-10-21", Count: 3}},
		PM:            &cache.PMAnalytics{Milestones: []cache.MilestoneStat{{Name: "Fixed milestone", Total: 1, Due: "2025-10-31"}}},
	}}, state)
	got := ansiEscape.ReplaceAllString(view.Render(state), "")
	if !strings.Contains(got, "due Oct 31 (9 days)") {
		t.Errorf("the milestone that is due 9 days and 12 hours after the load:\n%s", got)
	}
	if !strings.Contains(got, "▁▁▁█") {
		t.Errorf("the sparkline of the commits of the day of the load ends with no full block:\n%s", got)
	}
}
