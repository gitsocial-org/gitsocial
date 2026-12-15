// util_router_test.go - Tests for navigation router and location utilities
package tuicore

import (
	"testing"
)

func TestLocation_Param(t *testing.T) {
	loc := Location{Path: "/test", Params: map[string]string{"key": "value"}}
	if got := loc.Param("key"); got != "value" {
		t.Errorf("Param(key) = %q, want %q", got, "value")
	}
	if got := loc.Param("missing"); got != "" {
		t.Errorf("Param(missing) = %q, want empty", got)
	}
}

func TestLocation_Param_nilParams(t *testing.T) {
	loc := Location{Path: "/test"}
	if got := loc.Param("key"); got != "" {
		t.Errorf("Param(nil map) = %q, want empty", got)
	}
}

func TestLocation_Is(t *testing.T) {
	loc := Location{Path: "/social/timeline"}
	if !loc.Is("/social/timeline") {
		t.Error("Is() should match exact path")
	}
	if loc.Is("/social/detail") {
		t.Error("Is() should not match different path")
	}
}

func TestRouter_Push(t *testing.T) {
	r := NewRouter(Location{Path: "/start"})
	if r.Location().Path != "/start" {
		t.Errorf("initial path = %q", r.Location().Path)
	}

	r.push(Location{Path: "/second"}, nil)
	if r.Location().Path != "/second" {
		t.Errorf("after push path = %q", r.Location().Path)
	}
}

func TestRouter_Back(t *testing.T) {
	r := NewRouter(Location{Path: "/start"})
	r.push(Location{Path: "/second"}, nil)
	r.push(Location{Path: "/third"}, nil)

	if _, ok := r.back(); !ok {
		t.Error("back() should return true")
	}
	if r.Location().Path != "/second" {
		t.Errorf("after first back = %q, want /second", r.Location().Path)
	}

	if _, ok := r.back(); !ok {
		t.Error("back() should return true")
	}
	if r.Location().Path != "/start" {
		t.Errorf("after second back = %q, want /start", r.Location().Path)
	}

	if _, ok := r.back(); ok {
		t.Error("back() should return false when no history")
	}
}

func TestRouter_Replace(t *testing.T) {
	r := NewRouter(Location{Path: "/start"})
	r.push(Location{Path: "/second"}, nil)
	r.Replace(Location{Path: "/replaced"})

	if r.Location().Path != "/replaced" {
		t.Errorf("after replace = %q", r.Location().Path)
	}

	// Back should go to /start, not /second
	r.back()
	if r.Location().Path != "/start" {
		t.Errorf("after back = %q, want /start", r.Location().Path)
	}
}

func TestRouter_Back_empty(t *testing.T) {
	r := NewRouter(Location{Path: "/start"})
	if _, ok := r.back(); ok {
		t.Error("back() should return false with no history")
	}
	if r.Location().Path != "/start" {
		t.Errorf("path should not change, got %q", r.Location().Path)
	}
}

// TestState_backRestoresTheSourceOfTheEntry: a push saves the source of the present location with the history entry, and a back restores it; an entry with no source keeps the present one.
func TestState_backRestoresTheSourceOfTheEntry(t *testing.T) {
	s := &State{Router: NewRouter(LocTimeline)}
	timeline := &SourceContext{Path: LocTimeline.Path, Index: 2, Total: 9}
	s.Push(LocDetail("a"), timeline)
	s.Router.Replace(LocDetail("b"))
	if s.DetailSource != timeline {
		t.Fatalf("a replace of left or right changed the source to %v", s.DetailSource)
	}
	s.Push(LocCommitDiff("c"), nil)
	if s.DetailSource != nil {
		t.Fatalf("a push with no source has the source %v", s.DetailSource)
	}
	s.Back()
	if s.DetailSource != timeline || s.Router.Location().Param("postID") != "b" {
		t.Fatalf("back to the detail: source %v at %v, want the timeline at b", s.DetailSource, s.Router.Location())
	}
	issues := &SourceContext{Path: "/pm/issues", Index: 1, Total: 3}
	s.Push(Location{Path: "/pm/issues"}, nil)
	s.Push(LocPMIssueDetail("i"), issues)
	s.Back()
	if s.DetailSource != issues {
		t.Fatalf("back to a list with no saved source: source %v, want the issues of the detail", s.DetailSource)
	}
	s.Push(LocPMIssueDetail("j"), &SourceContext{Path: "/pm/issues", Index: 2, Total: 3})
	s.Back()
	s.Back()
	if s.DetailSource != timeline || s.Router.Location().Param("postID") != "b" {
		t.Fatalf("back to the first detail: source %v at %v, want the timeline at b", s.DetailSource, s.Router.Location())
	}
	s.Replace(LocTimeline, nil)
	s.Push(LocDetail("d"), nil)
	s.Back()
	if s.DetailSource != nil {
		t.Fatalf("a replace with no source left the source %v in the history", s.DetailSource)
	}
	s.Back()
	if !s.Router.Location().Is(LocTimeline.Path) {
		t.Fatalf("back with no history is at %v, want the timeline", s.Router.Location())
	}
}

func TestLocDetail(t *testing.T) {
	loc := LocDetail("abc123")
	if loc.Path != "/social/detail" {
		t.Errorf("Path = %q", loc.Path)
	}
	if loc.Param("postID") != "abc123" {
		t.Errorf("postID = %q", loc.Param("postID"))
	}
}

func TestLocRepository(t *testing.T) {
	loc := LocRepository("https://github.com/user/repo", "main")
	if loc.Path != "/social/repository" {
		t.Errorf("Path = %q", loc.Path)
	}
	if loc.Param("url") != "https://github.com/user/repo" {
		t.Errorf("url = %q", loc.Param("url"))
	}
	if loc.Param("branch") != "main" {
		t.Errorf("branch = %q", loc.Param("branch"))
	}
}

func TestLocRepository_noBranch(t *testing.T) {
	loc := LocRepository("https://github.com/user/repo", "")
	if loc.Param("branch") != "" {
		t.Errorf("branch = %q, want empty", loc.Param("branch"))
	}
}

func TestLocSearchQuery(t *testing.T) {
	loc := LocSearchQuery("hello world")
	if loc.Path != "/search" {
		t.Errorf("Path = %q", loc.Path)
	}
	if loc.Param("q") != "hello world" {
		t.Errorf("q = %q", loc.Param("q"))
	}
}

func TestLocPMIssueDetail(t *testing.T) {
	loc := LocPMIssueDetail("issue123")
	if loc.Path != "/pm/issue" {
		t.Errorf("Path = %q", loc.Path)
	}
	if loc.Param("issueID") != "issue123" {
		t.Errorf("issueID = %q", loc.Param("issueID"))
	}
}

func TestLocReviewPRDetail(t *testing.T) {
	loc := LocReviewPRDetail("pr456")
	if loc.Path != "/review/pr" {
		t.Errorf("Path = %q", loc.Path)
	}
	if loc.Param("prID") != "pr456" {
		t.Errorf("prID = %q", loc.Param("prID"))
	}
}

func TestLocReviewFeedbackInline(t *testing.T) {
	loc := LocReviewFeedbackInline("pr1", "main.go", 10, 15, "abc")
	if loc.Path != "/review/feedback" {
		t.Errorf("Path = %q", loc.Path)
	}
	if loc.Param("file") != "main.go" {
		t.Errorf("file = %q", loc.Param("file"))
	}
	if loc.Param("oldLine") != "10" {
		t.Errorf("oldLine = %q", loc.Param("oldLine"))
	}
	if loc.Param("newLine") != "15" {
		t.Errorf("newLine = %q", loc.Param("newLine"))
	}
}

// TestRouter_NavItemID_tags maps the workspace tags to their nav item and a remote's tags to the timeline.
func TestRouter_NavItemID_tags(t *testing.T) {
	r := NewRouter(LocRepoTags(""))
	if got := r.NavItemID(); got != "social.tags" {
		t.Errorf("workspace tags nav item = %q, want social.tags", got)
	}
	r.Replace(LocRepoTags("https://example.com/user/repo"))
	if got := r.NavItemID(); got != "social.timeline" {
		t.Errorf("remote tags nav item = %q, want social.timeline", got)
	}
}

func TestRouter_NavItemID_branches(t *testing.T) {
	r := NewRouter(LocRepoBranches(""))
	if got := r.NavItemID(); got != "social.branches" {
		t.Errorf("workspace branches nav item = %q, want social.branches", got)
	}
	r.Replace(LocRepoBranches("https://example.com/user/repo"))
	if got := r.NavItemID(); got != "social.timeline" {
		t.Errorf("remote branches nav item = %q, want social.timeline", got)
	}
	r.Replace(LocMyRepo)
	if got := r.NavItemID(); got != "social.myrepo" {
		t.Errorf("my repository nav item = %q, want social.myrepo", got)
	}
}
