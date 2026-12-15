// diff_test.go - Diff view key handling
package test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestDiffTabMovesToNextFile checks that tab in a diff view moves the file cursor and leaves focus alone.
func TestDiffTabMovesToNextFile(t *testing.T) {
	f := SetupFixture(t)
	commit := commitTwoFiles(t, f.Workdir)
	h := New(t, f.Workdir, f.CacheDir)

	h.NavigateTo(tuicore.LocCommitDiff(commit))
	if got := cursorLine(rendered(h)); !strings.Contains(got, "alpha.txt") {
		t.Fatalf("cursor starts on %q, want the alpha.txt header\n%s", got, rendered(h))
	}
	focused := h.model.Host().State().Focused

	h.SendKey("tab")

	if got := cursorLine(rendered(h)); !strings.Contains(got, "beta.txt") {
		t.Errorf("after tab the cursor is on %q, want the beta.txt header\n%s", got, rendered(h))
	}
	if h.model.Host().State().Focused != focused {
		t.Error("tab moved the panel focus; a diff view keeps tab for the next file")
	}
}

// TestDiff_wrapStaysForTheRun checks that a diff opened again after w is wrapped.
func TestDiff_wrapStaysForTheRun(t *testing.T) {
	f := SetupFixture(t)
	commit := commitWideChange(t, f.Workdir)
	h := New(t, f.Workdir, f.CacheDir)
	h.NavigateTo(tuicore.LocCommitDiff(commit))
	h.SendKeys("enter", "w")
	if out := rendered(h); !isWrapped(out, "xxxxxxxxxx") {
		t.Fatalf("w does not wrap the wide line:\n%s", out)
	}
	h.SendKey("esc")
	h.NavigateTo(tuicore.LocCommitDiff(commit))
	h.SendKey("enter")
	if out := rendered(h); !isWrapped(out, "xxxxxxxxxx") {
		t.Errorf("the diff opened again is not wrapped:\n%s", out)
	}
}

// TestDiff_wrapAndLayoutAreSharedByTheDiffViews checks that w and v in the commit diff apply to the changes view.
func TestDiff_wrapAndLayoutAreSharedByTheDiffViews(t *testing.T) {
	f := SetupFixture(t)
	commit := commitWideChange(t, f.Workdir)
	if err := os.WriteFile(filepath.Join(f.Workdir, "wide.txt"), []byte("work line "+strings.Repeat("y", 200)+"\n"), 0600); err != nil {
		t.Fatalf("write wide.txt: %v", err)
	}
	h := New(t, f.Workdir, f.CacheDir)
	h.NavigateTo(tuicore.LocCommitDiff(commit))
	h.SendKeys("enter", "w", "v")
	if out := rendered(h); !isWrapped(out, "xxxxxxxxxx") || !hasLineWith(out, "old line", "new line") {
		t.Fatalf("w and v do not give a wrapped split diff:\n%s", out)
	}
	h.NavigateTo(tuicore.LocChanges)
	renderedAfterLoad(h, []string{"wide.txt"})
	h.SendKey("enter")
	out := rendered(h)
	if !isWrapped(out, "yyyyyyyyyy") {
		t.Errorf("the changes view is not wrapped:\n%s", out)
	}
	if !hasLineWith(out, "new line", "work line") {
		t.Errorf("the changes view is not split:\n%s", out)
	}
}

// TestDiff_fullscreenDoesNotStay checks that a diff left in fullscreen by another key opens again in split with the nav panel.
func TestDiff_fullscreenDoesNotStay(t *testing.T) {
	f := SetupFixture(t)
	commit := commitWideChange(t, f.Workdir)
	h := New(t, f.Workdir, f.CacheDir)
	h.NavigateTo(tuicore.LocCommitDiff(commit))
	h.SendKeys("enter", "v", "v")
	if strings.Contains(rendered(h), "GitSocial") {
		t.Fatal("v v does not hide the nav panel")
	}
	h.SendKey("@")
	h.NavigateTo(tuicore.LocCommitDiff(commit))
	h.SendKey("enter")
	out := rendered(h)
	if !strings.Contains(out, "GitSocial") || !hasLineWith(out, "old line", "new line") {
		t.Fatalf("the diff opened again is not split with the nav panel:\n%s", out)
	}
	h.SendKey("v")
	if strings.Contains(rendered(h), "GitSocial") {
		t.Errorf("v after the open does not go from split to fullscreen:\n%s", rendered(h))
	}
}

// commitWideChange commits wide.txt, then a change of its line to a line wider than the panel, and returns the hash of the change.
func commitWideChange(t *testing.T, workdir string) string {
	t.Helper()
	var hash string
	for _, body := range []string{"old line\n", "new line " + strings.Repeat("x", 200) + "\n"} {
		if err := os.WriteFile(filepath.Join(workdir, "wide.txt"), []byte(body), 0600); err != nil {
			t.Fatalf("write wide.txt: %v", err)
		}
		if _, err := git.ExecGit(workdir, []string{"add", "wide.txt"}); err != nil {
			t.Fatalf("git add: %v", err)
		}
		var err error
		if hash, err = git.CreateCommit(workdir, git.CommitOptions{Message: "Change wide.txt"}); err != nil {
			t.Fatalf("CreateCommit: %v", err)
		}
	}
	return hash
}

// isWrapped reports whether the text of a wide line fills more than one rendered line.
func isWrapped(out, text string) bool {
	n := 0
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, text) {
			n++
		}
	}
	return n > 1
}

// hasLineWith reports whether one rendered line holds both texts, as a row of the split layout does.
func hasLineWith(out, left, right string) bool {
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, left) && strings.Contains(line, right) {
			return true
		}
	}
	return false
}

// commitTwoFiles adds a commit touching two files and returns its hash.
func commitTwoFiles(t *testing.T, workdir string) string {
	t.Helper()
	for _, name := range []string{"alpha.txt", "beta.txt"} {
		if err := os.WriteFile(filepath.Join(workdir, name), []byte(name+" body\n"), 0600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	if _, err := git.ExecGit(workdir, []string{"add", "alpha.txt", "beta.txt"}); err != nil {
		t.Fatalf("git add: %v", err)
	}
	hash, err := git.CreateCommit(workdir, git.CommitOptions{Message: "Add two files"})
	if err != nil {
		t.Fatalf("CreateCommit: %v", err)
	}
	return hash
}

// cursorLine returns the rendered line carrying the diff cursor indicator.
func cursorLine(out string) string {
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "▌") {
			return line
		}
	}
	return ""
}
