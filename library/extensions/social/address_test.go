// address_test.go - Tests for the stored address of a repository identity
package social

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestRepositoryAddress_eachStep: the workspace, a registered fork, a git remote and a list member give their stored address in that order, and an identity with none gives itself.
func TestRepositoryAddress_eachStep(t *testing.T) {
	t.Parallel()
	workdir := cloneFixture(t)
	const (
		origin = "git@host.example.invalid:o/ws.git"
		fork   = "git@host.example.invalid:o/fork.git"
		remote = "git@host.example.invalid:o/up.git"
		member = "git@host.example.invalid:o/member.git"
		token  = "https://user:tok@host.example.invalid/o/private.git"
		second = "https://host.example.invalid/o/up.git"
		none   = "https://host.example.invalid/o/none"
	)
	for name, url := range map[string]string{"up": remote, "private": token} {
		if _, err := git.ExecGit(workdir, []string{"remote", "add", name, url}); err != nil {
			t.Fatalf("add the git remote %s: %v", name, err)
		}
	}
	if err := gitmsg.AddFork(workdir, fork); err != nil {
		t.Fatalf("AddFork() error = %v", err)
	}
	// The origin is only in the value, so no other step can give its address.
	ws := gitmsg.ReadWorkspace(workdir)
	ws.RepoURL, ws.Address = protocol.NormalizeURL(origin), origin
	if res := CreateList(ws, "follow", "Follow"); !res.Success {
		t.Fatalf("CreateList() failed: %v", res.Error)
	}
	for _, address := range []string{member, second} {
		if res, _ := AddRepositoryToList(ws, "follow", address, "main", false); !res.Success {
			t.Fatalf("AddRepositoryToList(%s) failed: %v", address, res.Error)
		}
	}
	tests := []struct {
		step    string
		address string
		want    protocol.Address
	}{
		{"the workspace", origin, origin},
		{"a registered fork", fork, fork},
		{"a git remote before a list member", remote, remote},
		{"a list member", member, member},
		{"no stored address", none, none},
	}
	for _, tt := range tests {
		identity := protocol.NormalizeURL(tt.address)
		if identity == protocol.RepoID(tt.address) && tt.step != "no stored address" {
			t.Fatalf("%s: the identity %q should differ from the address", tt.step, identity)
		}
		if got := RepositoryAddress(ws, identity); got != tt.want {
			t.Errorf("RepositoryAddress(%s) of %s = %q, want %q", identity, tt.step, got, tt.want)
		}
	}
	if got := RepositoryAddress(ws, "https://host.example.invalid/o/private"); got != token {
		t.Errorf("RepositoryAddress of a git remote with user information = %q, want %q", got, token)
	}
}

// TestAddListMember_removesUserInformation stores a list member with no user information, gives the caller the fact, and keeps the cache key the identity.
func TestAddListMember_removesUserInformation(t *testing.T) {
	t.Parallel()
	ws := gitmsg.ReadWorkspace(cloneFixture(t))
	if res := CreateList(ws, "follow", "Follow"); !res.Success {
		t.Fatalf("CreateList() failed: %v", res.Error)
	}
	res, removed := AddRepositoryToList(ws, "follow", "https://user:tok@example.invalid/o/r.git", "main", false)
	if !res.Success || !removed || res.Data != "https://example.invalid/o/r.git#branch:main" {
		t.Fatalf("AddRepositoryToList() = %+v, removed %v", res, removed)
	}
	if res, removed := AddRepositoryToList(ws, "follow", "https://example.invalid/o/plain", "main", false); !res.Success || removed {
		t.Errorf("AddRepositoryToList() of an address with no user information = %+v, removed %v", res, removed)
	}
	list := GetList(ws, "follow")
	if !list.Success || list.Data == nil || strings.Contains(strings.Join(list.Data.Repositories, " "), "tok") {
		t.Errorf("GetList() = %+v, want no member with the token", list)
	}
}

// TestListMembers_oldIdentityRule: a list member stored with a token before the user information rule is listed one time, an add of each spelling writes it again with no user information on its own branch and gives the fact, and a remove of each spelling removes it.
func TestListMembers_oldIdentityRule(t *testing.T) {
	t.Parallel()
	const member = "https://user:tok@example.invalid/o/r.git#branch:main"
	const identity = "https://example.invalid/o/r"
	for _, spelling := range []string{"https://user:tok@example.invalid/o/r.git", identity, "git@example.invalid:o/r.git"} {
		ws := gitmsg.ReadWorkspace(cloneFixture(t))
		if res := CreateList(ws, "follow", "Follow"); !res.Success {
			t.Fatalf("CreateList() failed: %v", res.Error)
		}
		if err := gitmsg.AddListMember(ws.Dir, socialExtension, "follow", member); err != nil {
			t.Fatalf("AddListMember() error = %v", err)
		}
		if res, removed := AddRepositoryToList(ws, "follow", spelling, "feature", false); !res.Success || !removed || res.Data != "https://example.invalid/o/r.git#branch:main" {
			t.Errorf("AddRepositoryToList(%s) = %+v, removed %v, want the member written again and the fact", spelling, res, removed)
		}
		if list := GetList(ws, "follow"); !list.Success || list.Data == nil || len(list.Data.Repositories) != 1 || list.Data.Repositories[0] != "https://example.invalid/o/r.git#branch:main" {
			t.Errorf("GetList() after AddRepositoryToList(%s) = %+v, want the one member with no user information", spelling, list)
		}
		if got := RepositoryAddress(ws, identity); got != "https://example.invalid/o/r.git" {
			t.Errorf("RepositoryAddress(%s) = %q, want the stored address with no user information", identity, got)
		}
		if res, removed := AddRepositoryToList(ws, "follow", spelling, "main", false); res.Success || res.Error.Code != "REPOSITORY_EXISTS" || removed {
			t.Errorf("a second AddRepositoryToList(%s) = %+v, removed %v, want REPOSITORY_EXISTS", spelling, res, removed)
		}
		if res := RemoveRepositoryFromList(ws, "follow", spelling); !res.Success {
			t.Errorf("RemoveRepositoryFromList(%s) = %+v", spelling, res)
		}
		if list := GetList(ws, "follow"); !list.Success || list.Data == nil || len(list.Data.Repositories) != 0 {
			t.Errorf("GetList() after RemoveRepositoryFromList(%s) = %+v, want no member", spelling, list)
		}
	}
}

// TestAddListMember_defaultBranchReadAtTheTypedURL: the one read of the default branch gives git the URL as typed, with its credentials, and the member is stored without them.
func TestAddListMember_defaultBranchReadAtTheTypedURL(t *testing.T) {
	ws := gitmsg.ReadWorkspace(cloneFixture(t))
	if res := CreateList(ws, "follow", "Follow"); !res.Success {
		t.Fatalf("CreateList() failed: %v", res.Error)
	}
	const typed = "https://user:tok@example.invalid/o/r.git"
	var read []string
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		if len(args) > 0 && args[0] == "ls-remote" {
			read = args
			return &git.ExecResult{Stdout: "ref: refs/heads/trunk\tHEAD"}, nil
		}
		return git.DefaultExec(ctx, workdir, args)
	})
	defer restore()
	res, removed := AddRepositoryToList(ws, "follow", typed, "", false)
	if !res.Success || !removed || res.Data != "https://example.invalid/o/r.git#branch:trunk" {
		t.Errorf("AddRepositoryToList() = %+v, removed %v, want the member on the default branch with no user information", res, removed)
	}
	if strings.Join(read, " ") != "ls-remote --symref "+typed+" HEAD" {
		t.Errorf("the read of the default branch gave git %q, want the typed URL", read)
	}
}

// TestAddListMember_refusesAnAddressWithAHash: an address with a # is refused with INVALID_ARGUMENT, and no member ref and no cache row is written.
func TestAddListMember_refusesAnAddressWithAHash(t *testing.T) {
	ws := gitmsg.ReadWorkspace(cloneFixture(t))
	if res := CreateList(ws, "follow", "Follow"); !res.Success {
		t.Fatalf("CreateList() failed: %v", res.Error)
	}
	for _, typed := range []string{"/srv/repos/app#branch:*", "/srv/repos/other#branch:dev"} {
		res, _ := AddRepositoryToList(ws, "follow", typed, "", false)
		if res.Success || res.Error.Code != "INVALID_ARGUMENT" || !strings.Contains(res.Error.Message, "--branch") || !strings.Contains(res.Error.Message, "--all-branches") {
			t.Errorf("AddRepositoryToList(%s) = %+v, want INVALID_ARGUMENT that names --branch and --all-branches", typed, res)
		}
	}
	if refs, err := git.ExecGit(ws.Dir, []string{"for-each-ref", "refs/gitmsg/social/lists/follow/"}); err != nil || strings.Contains(refs.Stdout, "/items/") {
		t.Errorf("the refs of the list = %q, %v, want no member ref", refs.Stdout, err)
	}
	rows, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var n int
		err := db.QueryRow(`SELECT COUNT(*) FROM core_list_repositories WHERE git_dir = ? AND list_id = ?`, ws.CommonDir, "follow").Scan(&n)
		return n, err
	})
	if err != nil || rows != 0 {
		t.Errorf("cache rows of the list = %d, %v, want none", rows, err)
	}
}
