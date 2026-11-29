// view_issues_test.go - Tests for the load of the issue list
package tuipm

import (
	"os"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestLoadIssues_remoteRepositoryPrefersTheNamesOfTheWorkspace: the issue list of a remote repository names a contributor by the name of the workspace, as the base did.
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
		{Hash: "bbbbbbbbbbbb", RepoURL: remoteURL, Branch: "main", AuthorName: "Ada Remote", AuthorEmail: "ada@example.com", Message: "two", Timestamp: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)},
	}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	v := newIssuesView(workdir)
	v.repoURL = remoteURL
	msg, ok := v.loadIssues()().(issuesLoadedMsg)
	if !ok || msg.Err != nil {
		t.Fatalf("loadIssues() = %+v, want a loaded message", msg)
	}
	if got := msg.ContributorNames["ada@example.com"]; got != "Ada Workspace" {
		t.Errorf("name of ada@example.com = %q, want the name of the workspace", got)
	}
}
