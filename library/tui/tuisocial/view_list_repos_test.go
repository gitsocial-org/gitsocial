// view_list_repos_test.go - The repositories of a list and the lists of the picker hold their own members
package tuisocial

import (
	"slices"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestListRepos_membersApartFromThePickerLists loads a list, gives its members spare capacity with the sharing that the load made, adds and removes a row, and finds the members of the picker lists as the handlers wrote them.
func TestListRepos_membersApartFromThePickerLists(t *testing.T) {
	testutil.OpenTempCache(t, "")
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"config", "user.email", "me@example.com"}, {"config", "user.name", "Me"}, {"remote", "add", "origin", "https://github.com/user/repo.git"}, {"commit", "-q", "--allow-empty", "-m", "init"}} {
		if _, err := git.ExecGit(dir, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	ws := gitmsg.ReadWorkspace(dir)
	if res := social.CreateList(ws, "reading", "Reading"); !res.Success {
		t.Fatalf("CreateList: %s", res.Error.Text())
	}
	for _, u := range []string{"https://example.com/o/alpha", "https://example.com/o/charlie", "https://example.com/o/delta"} {
		if res, _ := social.AddRepositoryToList(ws, "reading", u, "", false); !res.Success {
			t.Fatalf("add %s: %s", u, res.Error.Text())
		}
	}
	state := &tuicore.State{Workdir: dir, Router: tuicore.NewRouter(tuicore.LocListRepos("reading")), Registry: tuicore.NewRegistry(), Width: 120, Height: 40}
	v := newListReposView(dir)
	msg := v.Activate(state)().(listReposLoadedMsg)
	picker := slices.IndexFunc(msg.lists, func(l social.List) bool { return l.ID == "reading" })
	if picker < 0 || len(msg.list.Repositories) != 3 {
		t.Fatalf("load = %+v, want the list of 3 members in the picker lists", msg)
	}
	shared := &msg.list.Repositories[0] == &msg.lists[picker].Repositories[0]
	msg.list.Repositories = append(make([]string, 0, 8), msg.list.Repositories...)
	if shared {
		msg.lists[picker].Repositories = msg.list.Repositories
	}
	v.Update(msg, state)
	v.Update(repoAddedMsg{ListID: "reading", ListName: "Reading", RepoURL: "https://example.com/o/bravo#branch:main"}, state)
	v.Update(repoRemovedMsg{ListID: "reading", RepoURL: "https://example.com/o/alpha#branch:main"}, state)
	want := []string{"https://example.com/o/bravo#branch:main", "https://example.com/o/charlie#branch:main", "https://example.com/o/delta#branch:main"}
	if !slices.Equal(v.repos, want) {
		t.Errorf("rows = %q, want %q", v.repos, want)
	}
	got := slices.Sorted(slices.Values(v.allLists[picker].Repositories))
	if !slices.Equal(got, want) {
		t.Errorf("members of the picker list = %q, want %q", v.allLists[picker].Repositories, want)
	}
}
