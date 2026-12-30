// provider_test.go - Tests for the release notification provider
package release

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// TestNewReleaseNotifications_excludesStaleCommit pins invariant 1 for the provider: a stale release of a followed repository does not notify.
func TestNewReleaseNotifications_excludesStaleCommit(t *testing.T) {
	setupTestDB(t)
	const workspaceURL, workdir = "https://github.com/ws/releases", "/workspace/releases"
	const repoURL, hash = "https://github.com/test/stale-new-release", "4e1ea5e00001"
	if err := cache.ExecLocked(func(db *sql.DB) error {
		if _, err := db.Exec(`INSERT INTO core_lists (id, name, source, version, git_dir) VALUES (?, ?, ?, ?, ?)`,
			"release-follow", "Follow", "local", "0.1.0", workdir); err != nil {
			return err
		}
		_, err := db.Exec(`INSERT INTO core_list_repositories (git_dir, list_id, repo_url, branch) VALUES (?, ?, ?, ?)`, workdir, "release-follow", repoURL, "main")
		return err
	}); err != nil {
		t.Fatalf("seed list: %v", err)
	}
	insertReleaseTestCommit(t, repoURL, hash)
	if err := InsertReleaseItem(ReleaseItem{RepoURL: repoURL, Hash: hash, Branch: releaseTestBranch, Tag: "v1.0.0"}); err != nil {
		t.Fatalf("InsertReleaseItem() error = %v", err)
	}
	if got, err := getNewReleaseNotifications(gitmsg.Workspace{Dir: workdir, Root: workdir, CommonDir: workdir, RepoURL: workspaceURL}, false, 0); err != nil || len(got) != 1 {
		t.Fatalf("getNewReleaseNotifications() before the stale mark = %d, %v, want 1", len(got), err)
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE core_commits SET stale_since = ? WHERE repo_url = ? AND hash = ?`, time.Now().UTC().Format(time.RFC3339), repoURL, hash)
		return err
	}); err != nil {
		t.Fatalf("mark stale: %v", err)
	}
	if got, err := getNewReleaseNotifications(gitmsg.Workspace{Dir: workdir, Root: workdir, CommonDir: workdir, RepoURL: workspaceURL}, false, 0); err != nil || len(got) != 0 {
		t.Errorf("getNewReleaseNotifications() after the stale mark = %d, %v, want 0", len(got), err)
	}
	if got, err := getNewReleaseNotifications(gitmsg.Workspace{Dir: workdir, Root: workdir, CommonDir: workdir, RepoURL: workspaceURL}, true, 0); err != nil || len(got) != 0 {
		t.Errorf("getNewReleaseNotifications(unread) after the stale mark = %d, %v, want 0", len(got), err)
	}
}

func TestNotificationText_fields(t *testing.T) {
	setupTestDB(t)
	const workspaceURL, workdir, repoURL = "https://github.com/ws/text", "/workspace/text", "https://github.com/test/text-release"
	if err := cache.ExecLocked(func(db *sql.DB) error {
		if _, err := db.Exec(`INSERT INTO core_lists (id, name, source, version, git_dir) VALUES (?, ?, ?, ?, ?)`, "text-follow", "Follow", "local", "0.1.0", workdir); err != nil {
			return err
		}
		_, err := db.Exec(`INSERT INTO core_list_repositories (git_dir, list_id, repo_url, branch) VALUES (?, ?, ?, ?)`, workdir, "text-follow", repoURL, "main")
		return err
	}); err != nil {
		t.Fatalf("seed list: %v", err)
	}
	cases := []struct {
		hash, message string
		item          ReleaseItem
		want          [3]string
	}{
		{"7e1000000001", "Faster sync\n\nNotes", ReleaseItem{Tag: "v1.2.0", Version: "1.2.0"}, [3]string{"Faster sync", "released v1.2.0", "⏏"}},
		{"7e1000000002", "Try it", ReleaseItem{Version: "2.0.0-rc.1", Prerelease: true}, [3]string{"Try it", "released v2.0.0-rc.1 (pre-release)", "⏏"}},
		{"7e1000000003", "v3.0.0", ReleaseItem{Tag: "v3.0.0"}, [3]string{"", "released v3.0.0", "⏏"}},
		{"7e1000000004", "No label", ReleaseItem{}, [3]string{"No label", "", "⏏"}},
		{"7e1000000005", "Next", ReleaseItem{Version: "v4.0.0"}, [3]string{"Next", "released v4.0.0", "⏏"}},
	}
	for i, c := range cases {
		if err := cache.InsertCommits([]cache.Commit{{Hash: c.hash, RepoURL: repoURL, Branch: releaseTestBranch, AuthorName: "Rel", AuthorEmail: "rel@test.com", Message: c.message, Timestamp: time.Date(2025, 10, 21, 12, i, 0, 0, time.UTC)}}); err != nil {
			t.Fatalf("InsertCommits() error = %v", err)
		}
		item := c.item
		item.RepoURL, item.Hash, item.Branch = repoURL, c.hash, releaseTestBranch
		if err := InsertReleaseItem(item); err != nil {
			t.Fatalf("InsertReleaseItem() error = %v", err)
		}
	}
	items, err := getNewReleaseNotifications(gitmsg.Workspace{Dir: workdir, Root: workdir, CommonDir: workdir, RepoURL: workspaceURL}, false, 0)
	if err != nil {
		t.Fatalf("getNewReleaseNotifications() error = %v", err)
	}
	got := make(map[string][3]string, len(items))
	for _, n := range items {
		got[n.Hash] = [3]string{n.Subject, n.Phrase, n.Glyph}
	}
	for _, c := range cases {
		if got[c.hash] != c.want {
			t.Errorf("%s = %q, want %q", c.hash, got[c.hash], c.want)
		}
	}
}

// TestNewReleaseNotifications_actorAndTime holds the actor, the time and the order of the release notifications, newest first, also for a release with origin fields and for a hand-made release with an adopted original, which gives the git author of the copy at its time.
func TestNewReleaseNotifications_actorAndTime(t *testing.T) {
	setupTestDB(t)
	const workspaceURL, workdir, repoURL = "https://github.com/ws/actor", "/workspace/actor", "https://github.com/test/actor-release"
	if err := cache.ExecLocked(func(db *sql.DB) error {
		if _, err := db.Exec(`INSERT INTO core_lists (id, name, source, version, git_dir) VALUES (?, ?, ?, ?, ?)`, "actor-follow", "Follow", "local", "0.1.0", workdir); err != nil {
			return err
		}
		_, err := db.Exec(`INSERT INTO core_list_repositories (git_dir, list_id, repo_url, branch) VALUES (?, ?, ?, ?)`, workdir, "actor-follow", repoURL, "main")
		return err
	}); err != nil {
		t.Fatalf("seed list: %v", err)
	}
	older, newer := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC), time.Date(2025, 10, 22, 12, 0, 0, 0, time.UTC)
	commits := []cache.Commit{
		{Hash: "ac7000000001", RepoURL: repoURL, Branch: releaseTestBranch, AuthorName: "Old", AuthorEmail: "old@test.com", Message: "One", Timestamp: older},
		{Hash: "ac7000000002", RepoURL: repoURL, Branch: releaseTestBranch, AuthorName: "Importer", AuthorEmail: "importer@test.com", Timestamp: older.Add(-time.Hour),
			Message: "Two\n\nGitMsg: ext=\"release\"; type=\"release\"; origin-author-email=\"forge@test.com\"; origin-author-name=\"Forge\"; origin-time=\"" + newer.Format(time.RFC3339) + "\"; v=\"0.1.0\""},
		{Hash: "ac7000000003", RepoURL: repoURL, Branch: releaseTestBranch, AuthorName: "Adopter", AuthorEmail: "adopter@test.com", Timestamp: older.Add(time.Hour),
			Message: "Three\n\nGitMsg: ext=\"release\"; type=\"release\"; adopts=\"https://example.test/ann/fork#commit:a11000000003@" + releaseTestBranch + "\"; v=\"0.1.0\"\n" +
				"GitMsg-Ref: ext=\"release\"; type=\"release\"; author=\"Ann\"; email=\"ann@example.test\"; time=\"2025-03-01T10:00:00Z\"; ref=\"https://example.test/ann/fork#commit:a11000000003@" + releaseTestBranch + "\"; v=\"0.1.0\"\n > Three"},
	}
	if err := cache.InsertCommits(commits); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	for _, c := range commits {
		if err := InsertReleaseItem(ReleaseItem{RepoURL: repoURL, Hash: c.Hash, Branch: releaseTestBranch, Tag: "v-" + c.Hash}); err != nil {
			t.Fatalf("InsertReleaseItem() error = %v", err)
		}
	}
	items, err := getNewReleaseNotifications(gitmsg.Workspace{Dir: workdir, Root: workdir, CommonDir: workdir, RepoURL: workspaceURL}, false, 0)
	if err != nil {
		t.Fatalf("getNewReleaseNotifications() error = %v", err)
	}
	for _, n := range items {
		if item, ok := n.Item.(ReleaseNotification); !ok || item.Actor != n.Actor {
			t.Errorf("the item of %s has the actor of %+v, want %+v", n.Type, n.Item, n.Actor)
		}
	}
	got := make([]string, 0, len(items))
	for _, n := range items {
		got = append(got, n.Hash+" "+n.Actor.Name+" "+n.Actor.Email+" "+n.Timestamp.UTC().Format(time.RFC3339))
	}
	want := []string{
		"ac7000000002 Forge forge@test.com " + newer.Format(time.RFC3339),
		"ac7000000003 Adopter adopter@test.com " + older.Add(time.Hour).Format(time.RFC3339),
		"ac7000000001 Old old@test.com " + older.Format(time.RFC3339),
	}
	if !slices.Equal(got, want) {
		t.Errorf("notifications = %q, want %q", got, want)
	}
}

// TestNewReleaseNotifications_subdirectoryReadsListsOfRoot: a workspace value whose Dir is a subdirectory finds the lists that the writers store under the common git directory of the root.
func TestNewReleaseNotifications_subdirectoryReadsListsOfRoot(t *testing.T) {
	setupTestDB(t)
	root, err := git.GetRootDir(initTestRepo(t))
	if err != nil {
		t.Fatalf("GetRootDir() error = %v", err)
	}
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	const workspaceURL, repoURL, hash = "https://github.com/ws/subdir", "https://github.com/test/subdir-release", "5ab000000001"
	gitDir := gitmsg.ReadWorkspace(root).CommonDir
	if err := cache.ExecLocked(func(db *sql.DB) error {
		if _, err := db.Exec(`INSERT INTO core_lists (id, name, source, version, git_dir) VALUES (?, ?, ?, ?, ?)`, "subdir-follow", "Follow", "local", "0.1.0", gitDir); err != nil {
			return err
		}
		_, err := db.Exec(`INSERT INTO core_list_repositories (git_dir, list_id, repo_url, branch) VALUES (?, ?, ?, ?)`, gitDir, "subdir-follow", repoURL, "main")
		return err
	}); err != nil {
		t.Fatalf("seed list: %v", err)
	}
	insertReleaseTestCommit(t, repoURL, hash)
	if err := InsertReleaseItem(ReleaseItem{RepoURL: repoURL, Hash: hash, Branch: releaseTestBranch, Tag: "v1.0.0"}); err != nil {
		t.Fatalf("InsertReleaseItem() error = %v", err)
	}
	ws := gitmsg.ReadWorkspace(sub)
	ws.RepoURL = workspaceURL
	if got, err := getNewReleaseNotifications(ws, false, 0); err != nil || len(got) != 1 {
		t.Errorf("getNewReleaseNotifications() from a subdirectory = %d, %v, want 1", len(got), err)
	}
}

// TestReleaseNotificationJSON_actorKey: the JSON of a release notification item has its actor under the key Actor with Name and Email, and no key ActorName or ActorEmail.
func TestReleaseNotificationJSON_actorKey(t *testing.T) {
	data, err := json.Marshal(ReleaseNotification{Actor: resolve.Author{Name: "Ann", Email: "ann@example.test"}})
	if err != nil {
		t.Fatal(err)
	}
	if text := string(data); !strings.Contains(text, `"Actor":{"Name":"Ann","Email":"ann@example.test"}`) || strings.Contains(text, "ActorName") || strings.Contains(text, "ActorEmail") {
		t.Errorf("JSON of a release notification item = %s, want the key Actor with Name and Email", text)
	}
}
