// local_identity_test.go - A local: identity of a directory whose name ends in .git names that directory
package main

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
)

// localGitSuffixRepo returns a work tree with no remote in a directory named x.git.
func localGitSuffixRepo(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "x.git")
	runGit(t, t.TempDir(), "init", "-q", "-b", "main", dir)
	runGit(t, dir, "config", "user.email", "local@example.com")
	runGit(t, dir, "config", "user.name", "Local")
	runGit(t, dir, "commit", "-q", "--allow-empty", "-m", "init")
	return dir
}

// listedIDs runs a list command with --json and returns the ID of each item.
func listedIDs(t *testing.T, dir, cacheDir string, args ...string) []string {
	t.Helper()
	stdout := mustRunCLI(t, dir, cacheDir, append([]string{"--json"}, args...)...)
	var items []struct{ ID string }
	if err := json.Unmarshal([]byte(stdout), &items); err != nil {
		t.Fatalf("%v --json output is not a JSON array: %v\n%s", args, err, stdout)
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	return ids
}

// cacheRepoURLs returns each distinct repository of the rows of core_commits and each comment target of social_items.
func cacheRepoURLs(t *testing.T, cacheDir string) []string {
	t.Helper()
	cache.Reset()
	if err := cache.Open(cacheDir); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	defer cache.Reset()
	urls, err := cache.QueryLocked(func(db *sql.DB) ([]string, error) {
		rows, err := db.Query(`SELECT repo_url FROM core_commits UNION SELECT original_repo_url FROM social_items WHERE original_repo_url IS NOT NULL AND original_repo_url != ''`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var url string
			if err := rows.Scan(&url); err != nil {
				return nil, err
			}
			out = append(out, url)
		}
		return out, rows.Err()
	})
	if err != nil {
		t.Fatalf("read the repositories of the cache: %v", err)
	}
	return urls
}

// TestLocalIdentity_gitSuffixDirectory: in a work tree x.git with no remote, show and pm issue comment take the reference that a list prints, the comment is listed under its issue, the timeline has the post, and the cache holds one repository.
func TestLocalIdentity_gitSuffixDirectory(t *testing.T) {
	dir, cacheDir := localGitSuffixRepo(t), t.TempDir()
	for _, ext := range []string{"social", "pm"} {
		mustRunCLI(t, dir, cacheDir, ext, "init")
	}
	mustRunCLI(t, dir, cacheDir, "pm", "issue", "create", "An issue")
	mustRunCLI(t, dir, cacheDir, "social", "post", "A post of x.git")
	issues := listedIDs(t, dir, cacheDir, "pm", "issue", "list")
	if len(issues) != 1 || !strings.HasPrefix(issues[0], "local:") || !strings.Contains(issues[0], "x.git#commit:") {
		t.Fatalf("pm issue list IDs = %v, want one full reference of the local: identity of x.git", issues)
	}
	for _, verb := range []string{"show", "history"} {
		if stdout, stderr, code := runInProcess(t, dir, cacheDir, verb, issues[0]); code != ExitSuccess || !strings.Contains(stdout, "An issue") {
			t.Errorf("%s %s: exit %d, stdout %q, stderr %q", verb, issues[0], code, stdout, stderr)
		}
	}
	mustRunCLI(t, dir, cacheDir, "pm", "issue", "comment", issues[0], "A comment")
	if comments := listedIDs(t, dir, cacheDir, "pm", "issue", "comments", issues[0]); len(comments) != 1 {
		t.Errorf("pm issue comments = %v, want the one comment", comments)
	}
	if stdout := mustRunCLI(t, dir, cacheDir, "social", "timeline"); !strings.Contains(stdout, "A post of x.git") {
		t.Errorf("social timeline has no post:\n%s", stdout)
	}
	if urls := cacheRepoURLs(t, cacheDir); len(urls) != 1 || !strings.HasSuffix(urls[0], "x.git") {
		t.Errorf("the repositories of the cache = %v, want the one local: identity of x.git", urls)
	}
}

// TestLocalIdentity_personalRepoGitSuffix: a personal memo repository in a directory p.git, outside the home directory and in it with the tilde form, gives a memo that show and edit find by the ID that the list prints.
func TestLocalIdentity_personalRepoGitSuffix(t *testing.T) {
	for name, prefix := range map[string]string{"an absolute path": "local:/", "a path in the home directory": "local:~/"} {
		t.Run(name, func(t *testing.T) {
			parent := t.TempDir()
			if prefix == "local:~/" {
				t.Setenv("HOME", parent)
			}
			t.Setenv("GITSOCIAL_PERSONAL_REPO", filepath.Join(parent, "p.git"))
			dir, cacheDir := localGitSuffixRepo(t), t.TempDir()
			mustRunCLI(t, dir, cacheDir, "memo", "personal", "init")
			mustRunCLI(t, dir, cacheDir, "memo", "create", "A personal memo", "--scope", "personal", "--body", "text")
			memos := listedIDs(t, dir, cacheDir, "memo", "list", "--tier", "personal")
			if len(memos) != 1 || !strings.HasPrefix(memos[0], prefix) || !strings.Contains(memos[0], "p.git#commit:") {
				t.Fatalf("memo list IDs = %v, want one full reference of the local: identity of p.git that starts with %s", memos, prefix)
			}
			if stdout, stderr, code := runInProcess(t, dir, cacheDir, "memo", "show", memos[0]); code != ExitSuccess || !strings.Contains(stdout, "A personal memo") {
				t.Errorf("memo show %s: exit %d, stdout %q, stderr %q", memos[0], code, stdout, stderr)
			}
			mustRunCLI(t, dir, cacheDir, "memo", "edit", memos[0], "--body", "new text")
			for _, url := range cacheRepoURLs(t, cacheDir) {
				if strings.HasSuffix(url, "/p") {
					t.Errorf("a row of the cache has the repository %q, want the local: identity of p.git", url)
				}
			}
		})
	}
}

// TestLocalIdentity_trailingSlashOfTheRoot: in a work tree with no remote, status, a list and a write from -C <root>/ and from -C <root> keep one repository in the cache.
func TestLocalIdentity_trailingSlashOfTheRoot(t *testing.T) {
	dir, cacheDir := localGitSuffixRepo(t), t.TempDir()
	mustRunCLI(t, dir+"/", cacheDir, "pm", "init")
	mustRunCLI(t, dir+"/", cacheDir, "pm", "issue", "create", "An issue from the root with a slash")
	mustRunCLI(t, dir, cacheDir, "pm", "issue", "create", "An issue from the root")
	for _, workdir := range []string{dir + "/", dir} {
		mustRunCLI(t, workdir, cacheDir, "status")
		if issues := listedIDs(t, workdir, cacheDir, "pm", "issue", "list"); len(issues) != 2 {
			t.Errorf("pm issue list from %q = %v, want the two issues", workdir, issues)
		}
	}
	if urls := cacheRepoURLs(t, cacheDir); len(urls) != 1 || strings.HasSuffix(urls[0], "/") {
		t.Errorf("the repositories of the cache = %v, want one local: identity with no trailing slash", urls)
	}
}
