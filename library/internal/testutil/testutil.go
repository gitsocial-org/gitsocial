// testutil.go - Shared test fixtures: temp cache lifecycle and clonable git repos.
//
// Placement: this package sits at library/internal rather than under
// library/core because Go's internal rule would otherwise hide it from
// library/extensions. It imports core packages only, so it never pulls an
// extension into a core test binary and adds no layer inversion. The two
// packages it cannot serve are core/cache and core/git themselves, whose
// in-package tests would form an import cycle; those keep local helpers.
package testutil

import (
	"cmp"
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
)

// OpenTempCache points the process cache at a fresh temp directory for one
// test. At cleanup it closes that cache and reopens restoreDir, which is the
// suite-wide cache a package TestMain opened; pass "" to leave it closed.
func OpenTempCache(t *testing.T, restoreDir string) {
	t.Helper()
	cache.Reset()
	if err := cache.Open(t.TempDir()); err != nil {
		t.Fatalf("cache.Open() error = %v", err)
	}
	t.Cleanup(func() {
		cache.Reset()
		if restoreDir != "" {
			_ = cache.Open(restoreDir)
		}
	})
}

// SkipWithoutFilesRefBackend skips the test unless the repository stores refs in files, the backend a ref lock blocks.
func SkipWithoutFilesRefBackend(t *testing.T, dir string) {
	t.Helper()
	if out, err := git.ExecGit(dir, []string{"rev-parse", "--show-ref-format"}); err == nil {
		if format := strings.TrimSpace(out.Stdout); format != "files" {
			t.Skipf("ref format is %q, and a ref lock blocks writes on the files backend", format)
		}
		return
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "reftable")); err == nil {
		t.Skip("ref format is reftable, and a ref lock blocks writes on the files backend")
	}
}

// NewRepoTemplate creates a git repo in a fresh temp directory with a test
// identity and one empty commit on `main`. Package TestMains build one and hand
// it to CopyRepo per test; the caller removes the directory when the suite ends.
func NewRepoTemplate() (string, error) {
	dir, err := os.MkdirTemp("", "gitsocial-test-repo-*")
	if err != nil {
		return "", err
	}
	if err := git.Init(dir, "main"); err != nil {
		return "", err
	}
	if _, err := git.ExecGit(dir, []string{"config", "user.email", "test@test.com"}); err != nil {
		return "", err
	}
	if _, err := git.ExecGit(dir, []string{"config", "user.name", "Test User"}); err != nil {
		return "", err
	}
	if _, err := git.CreateCommit(dir, git.CommitOptions{Message: "Initial commit", AllowEmpty: true}); err != nil {
		return "", err
	}
	return dir, nil
}

// CopyRepo copies a template repo into a fresh t.TempDir() and returns it.
// Copying is much cheaper than re-running git init for every test.
func CopyRepo(t *testing.T, template string) string {
	t.Helper()
	dst := t.TempDir()
	if err := copyTree(template, dst); err != nil {
		t.Fatalf("CopyRepo(%s): %v", template, err)
	}
	return dst
}

// copyTree recursively copies the contents of src into dst.
func copyTree(src, dst string) error {
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		srcPath := filepath.Join(src, entry.Name())
		dstPath := filepath.Join(dst, entry.Name())
		if entry.IsDir() {
			if err := os.MkdirAll(dstPath, 0o755); err != nil {
				return err
			}
			if err := copyTree(srcPath, dstPath); err != nil {
				return err
			}
			continue
		}
		if err := copyFile(srcPath, dstPath); err != nil {
			return err
		}
	}
	return nil
}

// copyFile copies one regular file, preserving its mode.
func copyFile(srcPath, dstPath string) error {
	info, err := os.Stat(srcPath)
	if err != nil {
		return err
	}
	srcFile, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer srcFile.Close()
	dstFile, err := os.OpenFile(dstPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, info.Mode())
	if err != nil {
		return err
	}
	defer dstFile.Close()
	_, err = io.Copy(dstFile, srcFile)
	return err
}

// ServeBare serves a bare repository on 127.0.0.1 and returns its URL: as static files over the dumb http transport, which needs update-server-info after each push, or through git http-backend over smart http.
func ServeBare(t *testing.T, bareDir string, smart bool) string {
	t.Helper()
	if _, err := git.ExecGit(bareDir, []string{"update-server-info"}); err != nil {
		t.Fatalf("update-server-info: %v", err)
	}
	handler := http.FileServer(http.Dir(filepath.Dir(bareDir)))
	if smart {
		out, err := exec.Command("git", "--exec-path").Output()
		backend := filepath.Join(strings.TrimSpace(string(out)), "git-http-backend")
		if _, statErr := os.Stat(backend); err != nil || statErr != nil {
			t.Skip("git has no http-backend")
		}
		handler = &cgi.Handler{Path: backend, InheritEnv: []string{"PATH"}, Env: []string{
			"GIT_PROJECT_ROOT=" + filepath.Dir(bareDir), "GIT_HTTP_EXPORT_ALL=1", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		}}
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server.URL + "/" + filepath.Base(bareDir)
}

// TipAuthorTime returns the author time, in seconds, of the tip of a branch of a repository.
func TipAuthorTime(t *testing.T, dir, branch string) int64 {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "log", "-1", "--format=%at", branch).Output()
	if err != nil {
		t.Fatalf("read the tip of %s: %v", branch, err)
	}
	at, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	if err != nil {
		t.Fatalf("parse the author time %q: %v", out, err)
	}
	return at
}

// CheckVersionTimes fails a test when an author time of the versions of an item, in the order of the writes, is not in a later second than the one before it, or is after the clock.
func CheckVersionTimes(t *testing.T, label string, times []int64) {
	t.Helper()
	now := time.Now().Unix()
	for i, at := range times {
		if i > 0 && at <= times[i-1] {
			t.Errorf("%s: version %d has the author time %d, want a later second than %d", label, i+1, at, times[i-1])
		}
		if at > now {
			t.Errorf("%s: version %d has the author time %d, after the clock %d", label, i+1, at, now)
		}
	}
}

// DamageExtConfig puts a commit whose message is no JSON object on the config ref of an extension and returns the tip before it, "" when there was none.
func DamageExtConfig(t *testing.T, dir, ext string) string {
	t.Helper()
	ref := "refs/gitmsg/" + ext + "/config"
	parent, _ := git.ReadRef(dir, ref)
	hash, err := git.CreateCommitTree(dir, "no JSON object", parent)
	if err != nil {
		t.Fatalf("create the damaged config commit: %v", err)
	}
	if err := git.WriteRef(dir, ref, hash); err != nil {
		t.Fatalf("write the damaged config ref: %v", err)
	}
	return parent
}

// Must returns the value of a call that a test expects to succeed, and panics on its error.
func Must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

// commitOfRef returns the repository and the hash of a full commit reference.
func commitOfRef(ref string) (string, string) {
	repo, rest, _ := strings.Cut(ref, "#commit:")
	hash, _, _ := strings.Cut(rest, "@")
	return repo, hash
}

// MentionEmails returns the emails that core_mentions holds for the commit of a full reference, sorted.
func MentionEmails(t *testing.T, ref string) []string {
	t.Helper()
	repo, hash := commitOfRef(ref)
	emails, err := cache.QueryLocked(func(db *sql.DB) ([]string, error) {
		rows, err := db.Query(`SELECT email FROM core_mentions WHERE repo_url = ? AND hash = ? ORDER BY email`, repo, hash)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var email string
			if err := rows.Scan(&email); err != nil {
				return nil, err
			}
			out = append(out, email)
		}
		return out, rows.Err()
	})
	if err != nil {
		t.Fatalf("read core_mentions: %v", err)
	}
	return emails
}

// MarkStale marks each cache row of the commit of a full reference stale, as a rebase that removed the commit from its branch does.
func MarkStale(t *testing.T, ref string) {
	t.Helper()
	repo, hash := commitOfRef(ref)
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE core_commits SET stale_since = '2025-10-22T00:00:00Z' WHERE repo_url = ? AND hash = ?`, repo, hash)
		return err
	}); err != nil {
		t.Fatalf("mark %s stale: %v", ref, err)
	}
}

// PlanAfterAnalyze runs ANALYZE on the cache and returns the lines of the EXPLAIN QUERY PLAN of a query, one per line.
func PlanAfterAnalyze(t *testing.T, query string, args []interface{}) string {
	t.Helper()
	if err := cache.RunAnalyze(); err != nil {
		t.Fatalf("ANALYZE: %v", err)
	}
	plan, err := cache.QueryLocked(func(db *sql.DB) ([]string, error) {
		rows, err := db.Query("EXPLAIN QUERY PLAN "+query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var lines []string
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				return nil, err
			}
			lines = append(lines, detail)
		}
		return lines, rows.Err()
	})
	if err != nil {
		t.Fatalf("EXPLAIN QUERY PLAN: %v", err)
	}
	return strings.Join(plan, "\n")
}

// StoredMessage returns the message of the live cache row of the commit of a full reference.
func StoredMessage(t *testing.T, ref string) string {
	t.Helper()
	repo, hash := commitOfRef(ref)
	message, err := cache.QueryLocked(func(db *sql.DB) (string, error) {
		var message string
		err := db.QueryRow(`SELECT message FROM core_commits WHERE repo_url = ? AND hash = ? ORDER BY `+cache.LiveFirstOrder("core_commits")+` LIMIT 1`, repo, hash).Scan(&message)
		return message, err
	})
	if err != nil {
		t.Fatalf("read the message of %s: %v", ref, err)
	}
	return message
}

// Pages loads a list one time with no limit and again in pages of two as the TUI loads them, with the cursor of the last row of each page, and gives the IDs of the two loads; load gives the ID and the page cursor of each row.
func Pages(load func(cursor string, limit int) ([]string, []string)) (string, string) {
	all, _ := load("", 0)
	var paged []string
	cursor := ""
	for range len(all) + 1 {
		ids, cursors := load(cursor, 3)
		more := len(ids) > 2
		ids, cursors = ids[:min(len(ids), 2)], cursors[:min(len(cursors), 2)]
		paged = append(paged, ids...)
		if !more {
			break
		}
		cursor = cursors[len(cursors)-1]
	}
	return strings.Join(all, " "), strings.Join(paged, " ")
}

// HistoryWithNoFirstVersion stores in the cache an issue of an owner, a proposal of a fork and two later edits of the owner, and deletes the row of the first version, so the oldest row of the history is the proposal; it returns the four rows, the first version first.
func HistoryWithNoFirstVersion(t *testing.T) []cache.Commit {
	t.Helper()
	const owner, fork, edits = "https://example.invalid/owner/repo", "https://example.invalid/fork/repo", "#commit:aaaaaaaaaaaa@gitmsg/pm"
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	rows := []cache.Commit{
		{Hash: "aaaaaaaaaaaa", RepoURL: owner, Message: "V1\n\n" + `GitMsg: ext="pm"; type="issue"; state="open"; v="0.1.0"`},
		{Hash: "bbbbbbbbbbbb", RepoURL: fork, Message: "P1\n\n" + `GitMsg: ext="pm"; type="issue"; state="open"; edits="` + owner + edits + `"; v="0.1.0"`},
		{Hash: "cccccccccccc", RepoURL: owner, Message: "V2\n\n" + `GitMsg: ext="pm"; type="issue"; state="open"; edits="` + edits + `"; v="0.1.0"`},
		{Hash: "dddddddddddd", RepoURL: owner, Message: "V3\n\n" + `GitMsg: ext="pm"; type="issue"; state="open"; edits="` + edits + `"; v="0.1.0"`},
	}
	for i := range rows {
		rows[i].Branch, rows[i].Timestamp = "gitmsg/pm", at.Add(time.Duration(i)*time.Minute)
	}
	if err := cache.InsertCommits(rows); err != nil {
		t.Fatalf("insert the history: %v", err)
	}
	if _, err := cache.ReconcileVersions(); err != nil {
		t.Fatalf("reconcile the history: %v", err)
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`DELETE FROM core_commits WHERE repo_url = ? AND hash = ?`, owner, rows[0].Hash)
		return err
	}); err != nil {
		t.Fatalf("delete the first version: %v", err)
	}
	return rows
}

// TipMessage returns the message of the tip of a branch of a repository, as git stores it.
func TipMessage(t *testing.T, dir, branch string) string {
	t.Helper()
	hash, err := git.ReadRef(dir, branch)
	if err != nil {
		t.Fatalf("read %s: %v", branch, err)
	}
	c, err := git.GetCommit(dir, hash)
	if err != nil || c == nil {
		t.Fatalf("read %s: %v", hash, err)
	}
	return c.Message
}

// CheckFirstVersion checks that the tip of a branch is the message that a builder gave, with the line end that git commit-tree adds, and returns the stored message.
func CheckFirstVersion(t *testing.T, dir, branch, built string, buildErr error) string {
	t.Helper()
	hash, err := git.ReadRef(dir, branch)
	if err != nil {
		t.Fatalf("read %s: %v", branch, err)
	}
	c, err := git.GetCommit(dir, hash)
	if err != nil || c == nil {
		t.Fatalf("read %s: %v", hash, err)
	}
	if buildErr != nil || c.Message != built+"\n" {
		t.Errorf("written %q, want the message of the builder %q (%v)", c.Message, built, buildErr)
	}
	return c.Message
}

// CheckFields checks that the header fields but type and v are those of want.
func CheckFields(t *testing.T, got, want map[string]string) {
	t.Helper()
	for name, value := range got {
		if name != "type" && name != "v" && want[name] != value {
			t.Errorf("field %s = %q, want %q", name, value, want[name])
		}
	}
	for name, value := range want {
		if got[name] != value {
			t.Errorf("field %s = %q, want %q", name, got[name], value)
		}
	}
}

// ShownAuthorCommits returns three items of a type in the repository and the branch of base, by one git author whose shown author differs from it: an origin email with a bad origin time, an origin name with an offset time, and an adopted copy of an original by Ann.
func ShownAuthorCommits(base cache.Commit, ext, itemType string) []cache.Commit {
	branch := base.Branch
	header := `GitMsg: ext="` + ext + `"; type="` + itemType + `"; `
	messages := []string{
		"Imported by email\n\n" + header + `origin-author-email="bob@example.test"; origin-platform="github"; origin-time="not-a-date"; state="open"; v="0.1.0"`,
		"Imported by name\n\n" + header + `origin-author-name="Carol"; origin-platform="github"; origin-time="2025-03-01T12:00:00+02:00"; state="open"; v="0.1.0"`,
		CopyMessage(ext, itemType, branch),
	}
	commits := make([]cache.Commit, len(messages))
	for i, message := range messages {
		commits[i] = cache.Commit{Hash: "c0de0000000" + strconv.Itoa(i+1), RepoURL: base.RepoURL, Branch: branch, AuthorName: "Maintainer", AuthorEmail: "maint@example.test",
			Message: message, Timestamp: time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)}
	}
	return commits
}

// ArrivalOrders are the orders of arrival of an equality test: each commit in its own fetch, in the given order and reversed, and one fetch batch for each branch.
var ArrivalOrders = []string{"given", "reverse", "batch"}

// ArrivalBatches gives the indexes of the commits of a case for each fetch of an order of ArrivalOrders; a batch has the commits of one branch, the newest first as git log gives them.
func ArrivalBatches(order string, times []int64, branches []string) [][]int {
	indexes := make([]int, len(times))
	for i := range indexes {
		indexes[i] = i
	}
	if order != "given" {
		slices.Reverse(indexes)
	}
	if order != "batch" {
		batches := make([][]int, len(indexes))
		for i, index := range indexes {
			batches[i] = []int{index}
		}
		return batches
	}
	slices.SortStableFunc(indexes, func(a, b int) int { return cmp.Compare(times[b], times[a]) })
	var batches [][]int
	of := map[string]int{}
	for _, index := range indexes {
		if _, ok := of[branches[index]]; !ok {
			of[branches[index]] = len(batches)
			batches = append(batches, nil)
		}
		batches[of[branches[index]]] = append(batches[of[branches[index]]], index)
	}
	return batches
}

// BoundCommit inserts the row of a commit with a signer key of its own and a positive binding of that key to its git author email, as a fetch and a pass of the forge leave them.
func BoundCommit(t *testing.T, c cache.Commit) {
	t.Helper()
	SignedCommit(t, c, c.AuthorEmail)
}

// SignedCommit inserts the row of a commit with a signer key of its own and, for an email that is not empty, a positive binding of that key to the email.
func SignedCommit(t *testing.T, c cache.Commit, bound string) {
	t.Helper()
	key := "AB12" + strings.ToUpper(c.Hash)
	c.SignerKey = &key
	if err := cache.InsertCommits([]cache.Commit{c}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	if bound == "" {
		return
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO core_verified_bindings (key_fingerprint, email, source, forge_host, verified, resolved_at) VALUES (?, ?, 'forge_gpg', 'example.test', 1, ?)`,
			key, bound, time.Now().UTC().Format(time.RFC3339))
		return err
	}); err != nil {
		t.Fatalf("insert binding: %v", err)
	}
}

// EditedByAnother inserts, each with a binding, an item of Ann that Bob edited and an item of Ann with no edit in the repository and the branch of base, and returns their references.
func EditedByAnother(t *testing.T, base cache.Commit, ext, itemType string) (edited, plain string) {
	t.Helper()
	branch := base.Branch
	header := `GitMsg: ext="` + ext + `"; type="` + itemType + `"; `
	at := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	for _, c := range []cache.Commit{
		{Hash: "a10000000001", AuthorName: "Ann", AuthorEmail: "ann@example.test", Timestamp: at, Message: "Crash\n\n" + header + `state="open"; v="0.1.0"`},
		{Hash: "a20000000001", AuthorName: "Bob", AuthorEmail: "bob@example.test", Timestamp: at.Add(time.Hour), Message: "Crash\n\n" + header + `edits="#commit:a10000000001@` + branch + `"; state="open"; v="0.1.0"`},
		{Hash: "a10000000002", AuthorName: "Ann", AuthorEmail: "ann@example.test", Timestamp: at, Message: "Leak\n\n" + header + `state="open"; v="0.1.0"`},
	} {
		c.RepoURL, c.Branch = base.RepoURL, branch
		BoundCommit(t, c)
	}
	return string(base.RepoURL) + "#commit:a10000000001@" + branch, string(base.RepoURL) + "#commit:a10000000002@" + branch
}

// CopyMessage returns the message of an adopted copy of the original a11000000003 of Ann in her fork, with the section of the original.
func CopyMessage(ext, itemType, branch string) string {
	original := "https://example.test/ann/fork#commit:a11000000003@" + branch
	return "Adopted\n\nGitMsg: ext=\"" + ext + "\"; type=\"" + itemType + "\"; adopts=\"" + original + "\"; state=\"open\"; v=\"0.1.0\"\n" +
		`GitMsg-Ref: ext="` + ext + `"; type="` + itemType + `"; author="Ann"; email="ann@example.test"; time="2025-03-01T10:00:00Z"; ref="` + original + `"; v="0.1.0"` + "\n > Adopted"
}

// AdoptedCopy inserts the original of Ann in her fork, signed with a binding, and the copy c0de00000003 of it in the repository and the branch of base by the git author of base, signed with a binding when signed, and returns the reference of the copy.
func AdoptedCopy(t *testing.T, base cache.Commit, ext, itemType string, signed bool) string {
	t.Helper()
	branch := base.Branch
	at := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	BoundCommit(t, cache.Commit{Hash: "a11000000003", RepoURL: "https://example.test/ann/fork", Branch: branch, AuthorName: "Ann", AuthorEmail: "ann@example.test", Timestamp: at.Add(-time.Hour),
		Message: "Adopted\n\nGitMsg: ext=\"" + ext + "\"; type=\"" + itemType + "\"; state=\"open\"; v=\"0.1.0\""})
	c := cache.Commit{Hash: "c0de00000003", RepoURL: base.RepoURL, Branch: branch, AuthorName: base.AuthorName, AuthorEmail: base.AuthorEmail, Timestamp: at, Message: CopyMessage(ext, itemType, branch)}
	if signed {
		BoundCommit(t, c)
	} else if err := cache.InsertCommits([]cache.Commit{c}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
	return string(base.RepoURL) + "#commit:c0de00000003@" + branch
}

// MarkPushed points the tracking ref of origin for a branch at its tip, as a push of the branch does.
func MarkPushed(t *testing.T, dir, branch string) {
	t.Helper()
	tip, err := git.ReadRef(dir, "refs/heads/"+branch)
	if err != nil {
		t.Fatalf("read the tip of %s: %v", branch, err)
	}
	if err := git.WriteRef(dir, "refs/remotes/origin/"+branch, tip); err != nil {
		t.Fatalf("write the tracking ref of %s: %v", branch, err)
	}
}

// UnpushedReads counts the git processes that read the commits of a branch that no branch of a remote has, while fn runs.
func UnpushedReads(fn func()) int {
	count := 0
	restore := git.SetExecutor(func(ctx context.Context, workdir string, args []string) (*git.ExecResult, error) {
		if len(args) > 0 && args[0] == "rev-list" && slices.ContainsFunc(args, func(arg string) bool { return strings.HasPrefix(arg, "--remotes=") }) {
			count++
		}
		return git.DefaultExec(ctx, workdir, args)
	})
	defer restore()
	fn()
	return count
}
