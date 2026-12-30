// config_read_test.go - Tests for the social writers over a config that cannot be read
package social

import (
	"os"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestSocialWriters_refuseAnUnreadableConfig: a post, a comment, a repost, a quote, an edit and a retraction over a social config that cannot be read give CONFIG_ERROR with the error of the read and write no commit.
func TestSocialWriters_refuseAnUnreadableConfig(t *testing.T) {
	workdir := initWorkspace(t)
	if err := gitmsg.SetExtConfigValue(workdir, "social", "branch", "gitmsg/posts"); err != nil {
		t.Fatal(err)
	}
	ws := gitmsg.ReadWorkspace(workdir)
	post := CreatePost(ws, "A post", nil)
	if !post.Success {
		t.Fatalf("CreatePost() = %+v", post.Error)
	}
	testutil.DamageExtConfig(t, workdir, "social")
	gitmsg.InvalidateExtConfig(workdir, "social")
	tips := func() string {
		out, _ := git.ExecGit(workdir, []string{"for-each-ref", "--format=%(refname) %(objectname)", "refs/heads/"})
		return out.Stdout
	}
	before := tips()
	writes := map[string]*result.Error{
		"CreatePost":    CreatePost(ws, "Another post", nil).Error,
		"CreateComment": CreateComment(ws, post.Data.ID, "A comment", nil).Error,
		"CreateRepost":  CreateRepost(ws, post.Data.ID, nil).Error,
		"CreateQuote":   CreateQuote(ws, post.Data.ID, "A quote", nil).Error,
		"EditPost":      EditPost(ws, post.Data.ID, "An edit", nil).Error,
		"RetractPost":   RetractPost(ws, post.Data.ID).Error,
	}
	for name, e := range writes {
		if e == nil || e.Code != "CONFIG_ERROR" || !strings.Contains(e.Message, "refs/gitmsg/social/config") {
			t.Errorf("%s over an unreadable config error = %+v, want CONFIG_ERROR with the error of the read", name, e)
		}
	}
	if after := tips(); after != before {
		t.Errorf("the branches moved:\nbefore %s\nafter  %s", before, after)
	}
}

// TestCreatePost_refusesABrokenConfigRef: a post over an empty social config ref file gives CONFIG_ERROR and writes no commit on the default branch.
func TestCreatePost_refusesABrokenConfigRef(t *testing.T) {
	workdir := initWorkspace(t)
	testutil.SkipWithoutFilesRefBackend(t, workdir)
	if err := gitmsg.SetExtConfigValue(workdir, "social", "branch", "gitmsg/posts"); err != nil {
		t.Fatal(err)
	}
	path := testutil.Must(git.ExecGit(workdir, []string{"rev-parse", "--path-format=absolute", "--git-path", "refs/gitmsg/social/config"}))
	if err := os.WriteFile(strings.TrimSpace(path.Stdout), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	gitmsg.InvalidateExtConfig(workdir, "social")
	res := CreatePost(gitmsg.ReadWorkspace(workdir), "A post", nil)
	if res.Success || res.Error.Code != "CONFIG_ERROR" || !strings.Contains(res.Error.Message, "refs/gitmsg/social/config") {
		t.Errorf("CreatePost() over a broken config ref = %+v, want CONFIG_ERROR that names the ref", res.Error)
	}
	if tip, _ := git.ReadRef(workdir, "refs/heads/gitmsg/social"); tip != "" {
		t.Error("CreatePost() wrote the default branch gitmsg/social")
	}
}
