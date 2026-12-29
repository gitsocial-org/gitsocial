// display_test.go - Content rendering verification for each TUI view
package test

import (
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

func TestDisplay(t *testing.T) {
	f := getFixture(t)
	h := New(t, f.Workdir, f.CacheDir)

	t.Run("Timeline", func(t *testing.T) {
		h.Navigate("/social/timeline")
		out := h.Rendered()
		assertNotEmpty(t, out)
		assertFitsTerminal(t, h)
		assertContains(t, out, "Alice")
		assertContains(t, out, "Timeline")
	})
	t.Run("Search", func(t *testing.T) {
		h.Navigate("/search")
		assertNotEmpty(t, h.Rendered())
		assertFitsTerminal(t, h)
	})
	t.Run("MyRepository", func(t *testing.T) {
		assertRendersItem(t, h, tuicore.Location{Path: "/social/repository"}, f.MemoSubject, f.EditedMemoSubj)
		assertFitsTerminal(t, h)
	})
	t.Run("Board", func(t *testing.T) {
		h.Navigate("/pm/board")
		out := h.Rendered()
		assertNotEmpty(t, out)
		assertFitsTerminal(t, h)
		assertContains(t, out, "Board")
	})
	t.Run("IssuesList", func(t *testing.T) {
		h.Navigate("/pm/issues")
		out := h.Rendered()
		assertNotEmpty(t, out)
		assertFitsTerminal(t, h)
		assertContains(t, out, f.IssueSubject)
	})
	t.Run("Milestones", func(t *testing.T) {
		h.Navigate("/pm/milestones")
		out := h.Rendered()
		assertNotEmpty(t, out)
		assertFitsTerminal(t, h)
		assertContains(t, out, f.MilestoneTitle)
	})
	t.Run("Sprints", func(t *testing.T) {
		h.Navigate("/pm/sprints")
		out := h.Rendered()
		assertNotEmpty(t, out)
		assertFitsTerminal(t, h)
		assertContains(t, out, f.SprintTitle)
	})
	t.Run("PRList", func(t *testing.T) {
		h.Navigate("/review/prs")
		out := h.Rendered()
		assertNotEmpty(t, out)
		assertFitsTerminal(t, h)
		assertContains(t, out, f.PRSubject)
	})
	t.Run("ReleasesList", func(t *testing.T) {
		h.Navigate("/release/list")
		out := h.Rendered()
		assertNotEmpty(t, out)
		assertFitsTerminal(t, h)
		assertContains(t, out, f.ReleaseSubject)
	})
	t.Run("Notifications", func(t *testing.T) {
		// The fork's cross-repo edit of the workspace issue is the seeded event.
		assertRendersItem(t, h, tuicore.Location{Path: "/notifications"}, "Bob edited your item", "bob/repo")
		assertFitsTerminal(t, h)
		// M is a reserved sidebar letter; the footer shows the view's read all on request.
		assertContains(t, stripANSI(h.Rendered()), "M:read all")
	})
	t.Run("Memos", func(t *testing.T) {
		assertRendersItem(t, h, tuicore.Location{Path: "/memo/list"},
			f.MemoSubject, f.MemoBody, f.MemoLabel, f.EditedMemoSubj, "[project]")
		assertFitsTerminal(t, h)
	})
	t.Run("ProjectMemos", func(t *testing.T) {
		assertRendersItem(t, h, tuicore.Location{Path: "/memo/project"}, f.MemoSubject, f.EditedMemoSubj)
		assertFitsTerminal(t, h)
	})
	t.Run("MemoDetail", func(t *testing.T) {
		assertRendersItem(t, h, tuicore.LocMemoDetail(f.MemoID), f.MemoSubject, f.MemoBody, f.MemoLabel)
		assertFitsTerminal(t, h)
	})
	t.Run("MemoHistory", func(t *testing.T) {
		assertRendersItem(t, h, tuicore.LocMemoHistory(f.EditedMemoID), f.EditedMemoSubj, "2 versions")
		assertFitsTerminal(t, h)
	})
	t.Run("MemoInherits", func(t *testing.T) {
		assertRendersItem(t, h, tuicore.Location{Path: "/memo/inherits"}, string(f.InheritURL))
		assertFitsTerminal(t, h)
	})
	t.Run("Forks", func(t *testing.T) {
		// The view renders fork URLs without the scheme.
		assertRendersItem(t, h, tuicore.LocForks, "Forks (1)", strings.TrimPrefix(string(f.ForkURL), "https://"))
		assertFitsTerminal(t, h)
	})
	t.Run("Settings", func(t *testing.T) {
		h.Navigate("/settings")
		out := h.Rendered()
		assertNotEmpty(t, out)
		assertFitsTerminal(t, h)
		assertContains(t, out, "Settings")
	})
	t.Run("Site", func(t *testing.T) {
		h.Navigate("/config/site")
		out := h.Rendered()
		assertNotEmpty(t, out)
		assertFitsTerminal(t, h)
		assertContains(t, out, "Site")
		assertContains(t, out, "title")
		assertContains(t, out, "accent")
		assertContains(t, out, "favicon")
	})
	t.Run("Cache", func(t *testing.T) {
		h.Navigate("/cache")
		out := h.Rendered()
		assertNotEmpty(t, out)
		assertFitsTerminal(t, h)
		assertContains(t, out, "Cache")
	})
	t.Run("Help", func(t *testing.T) {
		h.Navigate("/help")
		out := h.Rendered()
		assertNotEmpty(t, out)
		assertFitsTerminal(t, h)
		assertContains(t, out, "Help")
	})
}

// TestPRDetail_detailReader checks that the detail view shows the review summary of an approved pull request and the merge author of a merged one, which only review.GetPRDetail fills.
func TestPRDetail_detailReader(t *testing.T) {
	f := getFixture(t)
	h := New(t, f.Workdir, f.CacheDir)
	assertRendersItem(t, h, tuicore.LocReviewPRDetail(f.PRID), f.PRSubject, "1 approved, 0 changes requested, 0 pending")
	merged := review.GetPullRequests(gitmsg.Workspace{}, gitmsg.ReadWorkspace(f.Workdir).RepoURL, review.ReviewBranch, []string{string(review.PRStateMerged)}, "", 10)
	if !merged.Success || len(merged.Data) == 0 {
		t.Fatalf("no merged pull request in the fixture")
	}
	assertRendersItem(t, h, tuicore.LocReviewPRDetail(merged.Data[0].ID), "Merged by")
}

// TestDisplay_carriageReturnOfAnAuthor: an author name with a carriage return shows in the frame with no carriage return.
func TestDisplay_carriageReturnOfAnAuthor(t *testing.T) {
	f := SetupFixture(t)
	configureIdentityPanic(f.Workdir, "Mallory\rForged row", "mallory@example.test")
	h := New(t, f.Workdir, f.CacheDir)
	h.SetNavigationSync(true)
	h.Navigate("/settings")
	const content = "A post of Mallory"
	commitOutsidePost(t, f.Workdir, content)
	h.Navigate("/social/timeline")
	out := h.Rendered()
	assertContains(t, out, content)
	if strings.Contains(out, "\r") {
		t.Errorf("timeline frame holds a carriage return:\n%q", out)
	}
	assertContains(t, out, "Mallory")
	assertContains(t, out, "Forged row")
}
