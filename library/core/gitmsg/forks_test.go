// forks_test.go - Tests for the fork registry refs
package gitmsg

import (
	"errors"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestRemoveFork_registered removes a fork that was added.
func TestRemoveFork_registered(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	const forkURL = "https://example.com/alice/repo"

	if err := AddFork(dir, forkURL); err != nil {
		t.Fatalf("AddFork() error = %v", err)
	}
	if err := RemoveFork(dir, forkURL); err != nil {
		t.Fatalf("RemoveFork() error = %v", err)
	}
	if forks := ReadWorkspace(dir).Forks; len(forks) != 0 {
		t.Errorf("ReadWorkspace().Forks = %v, want none", forks)
	}
}

// TestRemoveFork_bySpelling removes a fork named by a spelling other than the stored one.
func TestRemoveFork_bySpelling(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	if err := AddFork(dir, "https://example.com/alice/repo.git"); err != nil {
		t.Fatalf("AddFork() error = %v", err)
	}
	if err := RemoveFork(dir, "git@example.com:alice/repo"); err != nil {
		t.Fatalf("RemoveFork() by another spelling: %v", err)
	}
	if forks := ReadWorkspace(dir).Forks; len(forks) != 0 {
		t.Errorf("ReadWorkspace().Forks = %v, want none", forks)
	}
}

// TestAddFork_keepsTheAddress reads a fork back as an identity and fetches it as written.
func TestAddFork_keepsTheAddress(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	const address = "https://example.com/alice/repo.git"
	const identity = "https://example.com/alice/repo"

	if err := AddFork(dir, address); err != nil {
		t.Fatalf("AddFork() error = %v", err)
	}
	// Another spelling of a registered fork is a no-op, and leaves the address alone.
	if err := AddFork(dir, "git@example.com:alice/repo"); err != nil {
		t.Fatalf("AddFork() second spelling: %v", err)
	}
	forks := ReadWorkspace(dir).Forks
	if len(forks) != 1 || forks[0] != identity {
		t.Fatalf("ReadWorkspace().Forks = %v, want [%s]", forks, identity)
	}
	if got := ReadWorkspace(dir).ForkAddresses[identity]; got != address {
		t.Errorf("ReadWorkspace().ForkAddresses[%s] = %q, want %q", identity, got, address)
	}
}

// TestRemoveFork_unregistered reports a URL that was never registered.
func TestRemoveFork_unregistered(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	const forkURL = "https://example.com/nobody/repo"

	err := RemoveFork(dir, forkURL)
	if !errors.Is(err, ErrForkNotRegistered) {
		t.Fatalf("RemoveFork() error = %v, want ErrForkNotRegistered", err)
	}
	if !strings.Contains(err.Error(), forkURL) {
		t.Errorf("RemoveFork() error = %q, want it to name %q", err, forkURL)
	}
}

// TestRemoveFork_invalidURL reports a URL that normalizes to nothing.
func TestRemoveFork_invalidURL(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	if err := RemoveFork(dir, ""); err == nil {
		t.Error("RemoveFork() error = nil, want an error for an empty URL")
	}
}

// TestRemoveFork_reKeyed lists once and removes a fork whose ref was written under an older identity rule.
func TestRemoveFork_reKeyed(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	const address = "https://example.com/alice/repo/"
	const identity = "https://example.com/alice/repo"

	// The ref sits where the address itself hashes, not where its identity does.
	hash, err := git.CreateCommitTree(dir, address+"\n", "")
	if err != nil {
		t.Fatalf("create fork ref commit: %v", err)
	}
	if err := git.WriteRef(dir, forkRefPath(address), hash); err != nil {
		t.Fatalf("write fork ref: %v", err)
	}
	if forks := ReadWorkspace(dir).Forks; len(forks) != 1 || forks[0] != identity {
		t.Fatalf("ReadWorkspace().Forks = %v, want [%s]", forks, identity)
	}
	if err := AddFork(dir, identity); err != nil {
		t.Fatalf("AddFork() error = %v", err)
	}
	if forks := ReadWorkspace(dir).Forks; len(forks) != 1 {
		t.Fatalf("ReadWorkspace().Forks after a re-add = %v, want the identity once", forks)
	}
	if err := RemoveFork(dir, address); err != nil {
		t.Fatalf("RemoveFork() error = %v", err)
	}
	if forks := ReadWorkspace(dir).Forks; len(forks) != 0 {
		t.Errorf("ReadWorkspace().Forks = %v, want none", forks)
	}
}

// TestAddFork_removesUserInformation stores the address of a fork with no user information and gives the caller the fact; an ssh:// user stays.
func TestAddFork_removesUserInformation(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	for address, want := range map[string]string{
		"https://user:tok@example.invalid/a/r.git": "https://example.invalid/a/r.git",
		"ssh://git@example.invalid/b/r.git":        "ssh://git@example.invalid/b/r.git",
		"https://example.invalid/c/r":              "https://example.invalid/c/r",
	} {
		removed, err := RegisterFork(dir, address)
		if err != nil {
			t.Fatalf("RegisterFork(%s) error = %v", address, err)
		}
		if removed != (address != want) {
			t.Errorf("RegisterFork(%s) removed = %v", address, removed)
		}
		if got := string(ReadWorkspace(dir).ForkAddresses[protocol.NormalizeURL(address)]); got != want {
			t.Errorf("stored address of %s = %q, want %q", address, got, want)
		}
	}
	out, err := git.ExecGit(dir, []string{"for-each-ref", "--format=%(contents)", forksRefPrefix})
	if err != nil || strings.Contains(out.Stdout, "tok") {
		t.Errorf("a fork ref holds the token: %q, %v", out.Stdout, err)
	}
}

// writeOldForkRef writes a live fork ref as the code before the user information rule did: the address with a token, at the hash of the identity with the token.
func writeOldForkRef(t *testing.T, dir string) string {
	t.Helper()
	const address = "https://user:tok@example.invalid/a/r.git"
	hash, err := git.CreateCommitTree(dir, address+"\n", "")
	if err != nil {
		t.Fatalf("create fork ref commit: %v", err)
	}
	old := forkRefPath("https://user:tok@example.invalid/a/r")
	if err := git.WriteRef(dir, old, hash); err != nil {
		t.Fatalf("write fork ref: %v", err)
	}
	return old
}

// TestForks_oldIdentityRule: a fork ref that the code before the user information rule keyed by an identity with a token is listed one time, an add of each spelling writes it again with no user information at the key of the identity and gives the fact, and a remove of each spelling removes it.
func TestForks_oldIdentityRule(t *testing.T) {
	t.Parallel()
	const identity = "https://example.invalid/a/r"
	for _, spelling := range []string{"https://user:tok@example.invalid/a/r.git", identity, "git@example.invalid:a/r.git"} {
		dir := initTestRepo(t)
		old := writeOldForkRef(t, dir)
		if ws := ReadWorkspace(dir); len(ws.Forks) != 1 || ws.Forks[0] != identity {
			t.Fatalf("before the add: forks %v, want [%s]", ws.Forks, identity)
		}
		removed, err := RegisterFork(dir, spelling)
		if err != nil || !removed {
			t.Fatalf("RegisterFork(%s) = %v, %v, want the fact of the removed user information", spelling, removed, err)
		}
		ws := ReadWorkspace(dir)
		if len(ws.Forks) != 1 || ws.Forks[0] != identity || ws.ForkAddresses[identity] != "https://example.invalid/a/r.git" {
			t.Errorf("after RegisterFork(%s): forks %v, addresses %v, want [%s] at the stored address with no user information", spelling, ws.Forks, ws.ForkAddresses, identity)
		}
		if refs := forkRefsFor(dir, identity); len(refs) != 1 || refs[0].Ref != forkRefPath(identity) {
			t.Errorf("after RegisterFork(%s): live fork refs %v, want one at %s", spelling, refs, forkRefPath(identity))
		}
		if _, live := ReadStateRef(dir, old); live {
			t.Errorf("after RegisterFork(%s): the old ref %s is live, want a tombstone", spelling, old)
		}
		if again, err := RegisterFork(dir, spelling); err != nil || again {
			t.Errorf("a second RegisterFork(%s) = %v, %v, want no write and no fact", spelling, again, err)
		}
		if err := RemoveFork(dir, spelling); err != nil {
			t.Fatalf("RemoveFork(%s) error = %v", spelling, err)
		}
		if forks := ReadWorkspace(dir).Forks; len(forks) != 0 {
			t.Errorf("after RemoveFork(%s): forks %v, want none", spelling, forks)
		}
	}
}

// TestAddFork_storedWithNoUserInformation: an add with a token of a fork that is stored with no user information writes nothing and gives no fact.
func TestAddFork_storedWithNoUserInformation(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	if err := AddFork(dir, "https://example.invalid/c/r"); err != nil {
		t.Fatalf("AddFork() error = %v", err)
	}
	before, _ := git.ReadRef(dir, forkRefPath("https://example.invalid/c/r"))
	removed, err := RegisterFork(dir, "https://user:tok@example.invalid/c/r.git")
	after, _ := git.ReadRef(dir, forkRefPath("https://example.invalid/c/r"))
	if err != nil || removed || before != after {
		t.Errorf("RegisterFork() with a token = %v, %v, tip %s to %s, want no write and no fact", removed, err, before, after)
	}
}

// TestRemoveFork_oldKeyStaysRemovedForTheImport: a remove of a fork under the old key also writes a tombstone at the key of the identity, so an import does not add the fork again.
func TestRemoveFork_oldKeyStaysRemovedForTheImport(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	writeOldForkRef(t, dir)
	if err := RemoveFork(dir, "https://example.invalid/a/r"); err != nil {
		t.Fatalf("RemoveFork() error = %v", err)
	}
	added, err := AddForks(dir, []string{"https://example.invalid/a/r.git"})
	if err != nil || added != 0 {
		t.Errorf("AddForks() after the remove = %d, %v, want 0", added, err)
	}
	if forks := ReadWorkspace(dir).Forks; len(forks) != 0 {
		t.Errorf("ReadWorkspace().Forks = %v, want none", forks)
	}
}

// TestAddForks_keepsALiveOldKey: an import of a fork that is live under the old key adds nothing and does not write the ref again.
func TestAddForks_keepsALiveOldKey(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	old := writeOldForkRef(t, dir)
	added, err := AddForks(dir, []string{"https://example.invalid/a/r"})
	if err != nil || added != 0 {
		t.Errorf("AddForks() = %d, %v, want 0", added, err)
	}
	if _, live := ReadStateRef(dir, old); !live {
		t.Errorf("the old ref %s is not live after the import", old)
	}
}
