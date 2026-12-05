// view_issues_test.go - Tests for the load and the pages of the issue list
package tuipm

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestLoadIssues_remoteRepositoryPrefersTheNamesOfTheWorkspace: the issue list of a remote repository holds the issues of that repository and names a contributor by the name of the workspace, as the base did.
func TestLoadIssues_remoteRepositoryPrefersTheNamesOfTheWorkspace(t *testing.T) {
	template, err := testutil.NewRepoTemplate()
	if err != nil {
		t.Fatalf("NewRepoTemplate() error = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(template) })
	workdir := testutil.CopyRepo(t, template)
	const workspaceURL, remoteURL = "https://example.com/team/app", "https://example.com/other/lib"
	if _, err := git.ExecGit(workdir, []string{"remote", "add", "origin", workspaceURL + ".git"}); err != nil {
		t.Fatalf("git remote add: %v", err)
	}
	testutil.OpenTempCache(t, "")
	if err := cache.InsertCommits([]cache.Commit{
		{Hash: "aaaaaaaaaaaa", RepoURL: workspaceURL, Branch: "main", AuthorName: "Ada Workspace", AuthorEmail: "ada@example.com", Message: "one", Timestamp: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
		{Hash: "bbbbbbbbbbbb", RepoURL: remoteURL, Branch: "gitmsg/pm", AuthorName: "Ada Remote", AuthorEmail: "ada@example.com", Message: "Remote issue\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; v=\"0.1.0\"", Timestamp: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)},
	}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if err := pm.InsertPMItem(pm.PMItem{RepoURL: remoteURL, Hash: "bbbbbbbbbbbb", Branch: "gitmsg/pm", Type: "issue", State: "open"}); err != nil {
		t.Fatalf("InsertPMItem() error = %v", err)
	}
	v := newIssuesView(workdir)
	v.repoURL = remoteURL
	msg, ok := v.loadIssues()().(issuesLoadedMsg)
	if !ok || msg.Err != nil {
		t.Fatalf("loadIssues() = %+v, want a loaded message", msg)
	}
	if len(msg.Issues) != 1 || msg.Issues[0].Repository != remoteURL {
		t.Errorf("issues = %+v, want the one issue of the repository of the route", msg.Issues)
	}
	if got := msg.ContributorNames["ada@example.com"]; got != "Ada Workspace" {
		t.Errorf("name of ada@example.com = %q, want the name of the workspace", got)
	}
}

// TestIssuesPaging_overForkRows fills the first page and keeps the next page when a registered fork mirrors each issue of the workspace.
func TestIssuesPaging_overForkRows(t *testing.T) {
	template, err := testutil.NewRepoTemplate()
	if err != nil {
		t.Fatalf("NewRepoTemplate() error = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(template) })
	workdir := testutil.CopyRepo(t, template)
	const workspaceURL, forkURL = "https://example.com/team/app", "https://example.com/fork/app"
	if _, err := git.ExecGit(workdir, []string{"remote", "add", "origin", workspaceURL + ".git"}); err != nil {
		t.Fatalf("git remote add: %v", err)
	}
	testutil.OpenTempCache(t, "")
	if err := gitmsg.AddFork(workdir, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	for i := 0; i <= tuicore.PageSize; i++ {
		hash := fmt.Sprintf("a%011d", i)
		when := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Second)
		for _, repo := range []protocol.RepoID{workspaceURL, forkURL} {
			if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: repo, Branch: "gitmsg/pm", AuthorName: "Bob", AuthorEmail: "bob@example.com", Message: "Issue " + hash, Timestamp: when}}); err != nil {
				t.Fatalf("InsertCommits() error = %v", err)
			}
			if err := pm.InsertPMItem(pm.PMItem{RepoURL: repo, Hash: hash, Branch: "gitmsg/pm", Type: "issue", State: "open"}); err != nil {
				t.Fatalf("InsertPMItem() error = %v", err)
			}
		}
	}
	view := newIssuesView(workdir)
	first, ok := view.loadIssues()().(issuesLoadedMsg)
	if !ok || first.Err != nil || len(first.Issues) != tuicore.PageSize || !first.HasMore || first.Total != tuicore.PageSize+1 {
		t.Fatalf("first page: %d issues, more %v, total %d, error %v; want %d, true, %d", len(first.Issues), first.HasMore, first.Total, first.Err, tuicore.PageSize, tuicore.PageSize+1)
	}
	view.Update(first, &tuicore.State{})
	next, ok := view.loadMoreIssues()().(issuesLoadedMsg)
	if !ok || next.Err != nil || len(next.Issues) != 1 || next.HasMore || next.Issues[0].Repository != workspaceURL {
		t.Errorf("next page: %d issues, more %v, error %v; want the 1 issue of the workspace and no more", len(next.Issues), next.HasMore, next.Err)
	}
}

// TestLoadIssues_remoteRepositoryHasNoForkOfTheWorkspace: the issue list of a followed repository holds no issue of a registered fork of the workspace.
func TestLoadIssues_remoteRepositoryHasNoForkOfTheWorkspace(t *testing.T) {
	template, err := testutil.NewRepoTemplate()
	if err != nil {
		t.Fatalf("NewRepoTemplate() error = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(template) })
	workdir := testutil.CopyRepo(t, template)
	const workspaceURL, forkURL, remoteURL = "https://example.com/team/app", "https://example.com/fork/app", "https://example.com/other/lib"
	if _, err := git.ExecGit(workdir, []string{"remote", "add", "origin", workspaceURL + ".git"}); err != nil {
		t.Fatalf("git remote add: %v", err)
	}
	testutil.OpenTempCache(t, "")
	if err := gitmsg.AddFork(workdir, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	for hash, repo := range map[string]protocol.RepoID{"bbbbbbbbbbbb": remoteURL, "cccccccccccc": forkURL} {
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: repo, Branch: "gitmsg/pm", AuthorName: "Bob", AuthorEmail: "bob@example.com", Message: "Issue " + hash, Timestamp: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)}}); err != nil {
			t.Fatalf("InsertCommits() error = %v", err)
		}
		if err := pm.InsertPMItem(pm.PMItem{RepoURL: repo, Hash: hash, Branch: "gitmsg/pm", Type: "issue", State: "open"}); err != nil {
			t.Fatalf("InsertPMItem() error = %v", err)
		}
	}
	v := newIssuesView(workdir)
	v.repoURL = remoteURL
	msg, ok := v.loadIssues()().(issuesLoadedMsg)
	if !ok || msg.Err != nil || len(msg.Issues) != 1 || msg.Issues[0].Repository != remoteURL || msg.Total != 1 {
		t.Errorf("issues = %+v, total %d; want the one issue of the followed repository", msg.Issues, msg.Total)
	}
}

// TestLoadIssues_showAllListsACanceledIssue: the "show all" mode of the issue list has no state filter, so it lists a canceled issue as pm issue list --state all does.
func TestLoadIssues_showAllListsACanceledIssue(t *testing.T) {
	template, err := testutil.NewRepoTemplate()
	if err != nil {
		t.Fatalf("NewRepoTemplate() error = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(template) })
	workdir := testutil.CopyRepo(t, template)
	testutil.OpenTempCache(t, "")
	issue := pm.CreateIssue(gitmsg.ReadWorkspace(workdir), "Dropped work", "", pm.CreateIssueOptions{})
	if !issue.Success {
		t.Fatalf("CreateIssue() failed: %s", issue.Error.Message)
	}
	canceled := pm.StateCancelled
	if updated := pm.UpdateIssue(gitmsg.ReadWorkspace(workdir), issue.Data.ID, pm.UpdateIssueOptions{State: &canceled}); !updated.Success {
		t.Fatalf("UpdateIssue() failed: %s", updated.Error.Message)
	}
	v := newIssuesView(workdir)
	v.showAll = true
	msg, ok := v.loadIssues()().(issuesLoadedMsg)
	if !ok || msg.Err != nil || len(msg.Issues) != 1 || msg.Total != 1 {
		t.Errorf("first page: %d issues, total %d, error %v; want the canceled issue", len(msg.Issues), msg.Total, msg.Err)
	}
	more, ok := v.loadMoreIssues()().(issuesLoadedMsg)
	if !ok || more.Err != nil || len(more.Issues) != 1 {
		t.Errorf("page from the start: %d issues, error %v; want the canceled issue", len(more.Issues), more.Err)
	}
}

// TestIssuesPaging_oneTimestamp shows each issue one time when the issues of two pages have one timestamp and a registered fork mirrors each issue.
func TestIssuesPaging_oneTimestamp(t *testing.T) {
	template, err := testutil.NewRepoTemplate()
	if err != nil {
		t.Fatalf("NewRepoTemplate() error = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(template) })
	workdir := testutil.CopyRepo(t, template)
	const workspaceURL, forkURL = "https://example.com/team/app", "https://example.com/fork/app"
	if _, err := git.ExecGit(workdir, []string{"remote", "add", "origin", workspaceURL + ".git"}); err != nil {
		t.Fatalf("git remote add: %v", err)
	}
	testutil.OpenTempCache(t, "")
	if err := gitmsg.AddFork(workdir, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	const count = tuicore.PageSize + 2
	when := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < count; i++ {
		hash := fmt.Sprintf("a%011d", (i*37)%count)
		for _, repo := range []protocol.RepoID{workspaceURL, forkURL} {
			if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: repo, Branch: "gitmsg/pm", AuthorName: "Bob", AuthorEmail: "bob@example.com", Message: "Issue " + hash, Timestamp: when}}); err != nil {
				t.Fatalf("InsertCommits() error = %v", err)
			}
			if err := pm.InsertPMItem(pm.PMItem{RepoURL: repo, Hash: hash, Branch: "gitmsg/pm", Type: "issue", State: "open"}); err != nil {
				t.Fatalf("InsertPMItem() error = %v", err)
			}
		}
	}
	view := newIssuesView(workdir)
	first, ok := view.loadIssues()().(issuesLoadedMsg)
	if !ok || first.Err != nil || len(first.Issues) != tuicore.PageSize || !first.HasMore {
		t.Fatalf("first page: %d issues, more %v, error %v; want %d and more", len(first.Issues), first.HasMore, first.Err, tuicore.PageSize)
	}
	view.Update(first, &tuicore.State{})
	next, ok := view.loadMoreIssues()().(issuesLoadedMsg)
	if !ok || next.Err != nil || next.HasMore {
		t.Fatalf("next page: more %v, error %v; want no more", next.HasMore, next.Err)
	}
	view.Update(next, &tuicore.State{})
	seen := map[string]bool{}
	for _, issue := range view.allIssues {
		if seen[issue.ID] || issue.Repository != workspaceURL {
			t.Errorf("issue %s is listed again or is not of the workspace", issue.ID)
		}
		seen[issue.ID] = true
	}
	if len(seen) != count {
		t.Errorf("the two pages hold %d issues, want %d", len(seen), count)
	}
}
