// user_ref_writers_test.go - Tests of the social writers for a hash that two registered forks hold
package social

import (
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
)

// TestSocialWriters_hashInTwoForks checks that each social write of a hash that two forks hold and the workspace does not stops with the error that lists both references, and writes no commit.
func TestSocialWriters_hashInTwoForks(t *testing.T) {
	workdir := initWorkspace(t)
	const forkA, forkB, hash = "https://example.com/a/fork", "https://example.com/b/fork", "ab12cd34ef56"
	ws := gitmsg.ReadWorkspace(workdir)
	ws.Forks = []protocol.RepoID{forkA, forkB}
	for _, repo := range ws.Forks {
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: repo, Branch: "gitmsg/social", AuthorName: "Fork", AuthorEmail: "fork@example.com", Message: "A fork post", Timestamp: time.Now()}}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
		if err := InsertSocialItem(SocialItem{RepoURL: repo, Hash: hash, Branch: "gitmsg/social", Type: "post"}); err != nil {
			t.Fatalf("InsertSocialItem: %v", err)
		}
	}
	count := func() string {
		res, err := git.ExecGit(workdir, []string{"rev-list", "--all", "--count"})
		if err != nil {
			t.Fatalf("rev-list: %v", err)
		}
		return strings.TrimSpace(res.Stdout)
	}
	before := count()
	writes := map[string]func() (bool, string){
		"comment": func() (bool, string) {
			r := CreateComment(ws, hash, "a comment", nil)
			return r.Success, r.Error.Text()
		},
		"repost":  func() (bool, string) { r := CreateRepost(ws, hash, nil); return r.Success, r.Error.Text() },
		"quote":   func() (bool, string) { r := CreateQuote(ws, hash, "a quote", nil); return r.Success, r.Error.Text() },
		"edit":    func() (bool, string) { r := EditPost(ws, hash, "an edit", nil); return r.Success, r.Error.Text() },
		"retract": func() (bool, string) { r := RetractPost(ws, hash); return r.Success, r.Error.Text() },
	}
	for name, write := range writes {
		ok, message := write()
		if ok || !strings.Contains(message, forkA+"#commit:"+hash) || !strings.Contains(message, forkB+"#commit:"+hash) {
			t.Errorf("%s: success %v, message %q, want the error that lists both references", name, ok, message)
		}
	}
	if after := count(); after != before {
		t.Errorf("the writes made commits: %s before, %s after", before, after)
	}
}
