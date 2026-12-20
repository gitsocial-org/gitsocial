// item_marks_test.go - Tests that the release card, which does not show the editor, shows no author mark after an edit by another person
package tuirelease

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestReleaseCard_hiddenEditorNoMark: the card of a release of Ann that Bob edited, each version signed with a binding, shows no editor and so no author mark; a release with no edit has the mark.
func TestReleaseCard_hiddenEditorNoMark(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const repo = protocol.RepoID("https://example.test/team/up")
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-b", "main"}, {"remote", "add", "origin", string(repo) + ".git"}} {
		if _, err := git.ExecGit(dir, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	edited, plain := testutil.EditedByAnother(t, cache.Commit{RepoURL: repo, Branch: release.ReleaseBranch}, "release", "release")
	for _, hash := range []string{"a10000000001", "a20000000001", "a10000000002"} {
		if err := release.InsertReleaseItem(release.ReleaseItem{RepoURL: repo, Hash: hash, Branch: release.ReleaseBranch, Tag: "v" + hash, Version: hash}); err != nil {
			t.Fatalf("InsertReleaseItem() error = %v", err)
		}
	}
	page := loadReleases(dir, tuicore.PagedQuery{Limit: 10})
	if page.Err != nil {
		t.Fatalf("loadReleases() error = %v", page.Err)
	}
	marks := map[string]string{}
	for _, row := range page.Rows {
		item := row.Item.(tuicore.Item)
		marks[item.ID] = item.VerifiedEmail
	}
	if got, ok := marks[edited]; !ok || got != "" {
		t.Errorf("edited release: author mark %q (listed %v), want none", got, ok)
	}
	if got := marks[plain]; got != "ann@example.test" {
		t.Errorf("release with no edit: author mark %q, want ann@example.test", got)
	}
}
