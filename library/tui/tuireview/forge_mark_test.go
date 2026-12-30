// forge_mark_test.go - Tests of the gray mark of a commit that a forge signed in the commit rows of the pull request detail
package tuireview

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestPRDetail_commitRowForgeMark: after the diff load, the commit row of a commit that the key of a forge signed shows the mark directly after its author, the row of a commit of another key shows none, and a glyph in the name of an author shows as no mark.
func TestPRDetail_commitRowForgeMark(t *testing.T) {
	testutil.OpenTempCache(t, "")
	dir := formTestRepo(t, "https://forge.example/team/app.git")
	ws := gitmsg.ReadWorkspace(dir)
	const forgeKey, otherKey = "0123456789ABCDEF0123456789ABCDEF01234567", "FEDCBA9876543210FEDCBA9876543210FEDCBA98"
	commit := func(name, subject, key string) {
		t.Helper()
		if _, err := git.ExecGit(dir, []string{"-c", "user.name=" + name, "commit", "--allow-empty", "-m", subject}); err != nil {
			t.Fatalf("commit: %v", err)
		}
		head, err := git.ExecGit(dir, []string{"rev-parse", "HEAD"})
		if err != nil {
			t.Fatalf("rev-parse: %v", err)
		}
		if err := cache.InsertCommits([]cache.Commit{{Hash: strings.TrimSpace(head.Stdout)[:12], RepoURL: ws.RepoURL, Branch: "feature", AuthorName: name, AuthorEmail: "form-test@example.com", Message: subject, Timestamp: time.Now(), SignerKey: &key}}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
	}
	if _, err := git.ExecGit(dir, []string{"switch", "-c", "feature"}); err != nil {
		t.Fatalf("switch: %v", err)
	}
	commit("Ada", "Merged on the forge", forgeKey)
	commit("Bob", "Signed by a person", otherKey)
	commit("Eve "+"\u26bf", "Glyph in the name", otherKey)
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO core_verified_bindings (key_fingerprint, email, source, forge_host, verified, resolved_at) VALUES (?, '', 'forge_signed', 'forge.test', 1, '2025-06-01T12:00:00Z')`, forgeKey)
		return err
	}); err != nil {
		t.Fatalf("write the forge_signed row: %v", err)
	}
	pr := review.PullRequest{ItemHead: resolve.ItemHead{ID: string(ws.RepoURL) + "#commit:abcdef012345@gitmsg/review", Repository: ws.RepoURL}, State: review.PRStateOpen, Base: "#branch:main", Head: "#branch:feature"}
	v := newPRDetailView(dir)
	v.SetSize(120, 40)
	state := &tuicore.State{Width: 120, Height: 40, Registry: tuicore.NewRegistry(), Router: tuicore.NewRouter(tuicore.LocReviewPRDetail(pr.ID))}
	v.Activate(state)
	load := v.Update(prDetailLoadedMsg{ws: ws, pr: &pr}, state)
	if load == nil {
		t.Fatal("the load of a local pull request starts no diff load")
	}
	v.Update(load(), state)
	got := ansi.Strip(v.sectionList.View())
	for _, want := range []string{"Merged on the forge  Ada ⚿ · ", "Signed by a person  Bob · ", "Glyph in the name  Eve  · "} {
		if !strings.Contains(got, want) {
			t.Errorf("detail %q, want the row %q", got, want)
		}
	}
	if n := strings.Count(got, "⚿"); n != 1 {
		t.Errorf("detail %q has %d marks, want 1", got, n)
	}
}
