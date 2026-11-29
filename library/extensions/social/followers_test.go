// followers_test.go - Tests for follower tracking
package social

import (
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
)

func TestInsertFollower(t *testing.T) {
	setupTestDB(t)
	err := insertFollower(gitmsg.Workspace{RepoURL: "https://github.com/bob/repo"}, "https://github.com/alice/repo", "list1", "abc123456789", time.Now())
	if err != nil {
		t.Fatalf("insertFollower() error = %v", err)
	}
}

func TestGetFollowers(t *testing.T) {
	setupTestDB(t)
	workspace := "https://github.com/bob/repo"
	insertFollower(gitmsg.Workspace{RepoURL: workspace}, "https://github.com/alice/repo", "list1", "aaa111222333", time.Now().Add(-1*time.Hour))
	insertFollower(gitmsg.Workspace{RepoURL: workspace}, "https://github.com/charlie/repo", "list1", "bbb111222333", time.Now())

	followers, err := GetFollowers(gitmsg.Workspace{RepoURL: workspace})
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
	insertFollower(gitmsg.Workspace{RepoURL: workspace}, "https://github.com/alice/repo", "list1", "aaa111222333", time.Now())
	insertFollower(gitmsg.Workspace{RepoURL: workspace}, "https://github.com/charlie/repo", "list1", "bbb111222333", time.Now())

	set, err := GetFollowerSet(gitmsg.Workspace{RepoURL: workspace})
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
