// view_forks_test.go - The fork view and the forks that do not answer
package tuiviews

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestForksView_noAnswer: the row of a fork that does not answer shows the time of its first failure in place of the last fetch, also for a fork that no fetch read; the row of another fork shows its last fetch, and a fact of a repository that is no registered fork shows nothing.
func TestForksView_noAnswer(t *testing.T) {
	testutil.OpenTempCache(t, "")
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.name", "Test"}, {"config", "user.email", "test@example.com"}} {
		if _, err := git.ExecGit(dir, args); err != nil {
			t.Fatal(err)
		}
	}
	const fetched, gone, never, removed = "https://example.com/a/fetched", "https://example.com/b/gone", "https://example.com/c/never", "https://example.com/d/removed"
	for _, fork := range []string{fetched, gone, never} {
		if err := gitmsg.AddFork(dir, fork); err != nil {
			t.Fatal(err)
		}
	}
	lastFetch := time.Now().Add(-3 * 24 * time.Hour)
	for _, fork := range []protocol.RepoID{fetched, gone} {
		if err := cache.InsertRepository(cache.Repository{URL: fork, Branch: "main", LastFetch: sql.NullString{String: lastFetch.Format(time.RFC3339), Valid: true}}); err != nil {
			t.Fatal(err)
		}
	}
	since := time.Now().Add(-2 * 24 * time.Hour)
	for _, fork := range []protocol.RepoID{gone, never, removed} {
		for _, at := range []time.Time{since, time.Now()} {
			if err := cache.RecordNoAnswer(fork, "gone", at); err != nil {
				t.Fatal(err)
			}
		}
	}
	v := NewForksView(dir)
	state := &tuicore.State{Workdir: dir, Width: 120, Height: 40, Registry: tuicore.NewRegistry(), Router: tuicore.NewRouter(tuicore.LocForks)}
	v.Update(v.Activate(state)(), state)
	rows := map[string]string{}
	for _, line := range strings.Split(ansiEscape.ReplaceAllString(v.Render(state), ""), "\n") {
		for _, fork := range []string{fetched, gone, never, removed} {
			if strings.Contains(line, strings.TrimPrefix(fork, "https://")) {
				rows[fork] = line
			}
		}
	}
	noAnswer := "no answer, " + tuicore.FormatTime(since)
	for _, fork := range []string{gone, never} {
		if !strings.Contains(rows[fork], noAnswer) {
			t.Errorf("row of %s = %q, want %q", fork, rows[fork], noAnswer)
		}
	}
	if row := rows[fetched]; !strings.Contains(row, tuicore.FormatTime(lastFetch)) || strings.Contains(row, "no answer") {
		t.Errorf("row of %s = %q, want its last fetch", fetched, row)
	}
	if row, ok := rows[removed]; ok {
		t.Errorf("a row of a repository that is no fork: %q", row)
	}
}
