// reachability_test.go - Tests for the fetch of each commit that a walked ref of a complete store reaches
package fetch

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/storage"
)

// fetchOnBranch fetches a followed repository on one branch, or on each branch with "*".
func fetchOnBranch(t *testing.T, cacheDir string, repo protocol.RepoID, src, branch string) {
	t.Helper()
	if _, err := fetchRepository(gitmsg.Workspace{Now: time.Now()}, cacheDir, repo, protocol.Address(src), true, branch, true, "", "", nil, nil); err != nil {
		t.Fatalf("fetchRepository(%s) error = %v", branch, err)
	}
}

// runGit runs a git command in dir and stops the test when it fails.
func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := git.ExecGit(dir, args); err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
}

// wantRow fails the test unless the commit has one row, live, under the branch.
func wantRow(t *testing.T, repo, hash, branch string) {
	t.Helper()
	if got := rowsOfHash(t, repo, hash); len(got) != 1 || got[0] != branch+" stale=false" {
		t.Errorf("rows of %s = %v, want [%s stale=false]", hash, got, branch)
	}
}

func TestFetchRepository_oldCommitThatArrivesLate(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	cases := []struct {
		name, follow, late string
		dropped            int
	}{
		{"new branch", "*", "late", 0},
		{"new content branch of a one-branch follow", "gitmsg/social", "gitmsg/pm", 0},
		{"force push", "gitmsg/social", "gitmsg/social", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			src := monthlySource(t)
			cacheDir := t.TempDir()
			fetchOnBranch(t, cacheDir, protocol.RepoID(src), src, c.follow)
			if c.dropped > 0 {
				runGit(t, src, "reset", "-q", "--hard", "HEAD~1")
			} else {
				runGit(t, src, "checkout", "-q", "-b", c.late, "HEAD~4")
			}
			late := datedCommit(t, src, "late", time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC))
			runGit(t, src, "checkout", "-q", "gitmsg/social")
			fetchOnBranch(t, cacheDir, protocol.RepoID(src), src, c.follow)
			wantRow(t, src, late, c.late)
			fetchOnBranch(t, cacheDir, protocol.RepoID(src), src, c.follow)
			wantRow(t, src, late, c.late)
			if live, stale := liveAndStale(t, src); live != 6-c.dropped || stale != c.dropped {
				t.Errorf("live = %d stale = %d, want %d and %d", live, stale, 6-c.dropped, c.dropped)
			}
		})
	}
}

func TestFetchRepository_followedLaterOnAllBranches(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	src := monthlySource(t)
	runGit(t, src, "checkout", "-q", "-b", "feature", "HEAD~4")
	first := datedCommit(t, src, "feature 1", time.Date(2026, 1, 20, 12, 0, 0, 0, time.UTC))
	second := datedCommit(t, src, "feature 2", time.Date(2026, 2, 20, 12, 0, 0, 0, time.UTC))
	runGit(t, src, "checkout", "-q", "gitmsg/social")
	cacheDir := t.TempDir()
	fetchOnBranch(t, cacheDir, protocol.RepoID(src), src, "gitmsg/social")
	if got := rowsOfHash(t, src, first); len(got) != 0 {
		t.Fatalf("the fetch of one branch stored %v", got)
	}
	fetchOnBranch(t, cacheDir, protocol.RepoID(src), src, "*")
	wantRow(t, src, first, "feature")
	wantRow(t, src, second, "feature")
	if live, stale := liveAndStale(t, src); live != 7 || stale != 0 {
		t.Errorf("live = %d stale = %d, want 7 and 0", live, stale)
	}
}

func TestFetchRepository_followedAfterAForkFetch(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	src := t.TempDir()
	if err := git.Init(src, "main"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	code := []string{
		datedCommit(t, src, "code 1", time.Date(2025, 3, 1, 12, 0, 0, 0, time.UTC)),
		datedCommit(t, src, "code 2", time.Date(2025, 4, 1, 12, 0, 0, 0, time.UTC)),
	}
	runGit(t, src, "checkout", "-q", "--orphan", "gitmsg/social")
	post := datedCommit(t, src, "post", time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC))
	ws := workspaceWithForks(t, []string{src})
	if stats := FetchForks(ws, t.TempDir(), nil, nil); len(stats.Errors) > 0 {
		t.Fatalf("FetchForks() errors = %+v", stats.Errors)
	}
	repo := ws.Forks[0]
	wantRow(t, string(repo), post, "gitmsg/social")
	fetchOnBranch(t, t.TempDir(), repo, src, "main")
	for _, hash := range code {
		wantRow(t, string(repo), hash, "main")
	}
}

func TestFetchRepository_lateCommitOfAContentBranch(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	for _, name := range []string{"aaa", "zzz"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := monthlySource(t)
			cacheDir := t.TempDir()
			fetchOnBranch(t, cacheDir, protocol.RepoID(src), src, "*")
			runGit(t, src, "checkout", "-q", "-b", "gitmsg/pm", "HEAD~4")
			issue := datedCommit(t, src, "issue", time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC))
			runGit(t, src, "checkout", "-q", "-b", name)
			code := datedCommit(t, src, "code", time.Date(2026, 2, 2, 12, 0, 0, 0, time.UTC))
			runGit(t, src, "checkout", "-q", "gitmsg/social")
			fetchOnBranch(t, cacheDir, protocol.RepoID(src), src, "*")
			wantRow(t, src, issue, "gitmsg/pm")
			wantRow(t, src, code, name)
		})
	}
}

// fetchCalls fetches a followed repository and returns the git commands that the fetch ran in its store; a caller is not parallel.
func fetchCalls(t *testing.T, cacheDir, src string) [][]string {
	t.Helper()
	storageDir := storage.GetStorageDir(cacheDir, protocol.RepoID(src))
	var calls [][]string
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		if workdir == storageDir {
			calls = append(calls, args)
		}
		return git.DefaultExec(ctx, workdir, args)
	})
	defer restore()
	fetchFollowed(t, cacheDir, src)
	return calls
}

// commitTree points the branch of src at a new commit with the message and a fixed time, and returns its short hash.
func commitTree(t *testing.T, src, message string, when time.Time) string {
	t.Helper()
	stamp := when.Format(time.RFC3339)
	cmd := exec.Command("git", "commit-tree", git.EmptyTreeHash, "-p", "HEAD")
	cmd.Dir = src
	cmd.Stdin = strings.NewReader(message)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@t.com", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@t.com",
		"GIT_AUTHOR_DATE="+stamp, "GIT_COMMITTER_DATE="+stamp)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("commit-tree: %v", err)
	}
	hash := strings.TrimSpace(string(out))
	runGit(t, src, "update-ref", "HEAD", hash)
	return hash[:12]
}

// TestFetchRepository_noNewCommitCostsOneQuery: a fetch with nothing new, also of a source with a merge commit, starts the git processes of the fetch before the rule and reads no commit by hash.
func TestFetchRepository_noNewCommitCostsOneQuery(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	src := monthlySource(t)
	runGit(t, src, "checkout", "-q", "-b", "side", "HEAD~2")
	datedCommit(t, src, "side", time.Date(2026, 3, 20, 12, 0, 0, 0, time.UTC))
	runGit(t, src, "checkout", "-q", "gitmsg/social")
	runGit(t, src, "-c", "user.name=T", "-c", "user.email=t@t.com", "merge", "-q", "--no-ff", "-m", "merge", "side")
	runGit(t, src, "branch", "-q", "-D", "side")
	cacheDir := t.TempDir()
	fetchFollowed(t, cacheDir, src)
	calls := fetchCalls(t, cacheDir, src)
	if len(calls) != 6 {
		t.Errorf("git processes = %d, want 6: %v", len(calls), calls)
	}
	for _, args := range calls {
		if slices.Contains(args, "--no-walk") || slices.Contains(args, "--source") {
			t.Errorf("a fetch with nothing new ran git %s", strings.Join(args, " "))
		}
	}
	if live, stale := liveAndStale(t, src); live != 6 || stale != 0 {
		t.Errorf("live = %d stale = %d, want 6 and 0", live, stale)
	}
}

func TestFetchAllBranches_shallowStoreSkipsTheMissingSet(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	src := monthlySource(t)
	cacheDir := t.TempDir()
	fetchFollowed(t, cacheDir, src)
	storageDir := storage.GetStorageDir(cacheDir, protocol.RepoID(src))
	runGit(t, storageDir, "fetch", "upstream", "+refs/heads/gitmsg/*:refs/heads/gitmsg/*", "--depth=2", "--no-tags")
	parent := strings.TrimSpace(fullRef(src, "HEAD~1"))[:12]
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`DELETE FROM core_commits WHERE repo_url = ? AND hash = ?`, src, parent)
		return err
	}); err != nil {
		t.Fatalf("delete the row: %v", err)
	}
	since := time.Date(2026, 5, 10, 11, 59, 0, 0, time.UTC)
	if _, err := fetchAllBranches(gitmsg.Workspace{Now: time.Now()}, storageDir, protocol.RepoID(src), "gitmsg/social", &since, false, nil); err != nil {
		t.Fatalf("fetchAllBranches() error = %v", err)
	}
	if got := rowsOfHash(t, src, parent); len(got) != 0 {
		t.Errorf("rows of %s after a read of a shallow store = %v, want none", parent, got)
	}
}

// TestFetchRepository_commitWithASeparatorByte: a commit whose message holds a separator byte of the reader gets a row with its message, and the next fetch with nothing new starts no other git process.
func TestFetchRepository_commitWithASeparatorByte(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	src := monthlySource(t)
	message := "post\x1ewith\x1fbytes\n"
	hash := commitTree(t, src, message, time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC))
	cacheDir := t.TempDir()
	fetchFollowed(t, cacheDir, src)
	wantRow(t, src, hash, "gitmsg/social")
	if calls := fetchCalls(t, cacheDir, src); len(calls) != 6 {
		t.Errorf("git processes of the next fetch = %d, want 6: %v", len(calls), calls)
	}
	stored, err := cache.QueryLocked(func(db *sql.DB) (string, error) {
		var m string
		return m, db.QueryRow(`SELECT message FROM core_commits WHERE repo_url = ? AND hash = ?`, src, hash).Scan(&m)
	})
	if err != nil || stored != message {
		t.Errorf("stored message = %q, %v, want %q", stored, err, message)
	}
}

// TestFetchRepository_unreadableCommitLogsOneWarnLine: a commit that the reader cannot read gets no row, and each fetch logs one warn line that names the repository and the commit.
func TestFetchRepository_unreadableCommitLogsOneWarnLine(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	var logs bytes.Buffer
	previous := slog.Default()
	log.Init(log.Config{Level: log.LevelWarn, Output: &logs})
	t.Cleanup(func() {
		log.Init(log.Config{Level: log.LevelInfo})
		slog.SetDefault(previous)
	})
	src := monthlySource(t)
	hash := commitTree(t, src, "post\x1e0123456789ab\x1fcut\n", time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC))
	cacheDir := t.TempDir()
	fetchFollowed(t, cacheDir, src)
	logs.Reset()
	fetchFollowed(t, cacheDir, src)
	if got := rowsOfHash(t, src, hash); len(got) != 0 {
		t.Fatalf("rows of the unreadable commit = %v, want none", got)
	}
	lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
	if len(lines) != 1 || !strings.Contains(lines[0], src) || !strings.Contains(lines[0], hash) || !strings.Contains(lines[0], "count=1") {
		t.Errorf("warn lines = %q, want one with the repository, the count 1 and %s", lines, hash)
	}
}

// TestMissingHashes_equalCountReadsNoHash: with as many live hashes as commits of the walk, the read of the missing set stops at the count, also when a hash has no row.
func TestMissingHashes_equalCountReadsNoHash(t *testing.T) {
	t.Parallel()
	repo := protocol.RepoID(testRepoURL(t))
	if err := cache.InsertCommits([]cache.Commit{{Hash: "aaaaaaaaaaaa", RepoURL: repo, Branch: "main", AuthorName: "T", AuthorEmail: "t@t.com", Message: "a", Timestamp: time.Now()}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if missing, err := missingHashes(repo, map[string]bool{"bbbbbbbbbbbb": true}); err != nil || len(missing) != 0 {
		t.Errorf("missingHashes() with an equal count = %v, %v, want none", missing, err)
	}
	if missing, err := missingHashes(repo, map[string]bool{"aaaaaaaaaaaa": true, "bbbbbbbbbbbb": true}); err != nil || !slices.Equal(missing, []string{"bbbbbbbbbbbb"}) {
		t.Errorf("missingHashes() with a lower count = %v, %v, want [bbbbbbbbbbbb]", missing, err)
	}
}

// TestFetchRepository_missingSetOfManyChunks: a branch of more commits than one read by hash takes, followed after a one-branch fetch, gets a row for each commit.
func TestFetchRepository_missingSetOfManyChunks(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test")
	}
	t.Parallel()
	const old = 2*noWalkLimit + 7
	src := t.TempDir()
	if err := git.Init(src, "gitmsg/social"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	var stream strings.Builder
	start := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)
	for i := range old + 1 {
		ref, message, when := "refs/heads/bulk", fmt.Sprintf("old %d\n", i), start.Add(time.Duration(i)*time.Hour)
		if i == old {
			ref, message, when = "refs/heads/gitmsg/social", "post\n", time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
		}
		fmt.Fprintf(&stream, "commit %s\ncommitter T <t@t.com> %d +0000\ndata %d\n%s\n", ref, when.Unix(), len(message), message)
	}
	cmd := exec.Command("git", "fast-import", "--quiet")
	cmd.Dir = src
	cmd.Stdin = strings.NewReader(stream.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fast-import: %v\n%s", err, out)
	}
	cacheDir := t.TempDir()
	fetchOnBranch(t, cacheDir, protocol.RepoID(src), src, "gitmsg/social")
	fetchOnBranch(t, cacheDir, protocol.RepoID(src), src, "*")
	if live, stale := liveAndStale(t, src); live != old+1 || stale != 0 {
		t.Errorf("live = %d stale = %d, want %d and 0", live, stale, old+1)
	}
}
