// fetch_close_test.go - tests for the close of a fetch: an edit or a retraction that arrives before its original, a failed recount, and a failed reconcile
package client

import (
	"bytes"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/core/search"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// closeSource is a source repository of a test with the entries of its commits for resolve.
type closeSource struct {
	dir     string
	entries []resolve.Entry
}

// newCloseSource makes a bare source repository with a user, in a new cache.
func newCloseSource(t *testing.T) *closeSource {
	t.Helper()
	if testing.Short() {
		t.Skip("real git")
	}
	testutil.OpenTempCache(t, "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := t.TempDir()
	mustGitIn(t, dir, "init", "-q", "--bare")
	mustGitIn(t, dir, "config", "user.name", "Ada")
	mustGitIn(t, dir, "config", "user.email", "ada@example.com")
	return &closeSource{dir: dir}
}

// sourceCommit writes a commit on a branch with one author and committer time and returns its short hash.
func sourceCommit(t *testing.T, s *closeSource, branch, message string, when time.Time) string {
	t.Helper()
	t.Setenv("GIT_COMMITTER_DATE", fmt.Sprintf("@%d +0000", when.Unix()))
	hash, err := git.CreateCommitOnBranch(s.dir, git.BranchCommit{Branch: branch, Message: message, AuthorTime: when, Signing: git.Unsigned})
	if err != nil {
		t.Fatalf("commit on %s: %v", branch, err)
	}
	entry := resolve.Entry{Hash: hash, Author: "Ada", Email: "ada@example.com", Time: when.Unix(), Fields: map[string]string{}}
	if msg := protocol.ParseMessage(message); msg != nil {
		entry.Ext, entry.Fields = msg.Header.Ext, msg.Header.Fields
	}
	s.entries = append(s.entries, entry)
	return hash
}

// sourceRepo is the identity of the source.
func sourceRepo(s *closeSource) protocol.RepoID {
	return protocol.IdentityOf(protocol.Address(s.dir))
}

// socialRef is the reference text of a social item of the source.
func socialRef(hash string) string {
	return "#commit:" + hash + "@gitmsg/social"
}

// readCounts reads the counts of each item of the source by the post reader, the items with no count left out.
func readCounts(t *testing.T, ws gitmsg.Workspace, repo protocol.RepoID, hashes []string) map[string]social.Interactions {
	t.Helper()
	out := map[string]social.Interactions{}
	for _, hash := range hashes {
		post := social.GetPost(ws, protocol.CreateRef(protocol.RefTypeCommit, hash, repo, "gitmsg/social"))
		if post.Success && post.Data.Interactions != (social.Interactions{}) {
			out[hash] = post.Data.Interactions
		}
	}
	return out
}

// resolveCounts gives the counts of resolve.InteractionCounts for the entries of the source, the items with no count left out.
func resolveCounts(s *closeSource) (map[string]social.Interactions, []string) {
	items := resolve.Items(s.entries, sourceRepo(s))
	out := map[string]social.Interactions{}
	hashes := make([]string, len(items))
	for i, counts := range resolve.InteractionCounts(s.entries, items, sourceRepo(s)) {
		hashes[i] = s.entries[items[i].Versions[0]].Hash
		if counts != (resolve.Counts{}) {
			out[hashes[i]] = social.Interactions{Comments: counts.Comments, Reposts: counts.Reposts, Quotes: counts.Quotes}
		}
	}
	return out, hashes
}

// liveCommentHashes gives the sorted hashes of the comments that GetComments reads on an item.
func liveCommentHashes(t *testing.T, repo protocol.RepoID, hash string) []string {
	t.Helper()
	posts, err := social.GetComments(protocol.CommitKey{RepoURL: repo, Hash: hash}, protocol.CreateRef(protocol.RefTypeCommit, hash, repo, "gitmsg/social"))
	if err != nil {
		t.Fatalf("GetComments(%s): %v", hash, err)
	}
	out := make([]string, 0, len(posts))
	for _, p := range posts {
		out = append(out, p.Display.CommitHash)
	}
	slices.Sort(out)
	return out
}

// TestFetchRepository_retractionBeforeItsOriginal: after one fetch of a post, a comment, a repost, a quote and the retraction of each, no retracted item is live and the counts are those of resolve.InteractionCounts.
func TestFetchRepository_retractionBeforeItsOriginal(t *testing.T) {
	src := newCloseSource(t)
	at := func(i int) time.Time { return time.Date(2026, 10, 1, 12, 0, i, 0, time.UTC) }
	post := sourceCommit(t, src, "gitmsg/social", "A post\n\n"+`GitMsg: ext="social"; type="post"; v="0.1.0"`, at(0))
	original := `original="` + socialRef(post) + `"; `
	comment := sourceCommit(t, src, "gitmsg/social", "A comment\n\n"+`GitMsg: ext="social"; type="comment"; `+original+`v="0.1.0"`, at(1))
	repost := sourceCommit(t, src, "gitmsg/social", "# Ada: A post\n\n"+`GitMsg: ext="social"; type="repost"; `+original+`v="0.1.0"`, at(2))
	quote := sourceCommit(t, src, "gitmsg/social", "Worth reading\n\n"+`GitMsg: ext="social"; type="quote"; `+original+`v="0.1.0"`, at(3))
	gone := sourceCommit(t, src, "gitmsg/social", "A second post\n\n"+`GitMsg: ext="social"; type="post"; v="0.1.0"`, at(4))
	live := sourceCommit(t, src, "gitmsg/social", "A live comment\n\n"+`GitMsg: ext="social"; type="comment"; `+original+`v="0.1.0"`, at(5))
	for i, item := range []string{comment, repost, quote} {
		sourceCommit(t, src, "gitmsg/social", `GitMsg: ext="social"; edits="`+socialRef(item)+`"; `+original+`retracted="true"; v="0.1.0"`, at(6+i))
	}
	sourceCommit(t, src, "gitmsg/social", `GitMsg: ext="social"; edits="`+socialRef(gone)+`"; retracted="true"; v="0.1.0"`, at(9))
	ws := gitmsg.Workspace{Dir: t.TempDir()}
	repo := sourceRepo(src)

	if res := FetchRepository(ws, t.TempDir(), protocol.Address(src.dir), "gitmsg/social"); !res.Success {
		t.Fatalf("FetchRepository: %s", res.Error.Message)
	}

	if got := liveCommentHashes(t, repo, post); !slices.Equal(got, []string{live}) {
		t.Errorf("live comments of the post = %v, want only %s", got, live)
	}
	listed := social.GetRepositoryPosts(ws, repo, "", nil)
	if !listed.Success {
		t.Fatalf("GetRepositoryPosts: %s", listed.Error.Message)
	}
	for _, p := range listed.Data {
		if slices.Contains([]string{comment, repost, quote, gone}, p.Display.CommitHash) {
			t.Errorf("the posts of the repository list the retracted item %s", p.Display.CommitHash)
		}
	}
	want, hashes := resolveCounts(src)
	if got := readCounts(t, ws, repo, hashes); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("counts of the post reader = %v, resolve.InteractionCounts = %v", got, want)
	}
}

// TestFetchRepository_editBeforeItsOriginal: after one fetch of a post and its edit, the post reader and the search give the text of the edit.
func TestFetchRepository_editBeforeItsOriginal(t *testing.T) {
	src := newCloseSource(t)
	post := sourceCommit(t, src, "gitmsg/social", "A post about a walrus\n\n"+`GitMsg: ext="social"; type="post"; v="0.1.0"`, time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC))
	sourceCommit(t, src, "gitmsg/social", "A post about a unicorn\n\n"+`GitMsg: ext="social"; type="post"; edits="`+socialRef(post)+`"; v="0.1.0"`, time.Date(2026, 10, 1, 12, 0, 10, 0, time.UTC))
	ws := gitmsg.Workspace{Dir: t.TempDir()}
	repo := sourceRepo(src)

	if res := FetchRepository(ws, t.TempDir(), protocol.Address(src.dir), "gitmsg/social"); !res.Success {
		t.Fatalf("FetchRepository: %s", res.Error.Message)
	}

	shown := social.GetPost(ws, protocol.CreateRef(protocol.RefTypeCommit, post, repo, "gitmsg/social"))
	if !shown.Success || !strings.Contains(shown.Data.Content, "unicorn") || strings.Contains(shown.Data.Content, "walrus") {
		t.Errorf("text of the post = %q, want the text of the edit", shown.Data.Content)
	}
	for word, want := range map[string]int{"unicorn": 1, "walrus": 0} {
		found, err := search.Search(ws, search.Params{Query: word, Repos: []protocol.RepoID{repo}})
		if err != nil {
			t.Fatalf("Search(%s): %v", word, err)
		}
		if len(found.Results) != want {
			t.Errorf("search %q finds %d items, want %d", word, len(found.Results), want)
		}
	}
}

// TestFetchRepositoryRange_editInAnEarlierWindow: after the window of a retraction and of an edit, then the window of their originals, the retracted comment is not live and the issue has the title and the state of its edit.
func TestFetchRepositoryRange_editInAnEarlierWindow(t *testing.T) {
	src := newCloseSource(t)
	october := func(day int) time.Time { return time.Date(2026, 10, day, 12, 0, 0, 0, time.UTC) }
	november := func(day int) time.Time { return time.Date(2026, 11, day, 12, 0, 0, 0, time.UTC) }
	post := sourceCommit(t, src, "gitmsg/social", "A post\n\n"+`GitMsg: ext="social"; type="post"; v="0.1.0"`, october(10))
	original := `original="` + socialRef(post) + `"; `
	comment := sourceCommit(t, src, "gitmsg/social", "A comment\n\n"+`GitMsg: ext="social"; type="comment"; `+original+`v="0.1.0"`, october(12))
	issue := sourceCommit(t, src, pm.PMBranch, "Old title\n\n"+`GitMsg: ext="pm"; type="issue"; state="open"; v="0.1.0"`, october(14))
	sourceCommit(t, src, "gitmsg/social", `GitMsg: ext="social"; edits="`+socialRef(comment)+`"; `+original+`retracted="true"; v="0.1.0"`, november(10))
	sourceCommit(t, src, pm.PMBranch, "New title\n\n"+`GitMsg: ext="pm"; type="issue"; state="closed"; edits="#commit:`+issue+`@`+pm.PMBranch+`"; v="0.1.0"`, november(12))
	ws := gitmsg.Workspace{Dir: t.TempDir(), Today: "2026-12-10"}
	repo := sourceRepo(src)
	cacheDir := t.TempDir()

	for _, window := range [][2]string{{"2026-11-01", "2026-11-30"}, {"2026-10-01", "2026-10-31"}} {
		if res := FetchRepositoryRange(ws, cacheDir, protocol.Address(src.dir), "gitmsg/social", window[0], window[1]); !res.Success {
			t.Fatalf("FetchRepositoryRange(%v): %s", window, res.Error.Message)
		}
	}

	if got := liveCommentHashes(t, repo, post); len(got) != 0 {
		t.Errorf("live comments of the post = %v, want none", got)
	}
	want, hashes := resolveCounts(src)
	if got := readCounts(t, ws, repo, hashes); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("counts of the post reader = %v, resolve.InteractionCounts = %v", got, want)
	}
	shown := pm.GetIssue(ws, protocol.CreateRef(protocol.RefTypeCommit, issue, repo, pm.PMBranch))
	if !shown.Success {
		t.Fatalf("GetIssue: %s", shown.Error.Message)
	}
	if shown.Data.Subject != "New title" || shown.Data.State != pm.StateClosed {
		t.Errorf("issue = %q in state %q, want %q in state %q", shown.Data.Subject, shown.Data.State, "New title", pm.StateClosed)
	}
}

// TestCloseFetch_warnsOfAFailedRecount: a recount that fails at the close of a fetch gives a warn line with its error.
func TestCloseFetch_warnsOfAFailedRecount(t *testing.T) {
	testutil.OpenTempCache(t, "")
	if err := cache.ExecLocked(func(db *sql.DB) error { _, err := db.Exec(`DROP TABLE social_items`); return err }); err != nil {
		t.Fatal(err)
	}
	output := &bytes.Buffer{}
	log.Init(log.Config{Level: log.LevelWarn, Output: output})
	defer log.Init(log.Config{Level: log.LevelInfo})
	closeFetch()
	if !strings.Contains(output.String(), "recount interactions failed") || !strings.Contains(output.String(), "social_items") {
		t.Errorf("log of the close = %q, want a warn line of the failed recount with its error", output)
	}
}

// TestCloseFetch_warnsOfAFailedReconcile: a reconcile that fails at the close of a fetch gives a warn line with its error.
func TestCloseFetch_warnsOfAFailedReconcile(t *testing.T) {
	testutil.OpenTempCache(t, "")
	if err := cache.ExecLocked(func(db *sql.DB) error { _, err := db.Exec(`DROP TABLE core_commits_version`); return err }); err != nil {
		t.Fatal(err)
	}
	output := &bytes.Buffer{}
	log.Init(log.Config{Level: log.LevelWarn, Output: output})
	defer log.Init(log.Config{Level: log.LevelInfo})
	closeFetch()
	if !strings.Contains(output.String(), "reconcile versions failed") || !strings.Contains(output.String(), "core_commits_version") {
		t.Errorf("log of the close = %q, want a warn line of the failed reconcile with its error", output)
	}
}

// TestFetchForks_warnsOfAFailedReconcile: a reconcile that fails after the fork fetch gives a warn line with its error.
func TestFetchForks_warnsOfAFailedReconcile(t *testing.T) {
	testutil.OpenTempCache(t, "")
	if err := cache.ExecLocked(func(db *sql.DB) error { _, err := db.Exec(`DROP TABLE core_commits_version`); return err }); err != nil {
		t.Fatal(err)
	}
	output := &bytes.Buffer{}
	log.Init(log.Config{Level: log.LevelWarn, Output: output})
	defer log.Init(log.Config{Level: log.LevelInfo})
	FetchForks(gitmsg.Workspace{Dir: t.TempDir()}, t.TempDir(), false)
	if !strings.Contains(output.String(), "reconcile versions failed") || !strings.Contains(output.String(), "core_commits_version") {
		t.Errorf("log of the fork fetch = %q, want a warn line of the failed reconcile with its error", output)
	}
}
