// fetch_test.go - Tests for release fetch wrapper
package release

import (
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

func TestProcessors(t *testing.T) {
	procs := Processors()
	if len(procs) != 1 {
		t.Errorf("len(Processors()) = %d, want 1", len(procs))
	}
}

func TestFetchRepository_error(t *testing.T) {
	setupTestDB(t)
	res := FetchRepository(gitmsg.Workspace{}, t.TempDir(), "file:///nonexistent/path/repo", "gitmsg/release")
	if res.Success {
		t.Error("FetchRepository() should fail for non-existent repo")
	}
}

func TestFetchRepository_defaultBranch(t *testing.T) {
	setupTestDB(t)
	res := FetchRepository(gitmsg.Workspace{}, t.TempDir(), "file:///nonexistent/path/repo", "")
	if res.Success {
		t.Error("FetchRepository() should fail for non-existent repo")
	}
}

func TestFetchRepository_success(t *testing.T) {
	setupTestDB(t)
	srcDir := initTestRepo(t)
	git.CreateCommitOnBranch(srcDir, "gitmsg/release", "Release v1.0.0\n\n"+`GitMsg: ext="release"; tag="v1.0.0"; v="0.1.0"`)

	bareDir := t.TempDir()
	git.ExecGit(bareDir, []string{"init", "--bare"})
	git.ExecGit(srcDir, []string{"push", bareDir, "gitmsg/release"})

	cacheDir := t.TempDir()
	res := FetchRepository(gitmsg.ReadWorkspace(srcDir), cacheDir, protocol.Address(bareDir), "gitmsg/release")
	if !res.Success {
		t.Fatalf("FetchRepository() failed: %s", res.Error.Message)
	}
	if res.Data.Items < 1 {
		t.Errorf("expected at least 1 item, got %d", res.Data.Items)
	}
}

// TestFetchRepository_rangeHasTheDateOfTheCommand: the fetch range of one repository ends at the date of the value, not in the year 0001.
func TestFetchRepository_rangeHasTheDateOfTheCommand(t *testing.T) {
	setupTestDB(t)
	srcDir := initTestRepo(t)
	git.CreateCommitOnBranch(srcDir, "gitmsg/release", "Release v1.0.0\n\n"+`GitMsg: ext="release"; tag="v1.0.0"; v="0.1.0"`)
	bareDir := t.TempDir()
	git.ExecGit(bareDir, []string{"init", "--bare"})
	git.ExecGit(srcDir, []string{"push", bareDir, "gitmsg/release"})
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	ws := gitmsg.Workspace{Dir: srcDir, Now: now, Today: "2026-06-15"}
	if res := FetchRepository(ws, t.TempDir(), protocol.Address(bareDir), "gitmsg/release"); !res.Success {
		t.Fatalf("FetchRepository() failed: %s", res.Error.Message)
	}
	ranges, err := cache.GetFetchRanges(protocol.RepoID(bareDir))
	if err != nil || len(ranges) == 0 {
		t.Fatalf("GetFetchRanges() = %v, %v, want one range or more", ranges, err)
	}
	for _, r := range ranges {
		if r.RangeStart < "2000" || r.RangeEnd < "2000" {
			t.Errorf("range %s to %s has a date before 2000", r.RangeStart, r.RangeEnd)
		}
		if r.RangeEnd != ws.Today {
			t.Errorf("range end = %s, want %s", r.RangeEnd, ws.Today)
		}
	}
}
