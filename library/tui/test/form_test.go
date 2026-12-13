// form_test.go - Form submit flows
package test

import (
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// TestMilestoneFormCreates submits the new-milestone form and expects the milestone detail view.
func TestMilestoneFormCreates(t *testing.T) {
	f := SetupFixture(t)
	h := New(t, f.Workdir, f.CacheDir)

	h.Navigate("/pm/new-milestone")
	if h.CurrentPath() != "/pm/new-milestone" {
		t.Fatalf("expected /pm/new-milestone, got %q", h.CurrentPath())
	}
	h.SendKeys(strings.Split("Beta cut", "")...)
	submitForm(h)

	if h.CurrentPath() != "/pm/milestone" {
		t.Fatalf("after submit: path = %q, want /pm/milestone\n%s", h.CurrentPath(), rendered(h))
	}
	assertContains(t, h.Rendered(), "Beta cut")
}

// TestSprintFormCreates submits the new-sprint form and expects the sprint detail view.
func TestSprintFormCreates(t *testing.T) {
	f := SetupFixture(t)
	h := New(t, f.Workdir, f.CacheDir)

	h.Navigate("/pm/new-sprint")
	if h.CurrentPath() != "/pm/new-sprint" {
		t.Fatalf("expected /pm/new-sprint, got %q", h.CurrentPath())
	}
	h.SendKeys(strings.Split("Sprint 42", "")...)
	h.SendKeys("tab", "tab")
	h.SendKeys(strings.Split("2026-01-01", "")...)
	h.SendKey("tab")
	h.SendKeys(strings.Split("2026-01-14", "")...)
	submitForm(h)

	if h.CurrentPath() != "/pm/sprint" {
		t.Fatalf("after submit: path = %q, want /pm/sprint\n%s", h.CurrentPath(), rendered(h))
	}
	assertContains(t, h.Rendered(), "Sprint 42")
}

// TestPMFormDates_fieldMessage keeps the milestone form and the sprint form open with the message of the field validator, beside the keys of the form, at a date field that is not valid.
func TestPMFormDates_fieldMessage(t *testing.T) {
	f := SetupFixture(t)
	due := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	dated := pm.CreateMilestone(gitmsg.ReadWorkspace(f.Workdir), "Dated milestone", "", pm.CreateMilestoneOptions{Due: &due})
	if !dated.Success {
		t.Fatal(dated.Error.Message)
	}
	type key = []string
	typed := func(s string) key { return strings.Split(s, "") }
	clear := key{"end"}
	for i := 0; i < len("2026-03-01"); i++ {
		clear = append(clear, "backspace")
	}
	cases := []struct {
		name string
		loc  tuicore.Location
		keys [][]string
		want string
	}{
		{"milestone due", tuicore.Location{Path: "/pm/new-milestone"}, [][]string{typed("Dated"), {"tab", "tab"}, typed("next friday")}, "invalid due date"},
		{"cleared due", tuicore.LocPMEditMilestone(dated.Data.ID), [][]string{{"tab", "tab"}, clear}, "due date cannot be cleared"},
		{"sprint start empty", tuicore.Location{Path: "/pm/new-sprint"}, [][]string{typed("Dated"), {"tab", "tab"}}, "start date is required"},
		{"sprint start", tuicore.Location{Path: "/pm/new-sprint"}, [][]string{typed("Dated"), {"tab", "tab"}, typed("1/2/2026")}, "invalid start date"},
		{"sprint end", tuicore.Location{Path: "/pm/new-sprint"}, [][]string{typed("Dated"), {"tab", "tab"}, typed("2026-01-01"), {"tab"}, typed("soon")}, "invalid end date"},
	}
	for _, tc := range cases {
		h := New(t, f.Workdir, f.CacheDir)
		h.SetSize(200, 40)
		h.NavigateTo(tc.loc)
		for _, keys := range tc.keys {
			h.SendKeys(keys...)
		}
		submitForm(h)
		if h.CurrentPath() != tc.loc.Path {
			t.Errorf("%s: path = %q, want the form", tc.name, h.CurrentPath())
		}
		assertFieldMessage(t, h, tc.name, tc.want)
	}
}

// assertFieldMessage checks that the message stands beside the keys of the form, where a field validator puts it, and not alone in the status line of a refused submit.
func assertFieldMessage(t *testing.T, h *Harness, name, want string) {
	t.Helper()
	out := rendered(h)
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, want) && strings.Contains(line, "esc:cancel") {
			return
		}
	}
	t.Errorf("%s: no line with %q beside the keys of the form:\n%s", name, want, out)
}

// submitForm tabs past every field to the submit button and presses it; the button ignores the extra tabs.
func submitForm(h *Harness) {
	for i := 0; i < 8; i++ {
		h.SendKey("tab")
	}
	h.SendKey("enter")
}

// TestPostEditForm_failedReadGoesBack: the edit form of a post that cannot be read shows the error and goes back, so a typed body cannot write an edit with no labels.
func TestPostEditForm_failedReadGoesBack(t *testing.T) {
	f := SetupFixture(t)
	h := New(t, f.Workdir, f.CacheDir)
	before := gitOut(t, f.Workdir, "rev-list", "--count", "--all")
	h.NavigateTo(tuicore.LocSocialPostForm("edit", "#commit:0123456789ab"))
	if h.CurrentPath() == "/social/post-form" {
		h.SendKeys(strings.Split("typed body", "")...)
		submitForm(h)
		t.Errorf("the edit form of a post that cannot be read stays open")
	}
	if after := gitOut(t, f.Workdir, "rev-list", "--count", "--all"); after != before {
		t.Errorf("commits = %s after the form, want %s", after, before)
	}
	assertContains(t, h.Rendered(), "post not found")
}

// TestCommentForm_targetShowsTheNewCount: after a comment on a post and a reply to a comment through the form, the detail and the timeline show the new comment count of each target.
func TestCommentForm_targetShowsTheNewCount(t *testing.T) {
	f := SetupFixture(t)
	h := New(t, f.Workdir, f.CacheDir)
	h.Navigate("/social/timeline")
	h.NavigateTo(tuicore.LocDetail(f.PostID))
	assertCardCount(t, h, "detail before", f.EditedContent, "↩ 1")
	h.SendKey("c")
	h.SendKeys(strings.Split("First new comment", "")...)
	submitForm(h)
	if h.CurrentPath() != "/social/detail" {
		t.Fatalf("after the comment: path = %q, want /social/detail", h.CurrentPath())
	}
	assertCardCount(t, h, "detail after the comment", f.EditedContent, "↩ 2")
	h.SendKey("esc")
	assertCardCount(t, h, "timeline after the comment", f.EditedContent, "↩ 2")
	h.NavigateTo(tuicore.LocDetail(f.PostID))
	h.SendKey("j")
	h.SendKey("c")
	h.SendKeys(strings.Split("A reply", "")...)
	submitForm(h)
	if h.CurrentPath() != "/social/detail" {
		t.Fatalf("after the reply: path = %q, want /social/detail", h.CurrentPath())
	}
	assertCardCount(t, h, "detail after the reply", f.CommentContent, "↩ 1")
	assertCardCount(t, h, "detail after the reply", f.EditedContent, "↩ 3")
	h.SendKey("esc")
	assertCardCount(t, h, "timeline after the reply", f.CommentContent, "↩ 1")
	assertCardCount(t, h, "timeline after the reply", f.EditedContent, "↩ 3")
}

// assertCardCount checks the header line above the first line with the content for the count.
func assertCardCount(t *testing.T, h *Harness, name, content, count string) {
	t.Helper()
	lines := strings.Split(rendered(h), "\n")
	for i := 1; i < len(lines); i++ {
		if strings.Contains(lines[i], content) {
			if !strings.Contains(lines[i-1], "· "+count+" ·") {
				t.Errorf("%s: header of %q = %q, want %q", name, content, strings.TrimSpace(lines[i-1]), count)
			}
			return
		}
	}
	t.Errorf("%s: no line with %q:\n%s", name, content, rendered(h))
}
