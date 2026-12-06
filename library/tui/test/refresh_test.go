// refresh_test.go - A data change refreshes the active view and keeps what the user set
package test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/memo"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
	"github.com/gitsocial-org/gitsocial/library/tui/tuisocial"
)

// stateRow is one route of the table: the seed gives the location, the keys make state, the write adds the data that must show after the fetch, and changes names the lines of the state that the write changes.
type stateRow struct {
	name    string
	seed    func(t *testing.T, f *Fixture) tuicore.Location
	keys    []string
	write   func(t *testing.T, f *Fixture) string
	changes []string
}

// routesWithNoStateRow names each route that has no row of the table, with the reason.
var routesWithNoStateRow = map[string]string{
	"/social/timeline":           "has a Refresh from before; its own tests hold the cursor over a fetch",
	"/notifications":             "has a Refresh from before; its own tests hold the cursor over a fetch",
	"/social/repository":         "has a Refresh from before",
	"/social/my-repository":      "has a Refresh from before",
	"/social/list":               "has a Refresh from before",
	"/memo/list":                 "has a Refresh from before",
	"/memo/personal":             "has a Refresh from before",
	"/memo/inherited":            "has a Refresh from before",
	"/memo/project":              "has a Refresh from before",
	"/memo/session/items":        "has a Refresh from before",
	"/social/thread":             "the thread of a post is the post view, which the /social/detail row holds",
	"/social/followers":          "the explore view under a second route, which the /social/explore row holds",
	"/pm/milestone/history":      "the history view of the /pm/issue/history row, under another route",
	"/pm/sprint/history":         "the history view of the /pm/issue/history row, under another route",
	"/release/history":           "the history view of the /pm/issue/history row, under another route",
	"/review/pr/history":         "the history view of the /pm/issue/history row, under another route",
	"/memo/history":              "the history view of the /pm/issue/history row, under another route",
	"/social/history":            "the history view of the /pm/issue/history row, under another route",
	"/pm/issue/history/diff":     "no Refresh: the diff of two fixed versions",
	"/pm/milestone/history/diff": "no Refresh: the diff of two fixed versions",
	"/pm/sprint/history/diff":    "no Refresh: the diff of two fixed versions",
	"/release/history/diff":      "no Refresh: the diff of two fixed versions",
	"/review/pr/history/diff":    "no Refresh: the diff of two fixed versions",
	"/memo/history/diff":         "no Refresh: the diff of two fixed versions",
	"/social/history/diff":       "no Refresh: the diff of two fixed versions",
	"/social/changes":            "no Refresh: the working tree, which a fetch does not change",
	"/review/pr/interdiff":       "no Refresh: the diff of two fixed versions",
	"/release/sbom":              "no Refresh: the SBOM of a fixed release",
	"/social/repository/code":    "no Refresh: the files of a fixed commit",
	"/search":                    "no Refresh: the results stay until the next query",
	"/search/help":               "no Refresh: static text",
	"/help":                      "no Refresh: static text",
	"/errorlog":                  "no Refresh: the log of the session, not the cache",
	"/config":                    "no Refresh: a fetched config shows at the next navigation",
	"/settings":                  "no Refresh: a fetched config shows at the next navigation",
	"/config/site":               "no Refresh: a fetched config shows at the next navigation",
	"/config/identity":           "no Refresh: a fetched config shows at the next navigation",
	"/pm/config":                 "no Refresh: a fetched config shows at the next navigation",
	"/pm/new-issue":              "a form, held by TestForms_fetchKeepsTheText",
	"/pm/edit-issue":             "a form, held by TestForms_fetchKeepsTheText",
	"/pm/new-milestone":          "a form, held by TestForms_fetchKeepsTheText",
	"/pm/edit-milestone":         "a form, held by TestForms_fetchKeepsTheText",
	"/pm/new-sprint":             "a form, held by TestForms_fetchKeepsTheText",
	"/pm/edit-sprint":            "a form, held by TestForms_fetchKeepsTheText",
	"/release/new":               "a form, held by TestForms_fetchKeepsTheText",
	"/release/edit":              "a form, held by TestForms_fetchKeepsTheText",
	"/review/new-pr":             "a form, held by TestForms_fetchKeepsTheText",
	"/review/edit-pr":            "a form, held by TestForms_fetchKeepsTheText",
	"/review/feedback":           "a form, held by TestForms_fetchKeepsTheText",
	"/social/post-form":          "a form, held by TestForms_fetchKeepsTheText",
	"/social/commit-form":        "a form, held by TestForms_fetchKeepsTheText",
	"/memo/new":                  "a form, held by TestForms_fetchKeepsTheText",
	"/memo/edit":                 "a form, held by TestForms_fetchKeepsTheText",
}

// TestViews_dataChangeKeepsTheState makes state in each view, writes new data, sends a fetch result, and finds the new data and the state.
func TestViews_dataChangeKeepsTheState(t *testing.T) {
	f := SetupFixture(t)
	ws := func() gitmsg.Workspace { return gitmsg.ReadWorkspace(f.Workdir) }
	comment := func(t *testing.T, target, text string) string {
		t.Helper()
		res := social.CreateComment(ws(), target, text, nil)
		if !res.Success {
			t.Fatalf("CreateComment %q: %s", text, res.Error.Message)
		}
		return res.Data.ID
	}
	firstComment := map[string]string{}
	commented := func(target func() string, prefix string) func(t *testing.T, f *Fixture) tuicore.Location {
		return func(t *testing.T, f *Fixture) tuicore.Location {
			for i := 1; i <= 3; i++ {
				id := comment(t, target(), fmt.Sprintf("%s comment %d", prefix, i))
				if i == 1 {
					firstComment[prefix] = id
				}
			}
			return tuicore.Location{}
		}
	}
	at := func(seed func(t *testing.T, f *Fixture) tuicore.Location, loc func() tuicore.Location) func(t *testing.T, f *Fixture) tuicore.Location {
		return func(t *testing.T, f *Fixture) tuicore.Location {
			seed(t, f)
			return loc()
		}
	}
	commentRow := func(name string, target func() string, loc func(string) tuicore.Location, changes ...string) stateRow {
		return stateRow{
			changes: changes,
			name:    name,
			seed:    at(commented(target, name), func() tuicore.Location { return loc(target()) }),
			keys:    []string{"end", "up"},
			write: func(t *testing.T, f *Fixture) string {
				comment(t, firstComment[name], name+" reply above the selected comment")
				return name + " reply above the selected comment"
			},
		}
	}
	prHead := ""
	feedback := func(t *testing.T, text string) string {
		if res := review.CreateFeedback(ws(), text, review.CreateFeedbackOptions{PullRequest: f.PRID, Commit: prHead, File: "alpha.txt", NewLine: 1}); !res.Success {
			t.Fatalf("CreateFeedback: %s", res.Error.Message)
		}
		return text
	}
	inList := func(t *testing.T, url string) {
		if res, _ := social.AddRepositoryToList(ws(), "reading", url, "main", false); !res.Success {
			t.Fatalf("AddRepositoryToList %s: %s", url, res.Error.Message)
		}
	}
	storedRepository := func(t *testing.T, name string, size int) {
		dir := filepath.Join(f.CacheDir, "repositories", "carol-"+name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
		if err := os.WriteFile(filepath.Join(dir, "pad"), make([]byte, size), 0o600); err != nil {
			t.Fatalf("write pad: %v", err)
		}
	}
	externalList := func(t *testing.T, id string) string {
		name := "Picks " + id
		if err := cache.InsertExternalRepoList(cache.ExternalRepoList{RepoURL: "https://example.com/dave/repo", ListID: id, Name: name}); err != nil {
			t.Fatalf("InsertExternalRepoList: %v", err)
		}
		return name
	}
	rows := []stateRow{
		commentRow("Issue", func() string { return f.IssueID }, tuicore.LocPMIssueDetail),
		commentRow("Milestone", func() string { return f.MilestoneID }, tuicore.LocPMMilestoneDetail),
		commentRow("Sprint", func() string { return f.SprintID }, tuicore.LocPMSprintDetail),
		commentRow("Release", func() string { return f.ReleaseID }, tuicore.LocReleaseDetail),
		commentRow("Memo", func() string { return f.MemoID }, tuicore.LocMemoDetail),
		commentRow("Pull request", func() string { return f.PRID }, tuicore.LocReviewPRDetail),
		commentRow("Post", func() string { return f.PostID }, tuicore.LocDetail, "· ↩ ", "Alice ⇡ · just now"),
		{
			name: "commit diff",
			seed: func(t *testing.T, f *Fixture) tuicore.Location {
				return tuicore.LocCommitDiff(commitTwoFiles(t, f.Workdir))
			},
			keys: []string{"tab", "enter"},
			write: func(t *testing.T, f *Fixture) string {
				social.CreatePost(ws(), "A post while a diff is open", nil)
				return ""
			},
		},
		{
			name: "pull request diff",
			seed: func(t *testing.T, f *Fixture) tuicore.Location {
				prHead = seedPRChange(t, f.Workdir, f.PRID)
				return tuicore.LocReviewDiff(f.PRID)
			},
			keys:  []string{"enter", "j", "j", "j", "j"},
			write: func(t *testing.T, f *Fixture) string { return feedback(t, "Feedback on the alpha line") },
		},
		{
			name:  "pull request diff, cursor on a feedback row",
			seed:  func(t *testing.T, f *Fixture) tuicore.Location { return tuicore.LocReviewDiff(f.PRID) },
			keys:  []string{"enter", "j", "j", "j", "j", "j"},
			write: func(t *testing.T, f *Fixture) string { return feedback(t, "Second feedback on the alpha line") },
		},
		{
			name: "analytics",
			seed: func(t *testing.T, f *Fixture) tuicore.Location { return tuicore.Location{Path: "/analytics"} },
			keys: []string{"j", "j", "j"},
			write: func(t *testing.T, f *Fixture) string {
				social.CreatePost(ws(), "A post for the analytics", nil)
				data, err := cache.GetAnalytics(ws().RepoURL, ws().Now)
				if err != nil {
					t.Fatalf("GetAnalytics: %v", err)
				}
				return fmt.Sprintf("%d total", data.TotalCommits)
			},
		},
		{
			name: "history",
			seed: func(t *testing.T, f *Fixture) tuicore.Location { return tuicore.LocPMIssueHistory(f.IssueID) },
			keys: []string{"down"},
			write: func(t *testing.T, f *Fixture) string {
				subject := "Dark mode, edited during a fetch"
				if res := pm.UpdateIssue(ws(), f.IssueID, pm.UpdateIssueOptions{Subject: &subject}); !res.Success {
					t.Fatalf("UpdateIssue: %s", res.Error.Message)
				}
				return subject
			},
			changes: []string{"Version 2"},
		},
		{
			name: "history in the detail of a version",
			seed: func(t *testing.T, f *Fixture) tuicore.Location { return tuicore.LocPMIssueHistory(f.IssueID) },
			keys: []string{"down", "enter"},
			write: func(t *testing.T, f *Fixture) string {
				subject := "Dark mode, edited again during a fetch"
				if res := pm.UpdateIssue(ws(), f.IssueID, pm.UpdateIssueOptions{Subject: &subject}); !res.Success {
					t.Fatalf("UpdateIssue: %s", res.Error.Message)
				}
				return ""
			},
			changes: []string{"Version 2 of"},
		},
		{
			name: "milestones",
			seed: func(t *testing.T, f *Fixture) tuicore.Location {
				for _, title := range []string{"Second milestone", "Third milestone"} {
					if res := pm.CreateMilestone(ws(), title, "", pm.CreateMilestoneOptions{}); !res.Success {
						t.Fatalf("CreateMilestone: %s", res.Error.Message)
					}
				}
				return tuicore.Location{Path: "/pm/milestones"}
			},
			keys: []string{"down"},
			write: func(t *testing.T, f *Fixture) string {
				if res := pm.CreateMilestone(ws(), "A milestone of the fetch", "", pm.CreateMilestoneOptions{}); !res.Success {
					t.Fatalf("CreateMilestone: %s", res.Error.Message)
				}
				return "A milestone of the fetch"
			},
		},
		{
			name: "sprints",
			seed: func(t *testing.T, f *Fixture) tuicore.Location {
				for i, title := range []string{"Second sprint", "Third sprint"} {
					start := time.Date(2030, 1, 1+i, 0, 0, 0, 0, time.UTC)
					if res := pm.CreateSprint(ws(), title, "", pm.CreateSprintOptions{State: pm.SprintStatePlanned, Start: start, End: start.AddDate(0, 0, 14)}); !res.Success {
						t.Fatalf("CreateSprint: %s", res.Error.Message)
					}
				}
				return tuicore.Location{Path: "/pm/sprints"}
			},
			keys: []string{"down"},
			write: func(t *testing.T, f *Fixture) string {
				start := time.Date(2030, 2, 1, 0, 0, 0, 0, time.UTC)
				if res := pm.CreateSprint(ws(), "A sprint of the fetch", "", pm.CreateSprintOptions{State: pm.SprintStatePlanned, Start: start, End: start.AddDate(0, 0, 14)}); !res.Success {
					t.Fatalf("CreateSprint: %s", res.Error.Message)
				}
				return "A sprint of the fetch"
			},
		},
		{
			name: "issues",
			seed: func(t *testing.T, f *Fixture) tuicore.Location {
				for _, subject := range []string{"Second issue of the list", "Third issue of the list"} {
					if res := pm.CreateIssue(ws(), subject, "", pm.CreateIssueOptions{}); !res.Success {
						t.Fatalf("CreateIssue: %s", res.Error.Message)
					}
				}
				return tuicore.Location{Path: "/pm/issues"}
			},
			keys: []string{"down"},
			write: func(t *testing.T, f *Fixture) string {
				if res := pm.CreateIssue(ws(), "An issue of the list refresh", "", pm.CreateIssueOptions{}); !res.Success {
					t.Fatalf("CreateIssue: %s", res.Error.Message)
				}
				return "An issue of the list refresh"
			},
		},
		{
			name: "pull requests",
			seed: func(t *testing.T, f *Fixture) tuicore.Location {
				for _, subject := range []string{"Second pull request of the list", "Third pull request of the list"} {
					if res := review.CreatePR(ws(), subject, "", review.CreatePROptions{Base: "main", Head: "dark-mode"}); !res.Success {
						t.Fatalf("CreatePR: %s", res.Error.Message)
					}
				}
				return tuicore.LocReviewPRs
			},
			keys: []string{"down"},
			write: func(t *testing.T, f *Fixture) string {
				if res := review.CreatePR(ws(), "A pull request of the list refresh", "", review.CreatePROptions{Base: "main", Head: "dark-mode"}); !res.Success {
					t.Fatalf("CreatePR: %s", res.Error.Message)
				}
				return "A pull request of the list refresh"
			},
		},
		{
			name: "releases",
			seed: func(t *testing.T, f *Fixture) tuicore.Location { return tuicore.LocReleaseList },
			keys: []string{"down"},
			write: func(t *testing.T, f *Fixture) string {
				if res := release.CreateRelease(ws(), "A release of the list refresh", "", release.CreateReleaseOptions{Tag: "v3.0.0", Version: "3.0.0"}); !res.Success {
					t.Fatalf("CreateRelease: %s", res.Error.Message)
				}
				return "A release of the list refresh"
			},
		},
		{
			name: "board",
			seed: func(t *testing.T, f *Fixture) tuicore.Location { return tuicore.Location{Path: "/pm/board"} },
			keys: []string{"right", "x"},
			write: func(t *testing.T, f *Fixture) string {
				text := "An issue of the fetch"
				if res := pm.CreateIssue(ws(), text, "", pm.CreateIssueOptions{}); !res.Success {
					t.Fatalf("CreateIssue: %s", res.Error.Message)
				}
				return text
			},
			changes: []string{"Open ("},
		},
		{
			name: "forks",
			seed: func(t *testing.T, f *Fixture) tuicore.Location { return tuicore.Location{Path: "/config/forks"} },
			keys: append([]string{"a"}, strings.Split("typed-fork", "")...),
			write: func(t *testing.T, f *Fixture) string {
				if err := gitmsg.AddFork(f.Workdir, "https://example.com/carol/repo"); err != nil {
					t.Fatalf("AddFork: %v", err)
				}
				return "carol/repo"
			},
		},
		{
			name: "branches",
			seed: func(t *testing.T, f *Fixture) tuicore.Location { return tuicore.LocRepoBranches("") },
			keys: []string{"down", "down"},
			write: func(t *testing.T, f *Fixture) string {
				social.CreatePost(ws(), "A post for the branch count", nil)
				branches, err := cache.GetRepositoryBranches(ws().RepoURL)
				if err != nil {
					t.Fatalf("GetRepositoryBranches: %v", err)
				}
				i := slices.IndexFunc(branches, func(b cache.BranchSummary) bool { return b.Name == "gitmsg/social" })
				if i < 0 {
					t.Fatal("no social branch in the cache")
				}
				return fmt.Sprintf("gitmsg/social · %d commits", branches[i].Commits)
			},
			changes: []string{"All branches"},
		},
		{
			name: "tags",
			seed: func(t *testing.T, f *Fixture) tuicore.Location {
				gitOut(t, f.Workdir, "tag", "v0.9.0", "main")
				gitOut(t, f.Workdir, "tag", "v1.0.0", "main")
				return tuicore.LocRepoTags("")
			},
			keys: []string{"down"},
			write: func(t *testing.T, f *Fixture) string {
				gitOut(t, f.Workdir, "tag", "v1.1.0", "main")
				return "v1.1.0"
			},
		},
		{
			name: "lists with the create form open",
			seed: func(t *testing.T, f *Fixture) tuicore.Location {
				if res := social.CreateList(ws(), "reading", "Reading"); !res.Success {
					t.Fatalf("CreateList: %s", res.Error.Message)
				}
				return tuicore.Location{Path: "/lists"}
			},
			keys: []string{"n", "t", "y"},
			write: func(t *testing.T, f *Fixture) string {
				if res := social.CreateList(ws(), "fetched", "Fetched list"); !res.Success {
					t.Fatalf("CreateList: %s", res.Error.Message)
				}
				return "Fetched list"
			},
		},
		{
			name: "list repositories with the add form open",
			seed: func(t *testing.T, f *Fixture) tuicore.Location {
				inList(t, "https://github.com/carol/atlas")
				return tuicore.LocListRepos("reading")
			},
			keys: []string{"a", "t", "y"},
			write: func(t *testing.T, f *Fixture) string {
				inList(t, "https://github.com/carol/zephyr")
				return "carol/zephyr"
			},
		},
		{
			name: "explore",
			seed: func(t *testing.T, f *Fixture) tuicore.Location { return tuicore.Location{Path: "/social/explore"} },
			keys: []string{"down"},
			write: func(t *testing.T, f *Fixture) string {
				inList(t, "https://github.com/carol/quill")
				return "carol/quill"
			},
		},
		{
			name: "lists of a repository",
			seed: func(t *testing.T, f *Fixture) tuicore.Location {
				externalList(t, "a")
				externalList(t, "b")
				return tuicore.LocRepoLists("https://example.com/dave/repo")
			},
			keys:  []string{"down"},
			write: func(t *testing.T, f *Fixture) string { return externalList(t, "c") },
		},
		{
			name: "cache",
			seed: func(t *testing.T, f *Fixture) tuicore.Location {
				for i := range 60 {
					storedRepository(t, fmt.Sprintf("%02d", i), 4096+i)
				}
				return tuicore.Location{Path: "/cache"}
			},
			keys: []string{"end"},
			write: func(t *testing.T, f *Fixture) string {
				storedRepository(t, "quill", 1)
				return ""
			},
		},
		{
			name: "inherits with the add form open",
			seed: func(t *testing.T, f *Fixture) tuicore.Location { return tuicore.Location{Path: "/memo/inherits"} },
			keys: []string{"n", "t", "y"},
			write: func(t *testing.T, f *Fixture) string {
				if res, _ := memo.AddInherit(ws(), "https://example.com/erin/notes"); !res.Success {
					t.Fatalf("AddInherit: %s", res.Error.Message)
				}
				return "erin/notes"
			},
		},
		{
			name: "sessions with the new form open",
			seed: func(t *testing.T, f *Fixture) tuicore.Location { return tuicore.Location{Path: "/memo/session"} },
			keys: []string{"n", "t", "y"},
			write: func(t *testing.T, f *Fixture) string {
				if res := memo.InitSession(ws(), "fetched-session"); !res.Success {
					t.Fatalf("InitSession: %s", res.Error.Message)
				}
				return "fetched-session"
			},
		},
	}
	covered := map[string]bool{}
	h := New(t, f.Workdir, f.CacheDir)
	h.SetSize(120, 60)
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			loc := row.seed(t, f)
			covered[loc.Path] = true
			h.NavigateTo(loc)
			before := contentBody(h.Rendered())

			h.SendKeys(row.keys...)
			state := withoutLinesOf(changedLines(before, contentBody(h.Rendered())), row.changes)
			if len(state) == 0 {
				t.Fatalf("the keys %v changed no line, so the row tests nothing:\n%s", row.keys, before)
			}
			shows := row.write(t, f)
			if shows != "" && strings.Contains(before, shows) {
				t.Fatalf("the view shows %q before the write, so the row tests no new data", shows)
			}
			h.sendMsg(tuisocial.FetchCompletedMsg{Auto: true})
			after := contentBody(h.Rendered())
			if shows != "" && !strings.Contains(after, shows) {
				t.Errorf("after the fetch the view does not show the new data %q:\n%s", shows, after)
			}
			if lost := changedLines(after, strings.Join(state, "\n")); len(lost) > 0 {
				t.Errorf("after the fetch the state is lost; missing lines:\n%s\nview:\n%s", strings.Join(lost, "\n"), after)
			}
		})
	}
	registered := map[string]bool{}
	for _, meta := range tuicore.AllViewMetas() {
		registered[meta.Path] = true
		if !covered[meta.Path] && routesWithNoStateRow[meta.Path] == "" {
			t.Errorf("route %s has no row and no reason in routesWithNoStateRow", meta.Path)
		}
	}
	for path := range routesWithNoStateRow {
		if !registered[path] {
			t.Errorf("routesWithNoStateRow names %s, which is no route", path)
		}
	}
}

// TestForms_fetchKeepsTheText types into a form, sends a fetch result, and finds the typed text.
func TestForms_fetchKeepsTheText(t *testing.T) {
	f := getFixture(t)
	for _, tc := range []struct {
		loc   tuicore.Location
		typed string
	}{
		{tuicore.Location{Path: "/pm/new-milestone"}, "Typed milestone"},
		{tuicore.LocSocialPostForm("post", ""), "Typed post"},
		{tuicore.LocPMEditIssue(f.IssueID), " typed edit"},
	} {
		h := New(t, f.Workdir, f.CacheDir)
		h.NavigateTo(tc.loc)
		h.SendKeys(strings.Split(tc.typed, "")...)
		if !strings.Contains(rendered(h), tc.typed) {
			t.Fatalf("%s: the typed text %q does not show before the fetch:\n%s", tc.loc.Path, tc.typed, rendered(h))
		}
		h.sendMsg(tuisocial.FetchCompletedMsg{Auto: true})
		if !strings.Contains(rendered(h), tc.typed) {
			t.Errorf("%s: the fetch result dropped the typed text %q:\n%s", tc.loc.Path, tc.typed, rendered(h))
		}
	}
}

// contentBody returns the lines inside the content panel of a frame, with no navigation panel and no title.
func contentBody(frame string) string {
	var lines []string
	for _, line := range strings.Split(stripANSI(frame), "\n") {
		rest, ok := strings.CutPrefix(line, "│")
		if !ok {
			continue
		}
		if _, content, found := strings.Cut(rest, "│"); found && strings.HasPrefix(content, "│") {
			lines = append(lines, strings.TrimRight(content, " "))
		}
	}
	return strings.Join(lines, "\n")
}

// withoutLinesOf drops each line that holds one of the texts.
func withoutLinesOf(lines, texts []string) []string {
	var kept []string
	for _, line := range lines {
		if !slices.ContainsFunc(texts, func(text string) bool { return strings.Contains(line, text) }) {
			kept = append(kept, line)
		}
	}
	return kept
}

// changedLines returns the lines of now that are not lines of was.
func changedLines(was, now string) []string {
	old := map[string]bool{}
	for _, line := range strings.Split(was, "\n") {
		old[line] = true
	}
	var changed []string
	for _, line := range strings.Split(now, "\n") {
		if !old[line] {
			changed = append(changed, line)
		}
	}
	return changed
}
