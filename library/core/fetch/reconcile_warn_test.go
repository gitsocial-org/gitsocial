// reconcile_warn_test.go - Tests of the warn line of a failed reconcile in the workspace sync
package fetch

import (
	"bytes"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestIngestWorkspaceCommits_warnsOfAFailedReconcile: a reconcile that fails in the workspace sync gives a warn line with its error, and the ingest goes on.
func TestIngestWorkspaceCommits_warnsOfAFailedReconcile(t *testing.T) {
	testutil.OpenTempCache(t, sharedCacheDir)
	dir := t.TempDir()
	if err := git.Init(dir, "main"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	hash := datedCommit(t, dir, "one", time.Now())
	// An edit with no version row, and a trigger that refuses the apply of the edit to its original.
	if err := cache.ExecLocked(func(db *sql.DB) error {
		for _, statement := range []string{
			`INSERT INTO core_commits (repo_url, hash, branch, message, timestamp) VALUES ('https://example.test/r', 'aaaaaaaaaaaa', 'main', 'original', '2026-01-01T00:00:00Z')`,
			`INSERT INTO core_commits (repo_url, hash, branch, message, timestamp, edits, is_edit_commit) VALUES ('https://example.test/r', 'bbbbbbbbbbbb', 'main', 'edit', '2026-01-02T00:00:00Z', '#commit:aaaaaaaaaaaa@main', 1)`,
			`CREATE TRIGGER refuse_apply BEFORE UPDATE OF has_edits ON core_commits BEGIN SELECT RAISE(ABORT, 'apply refused'); END`,
		} {
			if _, err := db.Exec(statement); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	output := &bytes.Buffer{}
	log.Init(log.Config{Level: log.LevelWarn, Output: output})
	defer log.Init(log.Config{Level: log.LevelInfo})
	ws := gitmsg.ReadWorkspace(dir)
	if err := IngestWorkspaceCommits(ws, "main", []string{hash}, nil); err != nil {
		t.Fatalf("IngestWorkspaceCommits() error = %v", err)
	}
	if !strings.Contains(output.String(), "workspace sync reconcile failed") || !strings.Contains(output.String(), "apply refused") {
		t.Errorf("log of the ingest = %q, want a warn line of the failed reconcile with its error", output)
	}
}
