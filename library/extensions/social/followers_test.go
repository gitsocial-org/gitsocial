// followers_test.go - Tests for follower tracking
package social

import (
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

func TestInsertFollower(t *testing.T) {
	setupTestDB(t)
	err := insertFollower(gitmsg.Workspace{RepoURL: "https://github.com/bob/repo"}, protocol.CommitKey{RepoURL: "https://github.com/alice/repo", Hash: "abc123456789"}, "list1", time.Now())
	if err != nil {
		t.Fatalf("insertFollower() error = %v", err)
	}
}

func TestGetFollowers(t *testing.T) {
	setupTestDB(t)
	workspace := "https://github.com/bob/repo"
	insertFollower(gitmsg.Workspace{RepoURL: protocol.RepoID(workspace)}, protocol.CommitKey{RepoURL: "https://github.com/alice/repo", Hash: "aaa111222333"}, "list1", time.Now().Add(-1*time.Hour))
	insertFollower(gitmsg.Workspace{RepoURL: protocol.RepoID(workspace)}, protocol.CommitKey{RepoURL: "https://github.com/charlie/repo", Hash: "bbb111222333"}, "list1", time.Now())

	followers, err := GetFollowers(gitmsg.Workspace{RepoURL: protocol.RepoID(workspace)})
	if err != nil {
		t.Fatalf("GetFollowers() error = %v", err)
	}
	if len(followers) != 2 {
		t.Errorf("expected 2 followers, got %d", len(followers))
	}
}

func TestGetFollowerSet(t *testing.T) {
	setupTestDB(t)
	workspace := "https://github.com/bob/repo"
	insertFollower(gitmsg.Workspace{RepoURL: protocol.RepoID(workspace)}, protocol.CommitKey{RepoURL: "https://github.com/alice/repo", Hash: "aaa111222333"}, "list1", time.Now())
	insertFollower(gitmsg.Workspace{RepoURL: protocol.RepoID(workspace)}, protocol.CommitKey{RepoURL: "https://github.com/charlie/repo", Hash: "bbb111222333"}, "list1", time.Now())

	set, err := GetFollowerSet(gitmsg.Workspace{RepoURL: protocol.RepoID(workspace)})
	if err != nil {
		t.Fatalf("GetFollowerSet() error = %v", err)
	}
	if len(set) != 2 {
		t.Errorf("expected 2 entries in set, got %d", len(set))
	}
	if !set["https://github.com/alice/repo"] {
		t.Error("alice should be in follower set")
	}
}

func TestGetFollowers_empty(t *testing.T) {
	setupTestDB(t)
	followers, err := GetFollowers(gitmsg.Workspace{RepoURL: "https://github.com/nobody/repo"})
	if err != nil {
		t.Fatalf("GetFollowers() error = %v", err)
	}
	if len(followers) != 0 {
		t.Errorf("expected 0 followers, got %d", len(followers))
	}
}
