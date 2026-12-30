// view_issues_test.go - Tests for the load, the pages and the keys of the issue list
package tuipm

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// issueForkURL is a registered fork of the workspace of the list tests.
const issueForkURL = "https://example.com/fork/app"

// seedIssues stores one open issue for each hash in each repository, at the time of the function of its index, with an assignee.
func seedIssues(t *testing.T, repos []protocol.RepoID, hashes []string, when func(i int) time.Time, assignee string) {
	t.Helper()
	commits := make([]cache.Commit, 0, len(hashes)*len(repos))
	items := make([]pm.PMItem, 0, len(hashes)*len(repos))
	for i, hash := range hashes {
		for _, repo := range repos {
			commits = append(commits, cache.Commit{Hash: hash, RepoURL: repo, Branch: pm.PMBranch, AuthorName: "Bob", AuthorEmail: "bob@example.com", Message: "Issue " + hash, Timestamp: when(i)})
			items = append(items, pm.PMItem{RepoURL: repo, Hash: hash, Branch: pm.PMBranch, Type: "issue", State: "open", Assignees: assignee})
		}
	}
	if err := cache.InsertCommits(commits); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if err := pm.InsertPMItems(items); err != nil {
		t.Fatalf("InsertPMItems() error = %v", err)
	}
}

// issueHashes returns count hashes in the order of the function of an index.
func issueHashes(count int, index func(i int) int) []string {
	hashes := make([]string, count)
	for i := range hashes {
		hashes[i] = fmt.Sprintf("a%011d", index(i))
	}
	return hashes
}

// secondsFrom returns the time of an index, one second after the time of the index before it.
func secondsFrom(i int) time.Time {
	return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Second)
}

// openIssues opens the issue list of a location and runs its load.
func openIssues(workdir string, loc tuicore.Location) (listView, *tuicore.State) {
	view := issueKind.newView(workdir)
	state := newListState(view, loc)
	runList(view, state, view.Activate(state))
	return view, state
}

// workspaceWithFork makes the workspace of the list tests with a registered fork.
func workspaceWithFork(t *testing.T) string {
	t.Helper()
	workdir := newListWorkspace(t)
	if err := gitmsg.AddFork(workdir, issueForkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	return workdir
}

// TestLoadIssues_remoteRepositoryPrefersTheNamesOfTheWorkspace: the issue list of a remote repository holds the issues of that repository and names a contributor by the name of the workspace, as the base did.
func TestLoadIssues_remoteRepositoryPrefersTheNamesOfTheWorkspace(t *testing.T) {
	workdir := newListWorkspace(t)
	const remoteURL = "https://example.com/other/lib"
	if err := cache.InsertCommits([]cache.Commit{
		{Hash: "aaaaaaaaaaaa", RepoURL: listWorkspaceURL, Branch: "main", AuthorName: "Ada Workspace", AuthorEmail: "ada@example.com", Message: "one", Timestamp: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
		{Hash: "bbbbbbbbbbbb", RepoURL: remoteURL, Branch: "gitmsg/pm", AuthorName: "Ada Remote", AuthorEmail: "ada@example.com", Message: "Remote issue\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; v=\"0.1.0\"", Timestamp: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)},
	}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if err := pm.InsertPMItem(pm.PMItem{RepoURL: remoteURL, Hash: "bbbbbbbbbbbb", Branch: "gitmsg/pm", Type: "issue", State: "open", Assignees: "ada@example.com"}); err != nil {
		t.Fatalf("InsertPMItem() error = %v", err)
	}
	view, state := openIssues(workdir, tuicore.Location{Path: "/pm/issues", Params: map[string]string{"url": remoteURL, "branch": "gitmsg/pm"}})
	if got := listIDs(view); len(got) != 1 || protocol.ParseRef(got[0]).Repository != remoteURL {
		t.Errorf("rows = %v, want the one issue of the repository of the route", got)
	}
	if body := renderList(view, state); !strings.Contains(body, "☛  Ada Workspace") {
		t.Errorf("the card does not name the assignee by the name of the workspace:\n%s", body)
	}
}

// TestIssuesList_namesOnTheNextPage: an issue of the next page names its assignee by the contributor name.
func TestIssuesList_namesOnTheNextPage(t *testing.T) {
	workdir := newListWorkspace(t)
	if err := cache.InsertCommits([]cache.Commit{{Hash: "cccccccccccc", RepoURL: listWorkspaceURL, Branch: "main", AuthorName: "Ada Lovelace", AuthorEmail: "ada@example.com", Message: "one", Timestamp: secondsFrom(0)}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	seedIssues(t, []protocol.RepoID{listWorkspaceURL}, issueHashes(tuicore.PageSize+1, func(i int) int { return i }), secondsFrom, "ada@example.com")
	view, state := openIssues(workdir, tuicore.Location{Path: "/pm/issues"})
	runList(view, state, view.LoadMorePosts())
	for range tuicore.PageSize {
		sendListKey(view, state, "j")
	}
	if body := renderList(view, state); view.GetItemCount() != tuicore.PageSize+1 || !strings.Contains(body, "Issue a00000000000") || !strings.Contains(body, "☛  Ada Lovelace") {
		t.Errorf("the next page: %d rows; want the last issue with the name of its assignee:\n%s", view.GetItemCount(), body)
	}
}

// TestIssuesPaging_overForkRows fills the first page and keeps the next page when a registered fork mirrors each issue of the workspace.
func TestIssuesPaging_overForkRows(t *testing.T) {
	workdir := workspaceWithFork(t)
	seedIssues(t, []protocol.RepoID{listWorkspaceURL, issueForkURL}, issueHashes(tuicore.PageSize+1, func(i int) int { return i }), secondsFrom, "")
	view, state := openIssues(workdir, tuicore.Location{Path: "/pm/issues"})
	if got, want := view.Title(), fmt.Sprintf("%s  Open Issues · 1/%d", issueKind.glyph, tuicore.PageSize+1); view.GetItemCount() != tuicore.PageSize || got != want {
		t.Fatalf("first page: %d rows, title %q; want %d rows and %q", view.GetItemCount(), got, tuicore.PageSize, want)
	}
	runList(view, state, view.LoadMorePosts())
	ids := listIDs(view)
	if len(ids) != tuicore.PageSize+1 || protocol.ParseRef(ids[len(ids)-1]).Repository != listWorkspaceURL {
		t.Errorf("next page: %d rows; want the 1 issue of the workspace added", len(ids))
	}
	if more := view.LoadMorePosts(); more != nil {
		t.Error("after the last page the view loads another page")
	}
}

// TestLoadIssues_remoteRepositoryHasNoForkOfTheWorkspace: the issue list of a followed repository holds no issue of a registered fork of the workspace.
func TestLoadIssues_remoteRepositoryHasNoForkOfTheWorkspace(t *testing.T) {
	workdir := workspaceWithFork(t)
	const remoteURL = "https://example.com/other/lib"
	seedIssues(t, []protocol.RepoID{remoteURL}, []string{"bbbbbbbbbbbb"}, secondsFrom, "")
	seedIssues(t, []protocol.RepoID{issueForkURL}, []string{"cccccccccccc"}, secondsFrom, "")
	view, _ := openIssues(workdir, tuicore.Location{Path: "/pm/issues", Params: map[string]string{"url": remoteURL, "branch": "gitmsg/pm"}})
	if got := listIDs(view); len(got) != 1 || protocol.ParseRef(got[0]).Repository != remoteURL || !strings.HasSuffix(view.Title(), "· 1/1") {
		t.Errorf("rows = %v, title %q; want the one issue of the followed repository", got, view.Title())
	}
}

// TestLoadIssues_showAllListsACanceledIssue: the "show all" mode of the issue list has no state filter, so it lists a canceled issue as pm issue list --state all does.
func TestLoadIssues_showAllListsACanceledIssue(t *testing.T) {
	workdir := newListWorkspace(t)
	issue := pm.CreateIssue(gitmsg.ReadWorkspace(workdir), "Dropped work", "", pm.CreateIssueOptions{})
	if !issue.Success {
		t.Fatalf("CreateIssue() failed: %s", issue.Error.Message)
	}
	canceled := pm.StateCancelled
	if updated := pm.UpdateIssue(gitmsg.ReadWorkspace(workdir), issue.Data.ID, pm.UpdateIssueOptions{State: &canceled}); !updated.Success {
		t.Fatalf("UpdateIssue() failed: %s", updated.Error.Message)
	}
	view, state := openIssues(workdir, tuicore.Location{Path: "/pm/issues"})
	if view.GetItemCount() != 0 {
		t.Fatalf("open issues = %d, want none", view.GetItemCount())
	}
	runList(view, state, sendListKey(view, state, "F"))
	if got := listIDs(view); len(got) != 1 || !strings.HasSuffix(view.Title(), "All Issues · 1/1") {
		t.Errorf("All: rows %v, title %q; want the canceled issue", got, view.Title())
	}
}

// TestIssuesPaging_oneTimestamp shows each issue one time when the issues of two pages have one timestamp and a registered fork mirrors each issue.
func TestIssuesPaging_oneTimestamp(t *testing.T) {
	workdir := workspaceWithFork(t)
	const count = tuicore.PageSize + 2
	seedIssues(t, []protocol.RepoID{listWorkspaceURL, issueForkURL}, issueHashes(count, func(i int) int { return (i * 37) % count }), func(int) time.Time { return secondsFrom(0) }, "")
	view, state := openIssues(workdir, tuicore.Location{Path: "/pm/issues"})
	if view.GetItemCount() != tuicore.PageSize {
		t.Fatalf("first page: %d issues, want %d", view.GetItemCount(), tuicore.PageSize)
	}
	runList(view, state, view.LoadMorePosts())
	seen := map[string]bool{}
	for _, id := range listIDs(view) {
		if seen[id] || protocol.ParseRef(id).Repository != listWorkspaceURL {
			t.Errorf("issue %s is listed again or is not of the workspace", id)
		}
		seen[id] = true
	}
	if len(seen) != count {
		t.Errorf("the two pages hold %d issues, want %d", len(seen), count)
	}
}

// navigation returns the location of the navigation of a command, or an empty location.
func navigation(cmd tea.Cmd) tuicore.Location {
	if cmd == nil {
		return tuicore.Location{}
	}
	msg, _ := cmd().(tuicore.NavigateMsg)
	return msg.Location
}

// TestIssuesList_keysOfTheView: K opens the forks, n the new issue form, both in the footer; a new issue loads the list from the top with the selection on row 1.
func TestIssuesList_keysOfTheView(t *testing.T) {
	workdir := newListWorkspace(t)
	seedListRows(t, issueKind, openRows(issueKind, 5, func(int) bool { return false })...)
	view, state := openIssues(workdir, tuicore.Location{Path: "/pm/issues"})
	if footer := renderList(view, state); !strings.Contains(footer, "n:new  F:filter  m:mine  K:forks  r:refresh  p:push") {
		t.Errorf("the footer does not have the keys of the list in their order:\n%s", footer)
	}
	if got := navigation(sendListKey(view, state, "K")); got.Path != tuicore.LocForks.Path {
		t.Errorf("K opens %q, want %q", got.Path, tuicore.LocForks.Path)
	}
	if got := navigation(sendListKey(view, state, "n")); got.Path != tuicore.LocPMNewIssue.Path {
		t.Errorf("n opens %q, want %q", got.Path, tuicore.LocPMNewIssue.Path)
	}
	sendListKey(view, state, "j")
	sendListKey(view, state, "j")
	newest := seedListRows(t, issueKind, listRow{index: 9, state: "open", author: "bob@example.com"})[9]
	runList(view, state, view.Update(issueCreatedMsg{Issue: pm.Issue{ItemHead: resolve.ItemHead{ID: newest}}}, state))
	if first, _ := view.GetItemAt(0); first != newest || !strings.HasSuffix(view.Title(), "· 1/6") {
		t.Errorf("after a new issue: first row %s, title %q; want the new issue and row 1 of 6", first, view.Title())
	}
	if cmd := view.Update(issueCreatedMsg{Err: fmt.Errorf("write failed")}, state); cmd != nil {
		t.Error("a failed create loads the list")
	}
}

// TestIssuesList_mineWithNoUserEmailKeepsEachRow: with no email of the user, "mine" keeps each issue.
func TestIssuesList_mineWithNoUserEmailKeepsEachRow(t *testing.T) {
	workdir := newListWorkspace(t)
	if _, err := git.ExecGit(workdir, []string{"config", "--unset", "user.email"}); err != nil {
		t.Fatalf("git config --unset user.email: %v", err)
	}
	seedIssues(t, []protocol.RepoID{listWorkspaceURL}, issueHashes(3, func(i int) int { return i }), secondsFrom, "bob@example.com")
	view, state := openIssues(workdir, tuicore.Location{Path: "/pm/issues"})
	runList(view, state, sendListKey(view, state, "m"))
	if got := view.GetItemCount(); got != 3 {
		t.Errorf("mine with no email of the user: %d rows, want the 3 issues", got)
	}
}

// TestIssuesList_unpushedMark: the card of an issue that is not pushed has the mark ⇡, and the card of a pushed issue has none.
func TestIssuesList_unpushedMark(t *testing.T) {
	workdir := newListWorkspace(t)
	if res := pm.CreateIssue(gitmsg.ReadWorkspace(workdir), "Pushed issue", "", pm.CreateIssueOptions{}); !res.Success {
		t.Fatalf("CreateIssue: %s", res.Error.Message)
	}
	if _, err := git.ExecGit(workdir, []string{"update-ref", "refs/remotes/origin/" + pm.PMBranch, pm.PMBranch}); err != nil {
		t.Fatalf("git update-ref: %v", err)
	}
	if res := pm.CreateIssue(gitmsg.ReadWorkspace(workdir), "Unpushed issue", "", pm.CreateIssueOptions{}); !res.Success {
		t.Fatalf("CreateIssue: %s", res.Error.Message)
	}
	view, state := openIssues(workdir, tuicore.Location{Path: "/pm/issues"})
	marks := map[string]bool{}
	for _, line := range strings.Split(renderList(view, state), "\n") {
		for _, subject := range []string{"Pushed issue", "Unpushed issue"} {
			if strings.Contains(line, subject) {
				marks[subject] = strings.Contains(line, "⇡")
			}
		}
	}
	if len(marks) != 2 || !marks["Unpushed issue"] || marks["Pushed issue"] {
		t.Errorf("unpushed marks = %v, want the mark on the unpushed issue only", marks)
	}
}

// TestLoadIssues_remoteRouteCountsItsRepository: the title of the issue list of a followed repository has the count of that repository, not of the workspace.
func TestLoadIssues_remoteRouteCountsItsRepository(t *testing.T) {
	workdir := newListWorkspace(t)
	const remoteURL = "https://example.com/other/lib"
	seedIssues(t, []protocol.RepoID{remoteURL}, issueHashes(2, func(i int) int { return i }), secondsFrom, "")
	seedIssues(t, []protocol.RepoID{listWorkspaceURL}, issueHashes(3, func(i int) int { return 10 + i }), secondsFrom, "")
	view, _ := openIssues(workdir, tuicore.Location{Path: "/pm/issues", Params: map[string]string{"url": remoteURL, "branch": pm.PMBranch}})
	if got := view.Title(); view.GetItemCount() != 2 || !strings.HasSuffix(got, "· 1/2") {
		t.Errorf("remote route: %d rows, title %q; want the 2 issues of the followed repository and 1/2", view.GetItemCount(), got)
	}
}
