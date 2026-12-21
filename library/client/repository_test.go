// repository_test.go - tests for the repository-removal sequence.
package client

import (
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// fetchSocialCommit ingests one commit the way the fetch path does.
func fetchSocialCommit(t *testing.T, repoURL, branch, hash, message string) {
	t.Helper()
	now := time.Now()
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: hash, RepoURL: protocol.RepoID(repoURL), Branch: branch,
		AuthorName: "Remote", AuthorEmail: "remote@test.com", Message: message, Timestamp: now,
	}}); err != nil {
		t.Fatalf("InsertCommits(%s): %v", hash, err)
	}
	commit := git.Commit{Hash: hash, Message: message, Author: "Remote", Email: "remote@test.com", Timestamp: now}
	msg := protocol.ParseMessage(message)
	for _, process := range processors() {
		process(commit, msg, protocol.RepoID(repoURL), branch)
	}
}

// TestRemoveRepository_recountsTheItemsItLeaves pins the recount after a removal:
// the comments a deleted repository carried stop counting on the posts that stay.
func TestRemoveRepository_recountsTheItemsItLeaves(t *testing.T) {
	testutil.OpenTempCache(t, "")
	repoA := "https://example.com/counts/a"
	repoB := "https://example.com/counts/b"
	branch := "gitmsg/social"

	fetchSocialCommit(t, repoA, branch, "c66600000001", "Root post")
	fetchSocialCommit(t, repoB, branch, "c66600000002",
		"Nice\n\n"+`GitMsg: ext="social"; type="comment"; original="`+repoA+`#commit:c66600000001@gitmsg/social"; v="0.1.0"`)
	counts, err := social.RefreshInteractionCounts(protocol.CommitKey{RepoURL: protocol.RepoID(repoA), Hash: "c66600000001"})
	if err != nil {
		t.Fatalf("RefreshInteractionCounts(): %v", err)
	}
	if counts.Comments != 1 {
		t.Fatalf("root comments with the comment fetched = %d, want 1", counts.Comments)
	}

	if err := RemoveRepository(protocol.RepoID(repoB), ""); err != nil {
		t.Fatalf("RemoveRepository(): %v", err)
	}
	counts, err = social.RefreshInteractionCounts(protocol.CommitKey{RepoURL: protocol.RepoID(repoA), Hash: "c66600000001"})
	if err != nil {
		t.Fatalf("RefreshInteractionCounts(): %v", err)
	}
	if counts.Comments != 0 {
		t.Errorf("root comments after the commenting repository is removed = %d, want 0", counts.Comments)
	}
}

// rowsNaming counts, for each table and column of the schema whose name ends in url, the rows that hold the identity, and the sync tips whose key ends in it.
func rowsNaming(t *testing.T, identity protocol.RepoID) map[string]int {
	t.Helper()
	counts, err := cache.QueryLocked(func(db *sql.DB) (map[string]int, error) {
		rows, err := db.Query(`SELECT m.name, p.name FROM sqlite_master m, pragma_table_info(m.name) p WHERE m.type = 'table'`)
		if err != nil {
			return nil, err
		}
		var queries []string
		for rows.Next() {
			var table, column string
			if err := rows.Scan(&table, &column); err != nil {
				rows.Close()
				return nil, err
			}
			switch {
			case strings.HasSuffix(column, "url"):
				queries = append(queries, fmt.Sprintf("SELECT '%s.%s', COUNT(*) FROM %s WHERE %s = ?1", table, column, table, column))
			case table == "core_sync_tips" && column == "key":
				queries = append(queries, "SELECT 'core_sync_tips.key', COUNT(*) FROM core_sync_tips WHERE key LIKE '%:' || ?1")
			}
		}
		rows.Close()
		counts := map[string]int{}
		for _, q := range queries {
			var name string
			var n int
			if err := db.QueryRow(q, identity).Scan(&name, &n); err != nil {
				return nil, err
			}
			if n > 0 {
				counts[name] = n
			}
		}
		return counts, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return counts
}

// TestDeleteRepository_keepsTheLists: after the delete of a followed repository in the cache view, no column whose name ends in url and no sync tip key holds it, other than the member rows of the lists of the workspace; the next fetch reads it again.
func TestDeleteRepository_keepsTheLists(t *testing.T) {
	if testing.Short() {
		t.Skip("real git")
	}
	testutil.OpenTempCache(t, "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	template, err := testutil.NewRepoTemplate()
	if err != nil {
		t.Fatal(err)
	}
	own := testutil.CopyRepo(t, template)
	origin := t.TempDir()
	mustGitIn(t, origin, "init", "-q", "--bare")
	mustGitIn(t, own, "remote", "add", "origin", origin)
	mustGitIn(t, own, "push", "-q", "origin", "--all")
	ws := gitmsg.ReadWorkspace(own)
	src := testutil.CopyRepo(t, template)
	id := protocol.NormalizeURL(src)
	if _, err := git.CreateCommitOnBranch(src, git.BranchCommit{Branch: "gitmsg/social", Message: "A post\n\n" + `GitMsg: ext="social"; type="post"; v="0.1.0"`, Signing: git.Unsigned}); err != nil {
		t.Fatal(err)
	}
	if err := gitmsg.WriteList(src, "social", "follow", gitmsg.ListData{ID: "follow", Name: "follow", Version: "0.1.0"}); err != nil {
		t.Fatal(err)
	}
	if err := gitmsg.AddListMember(src, "social", "follow", string(ws.RepoURL)+"#branch:main"); err != nil {
		t.Fatal(err)
	}
	if res := social.CreateList(ws, "reading", "reading"); !res.Success {
		t.Fatal(res.Error.Message)
	}
	if res, _ := social.AddRepositoryToList(ws, "reading", src, "gitmsg/social", false); !res.Success {
		t.Fatal(res.Error.Message)
	}
	cacheDir := t.TempDir()
	Fetch(ws, cacheDir, FetchOptions{})
	if err := cache.SetRepositoryMeta(id, "imported", "yes"); err != nil {
		t.Fatal(err)
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO core_merge_signers (repo_url, hash, signer_key) VALUES (?, 'abcdef123456', '')`, id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	before := rowsNaming(t, id)
	for _, table := range []string{"core_commits.repo_url", "core_merge_signers.repo_url", "social_items.repo_url", "core_repositories.url", "social_followers.repo_url", "social_repo_lists.repo_url", "core_repository_meta.repo_url", "core_list_repositories.repo_url"} {
		if before[table] == 0 {
			t.Fatalf("rows of %s before the delete = %v, want a row in %s", id, before, table)
		}
	}
	repo, err := cache.GetRepository(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := RemoveRepository(id, repo.StoragePath); err != nil {
		t.Fatalf("RemoveRepository(): %v", err)
	}
	want := map[string]int{"core_list_repositories.repo_url": 1, "social_repo_list_repositories.repo_url": 1}
	if after := rowsNaming(t, id); !maps.Equal(after, want) {
		t.Errorf("rows of %s after the delete = %v, want only the member rows of the lists of the workspace %v", id, after, want)
	}
	if members := cachedLists(t, ws.CommonDir)["reading"]; !slices.Contains(members, string(id)) {
		t.Errorf("members of the list after the delete = %v, want %s", members, id)
	}
	if lists, err := cache.GetExternalRepoLists(ws.RepoURL); err != nil || len(lists) != 1 || len(lists[0].Repositories) != 1 || lists[0].Repositories[0].RepoURL != id {
		t.Errorf("lists of the workspace in the lists of a repository = %+v, %v, want the member %s", lists, err, id)
	}
	Fetch(gitmsg.ReadWorkspace(own), cacheDir, FetchOptions{})
	if again := rowsNaming(t, id); again["core_commits.repo_url"] == 0 || again["social_items.repo_url"] == 0 {
		t.Errorf("rows of %s after the next fetch = %v, want its commits", id, again)
	}
}
