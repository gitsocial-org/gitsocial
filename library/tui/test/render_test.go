// render_test.go - A render reads the fields of its view and starts no git process and no cache query
package test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
	"github.com/gitsocial-org/gitsocial/library/tui/tuisocial"
)

// renderLocations returns a location with fixture data for each route whose view loads an item, a repository or a list.
func renderLocations(f *Fixture) map[string]tuicore.Location {
	locs := map[string]tuicore.Location{}
	for _, loc := range []tuicore.Location{
		tuicore.LocPMIssueDetail(f.IssueID), tuicore.LocPMEditIssue(f.IssueID), tuicore.LocPMIssueHistory(f.IssueID),
		tuicore.LocPMMilestoneDetail(f.MilestoneID), tuicore.LocPMEditMilestone(f.MilestoneID), tuicore.LocPMMilestoneHistory(f.MilestoneID),
		tuicore.LocPMSprintDetail(f.SprintID), tuicore.LocPMEditSprint(f.SprintID), tuicore.LocPMSprintHistory(f.SprintID),
		tuicore.LocReleaseDetail(f.ReleaseID), tuicore.LocReleaseEdit(f.ReleaseID), tuicore.LocReleaseSBOM(f.ReleaseID), tuicore.LocReleaseHistory(f.ReleaseID),
		tuicore.LocMemoDetail(f.MemoID), tuicore.LocMemoHistory(f.EditedMemoID),
		tuicore.LocReviewPRDetail(f.PRID), tuicore.LocReviewEditPR(f.PRID), tuicore.LocReviewFeedback(f.PRID, ""), tuicore.LocReviewPRHistory(f.PRID),
		tuicore.LocReviewDiff(f.PRID), tuicore.LocReviewInterdiff(f.PRID),
		tuicore.LocDetail(f.PostID), tuicore.LocHistory(f.PostID), tuicore.LocSocialPostForm("comment", f.PostID),
		tuicore.LocRepository(f.ForkURL, ""), tuicore.LocRepoBranches(f.ForkURL), tuicore.LocRepoTags(""), tuicore.LocExploreRelated(f.ForkURL),
		tuicore.LocRepoLists(f.ForkURL), tuicore.LocAnalyticsRepo(f.ForkURL), tuicore.LocMemoSessionItems(fixtureSessionID),
		tuicore.LocConfig("social"), tuicore.LocSearchQuery("hello"),
	} {
		locs[loc.Path] = loc
	}
	return locs
}

// countReads counts the git processes and the cache queries that fn starts: each connection that the pool closes after use is one query, while the pool keeps no idle connection.
func countReads(t *testing.T, fn func()) (gitProcesses, queries int64) {
	t.Helper()
	var calls atomic.Int64
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		calls.Add(1)
		return git.DefaultExec(ctx, workdir, args)
	})
	defer restore()
	db := cache.DB()
	db.SetMaxIdleConns(0)
	defer db.SetMaxIdleConns(16)
	before := db.Stats().MaxIdleClosed
	fn()
	return calls.Load(), db.Stats().MaxIdleClosed - before
}

// checkCounter fails the test when the counter does not give one query for one query.
func checkCounter(t *testing.T) {
	t.Helper()
	if _, queries := countReads(t, func() {
		_, _ = cache.QueryLocked(func(db *sql.DB) (int, error) {
			var n int
			return n, db.QueryRow(`SELECT 1`).Scan(&n)
		})
	}); queries != 1 {
		t.Fatalf("the counter gives %d for one query, want 1", queries)
	}
}

// renderTwice renders the view of the location after its load two times and fails on a git process or a cache query.
func renderTwice(t *testing.T, h *Harness, loc tuicore.Location) {
	t.Helper()
	for i := range 2 {
		processes, queries := countReads(t, func() { h.Rendered() })
		if processes != 0 || queries != 0 {
			t.Errorf("render %d of %s: %d git processes, %d cache queries, want none", i+1, loc.Key(), processes, queries)
		}
	}
}

// TestViews_renderStartsNoGit opens each route, lets its load end, and renders it two times: no render starts a git process or makes a cache query.
func TestViews_renderStartsNoGit(t *testing.T) {
	f := getFixture(t)
	checkCounter(t)
	locs := renderLocations(f)
	h := New(t, f.Workdir, f.CacheDir)
	for _, meta := range tuicore.AllViewMetas() {
		loc, ok := locs[meta.Path]
		if !ok {
			loc = tuicore.Location{Path: meta.Path}
		}
		t.Run(meta.Path, func(t *testing.T) {
			h.NavigateTo(loc)
			renderTwice(t, h, loc)
		})
	}
}

// TestViews_renderOfLinksAndFiles renders the data that only some items have: an issue with a link and an edit, and a feedback on a line of a file with a suggestion.
func TestViews_renderOfLinksAndFiles(t *testing.T) {
	f := SetupFixture(t)
	ws := gitmsg.ReadWorkspace(f.Workdir)
	linked := pm.CreateIssue(ws, "Issue with a link", "", pm.CreateIssueOptions{Blocks: []string{f.IssueID}})
	if !linked.Success {
		t.Fatal("seed: issue")
	}
	subject := "Issue with a link (edited)"
	if res := pm.UpdateIssue(ws, linked.Data.ID, pm.UpdateIssueOptions{Subject: &subject}); !res.Success {
		t.Fatal("seed: edit")
	}
	commit, err := git.CommitFiles(f.Workdir, "refs/heads/theme-file", "theme", map[string][]byte{"theme.css": []byte("body {\n  color: black;\n}\n")})
	if err != nil {
		t.Fatalf("CommitFiles: %v", err)
	}
	pr := review.CreatePR(ws, "Pull request with a file", "", review.CreatePROptions{Base: "main", Head: "theme-file"})
	if !pr.Success {
		t.Fatalf("seed: pull request: %s", pr.Error.Text())
	}
	if res := review.CreateFeedback(ws, "Use a variable\n\n```suggestion\n  color: var(--fg);\n```", review.CreateFeedbackOptions{PullRequest: pr.Data.ID, Commit: commit, File: "theme.css", NewLine: 2, Suggestion: true}); !res.Success {
		t.Fatalf("seed: feedback: %s", res.Error.Text())
	}
	checkCounter(t)
	h := New(t, f.Workdir, f.CacheDir)
	for _, row := range []struct {
		loc  tuicore.Location
		keys []string
		want string
	}{
		{tuicore.LocPMIssueDetail(linked.Data.ID), nil, "Add dark mode support"},
		{tuicore.LocPMIssueHistory(linked.Data.ID), []string{"down", "enter"}, "Add dark mode support"},
		{tuicore.LocReviewPRDetail(pr.Data.ID), nil, "color: black"},
	} {
		t.Run(row.loc.Path, func(t *testing.T) {
			h.NavigateTo(row.loc)
			h.SendKeys(row.keys...)
			if out := rendered(h); !strings.Contains(out, row.want) {
				t.Errorf("%s does not show %q:\n%s", row.loc.Key(), row.want, out)
			}
			renderTwice(t, h, row.loc)
		})
	}
}

// TestViews_activateReadsInItsCommand opens and refreshes each view that read its data on the UI goroutine: the view starts no git process and no cache query before its command runs, and shows its data after.
func TestViews_activateReadsInItsCommand(t *testing.T) {
	f := getFixture(t)
	checkCounter(t)
	for _, row := range []struct {
		loc  tuicore.Location
		want string
	}{
		{tuicore.LocRepoBranches(""), "All branches"},
		{tuicore.LocRepoTags(""), "No tags"},
		{tuicore.Location{Path: "/social/explore"}, "bob/repo"},
		{tuicore.Location{Path: "/cache"}, "Repositories"},
		{tuicore.LocForks, "github.com/bob/repo"},
		{tuicore.LocListRepos("memo-inherits"), "github.com/acme/handbook"},
		{tuicore.LocMemoInherits, string(f.InheritURL)},
		{tuicore.Location{Path: "/memo/session"}, fixtureSessionID},
	} {
		t.Run(row.loc.Path, func(t *testing.T) {
			h := New(t, f.Workdir, f.CacheDir)
			for _, step := range []string{"activate", "refresh"} {
				var cmd tea.Cmd
				processes, queries := countReads(t, func() { cmd = h.hold(push(row.loc)) })
				if processes != 0 || queries != 0 || cmd == nil {
					t.Errorf("%s of %s: %d git processes, %d cache queries, a command %v; want none, none and a command", step, row.loc.Key(), processes, queries, cmd != nil)
				}
				h.processCmds(cmd, 0)
				if out := rendered(h); !strings.Contains(out, row.want) {
					t.Errorf("%s of %s does not show %q:\n%s", step, row.loc.Key(), row.want, out)
				}
			}
		})
	}
}

// TestPRDetail_pushWithAnErrorRemovesTheUnpushedMark: a push to two remotes whose second fails moved the tracking ref of the head, so the result with its error removes the mark of a tip that is not on the remote.
func TestPRDetail_pushWithAnErrorRemovesTheUnpushedMark(t *testing.T) {
	f := SetupFixture(t)
	ws := gitmsg.ReadWorkspace(f.Workdir)
	pushed, err := git.CommitFiles(f.Workdir, "refs/heads/feat", "pushed", map[string][]byte{"a.txt": []byte("one\n")})
	if err != nil {
		t.Fatalf("CommitFiles: %v", err)
	}
	if _, err := git.ExecGit(f.Workdir, []string{"update-ref", "refs/remotes/origin/feat", pushed}); err != nil {
		t.Fatalf("update-ref: %v", err)
	}
	local, err := git.CommitFiles(f.Workdir, "refs/heads/feat", "local", map[string][]byte{"a.txt": []byte("two\n")})
	if err != nil {
		t.Fatalf("CommitFiles: %v", err)
	}
	pr := review.CreatePR(ws, "Pull request of a push", "", review.CreatePROptions{Base: "main", Head: "feat"})
	if !pr.Success {
		t.Fatalf("CreatePR: %s", pr.Error.Text())
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT OR REPLACE INTO review_branch_observations (repo_url, branch, tip, branch_exists, observed_at) VALUES (?, 'feat', ?, 1, '2025-10-21T12:00:00Z')`, ws.RepoURL, pushed[:12])
		return err
	}); err != nil {
		t.Fatalf("observation: %v", err)
	}
	h := New(t, f.Workdir, f.CacheDir)
	h.NavigateTo(tuicore.LocReviewPRDetail(pr.Data.ID))
	if out := rendered(h); !strings.Contains(out, "tip not on remote") {
		t.Fatalf("the detail before the push has no mark:\n%s", out)
	}
	if _, err := git.ExecGit(f.Workdir, []string{"update-ref", "refs/remotes/origin/feat", local}); err != nil {
		t.Fatalf("update-ref: %v", err)
	}
	h.sendMsg(tuisocial.PushCompletedMsg{Err: errors.New("remote backup: connection refused")})
	if out := rendered(h); strings.Contains(out, "tip not on remote") || !strings.Contains(out, "Push failed: remote backup") {
		t.Errorf("the detail after a push result with an error keeps the mark or has no error:\n%s", out)
	}
}
