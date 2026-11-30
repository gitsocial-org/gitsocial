// state_resolve_test.go - The list and fork readers over a test repository give the live lists, members and forks of resolve.Lists and resolve.Forks
package gitmsg

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// writeStateShapes writes lists and forks of each shape: a live list with a removed member, a list with no _meta, a deleted list with a live member, a meta that is not JSON, a ref of an unknown shape, two spellings of one fork and a removed fork.
func writeStateShapes(t *testing.T, dir string) {
	t.Helper()
	const L = "refs/gitmsg/social/lists/"
	commitStateRef(t, dir, L+"team/_meta", `{"version":"0.1.0","id":"team","name":"Team"}`, "")
	commitStateRef(t, dir, L+"team/items/111111111111", "https://example.com/b/repo#branch:main\n", "")
	commitStateRef(t, dir, L+"team/items/222222222222", "https://example.com/a/repo#branch:main\n", "")
	commitStateRef(t, dir, L+"team/items/333333333333", "", commitStateRef(t, dir, L+"team/items/333333333333", "https://example.com/gone/repo\n", ""))
	commitStateRef(t, dir, L+"bare/items/111111111111", "https://example.com/bare/repo\n", "")
	commitStateRef(t, dir, L+"gone/_meta", "", commitStateRef(t, dir, L+"gone/_meta", `{"id":"gone"}`, ""))
	commitStateRef(t, dir, L+"gone/items/111111111111", "https://example.com/orphan/repo\n", "")
	commitStateRef(t, dir, L+"text/_meta", "Team\n", "")
	commitStateRef(t, dir, L+"deep/_meta", `{"id":"deep"}`, "")
	commitStateRef(t, dir, L+"deep/items/a/b", "https://example.com/deep/repo\n", "")
	commitStateRef(t, dir, forksRefPrefix+"111111111111", "https://Example.com/one/repo.git\n", "")
	commitStateRef(t, dir, forksRefPrefix+"222222222222", "https://example.com/one/repo\n", "")
	commitStateRef(t, dir, forksRefPrefix+"333333333333", "", commitStateRef(t, dir, forksRefPrefix+"333333333333", "https://example.com/removed/repo\n", ""))
	commitStateRef(t, dir, forksRefPrefix+"444444444444", "https://example.com/two/repo\nfrom the import\n", "")
}

// TestStateReaders_equalResolve: EnumerateLists, ReadList and the forks of ReadWorkspace give the lists, the members and the forks of resolve.Lists and resolve.Forks for the tips of the repository.
func TestStateReaders_equalResolve(t *testing.T) {
	dir := initTestRepo(t)
	writeStateShapes(t, dir)
	tips, err := ReadStateTips(dir, "refs/gitmsg/")
	if err != nil || len(tips) != 14 {
		t.Fatalf("ReadStateTips() = %d tips, %v, want 14: %+v", len(tips), err, tips)
	}
	names, err := EnumerateLists(dir, "social")
	if err != nil {
		t.Fatalf("EnumerateLists() error = %v", err)
	}
	got := make([]string, 0, len(names))
	for _, name := range names {
		data, err := ReadList(dir, "social", name)
		if err != nil || data == nil {
			t.Fatalf("ReadList(%s) = %v, %v", name, data, err)
		}
		got = append(got, fmt.Sprint(name, data.Name, data.Repositories))
	}
	lists := resolve.Lists(tips)
	want := make([]string, 0, len(lists))
	for _, l := range lists {
		name, _ := l.Meta["name"].(string)
		want = append(want, fmt.Sprint(l.ID, name, l.Members))
	}
	if !slices.Equal(got, want) || len(got) != 2 {
		t.Errorf("lists = %v, resolve.Lists = %v, want deep and team", got, want)
	}
	for _, name := range []string{"bare", "gone", "text"} {
		if data, _ := ReadList(dir, "social", name); data != nil {
			t.Errorf("ReadList(%s) = %+v, want no list", name, data)
		}
	}
	forks := resolve.Forks(tips)
	if !slices.Equal(forks, []string{"https://Example.com/one/repo.git", "https://example.com/two/repo"}) {
		t.Errorf("resolve.Forks() = %v", forks)
	}
	identities := ReadWorkspace(dir).Forks
	addresses := ReadWorkspace(dir).ForkAddresses
	for i, address := range forks {
		if identities[i] != protocol.NormalizeURL(address) || addresses[identities[i]] != protocol.Address(address) {
			t.Errorf("fork %d: ReadWorkspace().Forks %v, ForkAddresses %v, resolve.Forks %v", i, identities, addresses, forks)
		}
	}
	if len(identities) != len(forks) || len(addresses) != len(forks) {
		t.Errorf("ReadWorkspace().Forks = %v, ReadWorkspace().ForkAddresses = %v, want the %d forks of resolve.Forks", identities, addresses, len(forks))
	}
}

// TestEnumerateLists_ownExtension: EnumerateLists reads only the lists of its extension.
func TestEnumerateLists_ownExtension(t *testing.T) {
	dir := initTestRepo(t)
	commitStateRef(t, dir, "refs/gitmsg/social/lists/team/_meta", `{"id":"team"}`, "")
	commitStateRef(t, dir, "refs/gitmsg/memo/lists/notes/_meta", `{"id":"notes"}`, "")
	for ext, want := range map[string][]string{"social": {"team"}, "memo": {"notes"}} {
		if got, err := EnumerateLists(dir, ext); err != nil || !slices.Equal(got, want) {
			t.Errorf("EnumerateLists(%s) = %v, %v, want %v", ext, got, err, want)
		}
	}
}

// TestStateReaders_unreadableTip: a member tip whose object is absent makes EnumerateLists and ReadList fail, not give an empty result.
func TestStateReaders_unreadableTip(t *testing.T) {
	dir := initTestRepo(t)
	commitStateRef(t, dir, "refs/gitmsg/social/lists/team/_meta", `{"id":"team"}`, "")
	broken := commitStateRef(t, dir, "refs/gitmsg/social/lists/team/items/111111111111", "https://example.com/a/repo\n", "")
	out, err := git.ExecGit(dir, []string{"rev-parse", "--absolute-git-dir"})
	if err != nil {
		t.Fatalf("rev-parse: %v", err)
	}
	if err := os.Remove(filepath.Join(strings.TrimSpace(out.Stdout), "objects", broken[:2], broken[2:])); err != nil {
		t.Fatalf("remove the tip object: %v", err)
	}
	if names, err := EnumerateLists(dir, "social"); err == nil {
		t.Errorf("EnumerateLists() = %v, nil, want an error", names)
	}
	if data, err := ReadList(dir, "social", "team"); err == nil {
		t.Errorf("ReadList() = %+v, nil, want an error", data)
	}
}
