// user_ref_test.go - Tests of the order in which a reference from a user names an item
package gitmsg

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestUserRefGroups_subdirectory checks that the followed group is the same from a subdirectory of the workspace as from its root, sorted by identity.
func TestUserRefGroups_subdirectory(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	root, err := git.GetRootDir(dir)
	if err != nil {
		t.Fatalf("GetRootDir: %v", err)
	}
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}
	const first, second = "https://example.com/a/followed", "https://example.com/b/followed"
	if err := cache.InsertList(cache.CachedList{ID: "reading", Name: "reading", Version: "0.1.0", Workdir: root, Repositories: []cache.ListRepository{{ListID: "reading", RepoURL: second, Branch: "main"}, {ListID: "reading", RepoURL: first, Branch: "main"}}}); err != nil {
		t.Fatalf("InsertList: %v", err)
	}
	for _, at := range []string{dir, sub} {
		ws := ReadWorkspace(at)
		ws.RepoURL = "https://example.com/team/ws"
		groups := UserRefGroups(ws)
		if got := groups[len(groups)-1]; !slices.Equal(got, []protocol.RepoID{first, second}) {
			t.Errorf("UserRefGroups(%s) followed = %q, want %q", at, got, []string{first, second})
		}
	}
}

// TestUserReference_order checks each rule of UserRef: the order of the groups, a reference with a repository, one hash in two repositories of one group as a read with its other keys and as a write, a short prefix that selects one item hash and then follows the groups, the hash of an edit, a stale item for each length and an unknown hash.
func TestUserReference_order(t *testing.T) {
	setupTestDB(t)
	const (
		ws, forkB, forkA = "https://example.com/team/ws", "https://example.com/b/fork", "https://example.com/a/fork"
		followed, other  = "https://example.com/team/followed", "https://example.com/team/other"
		other2           = "https://example.com/team/another"
	)
	dir := t.TempDir()
	if err := cache.InsertList(cache.CachedList{ID: "reading", Name: "reading", Version: "0.1.0", Workdir: dir, Repositories: []cache.ListRepository{{ListID: "reading", RepoURL: followed, Branch: "main"}}}); err != nil {
		t.Fatalf("InsertList: %v", err)
	}
	groups := UserRefGroups(Workspace{Dir: dir, Root: dir, RepoURL: ws, Forks: []protocol.RepoID{forkB, forkA}})
	if got := len(groups); got != 3 || groups[2][0] != followed {
		t.Fatalf("UserRefGroups() = %q, want the workspace, the forks and the followed repository", groups)
	}
	// rows holds each item of the reader with its repository and hash; a true value is an item with only stale rows.
	rows := map[protocol.CommitKey]bool{
		{RepoURL: ws, Hash: "a00000000001"}: false, {RepoURL: forkA, Hash: "a00000000001"}: false,
		{RepoURL: forkA, Hash: "a00000000002"}: false, {RepoURL: followed, Hash: "a00000000002"}: false,
		{RepoURL: followed, Hash: "a00000000003"}: false, {RepoURL: other, Hash: "a00000000003"}: false,
		{RepoURL: forkA, Hash: "a00000000004"}: false, {RepoURL: forkB, Hash: "a00000000004"}: false,
		{RepoURL: ws, Hash: "a00000000005"}: true, {RepoURL: forkA, Hash: "a00000000005"}: false,
		{RepoURL: other, Hash: "a00000000006"}: false, {RepoURL: other2, Hash: "a00000000006"}: false,
		{RepoURL: ws, Hash: "b10000000001"}: false, {RepoURL: ws, Hash: "b20000000001"}: false,
		{RepoURL: ws, Hash: "c10000000001"}: false, {RepoURL: forkA, Hash: "c10000000001"}: false,
		{RepoURL: ws, Hash: "d10000000001"}: false, {RepoURL: ws, Hash: "e10000000001"}: false,
		{RepoURL: ws, Hash: "f1a000000001"}: false, {RepoURL: ws, Hash: "f1b000000001"}: false,
		{RepoURL: forkA, Hash: "c20000000001"}: false, {RepoURL: forkB, Hash: "c20000000001"}: false,
		{RepoURL: ws, Hash: "9a0000000001"}: true, {RepoURL: forkA, Hash: "9b0000000001"}: false,
		{RepoURL: ws, Hash: "8a0000000001"}: true,
	}
	candidates := func(repo protocol.RepoID, prefix string) (live, stale []protocol.CommitKey, err error) {
		if prefix == "ee" {
			return nil, nil, errors.New("read the candidates")
		}
		for key, onlyStale := range rows {
			if (repo != "" && key.RepoURL != repo) || !strings.HasPrefix(key.Hash, prefix) {
				continue
			}
			if onlyStale {
				stale = append(stale, key)
			} else {
				live = append(live, key)
			}
		}
		return live, stale, nil
	}
	at := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	for item, edit := range map[string]string{"d10000000001": "e10000000001", "f1a000000001": "f1b000000001"} {
		if err := cache.InsertCommits([]cache.Commit{{Hash: item, RepoURL: ws, Branch: "main", Message: "Original", Timestamp: at}, {Hash: edit, RepoURL: ws, Branch: "main", Message: "Edit", Timestamp: at}}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
		if err := cache.InsertVersion(cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: ws, Hash: edit}, Branch: "main"}, protocol.ResolvedRef{RepoURL: ws, Hash: item, Branch: "main"}, false); err != nil {
			t.Fatalf("InsertVersion: %v", err)
		}
	}
	cases := []struct {
		name, ref string
		write     bool
		want      string
	}{
		{"the workspace wins over a fork", "a00000000001", false, ws},
		{"a fork wins over a followed repository", "a00000000002", false, forkA},
		{"a followed repository wins over another", "a00000000003", false, followed},
		{"#commit: with no repository reads as a bare hash", "#commit:a00000000001@main", false, ws},
		{"a reference with a URL names that repository", forkA + "#commit:a00000000001@main", false, forkA},
		{"a reference with a URL and no item there names none", forkB + "#commit:a00000000001", false, "error: " + sql.ErrNoRows.Error()},
		{"two forks of one group give the first fork of the workspace to a read", "a00000000004", false, forkB},
		{"two forks of one group stop a write", "a00000000004", true, "error: reference \"a00000000004\" names an item in more than one repository: use one of " + forkB + "#commit:a00000000004, " + forkA + "#commit:a00000000004"},
		{"two other repositories give the first identity to a read", "a00000000006", false, other2},
		{"a short prefix of one item names it", "b1", false, ws},
		{"a short prefix of two items is ambiguous", "b", false, "error: hash \"b\" is ambiguous between b10000000001 and b20000000001: use a longer prefix"},
		{"a short prefix of one item hash follows the order of the groups", "c1", false, ws},
		{"a short prefix of one item hash in two forks gives the first fork to a read", "c2", false, forkB},
		{"a short prefix of one item hash in two forks stops a write", "c2", true, "error: reference \"c2\" names an item in more than one repository: use one of " + forkB + "#commit:c20000000001, " + forkA + "#commit:c20000000001"},
		{"a short prefix counts a live item before an item with only stale rows", "9", false, forkA + " 9b0000000001"},
		{"a short prefix of an item with only stale rows names it", "8", false, ws + " 8a0000000001"},
		{"a hash of more than 12 characters is cut to 12", "a00000000001ffff", false, ws},
		{"the hash of an edit gives its item", "e10000000001", false, ws + " d10000000001"},
		{"a short prefix of an item and its edit names the item", "f1", false, ws + " f1a000000001"},
		{"a live row counts before a row that is only stale", "a00000000005", false, forkA},
		{"an unknown hash names none", "f00000000001", false, "error: " + sql.ErrNoRows.Error()},
		{"a text that is no reference names none", "#branch:main", false, "error: " + sql.ErrNoRows.Error()},
		{"an error of the reader is the error", "ee", false, "error: read the candidates"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			key, _, err := UserRef(groups, tc.ref, tc.write, candidates)
			got := key.RepoURL
			if strings.Contains(tc.want, " ") && !strings.HasPrefix(tc.want, "error: ") {
				got = protocol.RepoID(string(key.RepoURL) + " " + key.Hash)
			}
			if err != nil {
				got = protocol.RepoID("error: " + err.Error())
			}
			if got != protocol.RepoID(tc.want) {
				t.Errorf("UserRef(%q) = %q, want %q", tc.ref, got, tc.want)
			}
		})
	}
	if _, _, err := UserRef(groups, "f0", false, candidates); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("UserRef() of an unknown prefix = %v, want sql.ErrNoRows", err)
	}
	for ref, want := range map[string][]protocol.CommitKey{"a00000000004": {{RepoURL: forkA, Hash: "a00000000004"}}, "c2": {{RepoURL: forkA, Hash: "c20000000001"}}, "a00000000001": nil} {
		if _, others, err := UserRef(groups, ref, false, candidates); err != nil || !slices.Equal(others, want) {
			t.Errorf("UserRef(%q) others = %v, %v, want %v", ref, others, err, want)
		}
	}
}
