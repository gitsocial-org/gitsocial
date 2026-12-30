// edit_key_test.go - The edit key that the cache holds for an edited post
package social

import (
	"database/sql"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestEditPost_cacheHasTheEditKey: after an edit, the row of the post holds the repository and the hash of the edit, the key that the verification of the editor reads.
func TestEditPost_cacheHasTheEditKey(t *testing.T) {
	ws := gitmsg.ReadWorkspace(initWorkspace(t))
	post := CreatePost(ws, "A post to edit", nil)
	if !post.Success {
		t.Fatalf("CreatePost: %s", post.Error.Message)
	}
	edit := EditPost(ws, post.Data.ID, "The edited post", nil)
	if !edit.Success {
		t.Fatalf("EditPost: %s", edit.Error.Message)
	}
	var repoURL protocol.RepoID
	var hash string
	if err := cache.ExecLocked(func(db *sql.DB) error {
		return db.QueryRow(`SELECT COALESCE(resolved_edit_repo_url, ''), COALESCE(resolved_edit_hash, '') FROM core_commits WHERE repo_url = ? AND hash = ?`,
			ws.RepoURL, protocol.RefHash(post.Data.ID)).Scan(&repoURL, &hash)
	}); err != nil {
		t.Fatalf("read the edit key: %v", err)
	}
	if repoURL != ws.RepoURL || hash == "" || hash != edit.Data.Display.CommitHash {
		t.Errorf("the edit key of the row = %q %q, want %q %q", repoURL, hash, ws.RepoURL, edit.Data.Display.CommitHash)
	}
}
