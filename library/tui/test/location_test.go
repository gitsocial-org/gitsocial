// location_test.go - The state of a view belongs to the location that it shows
package test

import (
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/memo"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

// locationRow opens a, makes state with the keys, and then opens b of the same view.
type locationRow struct {
	name string
	a, b tuicore.Location
	keys []string
}

// routesWithNoLocationRow names each route that has no row of the table, with the reason.
var routesWithNoLocationRow = map[string]string{
	"/social/timeline":           "no parameter",
	"/notifications":             "no parameter",
	"/social/my-repository":      "no parameter",
	"/memo/list":                 "no parameter",
	"/memo/personal":             "no parameter",
	"/memo/inherited":            "no parameter",
	"/memo/project":              "no parameter",
	"/memo/session":              "no parameter",
	"/memo/inherits":             "no parameter",
	"/pm/board":                  "no parameter",
	"/pm/config":                 "no parameter",
	"/release/list":              "no parameter",
	"/review/prs":                "no parameter",
	"/social/changes":            "no parameter",
	"/social/followers":          "no parameter",
	"/search/help":               "no parameter",
	"/help":                      "no parameter",
	"/errorlog":                  "no parameter",
	"/settings":                  "no parameter",
	"/cache":                     "no parameter",
	"/config/forks":              "no parameter",
	"/config/site":               "no parameter",
	"/config/identity":           "no parameter",
	"/pm/new-milestone":          "no parameter",
	"/pm/new-sprint":             "no parameter",
	"/release/new":               "no parameter",
	"/review/new-pr":             "no parameter",
	"/social/commit-form":        "a parameter of the count of the files only, which the form shows",
	"/social/thread":             "the thread of a post is the post view, which the /social/detail rows hold",
	"/pm/milestone/history":      "the history view of the /pm/issue/history row, under another route",
	"/pm/sprint/history":         "the history view of the /pm/issue/history row, under another route",
	"/release/history":           "the history view of the /pm/issue/history row, under another route",
	"/review/pr/history":         "the history view of the /pm/issue/history row, under another route",
	"/memo/history":              "the history view of the /pm/issue/history row, under another route",
	"/social/history":            "the history view of the /pm/issue/history row, under another route",
	"/pm/milestone/history/diff": "the history diff view of the /pm/issue/history/diff row, under another route",
	"/pm/sprint/history/diff":    "the history diff view of the /pm/issue/history/diff row, under another route",
	"/release/history/diff":      "the history diff view of the /pm/issue/history/diff row, under another route",
	"/review/pr/history/diff":    "the history diff view of the /pm/issue/history/diff row, under another route",
	"/memo/history/diff":         "the history diff view of the /pm/issue/history/diff row, under another route",
	"/social/history/diff":       "the history diff view of the /pm/issue/history/diff row, under another route",
}

// TestViews_secondLocationEqualsAFirst opens location A, makes state with keys, opens location B of the same view, and compares the frame with B opened first in a new app.
func TestViews_secondLocationEqualsAFirst(t *testing.T) {
	fullTierOnly(t)
	f := SetupFixture(t)
	ws := func() gitmsg.Workspace { return gitmsg.ReadWorkspace(f.Workdir) }
	must := func(ok bool, what string) {
		t.Helper()
		if !ok {
			t.Fatalf("seed: %s", what)
		}
	}
	for _, target := range []string{f.IssueID, f.MilestoneID, f.SprintID, f.ReleaseID, f.MemoID, f.PRID, f.PostID} {
		for _, text := range []string{"First location comment", "Second location comment"} {
			must(social.CreateComment(ws(), target, text, nil).Success, "comment")
		}
	}
	issueB := pm.CreateIssue(ws(), "Second issue of the location test", "Body of B", pm.CreateIssueOptions{})
	must(issueB.Success, "issue")
	subject := "Second issue of the location test, edited"
	must(pm.UpdateIssue(ws(), issueB.Data.ID, pm.UpdateIssueOptions{Subject: &subject}).Success, "issue edit")
	milestoneB := pm.CreateMilestone(ws(), "Second milestone of the location test", "", pm.CreateMilestoneOptions{})
	must(milestoneB.Success, "milestone")
	sprintB := pm.CreateSprint(ws(), "Second sprint of the location test", "", pm.CreateSprintOptions{State: pm.SprintStatePlanned})
	must(sprintB.Success, "sprint")
	releaseB := release.CreateRelease(ws(), "Second release of the location test", "", release.CreateReleaseOptions{Tag: "v4.0.0", Version: "4.0.0"})
	must(releaseB.Success, "release")
	memoB := memo.CreateMemo(ws(), "Second memo of the location test", "Body of B", memo.CreateMemoOptions{Tier: memo.TierProject})
	must(memoB.Success, "memo")
	prB := review.CreatePR(ws(), "Second pull request of the location test", "", review.CreatePROptions{Base: "main", Head: "main"})
	must(prB.Success, "pull request")
	postB := social.CreatePost(ws(), "Second post of the location test", nil)
	must(postB.Success, "post")
	must(social.CreateList(ws(), "reading", "Reading").Success, "list")
	must(social.CreateList(ws(), "watching", "Watching").Success, "list")
	for _, url := range []string{fixtureForkURL, "https://github.com/carol/atlas", "https://github.com/carol/zephyr"} {
		res, _ := social.AddRepositoryToList(ws(), "reading", url, "main", false)
		must(res.Success, "list member")
	}
	must(memo.InitSession(ws(), "second-session").Success, "session")
	must(memo.CreateMemo(ws(), "Second memo of the session", "", memo.CreateMemoOptions{Tier: memo.TierSession}).Success, "session memo")
	gitOut(t, f.Workdir, "tag", "v0.9.0", "main")
	gitOut(t, f.Workdir, "tag", "v0.9.1", "main")
	must(cache.ReplaceExternalRepoLists("https://example.com/dave/repo", []cache.ExternalRepoList{{ListID: "a", Name: "Picks a"}, {ListID: "b", Name: "Picks b"}}) == nil, "external list")
	must(cache.UpdateRepositoryLastFetch(fixtureForkURL) == nil, "last fetch")
	commitA := commitTwoFiles(t, f.Workdir)
	commitB := strings.TrimSpace(gitOut(t, f.Workdir, "rev-parse", commitA+"~1"))
	seedPRChange(t, f.Workdir, f.PRID)
	fork := protocol.RepoID(fixtureForkURL)
	missingPost := "https://github.com/user/repo#commit:000000000000@gitmsg/social"
	details := []struct {
		name string
		loc  func(string) tuicore.Location
		a, b string
	}{
		{"issue", tuicore.LocPMIssueDetail, f.IssueID, issueB.Data.ID},
		{"milestone", tuicore.LocPMMilestoneDetail, f.MilestoneID, milestoneB.Data.ID},
		{"sprint", tuicore.LocPMSprintDetail, f.SprintID, sprintB.Data.ID},
		{"release", tuicore.LocReleaseDetail, f.ReleaseID, releaseB.Data.ID},
		{"memo", tuicore.LocMemoDetail, f.MemoID, memoB.Data.ID},
		{"pull request", tuicore.LocReviewPRDetail, f.PRID, prB.Data.ID},
		{"post", tuicore.LocDetail, f.PostID, postB.Data.ID},
	}
	rows := make([]locationRow, 0, 4*len(details))
	for _, d := range details {
		rows = append(rows,
			locationRow{d.name + ", the last row in raw mode", d.loc(d.a), d.loc(d.b), []string{"end", "v"}},
			locationRow{d.name + ", a search", d.loc(d.a), d.loc(d.b), []string{"/", "o", "enter"}},
			locationRow{d.name + ", a confirm", d.loc(d.a), d.loc(d.b), []string{confirmKey(d.name)}},
		)
	}
	rows = append(rows, locationRow{"post, the search input", tuicore.LocDetail(f.PostID), tuicore.LocDetail(postB.Data.ID), []string{"/", "o"}})
	for _, path := range []string{"/pm/issues", "/pm/milestones", "/pm/sprints"} {
		forkList := tuicore.Location{Path: path, Params: map[string]string{"url": fixtureForkURL}}
		rows = append(rows,
			locationRow{path + ", all states", tuicore.Location{Path: path}, forkList, []string{"F"}},
			locationRow{path + ", mine", tuicore.Location{Path: path}, forkList, []string{"m"}},
		)
	}
	rows = append(rows,
		locationRow{"post, an error of the load", tuicore.LocDetail(missingPost), tuicore.LocDetail(postB.Data.ID), nil},
		locationRow{"commit diff", tuicore.LocCommitDiff(commitA), tuicore.LocCommitDiff(commitB), []string{"tab", "enter", "j"}},
		locationRow{"pull request diff", tuicore.LocReviewDiff(f.PRID), tuicore.LocReviewDiff(prB.Data.ID), []string{"enter", "j", "j"}},
		locationRow{"interdiff", tuicore.LocReviewInterdiff(f.PRID), tuicore.LocReviewInterdiff(prB.Data.ID), []string{"j", "j"}},
		locationRow{"history", tuicore.LocPMIssueHistory(f.IssueID), tuicore.LocPMIssueHistory(issueB.Data.ID), []string{"down", "enter"}},
		locationRow{"history diff", tuicore.LocPMIssueHistoryDiff(f.IssueID, "", ""), tuicore.LocPMIssueHistoryDiff(issueB.Data.ID, "", ""), []string{"j", "j"}},
		locationRow{"sbom", tuicore.LocReleaseSBOM(f.ReleaseID), tuicore.LocReleaseSBOM(releaseB.Data.ID), nil},
		locationRow{"repository", tuicore.LocRepository("", ""), tuicore.LocRepository(fork, ""), []string{"down", "down"}},
		locationRow{"repository, the last fetch of another repository", tuicore.LocRepository(fork, ""), tuicore.LocRepository("https://github.com/carol/atlas", ""), nil},
		locationRow{"repository, a search", tuicore.LocRepository("", ""), tuicore.LocRepository(fork, ""), []string{"/", "o"}},
		locationRow{"branches", tuicore.LocRepoBranches(""), tuicore.LocRepoBranches(fork), []string{"down", "down"}},
		locationRow{"tags", tuicore.LocRepoTags(""), tuicore.LocRepoTags(fork), []string{"down"}},
		locationRow{"code", tuicore.LocRepoCode("", "", "", 0, 0), tuicore.LocRepoCode("", "", "alpha.txt", 0, 0), []string{"down", "down"}},
		locationRow{"explore", tuicore.LocExploreRelated(""), tuicore.LocExploreRelated(fork), []string{"down"}},
		locationRow{"lists of a repository", tuicore.LocRepoLists("https://example.com/dave/repo"), tuicore.LocRepoLists(fork), []string{"down"}},
		locationRow{"analytics", tuicore.LocAnalytics, tuicore.LocAnalyticsRepo(fork), []string{"j", "j", "j"}},
		locationRow{"list posts", tuicore.LocList("reading"), tuicore.LocList("watching"), []string{"/", "o"}},
		locationRow{"list repositories", tuicore.LocListRepos("reading"), tuicore.LocListRepos("watching"), []string{"down"}},
		locationRow{"list repositories, a list that is gone", tuicore.LocListRepos("reading"), tuicore.LocListRepos("gone"), []string{"down"}},
		locationRow{"list repositories, the add form", tuicore.LocListRepos("reading"), tuicore.LocListRepos("watching"), []string{"a", "t"}},
		locationRow{"lists", tuicore.LocLists, tuicore.LocListsWithRepo("https://github.com/carol/atlas"), []string{"down"}},
		locationRow{"search", tuicore.LocSearchQuery("dark"), tuicore.LocSearchQuery("hello"), []string{"down"}},
		locationRow{"config", tuicore.LocConfig("social"), tuicore.LocConfig("pm"), []string{"down"}},
		locationRow{"session memos", tuicore.LocMemoSessionItems(fixtureSessionID), tuicore.LocMemoSessionItems("second-session"), []string{"down"}},
		locationRow{"issue form", tuicore.LocPMEditIssue(f.IssueID), tuicore.LocPMEditIssue(issueB.Data.ID), []string{"x"}},
		locationRow{"sub-issue form", tuicore.LocPMNewSubIssue(f.IssueID), tuicore.LocPMNewSubIssue(issueB.Data.ID), []string{"x"}},
		locationRow{"milestone form", tuicore.LocPMEditMilestone(f.MilestoneID), tuicore.LocPMEditMilestone(milestoneB.Data.ID), []string{"x"}},
		locationRow{"sprint form", tuicore.LocPMEditSprint(f.SprintID), tuicore.LocPMEditSprint(sprintB.Data.ID), []string{"x"}},
		locationRow{"release form", tuicore.LocReleaseEdit(f.ReleaseID), tuicore.LocReleaseEdit(releaseB.Data.ID), []string{"x"}},
		locationRow{"pull request form", tuicore.LocReviewEditPR(f.PRID), tuicore.LocReviewEditPR(prB.Data.ID), []string{"x"}},
		locationRow{"feedback form", tuicore.LocReviewFeedback(f.PRID, ""), tuicore.LocReviewFeedback(prB.Data.ID, ""), []string{"x"}},
		locationRow{"post form", tuicore.LocSocialPostForm("comment", f.PostID), tuicore.LocSocialPostForm("comment", postB.Data.ID), []string{"x"}},
		locationRow{"memo form", tuicore.Location{Path: "/memo/edit", Params: map[string]string{"memoID": f.MemoID}}, tuicore.Location{Path: "/memo/edit", Params: map[string]string{"memoID": memoB.Data.ID}}, []string{"x"}},
		locationRow{"memo create form", tuicore.LocMemoNew("project"), tuicore.LocMemoNew("personal"), []string{"x"}},
	)
	covered := map[string]bool{}
	first := map[string]string{}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			covered[row.a.Path] = true
			key := row.b.Key()
			want, ok := first[key]
			if !ok {
				fresh := New(t, f.Workdir, f.CacheDir)
				fresh.NavigateTo(row.b)
				want = frameOfTheView(fresh.Rendered())
				first[key] = want
			}
			h := New(t, f.Workdir, f.CacheDir)
			h.NavigateTo(row.a)
			before := frameOfTheView(h.Rendered())
			if len(row.keys) > 0 {
				h.SendKeys(row.keys...)
				if frameOfTheView(h.Rendered()) == before {
					t.Fatalf("the keys %v changed no line, so the row tests nothing:\n%s", row.keys, before)
				}
			}
			h.NavigateTo(row.b)
			if got := frameOfTheView(h.Rendered()); got != want {
				t.Errorf("B after A differs from B first\nlines of B after A that B first does not have:\n%s\nlines of B first that B after A does not have:\n%s",
					strings.Join(changedLines(want, got), "\n"), strings.Join(changedLines(got, want), "\n"))
			}
		})
	}
	registered := map[string]bool{}
	for _, meta := range tuicore.AllViewMetas() {
		registered[meta.Path] = true
		if !covered[meta.Path] && routesWithNoLocationRow[meta.Path] == "" {
			t.Errorf("route %s has no row and no reason in routesWithNoLocationRow", meta.Path)
		}
	}
	for path := range routesWithNoLocationRow {
		if !registered[path] {
			t.Errorf("routesWithNoLocationRow names %s, which is no route", path)
		}
	}
}

// TestViews_backKeepsTheSelection makes state at a location, opens another location, and finds the same frame after a return and after a second navigation to the location.
func TestViews_backKeepsTheSelection(t *testing.T) {
	f := SetupFixture(t)
	ws := func() gitmsg.Workspace { return gitmsg.ReadWorkspace(f.Workdir) }
	must := func(ok bool, what string) {
		t.Helper()
		if !ok {
			t.Fatalf("seed: %s", what)
		}
	}
	for _, target := range []string{f.IssueID, f.MilestoneID, f.SprintID, f.ReleaseID, f.MemoID, f.PRID, f.PostID} {
		for _, text := range []string{"First return comment", "Second return comment"} {
			must(social.CreateComment(ws(), target, text, nil).Success, "comment")
		}
	}
	for _, subject := range []string{"Second issue of the return test", "Third issue of the return test"} {
		must(pm.CreateIssue(ws(), subject, "", pm.CreateIssueOptions{}).Success, "issue")
	}
	for _, text := range []string{"Second post of the return test", "Third post of the return test"} {
		must(social.CreatePost(ws(), text, nil).Success, "post")
	}
	must(memo.CreateMemo(ws(), "Second memo of the return test", "", memo.CreateMemoOptions{Tier: memo.TierSession}).Success, "memo")
	type returnRow struct {
		name string
		loc  tuicore.Location
		keys []string
	}
	rows := []returnRow{
		{"issue", tuicore.LocPMIssueDetail(f.IssueID), []string{"end", "v"}},
		{"issue, a search", tuicore.LocPMIssueDetail(f.IssueID), []string{"/", "o", "enter"}},
		{"milestone", tuicore.LocPMMilestoneDetail(f.MilestoneID), []string{"end", "v"}},
		{"sprint", tuicore.LocPMSprintDetail(f.SprintID), []string{"end", "v"}},
		{"release", tuicore.LocReleaseDetail(f.ReleaseID), []string{"end", "v"}},
		{"memo", tuicore.LocMemoDetail(f.MemoID), []string{"end", "v"}},
		{"pull request", tuicore.LocReviewPRDetail(f.PRID), []string{"end", "v"}},
		{"post", tuicore.LocDetail(f.PostID), []string{"end", "v"}},
		{"post, a search", tuicore.LocDetail(f.PostID), []string{"/", "o", "enter"}},
		{"timeline", tuicore.LocTimeline, []string{"down", "down"}},
		{"my repository", tuicore.LocMyRepo, []string{"down", "down"}},
		{"search", tuicore.LocSearchQuery("return test"), []string{"down"}},
		{"session memos", tuicore.Location{Path: "/memo/session/items", Params: map[string]string{"sessionID": fixtureSessionID}}, []string{"down"}},
		{"issues", tuicore.Location{Path: "/pm/issues"}, []string{"down"}},
		{"analytics", tuicore.LocAnalytics, []string{"j", "j", "j"}},
		{"config", tuicore.LocConfig("social"), []string{"down"}},
		{"settings", tuicore.Location{Path: "/settings"}, []string{"down", "down"}},
		{"site", tuicore.Location{Path: "/config/site"}, []string{"down"}},
		{"identity, the resolve input", tuicore.Location{Path: "/config/identity"}, []string{"r", "a", "b"}},
		{"pm config", tuicore.Location{Path: "/pm/config"}, []string{"down", "down"}},
	}
	h := New(t, f.Workdir, f.CacheDir)
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			h.NavigateTo(row.loc)
			before := frameOfTheView(h.Rendered())
			h.SendKeys(row.keys...)
			want := frameOfTheView(h.Rendered())
			if want == before {
				t.Fatalf("the keys %v changed no line, so the row tests nothing:\n%s", row.keys, before)
			}
			h.NavigateTo(tuicore.LocHelp)
			h.sendMsg(tuicore.NavigateMsg{Action: tuicore.NavBack})
			if got := frameOfTheView(h.Rendered()); got != want {
				t.Errorf("after a return the frame differs\nlines that the return adds:\n%s\nlines that the return drops:\n%s",
					strings.Join(changedLines(want, got), "\n"), strings.Join(changedLines(got, want), "\n"))
			}
			h.NavigateTo(tuicore.LocHelp)
			h.NavigateTo(row.loc)
			if got := frameOfTheView(h.Rendered()); got != want {
				t.Errorf("after a second navigation the frame differs\nlines that the navigation adds:\n%s\nlines that the navigation drops:\n%s",
					strings.Join(changedLines(want, got), "\n"), strings.Join(changedLines(got, want), "\n"))
			}
		})
	}
}

// TestViews_backAfterRightSelectsTheShownItem opens the first row of a list, moves to the next item in the detail, and finds the list on that item after a return.
func TestViews_backAfterRightSelectsTheShownItem(t *testing.T) {
	f := SetupFixture(t)
	ws := gitmsg.ReadWorkspace(f.Workdir)
	for _, subject := range []string{"Second issue of the right test", "Third issue of the right test"} {
		if !pm.CreateIssue(ws, subject, "", pm.CreateIssueOptions{}).Success {
			t.Fatalf("seed: issue")
		}
	}
	for _, text := range []string{"Second post of the right test", "Third post of the right test"} {
		if !social.CreatePost(ws, text, nil).Success {
			t.Fatalf("seed: post")
		}
	}
	for _, loc := range []tuicore.Location{{Path: "/pm/issues"}, tuicore.LocTimeline, tuicore.LocMyRepo, tuicore.LocSearchQuery("right test")} {
		t.Run(loc.Path, func(t *testing.T) {
			h := New(t, f.Workdir, f.CacheDir)
			h.NavigateTo(loc)
			h.SendKeys("down")
			want := frameOfTheView(h.Rendered())
			h.SendKeys("up", "enter", "right")
			h.sendMsg(tuicore.NavigateMsg{Action: tuicore.NavBack})
			if got := frameOfTheView(h.Rendered()); got != want {
				t.Errorf("the return does not select the shown item\nlines that the return adds:\n%s\nlines that the return drops:\n%s",
					strings.Join(changedLines(want, got), "\n"), strings.Join(changedLines(got, want), "\n"))
			}
		})
	}
}

// TestViews_openFromAListStartsTheDetail opens an issue from the list, sets the raw mode, returns, and opens it again from the list: the detail starts with no raw mode.
func TestViews_openFromAListStartsTheDetail(t *testing.T) {
	f := getFixture(t)
	h := New(t, f.Workdir, f.CacheDir)
	h.NavigateTo(tuicore.Location{Path: "/pm/issues"})
	h.SendKeys("enter")
	want := frameOfTheView(h.Rendered())
	h.SendKeys("v")
	if frameOfTheView(h.Rendered()) == want {
		t.Fatalf("the raw key changed no line:\n%s", want)
	}
	h.sendMsg(tuicore.NavigateMsg{Action: tuicore.NavBack})
	h.SendKeys("enter")
	if got := frameOfTheView(h.Rendered()); got != want {
		t.Errorf("the detail opened from the list again differs from the first\nlines that it adds:\n%s\nlines that it drops:\n%s",
			strings.Join(changedLines(want, got), "\n"), strings.Join(changedLines(got, want), "\n"))
	}
}

// seedRightPosts writes two more posts, so the timeline has a next item after its first row.
func seedRightPosts(t *testing.T, f *Fixture) {
	t.Helper()
	ws := gitmsg.ReadWorkspace(f.Workdir)
	for _, text := range []string{"Second post of the source test", "Third post of the source test"} {
		if !social.CreatePost(ws, text, nil).Success {
			t.Fatalf("seed: post")
		}
	}
}

// secondRowFrames returns the frame of the timeline with its second row selected and the frame of the detail of that row.
func secondRowFrames(t *testing.T, f *Fixture) (list, detail string) {
	t.Helper()
	h := New(t, f.Workdir, f.CacheDir)
	h.NavigateTo(tuicore.LocTimeline)
	h.SendKeys("down")
	list = frameOfTheView(h.Rendered())
	h.SendKeys("enter")
	return list, frameOfTheView(h.Rendered())
}

// assertFrame fails when the frame of the view differs from want.
func assertFrame(t *testing.T, h *Harness, what, want string) {
	t.Helper()
	if got := frameOfTheView(h.Rendered()); got != want {
		t.Errorf("%s differs\nlines that it adds:\n%s\nlines that it drops:\n%s",
			what, strings.Join(changedLines(want, got), "\n"), strings.Join(changedLines(got, want), "\n"))
	}
}

// TestViews_rightAfterAPushedViewMovesInTheList opens a detail from the timeline, opens a view from the detail and returns: right shows the next item of the timeline, and the return to the timeline selects it.
func TestViews_rightAfterAPushedViewMovesInTheList(t *testing.T) {
	f := SetupFixture(t)
	seedRightPosts(t, f)
	wantList, wantDetail := secondRowFrames(t, f)
	for _, row := range []struct{ key, path string }{{"d", "/diff"}, {"c", "/social/post-form"}} {
		t.Run(row.path, func(t *testing.T) {
			h := New(t, f.Workdir, f.CacheDir)
			h.NavigateTo(tuicore.LocTimeline)
			h.SendKeys("enter", row.key)
			if got := h.CurrentPath(); got != row.path {
				t.Fatalf("%s in the detail opened %s, want %s", row.key, got, row.path)
			}
			h.SendKeys("esc", "right")
			assertFrame(t, h, "the detail after right", wantDetail)
			h.sendMsg(tuicore.NavigateMsg{Action: tuicore.NavBack})
			assertFrame(t, h, "the timeline after the return", wantList)
		})
	}
}

// TestViews_rightAfterANestedListMovesInTheFirstList opens a detail from the timeline, a list from the detail and a detail from that list, and returns two times: right moves in the timeline.
func TestViews_rightAfterANestedListMovesInTheFirstList(t *testing.T) {
	f := SetupFixture(t)
	seedRightPosts(t, f)
	_, wantDetail := secondRowFrames(t, f)
	h := New(t, f.Workdir, f.CacheDir)
	h.NavigateTo(tuicore.LocTimeline)
	h.SendKeys("enter")
	h.NavigateTo(tuicore.Location{Path: "/pm/issues"})
	h.SendKeys("enter")
	if got := h.CurrentPath(); got != "/pm/issue" {
		t.Fatalf("enter in the issue list opened %s", got)
	}
	h.sendMsg(tuicore.NavigateMsg{Action: tuicore.NavBack})
	h.sendMsg(tuicore.NavigateMsg{Action: tuicore.NavBack})
	h.SendKeys("right")
	assertFrame(t, h, "the detail after right", wantDetail)
}

// TestViews_pushWithNoSourceHasNoLeftOrRight opens a detail from the timeline, then another post with no source: right does not move into the timeline.
func TestViews_pushWithNoSourceHasNoLeftOrRight(t *testing.T) {
	f := SetupFixture(t)
	seedRightPosts(t, f)
	h := New(t, f.Workdir, f.CacheDir)
	h.NavigateTo(tuicore.LocTimeline)
	h.SendKeys("enter")
	h.NavigateTo(tuicore.LocDetail(f.PostID))
	want := frameOfTheView(h.Rendered())
	h.SendKeys("right")
	assertFrame(t, h, "the detail with no source after right", want)
	if got := h.model.Router().Location(); got.Param("postID") != f.PostID {
		t.Errorf("right moved to %v", got)
	}
}

// confirmKey returns the key that opens a confirm in a detail view.
func confirmKey(name string) string {
	if name == "pull request" {
		return "C"
	}
	return "X"
}

// frameOfTheView returns the title and the body of the content panel of a frame, with no navigation panel.
func frameOfTheView(frame string) string {
	lines := strings.Split(stripANSI(frame), "\n")
	title := ""
	if len(lines) > 0 {
		if i := strings.LastIndex(lines[0], "╭"); i >= 0 {
			title = strings.TrimRight(lines[0][i:], "─╮ ")
		}
	}
	return title + "\n" + contentBody(frame)
}
