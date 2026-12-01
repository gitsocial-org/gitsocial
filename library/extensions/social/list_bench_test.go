//go:build bench

// list_bench_test.go - The list readers over a seeded cache of 50,000 commits and 20 lists, behind the bench tag
package social

import (
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

const (
	listBenchCommits = 50000
	listBenchRepos   = 200
	listBenchLists   = 20
	listBenchMembers = 5
)

// listBenchRepo returns the identity of the seeded repository i.
func listBenchRepo(i int) protocol.RepoID {
	return protocol.RepoID(fmt.Sprintf("https://example.test/listbench/repo%d", i))
}

// listBenchSeed opens a fresh cache with the commits, their social items and the lists of each root, and analyzes it.
func listBenchSeed(b *testing.B, ws gitmsg.Workspace, roots []string) {
	b.Helper()
	cache.Reset()
	if err := cache.Open(b.TempDir()); err != nil {
		b.Fatalf("cache.Open() error = %v", err)
	}
	b.Cleanup(func() {
		cache.Reset()
		if testCacheDir != "" {
			_ = cache.Open(testCacheDir)
		}
	})
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for from := 0; from < listBenchCommits; from += benchBatch {
		var commits []cache.Commit
		var items []SocialItem
		for i := from; i < min(from+benchBatch, listBenchCommits); i++ {
			repo := listBenchRepo(i % listBenchRepos)
			if i%50 == 0 {
				repo = ws.RepoURL
			}
			hash := fmt.Sprintf("%012x", i+1)
			email := fmt.Sprintf("bench%d@example.test", i%97)
			commits = append(commits, cache.Commit{RepoURL: repo, Hash: hash, Branch: benchBranch, AuthorName: "Bench", AuthorEmail: email,
				Message: "Bench item " + hash, Timestamp: start.Add(time.Duration(i) * time.Minute)})
			item := SocialItem{RepoURL: repo, Hash: hash, Branch: benchBranch, Type: "post"}
			if i%10 == 5 {
				// A comment on a post of the workspace or of a followed repository.
				target := (i / 10) * 10
				targetRepo := listBenchRepo(target % listBenchRepos)
				if target%50 == 0 {
					targetRepo = ws.RepoURL
				}
				item.Type = "comment"
				item.OriginalRepoURL = sql.Null[protocol.RepoID]{V: targetRepo, Valid: true}
				item.OriginalHash, item.OriginalBranch = fmt.Sprintf("%012x", target+1), benchBranch
			}
			items = append(items, item)
		}
		if err := cache.InsertCommits(commits); err != nil {
			b.Fatalf("InsertCommits() error = %v", err)
		}
		if err := insertSocialItems(items); err != nil {
			b.Fatalf("insertSocialItems() error = %v", err)
		}
	}
	for r, root := range roots {
		for l := 0; l < listBenchLists; l++ {
			var members []cache.ListRepository
			for m := 0; m < listBenchMembers; m++ {
				repo := listBenchRepo((l*listBenchMembers + m + r*listBenchLists*listBenchMembers) % listBenchRepos)
				members = append(members, cache.ListRepository{ListID: fmt.Sprintf("list%d", l), RepoURL: repo, Branch: "*", AddedAt: start})
			}
			if err := cache.InsertList(cache.CachedList{ID: fmt.Sprintf("list%d", l), Name: fmt.Sprintf("List %d", l), Version: "0.1.0",
				GitDir: root, CreatedAt: start, UpdatedAt: start, Repositories: members}); err != nil {
				b.Fatalf("InsertList() error = %v", err)
			}
		}
	}
	if err := cache.RunAnalyze(); err != nil {
		b.Fatalf("ANALYZE error = %v", err)
	}
}

// listBenchRepoDir creates a git repository with the seeded lists, for the list show that reads git.
func listBenchRepoDir(b *testing.B) string {
	b.Helper()
	dir := b.TempDir()
	if err := git.Init(dir, "main"); err != nil {
		b.Fatal(err)
	}
	for _, args := range [][]string{{"config", "user.name", "T"}, {"config", "user.email", "t@example.test"}} {
		if _, err := git.ExecGit(dir, args); err != nil {
			b.Fatal(err)
		}
	}
	for l := 0; l < listBenchLists; l++ {
		var members []string
		for m := 0; m < listBenchMembers; m++ {
			members = append(members, string(listBenchRepo(l*listBenchMembers+m))+"#branch:*")
		}
		id := fmt.Sprintf("list%d", l)
		if err := gitmsg.WriteList(dir, socialExtension, id, gitmsg.ListData{ID: id, Name: id, Version: "0.1.0", Repositories: members}); err != nil {
			b.Fatal(err)
		}
	}
	return dir
}

// BenchmarkListReaders reads the posts of a list, its count, the notifications and a list show, each after one warm run.
func BenchmarkListReaders(b *testing.B) {
	dir := listBenchRepoDir(b)
	ws := gitmsg.Workspace{Dir: dir, Root: dir, CommonDir: dir, RepoURL: "https://example.test/listbench/ws", Email: "bench0@example.test"}
	// A second git root with the same 20 list IDs and other members: the readers of the first must leave its rows out.
	listBenchSeed(b, ws, []string{dir, dir + "-other"})
	cases := []struct {
		name string
		read func() int
	}{
		{"list_posts", func() int { return len(getListPosts(ws, "list7", &GetPostsOptions{Limit: 50}).Data) }},
		{"list_count", func() int { return CountListPosts(ws, "list7") }},
		{"timeline", func() int { return len(getTimelinePosts(ws, &GetPostsOptions{Limit: 50, SkipUnpushed: true}).Data) }},
		{"notifications", func() int {
			n, err := getNotifications(ws, notificationFilter{})
			if err != nil {
				b.Fatal(err)
			}
			return len(n)
		}},
		{"list_show", func() int { return len(GetList(ws, "list7").Data.Repositories) }},
	}
	for _, c := range cases {
		b.Logf("%s reads %d", c.name, c.read())
	}
	b.ResetTimer()
	for _, c := range cases {
		b.Run(c.name, func(b *testing.B) {
			for range b.N {
				c.read()
			}
		})
	}
}
