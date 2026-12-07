// lists_test.go - The lists of the cache belong to a workspace: two workspaces with one list ID, and each reader of a list
package client

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/notifications"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/search"
	"github.com/gitsocial-org/gitsocial/library/extensions/memo"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

const listTestBranch = "gitmsg/social"

// listTestTime is the author time of each seeded commit.
var listTestTime = time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)

// twoClones returns the workspace values of two clones of one repository: one identity, two common git directories.
func twoClones(t *testing.T) (gitmsg.Workspace, gitmsg.Workspace) {
	t.Helper()
	template, err := testutil.NewRepoTemplate()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(template) })
	var out [2]gitmsg.Workspace
	for i := range out {
		dir := testutil.CopyRepo(t, template)
		if _, err := git.ExecGit(dir, []string{"remote", "add", "origin", "https://example.test/o/shared"}); err != nil {
			t.Fatal(err)
		}
		out[i] = gitmsg.ReadWorkspace(dir)
	}
	if out[0].RepoURL != out[1].RepoURL || out[0].CommonDir == out[1].CommonDir {
		t.Fatalf("clones = %q %q at %q %q, want one identity and two git directories", out[0].RepoURL, out[1].RepoURL, out[0].CommonDir, out[1].CommonDir)
	}
	return out[0], out[1]
}

// seedListPost caches one social commit of key by email, a comment on original when it is not nil.
func seedListPost(t *testing.T, key protocol.CommitKey, email string, original *protocol.CommitKey) {
	t.Helper()
	if err := cache.InsertCommits([]cache.Commit{{Hash: key.Hash, RepoURL: key.RepoURL, Branch: listTestBranch, AuthorName: email,
		AuthorEmail: email, Message: "text " + key.Hash, Timestamp: listTestTime}}); err != nil {
		t.Fatal(err)
	}
	item := social.SocialItem{RepoURL: key.RepoURL, Hash: key.Hash, Branch: listTestBranch, Type: "post"}
	if original != nil {
		item.Type, item.OriginalRepoURL = "comment", sql.Null[protocol.RepoID]{V: original.RepoURL, Valid: true}
		item.OriginalHash, item.OriginalBranch = original.Hash, listTestBranch
	}
	if err := social.InsertSocialItem(item); err != nil {
		t.Fatal(err)
	}
}

// seedListRelease caches one release commit of key.
func seedListRelease(t *testing.T, key protocol.CommitKey) {
	t.Helper()
	if err := cache.InsertCommits([]cache.Commit{{Hash: key.Hash, RepoURL: key.RepoURL, Branch: "gitmsg/release", AuthorName: "Rel",
		AuthorEmail: "rel@example.test", Message: "Release " + key.Hash, Timestamp: listTestTime}}); err != nil {
		t.Fatal(err)
	}
	if err := release.InsertReleaseItem(release.ReleaseItem{RepoURL: key.RepoURL, Hash: key.Hash, Branch: "gitmsg/release", Tag: "v1.0.0"}); err != nil {
		t.Fatal(err)
	}
}

// postRepos returns the sorted repositories of the posts of a reader, one time each.
func postRepos(t *testing.T, res social.Result[[]social.Post]) []string {
	t.Helper()
	if !res.Success {
		t.Fatalf("read posts: %s", res.Error.Message)
	}
	out := make([]string, 0, len(res.Data))
	for _, p := range res.Data {
		out = append(out, string(p.Repository))
	}
	return sortedSet(out)
}

// sortedSet returns the values sorted, each one time.
func sortedSet(values []string) []string {
	out := slices.Clone(values)
	slices.Sort(out)
	return slices.Compact(out)
}

// notificationKeys returns the sorted hashes of the notifications of a type.
func notificationKeys(t *testing.T, ws gitmsg.Workspace, typ string) []string {
	t.Helper()
	all, err := notifications.GetAll(ws, notifications.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, n := range all {
		if n.Type == typ {
			out = append(out, n.Hash)
		}
	}
	return sortedSet(out)
}

// networkRepos returns the sorted repositories of the network analytics of a common git directory, four days after the seeded commits.
func networkRepos(gitDir string) []string {
	repos := cache.GetNetworkAnalytics(gitDir, listTestTime.AddDate(0, 0, 4)).Repos
	out := make([]string, 0, len(repos))
	for _, r := range repos {
		out = append(out, string(r.URL))
	}
	return sortedSet(out)
}

// cachedLists returns the members of each list of a common git directory in the cache, as list ID and sorted members.
func cachedLists(t *testing.T, gitDir string) map[string][]string {
	t.Helper()
	lists, err := cache.GetLists(gitDir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, l := range lists {
		members := make([]string, 0, len(l.Repositories))
		for _, r := range l.Repositories {
			members = append(members, string(r.RepoURL))
		}
		out[l.ID] = sortedSet(members)
	}
	return out
}

// TestLists_twoWorkspacesOneID: two clones with a list of one ID and each with memo-inherits keep their own lists, timelines, counts, followed groups, release notifications and analytics after each sync of the other.
func TestLists_twoWorkspacesOneID(t *testing.T) {
	testutil.OpenTempCache(t, "")
	wsA, wsB := twoClones(t)
	type side struct {
		ws            gitmsg.Workspace
		team, inherit string
		release       protocol.CommitKey
	}
	sides := []side{
		{ws: wsA, team: "https://example.test/o/team-a", inherit: "https://example.test/o/inherit-a", release: protocol.CommitKey{RepoURL: "https://example.test/o/team-a", Hash: "a1a1a1a1a1a2"}},
		{ws: wsB, team: "https://example.test/o/team-b", inherit: "https://example.test/o/inherit-b", release: protocol.CommitKey{RepoURL: "https://example.test/o/team-b", Hash: "b1b1b1b1b1b2"}},
	}
	for i, s := range sides {
		if r := social.CreateList(s.ws, "team", "team"); !r.Success {
			t.Fatal(r.Error.Message)
		}
		if r, _ := social.AddRepositoryToList(s.ws, "team", s.team, "main", false); !r.Success {
			t.Fatal(r.Error.Message)
		}
		if r, _ := memo.AddInherit(s.ws, s.inherit); !r.Success {
			t.Fatal(r.Error.Message)
		}
		seedListPost(t, protocol.CommitKey{RepoURL: protocol.RepoID(s.team), Hash: fmt.Sprintf("%012d", 10+i)}, "x@example.test", nil)
		seedListPost(t, protocol.CommitKey{RepoURL: protocol.RepoID(s.inherit), Hash: fmt.Sprintf("%012d", 20+i)}, "y@example.test", nil)
		seedListRelease(t, s.release)
	}
	for round := 1; round <= 2; round++ {
		for synced, s := range sides {
			social.SyncWorkspaceLists(s.ws)
			for seen, o := range sides {
				if round == 1 && seen > synced {
					continue
				}
				name := fmt.Sprintf("round %d, after the sync of workspace %d, workspace %s", round, synced, o.ws.CommonDir)
				wantLists := map[string][]string{"team": {o.team}, memo.InheritsListID: {o.inherit}}
				if got := cachedLists(t, o.ws.CommonDir); fmt.Sprint(got) != fmt.Sprint(wantLists) {
					t.Errorf("%s: cached lists = %v, want %v", name, got, wantLists)
				}
				if got := postRepos(t, social.GetListPosts(o.ws, "team", nil)); !slices.Equal(got, []string{o.team}) {
					t.Errorf("%s: list posts = %v, want %v", name, got, []string{o.team})
				}
				both := sortedSet([]string{o.team, o.inherit})
				if got := postRepos(t, social.GetTimelinePosts(o.ws, nil)); !slices.Equal(got, both) {
					t.Errorf("%s: timeline = %v, want %v", name, got, both)
				}
				if got := social.CountListPosts(o.ws, "team"); got != 2 {
					t.Errorf("%s: list count = %d, want 2", name, got)
				}
				var followed []string
				for _, r := range gitmsg.UserRefGroups(o.ws)[2] {
					followed = append(followed, string(r))
				}
				if !slices.Equal(followed, both) {
					t.Errorf("%s: followed group = %v, want %v", name, followed, both)
				}
				if got := notificationKeys(t, o.ws, "new-release"); !slices.Equal(got, []string{o.release.Hash}) {
					t.Errorf("%s: new-release = %v, want %v", name, got, []string{o.release.Hash})
				}
				if got := networkRepos(o.ws.CommonDir); !slices.Equal(got, both) {
					t.Errorf("%s: network analytics = %v, want %v", name, got, both)
				}
			}
		}
	}
}

// TestListReaders_workspaceOfTheList: each reader of a list, called with the workspace A, gives no row of the list of workspace B with the same ID.
func TestListReaders_workspaceOfTheList(t *testing.T) {
	testutil.OpenTempCache(t, "")
	wsA, wsB := twoClones(t)
	const repoA, repoB, follower = "https://example.test/o/repo-a", "https://example.test/o/repo-b", "https://example.test/o/follower"
	insert := func(gitDir, id string, members map[protocol.RepoID]string) {
		repos := make([]cache.ListRepository, 0, len(members))
		for url, branch := range members {
			repos = append(repos, cache.ListRepository{ListID: id, RepoURL: url, Branch: branch, AddedAt: listTestTime})
		}
		if err := cache.InsertList(cache.CachedList{ID: id, Name: id, Version: "0.1.0", GitDir: gitDir, CreatedAt: listTestTime, UpdatedAt: listTestTime, Repositories: repos}); err != nil {
			t.Fatal(err)
		}
	}
	insert(wsA.CommonDir, "team", map[protocol.RepoID]string{repoA: "main"})
	insert(wsB.CommonDir, "team", map[protocol.RepoID]string{repoB: "main", follower: "dev"})
	insert(wsB.CommonDir, "b-only", map[protocol.RepoID]string{repoB: "main"})
	user := wsA.Email
	for _, s := range []struct{ repo, user, mate string }{{repoA, "a00000000001", "a00000000002"}, {repoB, "b00000000001", "b00000000002"}} {
		post := protocol.CommitKey{RepoURL: protocol.RepoID(s.repo), Hash: s.repo[len(s.repo)-1:] + "00000000000"}
		seedListPost(t, post, "author@example.test", nil)
		seedListPost(t, protocol.CommitKey{RepoURL: "https://example.test/o/user", Hash: s.user}, user, &post)
		seedListPost(t, protocol.CommitKey{RepoURL: "https://example.test/o/mate", Hash: s.mate}, "mate@example.test", &post)
		seedListRelease(t, protocol.CommitKey{RepoURL: protocol.RepoID(s.repo), Hash: s.repo[len(s.repo)-1:] + "0000000000f"})
	}
	seedListPost(t, protocol.CommitKey{RepoURL: repoB, Hash: "b00000000009"}, "author@example.test", nil)
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO social_followers (repo_url, workspace_url, detected_at, list_id) VALUES (?, ?, ?, ?)`,
			follower, wsA.RepoURL, listTestTime.Format(time.RFC3339), "team")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	searchRepos := func(params search.Params) []string {
		res, err := search.Search(wsA, params)
		if err != nil {
			t.Fatal(err)
		}
		out := make([]string, 0, len(res.Results))
		for _, r := range res.Results {
			out = append(out, string(r.RepoURL))
		}
		return sortedSet(out)
	}
	tests := []struct {
		name string
		read func() []string
		want []string
	}{
		{"cache.GetLists", func() []string {
			lists, _ := cache.GetLists(wsA.CommonDir)
			var out []string
			for _, l := range lists {
				for _, r := range l.Repositories {
					out = append(out, l.ID+" "+string(r.RepoURL))
				}
				if len(l.Repositories) == 0 {
					out = append(out, l.ID)
				}
			}
			return out
		}, []string{"team " + repoA}},
		{"cache.GetListIDs", func() []string { ids, _ := cache.GetListIDs(wsA.CommonDir); return ids }, []string{"team"}},
		{"cache.IsRepositoryInAnyList", func() []string {
			var out []string
			for _, r := range []protocol.RepoID{repoA, repoB, follower} {
				if cache.IsRepositoryInAnyList(r, wsA.CommonDir) {
					out = append(out, string(r))
				}
			}
			return out
		}, []string{repoA}},
		{"gitmsg.UserRefGroups", func() []string {
			followed := gitmsg.UserRefGroups(wsA)[2]
			out := make([]string, 0, len(followed))
			for _, r := range followed {
				out = append(out, string(r))
			}
			return out
		}, []string{repoA}},
		{"list posts", func() []string { return postRepos(t, social.GetListPosts(wsA, "team", nil)) }, []string{repoA}},
		{"list count", func() []string { return []string{fmt.Sprint(social.CountListPosts(wsA, "team"))} }, []string{"2"}},
		{"timeline", func() []string { return postRepos(t, social.GetTimelinePosts(wsA, nil)) }, []string{repoA}},
		{"thread notifications", func() []string { return notificationKeys(t, wsA, "comment") }, []string{"a00000000002"}},
		{"follow notification branch", func() []string {
			all, _ := notifications.GetAll(wsA, notifications.Filter{})
			var out []string
			for _, n := range all {
				if f, ok := n.Item.(social.Notification); ok && n.Type == "follow" {
					out = append(out, f.Branch)
				}
			}
			return out
		}, []string{"main"}},
		{"new-release notifications", func() []string { return notificationKeys(t, wsA, "new-release") }, []string{"a0000000000f"}},
		{"network analytics", func() []string { return networkRepos(wsA.CommonDir) }, []string{repoA}},
		{"search list filter", func() []string { return searchRepos(search.Params{Query: "list:team"}) }, []string{repoA}},
		{"search list scope", func() []string { return searchRepos(search.Params{List: "team"}) }, []string{repoA}},
		{"search timeline", func() []string { return searchRepos(search.Params{}) }, []string{repoA}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.read(); !slices.Equal(got, tt.want) {
				t.Errorf("%s(workspace A) = %v, want %v", tt.name, got, tt.want)
			}
		})
	}
}

// mustGitIn runs git in dir and fails the test on an error.
func mustGitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := git.ExecGit(dir, args); err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
}

// seedTeamList writes the list team with one member in the refs of ws, caches one post and one release of the member, and returns the release.
func seedTeamList(t *testing.T, ws gitmsg.Workspace, member string) protocol.CommitKey {
	t.Helper()
	if r := social.CreateList(ws, "team", "team"); !r.Success {
		t.Fatal(r.Error.Message)
	}
	if r, _ := social.AddRepositoryToList(ws, "team", member, "main", false); !r.Success {
		t.Fatal(r.Error.Message)
	}
	post := protocol.CommitKey{RepoURL: protocol.RepoID(member), Hash: "c00000000001"}
	rel := protocol.CommitKey{RepoURL: protocol.RepoID(member), Hash: "c0000000000f"}
	seedListPost(t, post, "x@example.test", nil)
	seedListRelease(t, rel)
	return rel
}

// TestLists_linkedWorktreeSharesTheLists: a linked worktree reads the lists that a sync of its main tree wrote, with no sync of its own: the list posts, the search by a list, the timeline and the notifications.
func TestLists_linkedWorktreeSharesTheLists(t *testing.T) {
	testutil.OpenTempCache(t, "")
	template, err := testutil.NewRepoTemplate()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(template) })
	mainTree := testutil.CopyRepo(t, template)
	mustGitIn(t, mainTree, "remote", "add", "origin", "https://example.test/o/shared")
	linked := filepath.Join(t.TempDir(), "linked")
	mustGitIn(t, mainTree, "worktree", "add", "-q", "-b", "wt", linked)
	wsMain := gitmsg.ReadWorkspace(mainTree)
	const member = "https://example.test/o/team"
	rel := seedTeamList(t, wsMain, member)
	social.SyncWorkspaceLists(wsMain)
	wsLinked := gitmsg.ReadWorkspace(linked)
	if wsLinked.Root == wsMain.Root {
		t.Fatalf("the linked worktree has the root %q of the main tree, want its own", wsLinked.Root)
	}
	if got := postRepos(t, social.GetListPosts(wsLinked, "team", nil)); !slices.Equal(got, []string{member}) {
		t.Errorf("list posts in the linked worktree = %v, want %v", got, []string{member})
	}
	res, err := search.Search(wsLinked, search.Params{Query: "list:team"})
	if err != nil {
		t.Fatal(err)
	}
	found := make([]string, 0, len(res.Results))
	for _, r := range res.Results {
		found = append(found, string(r.RepoURL))
	}
	if got := sortedSet(found); !slices.Equal(got, []string{member}) {
		t.Errorf("search list:team in the linked worktree = %v, want %v", got, []string{member})
	}
	if got := postRepos(t, social.GetTimelinePosts(wsLinked, nil)); !slices.Equal(got, []string{member}) {
		t.Errorf("timeline in the linked worktree = %v, want %v", got, []string{member})
	}
	if got := notificationKeys(t, wsLinked, "new-release"); !slices.Equal(got, []string{rel.Hash}) {
		t.Errorf("new-release in the linked worktree = %v, want %v", got, []string{rel.Hash})
	}
}

// TestLists_bareRepositoryEachSpelling: an absolute path, a relative path, a trailing slash and the current directory of a bare repository read the lists that a sync of another spelling wrote, and a sync of each writes one key.
func TestLists_bareRepositoryEachSpelling(t *testing.T) {
	testutil.OpenTempCache(t, "")
	template, err := testutil.NewRepoTemplate()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(template) })
	parent := t.TempDir()
	bare := filepath.Join(parent, "ws.git")
	mustGitIn(t, parent, "clone", "-q", "--bare", template, bare)
	mustGitIn(t, bare, "config", "user.email", "test@test.com")
	mustGitIn(t, bare, "config", "user.name", "Test User")
	mustGitIn(t, bare, "remote", "set-url", "origin", "https://example.test/o/bare")
	const member = "https://example.test/o/team"
	seedTeamList(t, gitmsg.ReadWorkspace(bare), member)
	spellings := map[string]func() gitmsg.Workspace{
		"absolute":       func() gitmsg.Workspace { return gitmsg.ReadWorkspace(bare) },
		"trailing slash": func() gitmsg.Workspace { return gitmsg.ReadWorkspace(bare + "/") },
		"relative": func() gitmsg.Workspace {
			t.Chdir(parent)
			return gitmsg.ReadWorkspace("ws.git")
		},
		"current directory": func() gitmsg.Workspace {
			t.Chdir(bare)
			wd, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			return gitmsg.ReadWorkspace(wd)
		},
	}
	first := gitmsg.ReadWorkspace(bare)
	social.SyncWorkspaceLists(first)
	for name, read := range spellings {
		ws := read()
		if got := postRepos(t, social.GetListPosts(ws, "team", nil)); !slices.Equal(got, []string{member}) {
			t.Errorf("%s: list posts before a sync of this spelling = %v, want %v", name, got, []string{member})
		}
		social.SyncWorkspaceLists(ws)
	}
	keys, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var n int
		return n, db.QueryRow(`SELECT COUNT(*) FROM core_lists`).Scan(&n)
	})
	if err != nil {
		t.Fatal(err)
	}
	if keys != 1 {
		t.Errorf("cached lists after a sync of each spelling = %d, want 1: one key for each spelling", keys)
	}
}

// TestLists_deletedListLeavesTheCache: after a list is deleted or a member removed in the refs, the next sync of the lists removes its rows, and no reader shows its members.
func TestLists_deletedListLeavesTheCache(t *testing.T) {
	testutil.OpenTempCache(t, "")
	ws, _ := twoClones(t)
	const member, other = "https://example.test/o/team", "https://example.test/o/other"
	rel := seedTeamList(t, ws, member)
	if r := social.CreateList(ws, "keep", "keep"); !r.Success {
		t.Fatal(r.Error.Message)
	}
	if r, _ := social.AddRepositoryToList(ws, "keep", other, "main", false); !r.Success {
		t.Fatal(r.Error.Message)
	}
	if _, err := SyncWorkspaceLocal(ws); err != nil {
		t.Fatal(err)
	}
	if got := cachedLists(t, ws.CommonDir); fmt.Sprint(got) != fmt.Sprint(map[string][]string{"keep": {other}, "team": {member}}) {
		t.Fatalf("cached lists before the delete = %v", got)
	}
	if r := social.DeleteList(ws, "team"); !r.Success {
		t.Fatal(r.Error.Message)
	}
	if r := social.RemoveRepositoryFromList(ws, "keep", other); !r.Success {
		t.Fatal(r.Error.Message)
	}
	// The delete and the remove write no commit, so this sync reads no new commit.
	if _, err := SyncWorkspaceLocal(ws); err != nil {
		t.Fatal(err)
	}
	if got := cachedLists(t, ws.CommonDir); fmt.Sprint(got) != fmt.Sprint(map[string][]string{"keep": {}}) {
		t.Errorf("cached lists after the sync = %v, want the list keep with no member", got)
	}
	if got := postRepos(t, social.GetListPosts(ws, "team", nil)); len(got) != 0 {
		t.Errorf("posts of the deleted list = %v, want none", got)
	}
	if got := postRepos(t, social.GetTimelinePosts(ws, nil)); slices.Contains(got, member) {
		t.Errorf("timeline after the delete = %v, want no post of the deleted list", got)
	}
	if got := notificationKeys(t, ws, "new-release"); slices.Contains(got, rel.Hash) {
		t.Errorf("new-release after the delete = %v, want no release of the deleted list", got)
	}
	rows, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var n int
		return n, db.QueryRow(`SELECT COUNT(*) FROM core_list_repositories`).Scan(&n)
	})
	if err != nil || rows != 0 {
		t.Errorf("member rows after the sync = %d, %v, want 0", rows, err)
	}
}

// TestListReaders_listNameOfTwoKeys: the list: filter of the search finds a list by its name among the lists of the workspace only, when another workspace has a list of the same name.
func TestListReaders_listNameOfTwoKeys(t *testing.T) {
	testutil.OpenTempCache(t, "")
	wsA, wsB := twoClones(t)
	const repoA, repoB = "https://example.test/o/name-a", "https://example.test/o/name-b"
	for _, l := range []struct {
		gitDir, id string
		repo       protocol.RepoID
	}{{wsA.CommonDir, "a-team", repoA}, {wsB.CommonDir, "b-team", repoB}} {
		if err := cache.InsertList(cache.CachedList{ID: l.id, Name: "Team", Version: "0.1.0", GitDir: l.gitDir,
			Repositories: []cache.ListRepository{{ListID: l.id, RepoURL: l.repo, Branch: "main"}}}); err != nil {
			t.Fatal(err)
		}
		seedListPost(t, protocol.CommitKey{RepoURL: l.repo, Hash: l.id[:1] + "10000000000"}, "x@example.test", nil)
	}
	res, err := search.Search(wsA, search.Params{Query: "list:Team"})
	if err != nil {
		t.Fatal(err)
	}
	found := make([]string, 0, len(res.Results))
	for _, r := range res.Results {
		found = append(found, string(r.RepoURL))
	}
	if got := sortedSet(found); !slices.Equal(got, []string{repoA}) {
		t.Errorf("search list:Team in workspace A = %v, want %v", got, []string{repoA})
	}
}

// TestAddRepositoryToList_cacheKeyOfTheWorkspace: a member that a linked worktree adds is in the cached list of the common git directory at once, with no sync.
func TestAddRepositoryToList_cacheKeyOfTheWorkspace(t *testing.T) {
	testutil.OpenTempCache(t, "")
	mainTree, _ := twoClones(t)
	linked := filepath.Join(t.TempDir(), "linked")
	mustGitIn(t, mainTree.Dir, "worktree", "add", "-q", "-b", "wt", linked)
	if r := social.CreateList(mainTree, "team", "team"); !r.Success {
		t.Fatal(r.Error.Message)
	}
	social.SyncWorkspaceLists(mainTree)
	const member = "https://example.test/o/added"
	if r, _ := social.AddRepositoryToList(gitmsg.ReadWorkspace(linked), "team", member, "main", false); !r.Success {
		t.Fatal(r.Error.Message)
	}
	if got := cachedLists(t, mainTree.CommonDir); !slices.Equal(got["team"], []string{member}) {
		t.Errorf("cached members of team after the add in the linked worktree = %v, want %v", got["team"], []string{member})
	}
}

// TestSyncWorkspaceLocal_listsCostOneProcess: a workspace sync that finds no change of a branch or a list runs one git process for the lists, and a new list reaches the cache at the next sync.
func TestSyncWorkspaceLocal_listsCostOneProcess(t *testing.T) {
	testutil.OpenTempCache(t, "")
	ws, _ := twoClones(t)
	if _, err := SyncWorkspaceLocal(ws); err != nil {
		t.Fatal(err)
	}
	var all, lists int
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		all++
		if strings.Contains(strings.Join(args, " "), "refs/gitmsg/social/lists/") {
			lists++
		}
		return git.DefaultExec(ctx, workdir, args)
	})
	_, err := SyncWorkspaceLocal(ws)
	restore()
	if err != nil || all != 2 || lists != 1 {
		t.Errorf("sync with no change: %d git processes, %d of the lists, %v; want 2 and 1", all, lists, err)
	}
	if r := social.CreateList(ws, "later", "Later"); !r.Success {
		t.Fatal(r.Error.Message)
	}
	if _, err := SyncWorkspaceLocal(ws); err != nil {
		t.Fatal(err)
	}
	if got := cache.ListIDOf(ws.CommonDir, "Later"); got != "later" {
		t.Errorf("ListIDOf(Later) after the next sync = %q, want later", got)
	}
}
