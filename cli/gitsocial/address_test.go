// address_test.go - Tests for the address and the identity that a command of one repository reads
package main

import (
	"crypto/sha256"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/settings"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
)

// TestRepoFlag_listsByIdentity: --repo with a .git address lists the issues, the pull requests and the releases of the repository, which the cache keys by the identity.
func TestRepoFlag_listsByIdentity(t *testing.T) {
	source := destructiveRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, source, cacheDir, "pm", "issue", "create", "An issue of the source")
	mustRunCLI(t, source, cacheDir, "review", "init")
	mustRunCLI(t, source, cacheDir, "review", "pr", "create", "A pull request of the source", "--base", "main", "--head", "feature-merge")
	mustRunCLI(t, source, cacheDir, "release", "create", "A release of the source", "--tag", "v1.0.0", "--version", "1.0.0")
	bare := filepath.Join(t.TempDir(), "source.git")
	runGit(t, filepath.Dir(bare), "init", "-q", "--bare", bare)
	runGit(t, source, "push", "-q", bare, "refs/heads/*:refs/heads/*", "refs/gitmsg/*:refs/gitmsg/*")
	reader := initCLITestRepo(t)
	// One cache for each list: a fetch with the processors of one extension marks the commits as fetched for the others.
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"pm", "issue", "list", "--repo", bare}, "An issue of the source"},
		{[]string{"review", "pr", "list", "--repo", bare}, "A pull request of the source"},
		{[]string{"release", "list", "--repo", bare}, "A release of the source"},
	} {
		if out := mustRunCLI(t, reader, t.TempDir(), tt.args...); !strings.Contains(out, tt.want) {
			t.Errorf("%v:\n%s\nwant %q", tt.args, out, tt.want)
		}
	}
}

// lfsServerAt serves the LFS batch API of one repository path, and a 404 for each other path, so a request names the address that the client was given.
func lfsServerAt(t *testing.T, repoPath string, payload []byte) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case repoPath + "/info/lfs/objects/batch":
			fmt.Fprintf(w, `{"objects":[{"actions":{"download":{"href":%q}}}]}`, srv.URL+"/download")
		case "/download":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestReleaseArtifactsExport_fetchesAtTheOriginAddress: an artifact whose LFS object is not local is downloaded from the address of the origin, not from its identity.
func TestReleaseArtifactsExport_fetchesAtTheOriginAddress(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	payload := []byte("app bytes")
	srv := lfsServerAt(t, "/o/r.git.git", payload)
	dir := initCLITestRepo(t)
	runGit(t, dir, "remote", "set-url", "origin", srv.URL+"/o/r.git.git")
	pointer := filepath.Join(t.TempDir(), "app.tar.gz")
	if err := os.WriteFile(pointer, git.FormatLFSPointer(fmt.Sprintf("%x", sha256.Sum256(payload)), int64(len(payload))), 0o600); err != nil {
		t.Fatal(err)
	}
	if res := release.AddArtifacts(gitmsg.ReadWorkspace(dir), "1.0.0", []string{pointer}); !res.Success {
		t.Fatalf("AddArtifacts: %s", res.Error.Message)
	}
	out := mustRunCLI(t, dir, t.TempDir(), "release", "artifacts", "export", "1.0.0", "app.tar.gz")
	got, err := os.ReadFile(filepath.Join(git.DownloadsDir(), "app.tar.gz"))
	if err != nil || string(got) != string(payload) {
		t.Errorf("exported artifact = %q, %v, want the object of the origin address\n%s", got, err, out)
	}
}

// TestFetch_emptyArgument: fetch and social fetch with an empty argument are a usage error with a clear message, and contact nothing.
func TestFetch_emptyArgument(t *testing.T) {
	dir := initCLITestRepo(t)
	for _, args := range [][]string{{"fetch", ""}, {"social", "fetch", " "}} {
		_, stderr, code := runInProcess(t, dir, t.TempDir(), args...)
		if code != ExitInvalidArgs || !strings.Contains(stderr, "no repository URL") {
			t.Errorf("%q: exit %d, stderr %q, want exit %d with no repository URL", args, code, stderr, ExitInvalidArgs)
		}
	}
}

// TestCLI_credentialsNotStoredLine: each writer of a stored address prints one line on stderr when it removed user information, with --json too, and no output holds the token.
func TestCLI_credentialsNotStoredLine(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "social", "list", "create", "follow")
	for _, json := range []string{"", "--json"} {
		url := "https://user:tok@example.invalid/x/r" + json + ".git"
		for _, args := range [][]string{
			{"fork", "add", url},
			{"review", "fork", "add", strings.Replace(url, "/x/", "/y/", 1)},
			{"social", "list", "add", "follow", url, "--branch", "main"},
			{"memo", "inherit", "add", url},
		} {
			if json != "" {
				args = append(args, json)
			}
			stdout, stderr, code := runInProcess(t, dir, cacheDir, args...)
			if code != 0 || strings.Count(stderr, "credentials in the URL are not stored: use a git credential helper") != 1 || strings.Contains(stdout+stderr, "tok") {
				t.Errorf("%v: exit %d, stdout %q, stderr %q, want 1 line", args, code, stdout, stderr)
			}
		}
	}
}

// noTokenCommands are the commands of TestCLI_noTokenOfTheOrigin that read a workspace and print its items, each run plain and with --json.
func noTokenCommands(postID string) [][]string {
	return [][]string{
		{"status"}, {"social", "timeline"}, {"pm", "issue", "list"}, {"pm", "milestone", "list"}, {"notifications"}, {"notifications", "level"},
		{"notifications", "level", "https://user:tok@example.invalid/x/r"}, {"fork", "list"}, {"social", "list", "show", "follow"}, {"social", "list", "ls"},
		{"memo", "inherit", "list"}, {"memo", "list"}, {"release", "list"}, {"release", "show", "v1.0.0"}, {"review", "pr", "list"},
		{"log"}, {"log", "--scope", "timeline"}, {"search", "post"}, {"show", postID}, {"history", postID},
	}
}

// runWithNoToken runs a command plain and with --json, and reports an exit that is not zero or an output that holds one of the tokens.
func runWithNoToken(t *testing.T, dir, cacheDir string, tokens []string, args ...string) {
	t.Helper()
	for _, json := range []bool{false, true} {
		run := args
		if json {
			run = append([]string{"--json"}, args...)
		}
		stdout, stderr, code := runInProcess(t, dir, cacheDir, run...)
		for _, token := range tokens {
			if code != 0 || strings.Contains(stdout+stderr, token) {
				t.Errorf("%v: exit %d, holds %q: stdout %q, stderr %q", run, code, token, stdout, stderr)
				break
			}
		}
	}
}

// seedItems writes one item of each extension in the workspace and returns the ID of the post.
func seedItems(t *testing.T, dir, cacheDir string) string {
	t.Helper()
	runGit(t, dir, "branch", "feature-merge")
	postID := createdID(t, dir, cacheDir, "social", "post", "a post")
	for _, args := range [][]string{
		{"pm", "issue", "create", "an issue"}, {"pm", "milestone", "create", "a milestone"},
		{"review", "init"}, {"review", "pr", "create", "a pull request", "--base", "main", "--head", "feature-merge"},
		{"release", "init"}, {"release", "create", "a release", "--tag", "v1.0.0", "--version", "1.0.0"},
		{"memo", "project", "init"}, {"memo", "create", "a memo", "--scope", "project", "--body", "text"},
		{"social", "list", "create", "follow"},
	} {
		mustRunCLI(t, dir, cacheDir, args...)
	}
	return postID
}

// TestCLI_noTokenOfTheOrigin: in a workspace whose origin has a token, with debug lines on, no output of a command, cache row, written message, state ref or personal setting holds the token; over old data that the code before the user information rule wrote, no output, cache row, live state ref or present setting holds one of its tokens. Git may use no network protocol.
func TestCLI_noTokenOfTheOrigin(t *testing.T) {
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	t.Run("new data", func(t *testing.T) {
		t.Setenv("GITSOCIAL_PERSONAL_REPO", t.TempDir()+"/personal")
		const token = "tok@"
		dir := initCLITestRepo(t)
		cacheDir := t.TempDir()
		runGit(t, dir, "remote", "set-url", "origin", "https://user:tok@example.invalid/o/r.git")
		mustRunCLI(t, dir, cacheDir, "settings", "set", "log.level", "debug")
		if _, stderr, _ := runInProcess(t, dir, cacheDir, "status"); !strings.Contains(stderr, "git command") {
			t.Fatalf("status prints no debug line of git: %q", stderr)
		}
		postID := seedItems(t, dir, cacheDir)
		mustRunCLI(t, dir, cacheDir, "notifications", "level", "all")
		for _, args := range append(noTokenCommands(postID), []string{"social", "post", "another post"}, []string{"social", "comment", postID, "a comment"}, []string{"pm", "issue", "create", "another issue"}) {
			runWithNoToken(t, dir, cacheDir, []string{token}, args...)
		}
		for _, args := range [][]string{
			{"pm", "issue", "create", "a child", "--parent", "https://user:tok@example.invalid/o/r#commit:000000000000"},
			{"social", "comment", "https://user:tok@example.invalid/z/r#commit:000000000000", "a comment"},
			{"social", "repost", "https://user:tok@example.invalid/z/r#commit:000000000000"},
			{"social", "quote", "https://user:tok@example.invalid/z/r#commit:000000000000", "a quote"},
			{"show", "https://user:tok@example.invalid/z/r#commit:000000000000"},
			{"fork", "remove", "https://user:tok@example.invalid/none/r"},
		} {
			for _, json := range []bool{false, true} {
				run := args
				if json {
					run = append([]string{"--json"}, args...)
				}
				if stdout, stderr, _ := runInProcess(t, dir, cacheDir, run...); strings.Contains(stdout+stderr, token) {
					t.Errorf("%v: stdout %q, stderr %q", run, stdout, stderr)
				}
			}
		}
		// A fetch of a typed URL with a token reaches a local repository by insteadOf, so no host is contacted.
		upstream := filepath.Join(t.TempDir(), "up")
		runGit(t, filepath.Dir(upstream), "init", "-q", "--bare", upstream+".git")
		runGit(t, dir, "push", "-q", upstream+".git", "main")
		t.Setenv("GIT_CONFIG_COUNT", "1")
		t.Setenv("GIT_CONFIG_KEY_0", "url."+filepath.Dir(upstream)+"/.insteadOf")
		t.Setenv("GIT_CONFIG_VALUE_0", "https://user:tok@example.invalid/")
		for _, args := range [][]string{{"fetch", "https://user:tok@example.invalid/up.git"}, {"social", "fetch", "https://user:tok@example.invalid/up.git"}} {
			runWithNoToken(t, dir, cacheDir, []string{token}, args...)
		}
		const url = "https://user:tok@example.invalid/new/r.git"
		for _, json := range []string{"", "--json"} {
			for _, step := range [][2][]string{
				{{"fork", "add", url}, {"fork", "remove", url}},
				{{"social", "list", "add", "follow", url, "--branch", "main"}, {"social", "list", "remove", "follow", url}},
				{{"memo", "inherit", "add", url}, {"memo", "inherit", "remove", url}},
			} {
				mustRunCLI(t, dir, cacheDir, step[0]...)
				run := step[1]
				if json != "" {
					run = append([]string{json}, run...)
				}
				if stdout, stderr, code := runInProcess(t, dir, cacheDir, run...); code != 0 || strings.Contains(stdout+stderr, token) {
					t.Errorf("%v: exit %d, stdout %q, stderr %q", run, code, stdout, stderr)
				}
			}
		}
		for _, args := range [][]string{{"log", "--all", "--format=%B"}, {"for-each-ref", "--format=%(refname) %(contents)"}} {
			if out, err := git.ExecGit(dir, args); err != nil || strings.Contains(out.Stdout, token) {
				t.Errorf("git %v holds the token: %v\n%s", args, err, out.Stdout)
			}
		}
		for _, name := range []string{"cache.db", "cache.db-wal"} {
			data, _ := os.ReadFile(filepath.Join(cacheDir, name)) // an absent WAL is no row
			if strings.Contains(string(data), token) {
				t.Errorf("%s holds the token", name)
			}
		}
		if out, err := git.ExecGit(os.Getenv("GITSOCIAL_PERSONAL_REPO"), []string{"log", "--all", "--format=%B"}); err != nil || strings.Contains(out.Stdout, token) {
			t.Errorf("the personal repo holds the token: %v\n%s", err, out.Stdout)
		}
	})
	// Accepted by decision, so not searched: the history of refs/gitmsg/core/config in the personal repo keeps the old keys (a pushed ref is not rewritten, and the move prints a line about it); the history of an old fork, list member or inherit ref keeps its address (a removal adds a tombstone, and an add writes the element again); the storage clone of an old list member keeps its remote URL (git gets the stored address); the git config of the workspace keeps the origin with its token (git uses it by the remote name).
	t.Run("old data", func(t *testing.T) {
		t.Setenv("GITSOCIAL_PERSONAL_REPO", t.TempDir()+"/personal")
		tokens := []string{":tok0", ":tok1", ":tok2", ":tok3", ":tok4"}
		const identity, oldIdentity = "https://example.invalid/o/r", "https://user:tok0@example.invalid/o/r"
		dir := initCLITestRepo(t)
		cacheDir := t.TempDir()
		runGit(t, dir, "remote", "set-url", "origin", identity+".git")
		postID := seedItems(t, dir, cacheDir)
		mustRunCLI(t, dir, cacheDir, "social", "timeline")
		makeOldCache(t, identity, oldIdentity)
		runGit(t, dir, "remote", "set-url", "origin", "https://user:tok0@example.invalid/o/r.git")
		fork := "https://user:tok1@example.invalid/old/fork.git"
		if hash, err := git.CreateCommitTree(dir, fork+"\n", ""); err != nil || git.WriteRef(dir, "refs/gitmsg/core/forks/"+fmt.Sprintf("%x", sha256.Sum256([]byte("https://user:tok1@example.invalid/old/fork")))[:12], hash) != nil {
			t.Fatalf("write the old fork ref: %v", err)
		}
		if err := gitmsg.AddListMember(dir, "social", "follow", "https://user:tok2@example.invalid/old/member.git#branch:main"); err != nil {
			t.Fatalf("write the old list member: %v", err)
		}
		const inherit = "https://user:tok3@example.invalid/old/memo"
		if _, err := gitmsg.AddStateRef(dir, "refs/gitmsg/memo/inherits/"+fmt.Sprintf("%x", sha256.Sum256([]byte(inherit)))[:12], inherit+"\n"); err != nil {
			t.Fatalf("write the old inherit ref: %v", err)
		}
		path, err := settings.EnsurePersonalRepo()
		if err != nil {
			t.Fatal(err)
		}
		if err := gitmsg.WriteExtConfig(path, settings.PersonalConfigExt, map[string]interface{}{
			"notifications.levels":  map[string]interface{}{oldIdentity: "off", "https://user:tok4@example.invalid/x/r": "off"},
			"fetch.workspace_modes": map[string]interface{}{oldIdentity: "default", "https://user:tok4@example.invalid/x/r": "*"},
		}); err != nil {
			t.Fatal(err)
		}
		for _, args := range noTokenCommands(postID) {
			runWithNoToken(t, dir, cacheDir, tokens, args...)
		}
		for _, held := range [][]string{textsHolding(t, ":tok")} {
			if len(held) > 0 {
				t.Errorf("cache columns hold a token: %v", held)
			}
		}
		gitmsg.InvalidateExtConfig(path, settings.PersonalConfigExt)
		if config, err := gitmsg.ReadExtConfig(path, settings.PersonalConfigExt); err != nil || strings.Contains(fmt.Sprint(config), ":tok") {
			t.Errorf("the present personal config holds a token: %v, %v", config, err)
		}
		for _, args := range [][]string{{"fork", "remove", "https://example.invalid/old/fork"}, {"social", "list", "remove", "follow", "https://example.invalid/old/member"}, {"memo", "inherit", "remove", "https://example.invalid/old/memo"}} {
			if stdout, stderr, code := runInProcess(t, dir, cacheDir, args...); code != 0 || strings.Contains(stdout+stderr, ":tok") {
				t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, stdout, stderr)
			}
		}
		for _, args := range [][]string{{"log", "--branches", "--format=%B"}, {"for-each-ref", "--format=%(refname) %(contents)", "refs/gitmsg/"}} {
			if out, err := git.ExecGit(dir, args); err != nil || strings.Contains(out.Stdout, ":tok") {
				t.Errorf("git %v holds a token: %v\n%s", args, err, out.Stdout)
			}
		}
	})
}

// TestCLI_noTokenOfThePersonalRemote: personal init and personal status, plain and with --json, name the remote of the personal repo with no token.
func TestCLI_noTokenOfThePersonalRemote(t *testing.T) {
	t.Setenv("GITSOCIAL_PERSONAL_REPO", t.TempDir()+"/personal")
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()
	const remote = "https://user:tok@example.invalid/me/personal.git"
	for _, args := range [][]string{
		{"personal", "init", "--remote", remote}, {"--json", "personal", "init", "--remote", remote},
		{"personal", "status"}, {"--json", "personal", "status"},
	} {
		stdout, stderr, code := runInProcess(t, dir, cacheDir, args...)
		if code != 0 || strings.Contains(stdout+stderr, "tok@") || !strings.Contains(stdout, "example.invalid/me/personal.git") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q, want the remote with no token", args, code, stdout, stderr)
		}
	}
}

// TestWorkspaceSync_identityRuleChange: over a cache whose workspace rows the code before the user information rule keyed by an identity with the token, the first command that syncs builds the rows under the new identity, the timeline and the issue list show each item one time, and the read state of a notification holds.
func TestWorkspaceSync_identityRuleChange(t *testing.T) {
	t.Setenv("GITSOCIAL_PERSONAL_REPO", t.TempDir()+"/personal")
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	const oldIdentity, identity = "https://user:tok@example.invalid/o/r", "https://example.invalid/o/r"
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	runGit(t, dir, "remote", "set-url", "origin", identity+".git")
	mustRunCLI(t, dir, cacheDir, "social", "post", "my post")
	mustRunCLI(t, dir, cacheDir, "pm", "issue", "create", "my issue")
	runGit(t, dir, "branch", "feature-merge")
	for _, args := range [][]string{
		{"pm", "milestone", "create", "my milestone"}, {"review", "init"}, {"review", "pr", "create", "my pull request", "--base", "main", "--head", "feature-merge"},
		{"release", "init"}, {"release", "create", "my release", "--tag", "v1.0.0", "--version", "1.0.0"},
		{"memo", "project", "init"}, {"memo", "create", "my memo", "--scope", "project", "--body", "text"},
	} {
		mustRunCLI(t, dir, cacheDir, args...)
	}
	mention := exec.Command("git", "-C", dir, "commit-tree", "gitmsg/social^{tree}", "-p", "gitmsg/social", "-m", "a post of another author for @cli-test@test.com")
	mention.Env = append(os.Environ(), "GIT_AUTHOR_EMAIL=other@test.com", "GIT_AUTHOR_NAME=Other")
	out, err := mention.Output()
	if err != nil {
		t.Fatalf("commit the mention: %v", err)
	}
	runGit(t, dir, "update-ref", "refs/heads/gitmsg/social", strings.TrimSpace(string(out)))
	mustRunCLI(t, dir, cacheDir, "social", "timeline")
	if out := mustRunCLI(t, dir, cacheDir, "--json", "notifications", "count"); !strings.Contains(out, `"unread": 1`) {
		t.Fatalf("notifications count before = %s, want one", out)
	}
	mustRunCLI(t, dir, cacheDir, "notifications", "read-all")
	mustRunCLI(t, dir, cacheDir, "social", "list", "create", "reading")
	mustRunCLI(t, dir, cacheDir, "social", "timeline")
	if err := cache.AddRepositoryToList(gitmsg.ReadWorkspace(dir).CommonDir, "reading", identity, "main"); err != nil {
		t.Fatal(err)
	}
	makeOldCache(t, identity, oldIdentity)
	runGit(t, dir, "remote", "set-url", "origin", oldIdentity+".git")
	timeline := mustRunCLI(t, dir, cacheDir, "--json", "social", "timeline")
	if strings.Count(timeline, `"Content": "my post"`) != 1 || strings.Contains(timeline, "tok@") {
		t.Errorf("timeline after the rule change = %s, want the post one time and no token", timeline)
	}
	if held := textsHolding(t, oldIdentity); len(held) > 0 {
		t.Errorf("after the first command, cache columns hold the old identity: %v", held)
	}
	for _, tt := range []struct {
		args []string
		item string
	}{
		{[]string{"pm", "issue", "list"}, "my issue"}, {[]string{"pm", "milestone", "list"}, "my milestone"},
		{[]string{"review", "pr", "list"}, "my pull request"}, {[]string{"release", "list"}, "my release"}, {[]string{"memo", "list"}, "my memo"},
	} {
		if out := mustRunCLI(t, dir, cacheDir, append([]string{"--json"}, tt.args...)...); strings.Count(out, tt.item) != 1 || strings.Contains(out, "tok@") {
			t.Errorf("%v after the rule change = %s, want %q one time and no token", tt.args, out, tt.item)
		}
	}
	if out := mustRunCLI(t, dir, cacheDir, "--json", "notifications", "count"); !strings.Contains(out, `"unread": 0`) {
		t.Errorf("notifications count after the rule change = %s, want the read state to hold", out)
	}
	rows, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var n int
		return n, db.QueryRow(`SELECT COUNT(*) FROM core_commits WHERE repo_url = ?`, identity).Scan(&n)
	})
	if err != nil || rows == 0 {
		t.Errorf("rows under the new identity = %d, %v, want the rows built again", rows, err)
	}
}

// textsHolding returns each table and text column of the cache with a value that holds the text.
func textsHolding(t *testing.T, text string) []string {
	t.Helper()
	held, err := cache.QueryLocked(func(db *sql.DB) ([]string, error) {
		columns, err := db.Query(`SELECT m.name, c.name FROM sqlite_master m, pragma_table_info(m.name) c WHERE m.type = 'table' AND upper(c.type) = 'TEXT'`)
		if err != nil {
			return nil, err
		}
		var pairs [][2]string
		for columns.Next() {
			var table, column string
			if err := columns.Scan(&table, &column); err != nil {
				columns.Close()
				return nil, err
			}
			pairs = append(pairs, [2]string{table, column})
		}
		columns.Close()
		var out []string
		for _, pair := range pairs {
			var n int
			if err := db.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %q WHERE instr(%q, ?) > 0`, pair[0], pair[1]), text).Scan(&n); err != nil {
				return nil, err
			}
			if n > 0 {
				out = append(out, fmt.Sprintf("%s.%s: %d", pair[0], pair[1], n))
			}
		}
		return out, nil
	})
	if err != nil {
		t.Fatalf("read the cache: %v", err)
	}
	return held
}

// makeOldCache gives each text column of the cache the old text in place of the new one, as the code before the user information rule wrote it.
func makeOldCache(t *testing.T, newText, oldText string) {
	t.Helper()
	if err := cache.ExecLocked(func(db *sql.DB) error {
		tables, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table'`)
		if err != nil {
			return err
		}
		var names []string
		for tables.Next() {
			var name string
			if err := tables.Scan(&name); err != nil {
				return err
			}
			names = append(names, name)
		}
		tables.Close()
		for _, table := range names {
			columns, err := db.Query(`SELECT name, type FROM pragma_table_info(?)`, table)
			if err != nil {
				return err
			}
			var texts []string
			for columns.Next() {
				var name, kind string
				if err := columns.Scan(&name, &kind); err != nil {
					return err
				}
				if strings.EqualFold(kind, "TEXT") {
					texts = append(texts, name)
				}
			}
			columns.Close()
			for _, column := range texts {
				if _, err := db.Exec(fmt.Sprintf(`UPDATE %q SET %q = replace(%q, ?, ?) WHERE instr(%q, ?) > 0`, table, column, column, column), newText, oldText, newText); err != nil {
					return fmt.Errorf("%s.%s: %w", table, column, err)
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("make the cache of older code: %v", err)
	}
}
