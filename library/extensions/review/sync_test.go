// sync_test.go - Tests for review commit processing and workspace sync
package review

import (
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

var repoTemplate string
var testCacheDir string

func TestMain(m *testing.M) {
	dir, err := testutil.NewRepoTemplate()
	if err != nil {
		panic(err)
	}
	// Pre-create a `feature` branch so tests using `Head: "feature"` resolve to
	// a real tip without needing per-test branch setup. Tests exercising
	// other branch names create them inline.
	git.ExecGit(dir, []string{"branch", "feature"})
	git.ExecGit(dir, []string{"remote", "add", "origin", "https://github.com/test/repo.git"})
	// Plant remote tracking refs for main/feature to mirror the post-fetch
	// state of a real workspace. Branch observation tests rely on these
	// existing so origin/main isn't reported as "deleted".
	mainTip, _ := git.ReadRef(dir, "main")
	if mainTip != "" {
		_ = git.WriteRef(dir, "refs/remotes/origin/main", mainTip)
		_ = git.WriteRef(dir, "refs/remotes/origin/feature", mainTip)
	}
	repoTemplate = dir

	cacheDir, _ := os.MkdirTemp("", "review-test-cache-*")
	cache.Open(cacheDir)
	testCacheDir = cacheDir

	code := m.Run()
	cache.Reset()
	os.RemoveAll(cacheDir)
	os.RemoveAll(dir)
	os.Exit(code)
}

func setupTestDB(t *testing.T) {
	t.Helper()
	testutil.OpenTempCache(t, testCacheDir)
}

// syncWorkspace runs the batch workspace sync with this extension's sync func.
func syncWorkspace(workdir string) error {
	_, err := fetch.SyncWorkspaceLocal(gitmsg.ReadWorkspace(workdir), []fetch.WorkspaceSyncFunc{SyncWorkspaceBatch})
	return err
}

const reviewTestBranch = "gitmsg/review"
const reviewTestRepoURL = "https://github.com/test/repo"

// nextSecond waits for the wall clock to tick, so consecutive edits sort by timestamp rather than by the hash tie-break.
func nextSecond() {
	time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second + 10*time.Millisecond)))
}

func initTestRepo(t *testing.T) string {
	t.Helper()
	return testutil.CopyRepo(t, repoTemplate)
}

func insertReviewTestCommit(t *testing.T, repoURL, hash string) {
	t.Helper()
	if err := cache.InsertCommits([]cache.Commit{{
		Hash:        hash,
		RepoURL:     protocol.RepoID(repoURL),
		Branch:      reviewTestBranch,
		AuthorName:  "Test User",
		AuthorEmail: "test@test.com",
		Message:     "test commit",
		Timestamp:   time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatalf("InsertCommits() error = %v", err)
	}
}

func countReviewItems(t *testing.T) int {
	t.Helper()
	count, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var c int
		err := db.QueryRow(`SELECT COUNT(*) FROM review_items`).Scan(&c)
		return c, err
	})
	if err != nil {
		t.Fatalf("countReviewItems query error = %v", err)
	}
	return count
}

func queryReviewItem(t *testing.T, repoURL, hash, branch string) ReviewItem { //nolint:unparam
	t.Helper()
	item, err := cache.QueryLocked(func(db *sql.DB) (ReviewItem, error) {
		var r ReviewItem
		var suggestion int
		err := db.QueryRow(`SELECT repo_url, hash, branch, type, COALESCE(state, ''), COALESCE(base, ''), COALESCE(head, ''), COALESCE(closes, ''), COALESCE(reviewers, ''),
			COALESCE(pull_request_repo_url, ''), COALESCE(pull_request_hash, ''), COALESCE(pull_request_branch, ''),
			COALESCE(commit_ref, ''), COALESCE(file, ''), COALESCE(old_line, 0), COALESCE(new_line, 0), COALESCE(old_line_end, 0), COALESCE(new_line_end, 0), COALESCE(review_state, ''), suggestion
			FROM review_items WHERE repo_url = ? AND hash = ? AND branch = ?`,
			repoURL, hash, branch).Scan(
			&r.RepoURL, &r.Hash, &r.Branch, &r.Type, &r.State, &r.Base, &r.Head, &r.Closes, &r.Reviewers,
			&r.PullRequest.RepoURL, &r.PullRequest.Hash, &r.PullRequest.Branch,
			&r.CommitRef, &r.File, &r.OldLine, &r.NewLine, &r.OldLineEnd, &r.NewLineEnd, &r.ReviewStateField, &suggestion,
		)
		r.Suggestion = suggestion
		return r, err
	})
	if err != nil {
		t.Fatalf("queryReviewItem error = %v", err)
	}
	return item
}

// TestProcessReviewCommit_otherBranch checks GITMSG.md 3.4: only gitmsg/review is scanned.
func TestProcessReviewCommit_otherBranch(t *testing.T) {
	setupTestDB(t)
	hash := "v1a2b3c4d5e6"
	content := "Add feature\n\n" + `GitMsg: ext="review"; type="pull-request"; state="open"; base="#branch:main"; head="#branch:feature"; v="0.1.0"`
	insertReviewTestCommit(t, reviewTestRepoURL, hash)

	processReviewCommit(git.Commit{Hash: hash, Timestamp: time.Now()}, protocol.ParseMessage(content), reviewTestRepoURL, "main")
	if count := countReviewItems(t); count != 0 {
		t.Errorf("review_items = %d for a commit on main, want 0", count)
	}
}

func TestProcessReviewCommit_nilMessage(t *testing.T) {
	setupTestDB(t)
	gc := git.Commit{Hash: "abc123456789"}
	processReviewCommit(gc, nil, reviewTestRepoURL, reviewTestBranch)
	if count := countReviewItems(t); count != 0 {
		t.Errorf("expected 0 review_items, got %d", count)
	}
}

func TestProcessReviewCommit_wrongExtension(t *testing.T) {
	setupTestDB(t)
	msg := &protocol.Message{
		Content: "A social post",
		Header:  protocol.Header{Ext: "social", V: "0.1.0", Fields: map[string]string{"type": "post"}},
	}
	gc := git.Commit{Hash: "abc123456789"}
	processReviewCommit(gc, msg, reviewTestRepoURL, reviewTestBranch)
	if count := countReviewItems(t); count != 0 {
		t.Errorf("expected 0 review_items for wrong ext, got %d", count)
	}
}

func TestProcessReviewCommit_basicPR(t *testing.T) {
	setupTestDB(t)
	hash := "pr0123456789"
	content := "Add feature\n\n" + `GitMsg: ext="review"; type="pull-request"; state="open"; base="#branch:main"; head="#branch:feature"; closes="#commit:iss1,#commit:iss2"; reviewers="bob@test.com"; v="0.1.0"`
	insertReviewTestCommit(t, reviewTestRepoURL, hash)

	msg := protocol.ParseMessage(content)
	gc := git.Commit{Hash: hash, Timestamp: time.Now()}
	processReviewCommit(gc, msg, reviewTestRepoURL, reviewTestBranch)

	item := queryReviewItem(t, reviewTestRepoURL, hash, reviewTestBranch)
	if item.Type != "pull-request" {
		t.Errorf("Type = %q, want pull-request", item.Type)
	}
	if item.State != "open" {
		t.Errorf("State = %v, want open", item.State)
	}
	if item.Base != "#branch:main" {
		t.Errorf("Base = %v, want #branch:main", item.Base)
	}
	if item.Head != "#branch:feature" {
		t.Errorf("Head = %v, want #branch:feature", item.Head)
	}
	if item.Closes != "#commit:iss1,#commit:iss2" {
		t.Errorf("Closes = %v", item.Closes)
	}
	if item.Reviewers != "bob@test.com" {
		t.Errorf("Reviewers = %v", item.Reviewers)
	}
}

func TestProcessReviewCommit_feedback(t *testing.T) {
	setupTestDB(t)
	hash := "fb0123456789"
	content := "Looks good\n\n" + `GitMsg: ext="review"; type="feedback"; pull-request="#commit:ab0c12345678@gitmsg/review"; review-state="approved"; v="0.1.0"`
	insertReviewTestCommit(t, reviewTestRepoURL, hash)

	msg := protocol.ParseMessage(content)
	gc := git.Commit{Hash: hash, Timestamp: time.Now()}
	processReviewCommit(gc, msg, reviewTestRepoURL, reviewTestBranch)

	item := queryReviewItem(t, reviewTestRepoURL, hash, reviewTestBranch)
	if item.Type != "feedback" {
		t.Errorf("Type = %q, want feedback", item.Type)
	}
	if item.ReviewStateField != "approved" {
		t.Errorf("ReviewState = %v, want approved", item.ReviewStateField)
	}
	if item.PullRequest.Hash != "ab0c12345678" {
		t.Errorf("PullRequest.Hash = %v, want ab0c12345678", item.PullRequest.Hash)
	}
	if item.PullRequest.RepoURL != reviewTestRepoURL {
		t.Errorf("PullRequest.RepoURL = %v, want %s", item.PullRequest.RepoURL, reviewTestRepoURL)
	}
	if item.PullRequest.Branch != reviewTestBranch {
		t.Errorf("PullRequest.Branch = %v, want %s", item.PullRequest.Branch, reviewTestBranch)
	}
}

func TestProcessReviewCommit_withEditsRef(t *testing.T) {
	setupTestDB(t)
	canonicalHash := "ca0123456789"
	editHash := "ed0123456789"
	insertReviewTestCommit(t, reviewTestRepoURL, canonicalHash)
	insertReviewTestCommit(t, reviewTestRepoURL, editHash)

	canonContent := "Original PR\n\n" + `GitMsg: ext="review"; type="pull-request"; state="open"; v="0.1.0"`
	msg := protocol.ParseMessage(canonContent)
	processReviewCommit(git.Commit{Hash: canonicalHash, Timestamp: time.Now()}, msg, reviewTestRepoURL, reviewTestBranch)

	editContent := "Updated PR\n\n" + `GitMsg: ext="review"; type="pull-request"; state="merged"; edits="#commit:` + canonicalHash + `@gitmsg/review"; v="0.1.0"`
	editMsg := protocol.ParseMessage(editContent)
	processReviewCommit(git.Commit{Hash: editHash, Timestamp: time.Now()}, editMsg, reviewTestRepoURL, reviewTestBranch)

	count, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var c int
		err := db.QueryRow(`SELECT COUNT(*) FROM core_commits_version WHERE edit_hash = ? AND canonical_hash = ?`,
			editHash, canonicalHash).Scan(&c)
		return c, err
	})
	if err != nil {
		t.Fatalf("query error = %v", err)
	}
	if count != 1 {
		t.Errorf("expected 1 version row, got %d", count)
	}
}

func TestProcessReviewCommit_crossRepoEdit(t *testing.T) {
	setupTestDB(t)
	canonHash := "ce0123456789"
	editHash := "ce0234567890"
	insertReviewTestCommit(t, reviewTestRepoURL, canonHash)
	insertReviewTestCommit(t, reviewTestRepoURL, editHash)

	editContent := "Edited\n\n" + `GitMsg: ext="review"; type="pull-request"; edits="https://github.com/other/repo#commit:` + canonHash + `@gitmsg/review"; v="0.1.0"`
	msg := protocol.ParseMessage(editContent)
	processReviewCommit(git.Commit{Hash: editHash, Timestamp: time.Now()}, msg, reviewTestRepoURL, reviewTestBranch)
}

// TestProcessReviewCommit_crossRepoHeadKeepsText caches a relative head as the message writes it, also when the base names another repository.
func TestProcessReviewCommit_crossRepoHeadKeepsText(t *testing.T) {
	setupTestDB(t)
	hash := "xr0123456789"
	content := "Cross-repo PR\n\n" + `GitMsg: ext="review"; type="pull-request"; state="open"; base="https://github.com/upstream/repo#branch:main"; head="#branch:feature"; v="0.1.0"`
	insertReviewTestCommit(t, reviewTestRepoURL, hash)

	msg := protocol.ParseMessage(content)
	processReviewCommit(git.Commit{Hash: hash, Timestamp: time.Now()}, msg, reviewTestRepoURL, reviewTestBranch)

	item := queryReviewItem(t, reviewTestRepoURL, hash, reviewTestBranch)
	if item.Head != "#branch:feature" {
		t.Errorf("Head = %v, want the text of the message", item.Head)
	}
}

func TestProcessReviewCommit_lineFields(t *testing.T) {
	setupTestDB(t)
	hash := "ln0123456789"
	content := "Inline comment\n\n" + `GitMsg: ext="review"; type="feedback"; commit="abc123"; file="main.go"; old-line="10"; new-line="15"; old-line-end="12"; new-line-end="17"; v="0.1.0"`
	insertReviewTestCommit(t, reviewTestRepoURL, hash)

	msg := protocol.ParseMessage(content)
	processReviewCommit(git.Commit{Hash: hash, Timestamp: time.Now()}, msg, reviewTestRepoURL, reviewTestBranch)

	item := queryReviewItem(t, reviewTestRepoURL, hash, reviewTestBranch)
	if item.OldLine != 10 {
		t.Errorf("OldLine = %v, want 10", item.OldLine)
	}
	if item.NewLine != 15 {
		t.Errorf("NewLine = %v, want 15", item.NewLine)
	}
	if item.OldLineEnd != 12 {
		t.Errorf("OldLineEnd = %v, want 12", item.OldLineEnd)
	}
	if item.NewLineEnd != 17 {
		t.Errorf("NewLineEnd = %v, want 17", item.NewLineEnd)
	}
	if item.CommitRef != "abc123" {
		t.Errorf("CommitRef = %v, want abc123", item.CommitRef)
	}
	if item.File != "main.go" {
		t.Errorf("File = %v, want main.go", item.File)
	}
}

func TestProcessReviewCommit_suggestion(t *testing.T) {
	setupTestDB(t)
	hash := "sg0123456789"
	content := "Use this instead\n\n" + `GitMsg: ext="review"; type="feedback"; suggestion="true"; v="0.1.0"`
	insertReviewTestCommit(t, reviewTestRepoURL, hash)

	msg := protocol.ParseMessage(content)
	processReviewCommit(git.Commit{Hash: hash, Timestamp: time.Now()}, msg, reviewTestRepoURL, reviewTestBranch)

	item := queryReviewItem(t, reviewTestRepoURL, hash, reviewTestBranch)
	if item.Suggestion != 1 {
		t.Errorf("Suggestion = %d, want 1", item.Suggestion)
	}
}

func TestProcessReviewCommit_retraction(t *testing.T) {
	setupTestDB(t)
	canonHash := "ae0123456789"
	retractHash := "ae0234567890"
	insertReviewTestCommit(t, reviewTestRepoURL, canonHash)
	insertReviewTestCommit(t, reviewTestRepoURL, retractHash)

	canonContent := "PR\n\n" + `GitMsg: ext="review"; type="pull-request"; state="open"; v="0.1.0"`
	msg := protocol.ParseMessage(canonContent)
	processReviewCommit(git.Commit{Hash: canonHash, Timestamp: time.Now()}, msg, reviewTestRepoURL, reviewTestBranch)

	retractContent := `GitMsg: ext="review"; type="pull-request"; edits="#commit:` + canonHash + `@gitmsg/review"; retracted="true"; v="0.1.0"`
	retractMsg := protocol.ParseMessage(retractContent)
	processReviewCommit(git.Commit{Hash: retractHash, Timestamp: time.Now()}, retractMsg, reviewTestRepoURL, reviewTestBranch)

	count, err := cache.QueryLocked(func(db *sql.DB) (int, error) {
		var c int
		err := db.QueryRow(`SELECT COUNT(*) FROM core_commits_version WHERE edit_hash = ? AND is_retracted = 1`,
			retractHash).Scan(&c)
		return c, err
	})
	if err != nil {
		t.Fatalf("query error = %v", err)
	}
	if count != 1 {
		t.Errorf("expected 1 retraction version row, got %d", count)
	}
}

func TestProcessReviewCommit_dbError(t *testing.T) {
	cache.Reset()
	t.Cleanup(func() {
		cache.Reset()
		cache.Open(testCacheDir)
	})

	content := "PR\n\n" + `GitMsg: ext="review"; type="pull-request"; v="0.1.0"`
	msg := protocol.ParseMessage(content)
	gc := git.Commit{Hash: "abc123456789", Timestamp: time.Now()}
	processReviewCommit(gc, msg, reviewTestRepoURL, reviewTestBranch)
}

func TestSyncWorkspace(t *testing.T) {
	t.Parallel()

	t.Run("noBranch", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		// own URL: a sync of the shared URL marks the rows of the other parallel tests stale, and a writer refuses such an item
		git.ExecGit(dir, []string{"remote", "set-url", "origin", "https://github.com/test/sync-no-branch.git"})
		if err := syncWorkspace(dir); err != nil {
			t.Fatalf("syncWorkspace() error = %v", err)
		}
	})

	t.Run("withCommits", func(t *testing.T) {
		t.Parallel()
		dir := initTestRepo(t)
		// own URL: a parallel sync of another copy of the template marks rows it does not reach stale
		git.ExecGit(dir, []string{"remote", "set-url", "origin", "https://github.com/test/sync-with-commits.git"})
		git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/review", Message: "Add feature\n\n" + `GitMsg: ext="review"; type="pull-request"; state="open"; base="#branch:main"; head="#branch:feature"; v="0.1.0"`, Signing: git.Unsigned})
		git.CreateCommitOnBranch(dir, git.BranchCommit{Branch: "gitmsg/review", Message: "Fix bug\n\n" + `GitMsg: ext="review"; type="pull-request"; state="open"; base="#branch:main"; head="#branch:bugfix"; v="0.1.0"`, Signing: git.Unsigned})

		if err := syncWorkspace(dir); err != nil {
			t.Fatalf("syncWorkspace() error = %v", err)
		}

		res := GetPullRequests(gitmsg.Workspace{}, "https://github.com/test/sync-with-commits", "gitmsg/review", nil, "", 10)
		if !res.Success {
			t.Fatalf("GetPullRequests() failed: %s", res.Error.Message)
		}
		if len(res.Data) < 2 {
			t.Errorf("expected at least 2 PRs, got %d", len(res.Data))
		}
	})
}

func TestProcessReviewCommit_feedbackWithNoBranchInPRRef(t *testing.T) {
	setupTestDB(t)
	hash := "fb1234567890"
	content := "Comment\n\n" + `GitMsg: ext="review"; type="feedback"; pull-request="#commit:ab0c12345678"; v="0.1.0"`
	insertReviewTestCommit(t, reviewTestRepoURL, hash)

	msg := protocol.ParseMessage(content)
	gc := git.Commit{Hash: hash, Timestamp: time.Now()}
	processReviewCommit(gc, msg, reviewTestRepoURL, reviewTestBranch)

	item := queryReviewItem(t, reviewTestRepoURL, hash, reviewTestBranch)
	if item.PullRequest.Branch != reviewTestBranch {
		t.Errorf("PullRequest.Branch = %v, want %s (should default to commit branch)", item.PullRequest.Branch, reviewTestBranch)
	}
}

// specPRFieldOrder is GITREVIEW.md 1.2's field order behind the core header prelude of GITMSG.md 1.2.
var specPRFieldOrder = []string{
	"ext", "type", "edits", "accepts", "adopts", "retracted",
	"state", "draft", "base", "base-tip", "head", "head-tip",
	"depends-on", "closes", "merge-base", "merge-head", "reviewers", "labels", "v",
}

// assertPRFieldOrder reports header fields that appear out of the spec's order, or are unknown.
func assertPRFieldOrder(t *testing.T, message string, want ...string) {
	t.Helper()
	line := ""
	for _, l := range strings.Split(message, "\n") {
		if strings.HasPrefix(l, "GitMsg: ") {
			line = strings.TrimPrefix(l, "GitMsg: ")
			break
		}
	}
	if line == "" {
		t.Fatalf("no GitMsg header in message:\n%s", message)
	}
	seen := map[string]bool{}
	pos := 0
	for _, field := range strings.Split(line, "; ") {
		key, _, ok := strings.Cut(field, "=")
		if !ok {
			t.Fatalf("malformed header field %q in: %s", field, line)
		}
		seen[key] = true
		next := pos
		for next < len(specPRFieldOrder) && specPRFieldOrder[next] != key {
			next++
		}
		if next == len(specPRFieldOrder) {
			t.Fatalf("header field %q is out of spec order or unknown in: %s", key, line)
		}
		pos = next
	}
	for _, key := range want {
		if !seen[key] {
			t.Errorf("header should carry %q: %s", key, line)
		}
	}
}

// headerOf returns the raw commit message of a review commit named by a ref.
func headerOf(t *testing.T, workdir, ref string) string {
	t.Helper()
	commit, err := git.GetCommit(workdir, protocol.ParseRef(ref).Value)
	if err != nil || commit == nil {
		t.Fatalf("GetCommit %s: %v", ref, err)
	}
	return commit.Message
}

func TestPRHeaderOrder_adoptedCopy(t *testing.T) {
	setupTestDB(t)
	alice, bob, upstreamURL, forkURL := forkPRFixture(t)
	if err := gitmsg.AddFork(alice, forkURL); err != nil {
		t.Fatalf("AddFork: %v", err)
	}

	created := CreatePR(gitmsg.ReadWorkspace(bob), "Fix the bug", "the body", CreatePROptions{
		Base:      upstreamURL + "#branch:main",
		Head:      "feature",
		Reviewers: []string{"alice@test.com"},
		Labels:    []string{"kind/bug"},
	})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	assertPRFieldOrder(t, headerOf(t, bob, created.Data.ID), "state", "base", "head", "reviewers")

	closed := ClosePR(gitmsg.ReadWorkspace(alice), created.Data.ID)
	if !closed.Success {
		t.Fatalf("ClosePR: %s", closed.Error.Message)
	}
	assertPRFieldOrder(t, headerOf(t, alice, closed.Data.ID), "adopts")
}

func TestPRHeaderOrder_acceptedMirrorEdit(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)

	created := CreatePR(gitmsg.ReadWorkspace(dir), "Add a feature", "", CreatePROptions{Base: "#branch:main", Head: "#branch:feature"})
	if !created.Success {
		t.Fatalf("CreatePR: %s", created.Error.Message)
	}
	proposal := "https://github.com/fork/repo#commit:abc123456789@gitmsg/review"
	edited := UpdatePR(gitmsg.ReadWorkspace(dir), created.Data.ID, UpdatePROptions{
		Attribution: &protocol.Ref{Ext: "review", Author: "Bob", Email: "bob@test.com", Ref: proposal, V: "0.1.0"},
	})
	if !edited.Success {
		t.Fatalf("UpdatePR: %s", edited.Error.Message)
	}
	head, err := git.ReadRef(dir, reviewTestBranch)
	if err != nil {
		t.Fatalf("ReadRef %s: %v", reviewTestBranch, err)
	}
	assertPRFieldOrder(t, headerOf(t, dir, "#commit:"+head), "accepts", "edits")
}

func TestBoolToInt(t *testing.T) {
	if boolToInt(true) != 1 {
		t.Error("boolToInt(true) should be 1")
	}
	if boolToInt(false) != 0 {
		t.Error("boolToInt(false) should be 0")
	}
}

// TestMessageToReviewItem_lineFields keeps a malformed line number out of the row.
func TestMessageToReviewItem_lineFields(t *testing.T) {
	tests := []struct {
		value string
		want  int
		valid bool
	}{
		{"42", 42, true},
		{"0", 0, false},
		{"-3", 0, false},
		{"abc", 0, false},
		{"12x3", 0, false},
		{"", 0, false},
	}
	for _, tt := range tests {
		content := "Inline\n\n" + `GitMsg: ext="review"; type="feedback"; new-line="` + tt.value + `"; v="0.1.0"`
		msg := protocol.ParseMessage(content)
		item := MessageToReviewItem(msg, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: reviewTestRepoURL, Hash: "ln1234567890"}, Branch: reviewTestBranch})
		if (item.NewLine != 0) != tt.valid || item.NewLine != tt.want {
			t.Errorf("new-line=%q gave %+v, want valid=%v value=%d", tt.value, item.NewLine, tt.valid, tt.want)
		}
	}
}

// TestMessageToReviewItem_refKey checks that the pull-request field is stored by resolve.RefKey: a hint with +, a full reference to another repository, #unknown:<hash>, and the branch of the row for a reference with no hint.
func TestMessageToReviewItem_refKey(t *testing.T) {
	const fork = "https://example.com/team/fork"
	row := cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: reviewTestRepoURL, Hash: "fb0123456789"}, Branch: reviewTestBranch}
	for ref, want := range map[string]string{
		"#commit:aa0123456789@feature+x":        reviewTestRepoURL + " aa0123456789 feature+x",
		fork + "#commit:aa0123456789@feature+x": fork + " aa0123456789 feature+x",
		"#unknown:aa0123456789":                 reviewTestRepoURL + " aa0123456789 " + reviewTestBranch,
		"not a reference":                       "  ",
	} {
		msg := protocol.ParseMessage("Ok\n\nGitMsg: ext=\"review\"; type=\"feedback\"; pull-request=\"" + ref + "\"; v=\"0.1.0\"")
		item := MessageToReviewItem(msg, row)
		if got := string(item.PullRequest.RepoURL) + " " + item.PullRequest.Hash + " " + item.PullRequest.Branch; got != want {
			t.Errorf("pull-request %q is stored as %q, want %q", ref, got, want)
		}
	}
}
