// author_time_test.go - The time of the cache row of a local social write
package social

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestWriters_storeTheAuthorTime: the row of a post, a comment and an edit has the author time of its commit, as a sync into an empty cache stores it.
func TestWriters_storeTheAuthorTime(t *testing.T) {
	workdir := initWorkspace(t)
	t.Setenv("GIT_AUTHOR_DATE", "2020-02-03T04:05:06Z")
	ws := gitmsg.ReadWorkspace(workdir)
	post := CreatePost(ws, "A post with a past author time", nil)
	if !post.Success {
		t.Fatalf("CreatePost: %s", post.Error.Message)
	}
	comment := CreateComment(ws, post.Data.ID, "A comment", nil)
	if !comment.Success {
		t.Fatalf("CreateComment: %s", comment.Error.Message)
	}
	edit := EditPost(ws, post.Data.ID, "The edited post", nil)
	if !edit.Success {
		t.Fatalf("EditPost: %s", edit.Error.Message)
	}
	written := map[string]string{"post": post.Data.Display.CommitHash, "comment": comment.Data.Display.CommitHash, "edit": edit.Data.Display.CommitHash}
	stored := func(hash string) cache.Commit {
		t.Helper()
		row, err := cache.GetCommit(protocol.CommitKey{RepoURL: ws.RepoURL, Hash: hash})
		if err != nil {
			t.Fatalf("cache.GetCommit(%s): %v", hash, err)
		}
		return row
	}
	local := map[string]cache.Commit{}
	for name, hash := range written {
		commit, err := git.GetCommit(workdir, hash)
		if err != nil || commit == nil {
			t.Fatalf("git.GetCommit(%s): %v", hash, err)
		}
		local[name] = stored(hash)
		if !local[name].Timestamp.Equal(commit.Timestamp) {
			t.Errorf("the %s row has the time %s, want the author time %s", name, local[name].Timestamp, commit.Timestamp)
		}
	}
	testutil.OpenTempCache(t, testCacheDir)
	if err := syncWorkspace(workdir); err != nil {
		t.Fatalf("sync into an empty cache: %v", err)
	}
	for name, hash := range written {
		if synced := stored(hash); !synced.Timestamp.Equal(local[name].Timestamp) {
			t.Errorf("the %s row of the sync has the time %s, the row of the write %s", name, synced.Timestamp, local[name].Timestamp)
		}
	}
}
