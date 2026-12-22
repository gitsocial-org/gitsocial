// inherits_test.go - Tests for the removal of a memo inherit as a tombstone
package memo

import (
	"context"
	"errors"
	"slices"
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
	if r, _ := AddInherit(gitmsg.ReadWorkspace(dir), string(url)); !r.Success {
		t.Fatalf("AddInherit: %s", r.Error.Message)
	}
	if _, err := gitmsg.PushWithProgress(dir, false, nil, "origin", false, false, false, nil, nil); err != nil {
		t.Fatalf("PushWithProgress() error = %v", err)
	}

	if r := RemoveInherit(gitmsg.ReadWorkspace(dir), string(url)); !r.Success || !r.Data {
		t.Fatalf("RemoveInherit: success=%v data=%v err=%+v", r.Success, r.Data, r.Error)
	}
	if slices.Contains(ListInherits(gitmsg.ReadWorkspace(dir)), url) {
		t.Error("the identity in ListInherits = true for a tombstone")
	}
	if _, err := gitmsg.PushWithProgress(dir, false, nil, "origin", false, false, false, nil, nil); err != nil {
		t.Fatalf("PushWithProgress() error = %v", err)
	}
	if err := gitmsg.FetchStateRefs(dir, "origin"); err != nil {
		t.Fatalf("FetchStateRefs() error = %v", err)
	}

	if slices.Contains(ListInherits(gitmsg.ReadWorkspace(dir)), url) {
		t.Error("the identity in ListInherits = true after push and fetch")
	}
	if listed := ListInherits(gitmsg.ReadWorkspace(dir)); len(listed) != 0 {
		t.Errorf("ListInherits() = %v, want none", listed)
	}
	if r := RemoveInherit(gitmsg.ReadWorkspace(dir), string(url)); !r.Success || r.Data {
		t.Errorf("second RemoveInherit: success=%v data=%v, want success=true data=false", r.Success, r.Data)
	}
}

func TestAddInherit_afterRemoval(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	dir := initTestRepo(t)
	url := protocol.NormalizeURL("https://example.com/org-policies.git")
	if r, _ := AddInherit(gitmsg.ReadWorkspace(dir), string(url)); !r.Success {
		t.Fatalf("AddInherit: %s", r.Error.Message)
	}
	if r := RemoveInherit(gitmsg.ReadWorkspace(dir), string(url)); !r.Success {
		t.Fatalf("RemoveInherit: %s", r.Error.Message)
	}

	if r, _ := AddInherit(gitmsg.ReadWorkspace(dir), string(url)); !r.Success || !r.Data {
		t.Fatalf("second AddInherit: success=%v data=%v err=%+v", r.Success, r.Data, r.Error)
	}
	if !slices.Contains(ListInherits(gitmsg.ReadWorkspace(dir)), url) {
		t.Error("the identity in ListInherits = false after a second add")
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
	if r, _ := AddInherit(gitmsg.ReadWorkspace(dir), address); !r.Success {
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

// TestAddInherit_removesUserInformation stores an inherit and its list member with no user information, and gives the caller the fact.
func TestAddInherit_removesUserInformation(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	dir := initTestRepo(t)
	const identity = "https://example.invalid/m/r"
	r, removed := AddInherit(gitmsg.ReadWorkspace(dir), "https://user:tok@example.invalid/m/r.git")
	if !r.Success || !removed {
		t.Fatalf("AddInherit() = %+v, removed %v", r, removed)
	}
	if got := ListInherits(gitmsg.ReadWorkspace(dir)); len(got) != 1 || got[0] != identity {
		t.Errorf("ListInherits() = %v, want [%s]", got, identity)
	}
	out, err := git.ExecGit(dir, []string{"for-each-ref", "--format=%(contents)", "refs/gitmsg/"})
	if err != nil || strings.Contains(out.Stdout, "tok") {
		t.Errorf("a state ref holds the token: %q, %v", out.Stdout, err)
	}
	if r, removed := AddInherit(gitmsg.ReadWorkspace(dir), "https://example.invalid/m/other"); !r.Success || removed {
		t.Errorf("AddInherit() of an address with no user information = %+v, removed %v", r, removed)
	}
	if r, removed := AddInherit(gitmsg.ReadWorkspace(dir), "https://user:tok@example.invalid/m/r.git"); !r.Success || r.Data || removed {
		t.Errorf("AddInherit() with a token of an inherit stored with none = %+v, removed %v, want no write and no fact", r, removed)
	}
}

// TestAddInherit_repairsTheListMember: an add of a live inherit whose list member was removed makes the member live again, as before the user information rule.
func TestAddInherit_repairsTheListMember(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	dir := initTestRepo(t)
	const url = "https://example.invalid/m/r"
	if r, _ := AddInherit(gitmsg.ReadWorkspace(dir), url); !r.Success {
		t.Fatalf("AddInherit() = %+v", r)
	}
	if r := social.RemoveRepositoryFromList(gitmsg.ReadWorkspace(dir), InheritsListID, url); !r.Success {
		t.Fatalf("RemoveRepositoryFromList() = %+v", r)
	}
	if r, _ := AddInherit(gitmsg.ReadWorkspace(dir), url); !r.Success || r.Data {
		t.Errorf("AddInherit() of a live inherit = %+v, want no new inherit", r)
	}
	if list := social.GetList(gitmsg.ReadWorkspace(dir), InheritsListID); !list.Success || list.Data == nil || len(list.Data.Repositories) != 1 {
		t.Errorf("the list %s after the add = %+v, want the member live again", InheritsListID, list)
	}
}

// TestInherits_oldIdentityRule: an inherit ref and its list member that the code before the user information rule wrote with a token are listed one time, an add of each spelling writes both again with no user information and gives the fact, and a remove of each spelling removes them.
func TestInherits_oldIdentityRule(t *testing.T) {
	const old = "https://user:tok@example.invalid/m/r"
	const identity = "https://example.invalid/m/r"
	for _, spelling := range []string{old + ".git", identity, "git@example.invalid:m/r.git"} {
		setupTestDB(t)
		freshHome(t)
		dir := initTestRepo(t)
		ws := gitmsg.ReadWorkspace(dir)
		if _, err := gitmsg.AddStateRef(dir, inheritRefPath(old), old+"\n"); err != nil {
			t.Fatalf("write the old inherit ref: %v", err)
		}
		if res := social.CreateList(ws, InheritsListID, inheritsListName); !res.Success {
			t.Fatalf("CreateList() failed: %v", res.Error)
		}
		if err := gitmsg.AddListMember(dir, "social", InheritsListID, old+"#branch:*"); err != nil {
			t.Fatalf("AddListMember() error = %v", err)
		}
		if got := ListInherits(ws); len(got) != 1 || got[0] != identity {
			t.Errorf("ListInherits() before the add = %v, want [%s]", got, identity)
		}
		if r, removed := AddInherit(ws, spelling); !r.Success || !r.Data || !removed {
			t.Errorf("AddInherit(%s) = %+v, removed %v, want the inherit written again and the fact", spelling, r, removed)
		}
		if got := ListInherits(ws); len(got) != 1 || got[0] != identity {
			t.Errorf("ListInherits() after AddInherit(%s) = %v, want [%s]", spelling, got, identity)
		}
		if _, live := gitmsg.ReadStateRef(dir, inheritRefPath(old)); live {
			t.Errorf("after AddInherit(%s): the old ref is live, want a tombstone", spelling)
		}
		if out, err := git.ExecGit(dir, []string{"for-each-ref", "--format=%(contents)", "refs/gitmsg/"}); err != nil || strings.Contains(out.Stdout, "tok") {
			t.Errorf("after AddInherit(%s): a live state ref holds the token: %q, %v", spelling, out.Stdout, err)
		}
		if got := social.RepositoryAddress(ws, identity); got != identity {
			t.Errorf("RepositoryAddress(%s) = %q, want %q", identity, got, identity)
		}
		if r, removed := AddInherit(ws, spelling); !r.Success || r.Data || removed {
			t.Errorf("a second AddInherit(%s) = %+v, removed %v, want no write and no fact", spelling, r, removed)
		}
		if !slices.Contains(ListInherits(ws), identity) {
			t.Errorf("ListInherits() after a second AddInherit(%s) misses the identity", spelling)
		}
		if r := RemoveInherit(ws, spelling); !r.Success || !r.Data {
			t.Errorf("RemoveInherit(%s) = %+v, want removed", spelling, r)
		}
		if got := ListInherits(ws); len(got) != 0 {
			t.Errorf("ListInherits() after RemoveInherit(%s) = %v, want none", spelling, got)
		}
		if list := social.GetList(ws, InheritsListID); !list.Success || list.Data == nil || len(list.Data.Repositories) != 0 {
			t.Errorf("the list %s after RemoveInherit(%s) = %+v, want no member", InheritsListID, spelling, list)
		}
	}
}

// TestListInherits_oneTimeForEachIdentity: two live inherit refs of one identity are listed one time.
func TestListInherits_oneTimeForEachIdentity(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	dir := initTestRepo(t)
	for _, address := range []string{"https://user:tok@example.invalid/m/r", "https://example.invalid/m/r.git"} {
		if _, err := gitmsg.AddStateRef(dir, inheritRefPath(protocol.RepoID(address)), address+"\n"); err != nil {
			t.Fatalf("write the inherit ref: %v", err)
		}
	}
	if got := ListInherits(gitmsg.ReadWorkspace(dir)); len(got) != 1 || got[0] != "https://example.invalid/m/r" {
		t.Errorf("ListInherits() = %v, want the identity one time", got)
	}
}

// TestAddInherit_refusesAnAddressWithAHash refuses an address with a # with INVALID_ARGUMENT before any write: no inherit ref and no list member.
func TestAddInherit_refusesAnAddressWithAHash(t *testing.T) {
	setupTestDB(t)
	freshHome(t)
	dir := initTestRepo(t)
	r, _ := AddInherit(gitmsg.ReadWorkspace(dir), "https://example.invalid/m/r#branch:main")
	if r.Success || r.Error.Code != "INVALID_ARGUMENT" || !strings.Contains(r.Error.Message, "#") {
		t.Errorf("AddInherit() of an address with a # = %+v, want INVALID_ARGUMENT", r)
	}
	if got := ListInherits(gitmsg.ReadWorkspace(dir)); len(got) != 0 {
		t.Errorf("ListInherits() after the refusal = %v, want none", got)
	}
	if list := social.GetList(gitmsg.ReadWorkspace(dir), InheritsListID); list.Success && list.Data != nil && len(list.Data.Repositories) != 0 {
		t.Errorf("the list %s after the refusal = %+v, want no member", InheritsListID, list.Data)
	}
}
