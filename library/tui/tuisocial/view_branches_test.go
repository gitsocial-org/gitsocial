// view_branches_test.go - The branches view reports a failed load, labels the rows and opens the picked branch
package tuisocial

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	tea "charm.land/bubbletea/v2"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// ansiCodes matches the escape sequences a render carries.
var ansiCodes = regexp.MustCompile(`\x1b\[[0-9;]*m|\x1b\]8;;[^\x1b]*\x1b\\`)

// loadedBranchesView returns a view over three branches of a repository, with main as the default.
func loadedBranchesView() *branchesView {
	view := newBranchesView()
	view.url = "https://github.com/user/repo"
	view.name = "user/repo"
	view.Update(branchesLoadedMsg{Default: "main", Branches: []cache.BranchSummary{
		{Name: "feature/dark", Commits: 3, LastTime: time.Now().Add(-time.Hour)},
		{Name: "main", Commits: 12, LastTime: time.Now().Add(-24 * time.Hour)},
		{Name: "gitmsg/social", Commits: 1, LastTime: time.Now().Add(-48 * time.Hour)},
	}}, &tuicore.State{})
	return view
}

// TestBranchesLoadFailureSurfaces checks that a failed branch load reaches the status bar.
func TestBranchesLoadFailureSurfaces(t *testing.T) {
	view := newBranchesView()
	view.loading = true
	state := &tuicore.State{}
	view.Update(branchesLoadedMsg{Err: errors.New("query branches: cache closed")}, state)
	if state.Message != "query branches: cache closed" {
		t.Errorf("Message = %q, want the error text", state.Message)
	}
	if state.MessageType != tuicore.MessageTypeError {
		t.Errorf("MessageType = %v, want MessageTypeError", state.MessageType)
	}
	if view.loading {
		t.Error("a failed load left the view loading; the panel would keep saying Loading")
	}
}

// TestBranchesRender checks the all-branches row, the ahead label of a feature branch and the default mark.
func TestBranchesRender(t *testing.T) {
	view := loadedBranchesView()
	out := ansiCodes.ReplaceAllString(view.Render(&tuicore.State{Width: 120, Height: 40, Registry: tuicore.NewRegistry()}), "")
	for _, want := range []string{"All branches · 16 commits", "feature/dark · 3 ahead", "main · 12 commits", "default", "gitmsg/social · 1 commit"} {
		if !strings.Contains(out, want) {
			t.Errorf("render lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "gitmsg/social · 1 ahead") || strings.Contains(out, "main · 12 ahead") {
		t.Errorf("a content or default branch is labeled ahead:\n%s", out)
	}
}

// TestBranchesEnterReplacesLocation checks that Enter replaces the location with the Repository view on the picked branch, and on every branch from the first row.
func TestBranchesEnterReplacesLocation(t *testing.T) {
	view := loadedBranchesView()
	open := func(cursor int) tuicore.NavigateMsg {
		t.Helper()
		view.cursor = cursor
		cmd := view.Update(tea.KeyPressMsg{Code: tea.KeyEnter}, &tuicore.State{})
		if cmd == nil {
			t.Fatalf("enter on row %d returned no command", cursor)
		}
		nav, ok := cmd().(tuicore.NavigateMsg)
		if !ok || nav.Action != tuicore.NavReplace {
			t.Fatalf("enter on row %d = %+v, want a NavReplace", cursor, nav)
		}
		return nav
	}
	if loc := open(2).Location; loc.Path != "/social/repository" || protocol.RepoID(loc.Param("url")) != view.url || loc.Param("branch") != "main" {
		t.Errorf("row 2 opens %+v, want the repository on main", loc)
	}
	if loc := open(0).Location; loc.Param("branch") != "" || protocol.RepoID(loc.Param("url")) != view.url {
		t.Errorf("row 0 opens %+v, want the repository on every branch", loc)
	}
}

// TestBranchesRefresh_keepsTheCursorOnTheBranch: a reload that moves the selected branch to another row keeps the cursor on that branch, and a reload with no such branch keeps the index, clamped.
func TestBranchesRefresh_keepsTheCursorOnTheBranch(t *testing.T) {
	view := loadedBranchesView()
	selected := func() string {
		if view.cursor == 0 {
			return "All branches"
		}
		return view.branches[view.cursor-1].Name
	}
	reload := func(names ...string) {
		branches := make([]cache.BranchSummary, 0, len(names))
		for _, name := range names {
			branches = append(branches, cache.BranchSummary{Name: name, Commits: 1})
		}
		view.Update(branchesLoadedMsg{Default: "main", Branches: branches}, &tuicore.State{})
	}
	view.cursor = 3
	reload("gitmsg/social", "feature/dark", "main")
	if got := selected(); view.cursor != 1 || got != "gitmsg/social" {
		t.Errorf("after a reorder the cursor is on row %d, %q, want row 1, gitmsg/social", view.cursor, got)
	}
	view.cursor = 0
	reload("main", "gitmsg/social", "feature/dark")
	if got := selected(); got != "All branches" {
		t.Errorf("after a reorder the first row gives %q, want All branches", got)
	}
	view.cursor = 2
	reload("main", "feature/dark", "gitmsg/pm")
	if got := selected(); view.cursor != 2 || got != "feature/dark" {
		t.Errorf("with the branch gone the cursor is on row %d, %q, want the index 2", view.cursor, got)
	}
	view.cursor = 3
	reload("main")
	if view.cursor != 1 {
		t.Errorf("with the branch gone and fewer rows the cursor is on row %d, want the last row 1", view.cursor)
	}
}

// TestBranchesActivate_workspaceByIdentity checks that the branches of the identity of an origin with .git are the branches of the workspace.
func TestBranchesActivate_workspaceByIdentity(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "https://github.com/user/repo.git"}} {
		if _, err := git.ExecGit(dir, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	view := newBranchesView()
	state := &tuicore.State{Workdir: dir, Router: tuicore.NewRouter(tuicore.LocRepoBranches("https://github.com/user/repo"))}
	view.Update(view.Activate(state)(), state)
	if !view.isWorkspace || view.name != "My Repository" {
		t.Errorf("isWorkspace = %v, name = %q, want the workspace", view.isWorkspace, view.name)
	}
}

// TestBranchesAndTags_refreshKeepsTheRepository: at a location that names the origin by its identity, the first frame names no other repository, and the title, the workspace flag and the URL are equal before, during and after a refresh.
func TestBranchesAndTags_refreshKeepsTheRepository(t *testing.T) {
	testutil.OpenTempCache(t, "")
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"config", "user.email", "me@example.com"}, {"config", "user.name", "Me"}, {"remote", "add", "origin", "https://github.com/user/repo.git"}, {"commit", "-q", "--allow-empty", "-m", "init"}} {
		if _, err := git.ExecGit(dir, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	branches, tags := newBranchesView(), newTagsView()
	for _, row := range []struct {
		name string
		view interface {
			tuicore.ViewRefresher
			Update(tea.Msg, *tuicore.State) tea.Cmd
			Activate(*tuicore.State) tea.Cmd
			Title() string
		}
		loc     tuicore.Location
		first   string
		current func() string
	}{
		{"branches", branches, tuicore.LocRepoBranches("https://github.com/user/repo"), "⎇  Branches", func() string {
			return fmt.Sprintf("%s %v %q", branches.Title(), branches.isWorkspace, branches.url)
		}},
		{"tags", tags, tuicore.LocRepoTags("https://github.com/user/repo"), "⌗  Tags", func() string {
			return fmt.Sprintf("%s %q %q", tags.Title(), tags.url, tags.repoDir)
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			state := &tuicore.State{Workdir: dir, Router: tuicore.NewRouter(row.loc), Registry: tuicore.NewRegistry(), Width: 120, Height: 40}
			cmd := row.view.Activate(state)
			first := row.view.Title()
			row.view.Update(cmd(), state)
			before := row.current()
			if !strings.Contains(before, "My Repository") || (first != row.first && !strings.HasPrefix(before, first+" ")) {
				t.Errorf("first frame %q, after the load %q; want the workspace after the load and no other repository first", first, before)
			}
			cmd = row.view.Refresh(state)
			if during := row.current(); during != before {
				t.Errorf("during the refresh %q, want %q", during, before)
			}
			row.view.Update(cmd(), state)
			if after := row.current(); after != before {
				t.Errorf("after the refresh %q, want %q", after, before)
			}
		})
	}
}
