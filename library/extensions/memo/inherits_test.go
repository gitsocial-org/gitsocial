// inherits_test.go - Tests for the removal of a memo inherit as a tombstone
package memo

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/storage"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
)

func TestRemoveInherit_survivesPushAndFetch(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	dir := initTestRepo(t)
	bare := t.TempDir()
	for _, step := range [][]string{{"-C", bare, "init", "--bare"}, {"-C", dir, "remote", "set-url", "origin", bare}} {
		if _, err := git.ExecGit(dir, step); err != nil {
			t.Fatalf("git %v: %v", step, err)
		}
	}
	url := protocol.NormalizeURL("https://example.com/org-policies.git")
	if r := AddInherit(gitmsg.ReadWorkspace(dir), url); !r.Success {
		t.Fatalf("AddInherit: %s", r.Error.Message)
	}
	if _, err := gitmsg.Push(dir, false, nil, "origin", false); err != nil {
		t.Fatalf("Push() error = %v", err)
	}

	if r := RemoveInherit(gitmsg.ReadWorkspace(dir), url); !r.Success || !r.Data {
		t.Fatalf("RemoveInherit: success=%v data=%v err=%+v", r.Success, r.Data, r.Error)
	}
	if IsInherited(gitmsg.ReadWorkspace(dir), url) {
		t.Error("IsInherited = true for a tombstone")
	}
	if _, err := gitmsg.Push(dir, false, nil, "origin", false); err != nil {
		t.Fatalf("Push() error = %v", err)
	}
	if err := gitmsg.FetchStateRefs(dir, "origin"); err != nil {
		t.Fatalf("FetchStateRefs() error = %v", err)
	}

	if IsInherited(gitmsg.ReadWorkspace(dir), url) {
		t.Error("IsInherited = true after push and fetch")
	}
	if listed := ListInherits(gitmsg.ReadWorkspace(dir)); len(listed) != 0 {
		t.Errorf("ListInherits() = %v, want none", listed)
	}
	if r := RemoveInherit(gitmsg.ReadWorkspace(dir), url); !r.Success || r.Data {
		t.Errorf("second RemoveInherit: success=%v data=%v, want success=true data=false", r.Success, r.Data)
	}
}

func TestAddInherit_afterRemoval(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	dir := initTestRepo(t)
	url := protocol.NormalizeURL("https://example.com/org-policies.git")
	if r := AddInherit(gitmsg.ReadWorkspace(dir), url); !r.Success {
		t.Fatalf("AddInherit: %s", r.Error.Message)
	}
	if r := RemoveInherit(gitmsg.ReadWorkspace(dir), url); !r.Success {
		t.Fatalf("RemoveInherit: %s", r.Error.Message)
	}

	if r := AddInherit(gitmsg.ReadWorkspace(dir), url); !r.Success || !r.Data {
		t.Fatalf("second AddInherit: success=%v data=%v err=%+v", r.Success, r.Data, r.Error)
	}
	if !IsInherited(gitmsg.ReadWorkspace(dir), url) {
		t.Error("IsInherited = false after a second add")
	}
	parent, err := git.GetCommitMessage(dir, inheritRefPath(url)+"^")
	if err != nil {
		t.Fatalf("read parent: %v", err)
	}
	if msg := strings.TrimSpace(parent); msg != "" {
		t.Errorf("parent of the second add = %q, want the tombstone", msg)
	}
}

// TestInherit_fetchesAtItsAddress adds an inherit by an scp address: the list of inherits gives its identity, and the fetch points the storage clone at the address; no command contacts the host.
func TestInherit_fetchesAtItsAddress(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	dir := initTestRepo(t)
	const address = "git@example.invalid:m/r.git"
	identity := protocol.NormalizeURL(address)
	if r := AddInherit(gitmsg.ReadWorkspace(dir), address); !r.Success {
		t.Fatalf("AddInherit: %s", r.Error.Message)
	}
	if got := ListInherits(gitmsg.ReadWorkspace(dir)); len(got) != 1 || got[0] != identity {
		t.Errorf("ListInherits() = %v, want [%s]", got, identity)
	}
	msg, err := git.ExecGit(dir, []string{"log", "-1", "--format=%B", inheritRefPath(identity)})
	if err != nil {
		t.Fatalf("read the inherit ref: %v", err)
	}
	if got := strings.TrimSpace(msg.Stdout); got != address {
		t.Errorf("message of the inherit ref = %q, want the address %q", got, address)
	}
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		if len(args) > 0 && (args[0] == "fetch" || args[0] == "ls-remote") {
			return &git.ExecResult{}, errors.New("no remote is contacted in this test")
		}
		return git.DefaultExec(ctx, workdir, args)
	})
	defer restore()
	cacheDir := t.TempDir()
	social.Fetch(gitmsg.ReadWorkspace(dir), cacheDir, nil)
	upstream, err := git.ExecGit(storage.GetStorageDir(cacheDir, identity), []string{"config", "--get", "remote.upstream.url"})
	if err != nil {
		t.Fatalf("read remote.upstream.url: %v", err)
	}
	if got := strings.TrimSpace(upstream.Stdout); got != address {
		t.Errorf("remote.upstream.url = %q, want the address %q", got, address)
	}
}
