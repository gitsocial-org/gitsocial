// workspace_issues_test.go - Tests for the limit of the issue list of the workspace and its forks
package pm

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// TestGetWorkspaceIssues_limitAfterTheForkFilter applies the limit after the fork filter: a fork that mirrors each issue takes no place of the page, the order stays newest first, and the next page has the rest.
func TestGetWorkspaceIssues_limitAfterTheForkFilter(t *testing.T) {
	setupTestDB(t)
	const workspace, fork = "https://github.com/test/limit", "https://github.com/test/limit-fork"
	var newestFirst []string
	for i := 0; i < 6; i++ {
		hash := fmt.Sprintf("a%011d", i)
		for _, repo := range []string{workspace, fork} {
			processPM(t, repo, hash, i, "Issue "+hash+"\n\n"+`GitMsg: ext="pm"; type="issue"; state="open"; v="0.1.0"`)
		}
		newestFirst = append([]string{hash}, newestFirst...)
	}
	ws := gitmsg.Workspace{RepoURL: workspace, Forks: []protocol.RepoID{fork}}
	ids := func(issues []Issue) string {
		out := make([]string, 0, len(issues))
		for _, issue := range issues {
			if issue.Repository != workspace {
				t.Errorf("issue %s is of %s, want the workspace row", issue.ID, issue.Repository)
			}
			out = append(out, protocol.RefHash(issue.ID))
		}
		return strings.Join(out, ",")
	}
	for limit, want := range map[int][]string{4: newestFirst[:4], 20: newestFirst, 0: newestFirst} {
		issues, err := GetWorkspaceIssues(ws, PMQuery{States: []string{"open"}, Limit: limit})
		if err != nil || ids(issues) != strings.Join(want, ",") {
			t.Errorf("limit %d: %s, %v; want %v", limit, ids(issues), err, want)
		}
	}
	first := GetIssuesWithForks(ws, []string{"open"}, "", 4).Data
	if len(first) == 4 {
		next := GetIssuesWithForks(ws, []string{"open"}, first[3].Timestamp.Format(time.RFC3339), 4).Data
		if ids(next) != strings.Join(newestFirst[4:], ",") {
			t.Errorf("the page after the cursor = %s, want %v", ids(next), newestFirst[4:])
		}
	}
	if got := CountIssuesWithForks(ws, []string{"open"}); got != 6 {
		t.Errorf("CountIssuesWithForks = %d, want 6", got)
	}
}

const openIssue = "Issue\n\n" + `GitMsg: ext="pm"; type="issue"; state="open"; v="0.1.0"`

// listedRows gives each issue as the last letter of its repository, a colon and the first four characters of its hash.
func listedRows(issues []Issue) string {
	out := make([]string, 0, len(issues))
	for _, issue := range issues {
		repo := string(issue.Repository)
		out = append(out, repo[len(repo)-1:]+":"+protocol.RefHash(issue.ID)[:4])
	}
	return strings.Join(out, " ")
}

// TestPMLists_tieOrderOfMain keeps the order of rows with one sort key: four issues and three sprints of one minute, with no label, no due date and one start date, written in an order that is not the order of their hashes; the want is the order of the code before the fork filter went into the SQL.
func TestPMLists_tieOrderOfMain(t *testing.T) {
	setupTestDB(t)
	const workspace = "https://github.com/test/ties-w"
	for _, hash := range []string{"c00000000000", "a00000000000", "d00000000000", "b00000000000"} {
		processPM(t, workspace, hash, 0, openIssue)
	}
	for _, hash := range []string{"f20000000000", "e00000000000", "f10000000000"} {
		processPM(t, workspace, hash, 0, "Sprint\n\n"+`GitMsg: ext="pm"; type="sprint"; state="active"; start="2026-01-01"; end="2026-01-14"; v="0.1.0"`)
	}
	ws := gitmsg.Workspace{RepoURL: workspace}
	got := make([]string, 0, 8)
	for _, sort := range []string{"", "priority", "priority:asc", "created", "created:asc", "due", "due:asc"} {
		field, order, _ := strings.Cut(sort, ":")
		issues, err := GetWorkspaceIssues(ws, PMQuery{States: []string{"open"}, SortField: field, SortOrder: order, Limit: 20})
		if err != nil {
			t.Fatalf("GetWorkspaceIssues(%q) error = %v", sort, err)
		}
		got = append(got, sort+"="+listedRows(issues))
	}
	sprints := GetSprints(workspace, "", nil, "", 20).Data
	hashes := make([]string, 0, len(sprints))
	for _, s := range sprints {
		hashes = append(hashes, protocol.RefHash(s.ID)[:4])
	}
	got = append(got, "sprints="+strings.Join(hashes, " "))
	want := []string{
		"=w:c000 w:a000 w:d000 w:b000", "priority=w:c000 w:a000 w:d000 w:b000", "priority:asc=w:c000 w:a000 w:d000 w:b000",
		"created=w:c000 w:a000 w:d000 w:b000", "created:asc=w:b000 w:d000 w:a000 w:c000",
		"due=w:c000 w:a000 w:d000 w:b000", "due:asc=w:c000 w:a000 w:d000 w:b000", "sprints=f200 e000 f100",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("order:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestGetWorkspaceIssues_workspaceRowAtEachLimit gives the workspace row of each hash that the workspace has, at each limit: a fork whose identity sorts before the workspace, a fork that does not have the newest issues, and two forks.
func TestGetWorkspaceIssues_workspaceRowAtEachLimit(t *testing.T) {
	const workspace = "https://github.com/test/limit-w"
	cases := []struct {
		name  string
		forks map[string]int
	}{
		{"a fork that sorts first", map[string]int{"https://github.com/test/a-fork-f": 6}},
		{"a fork with the oldest issues", map[string]int{"https://github.com/test/a-fork-f": 3}},
		{"two forks", map[string]int{"https://github.com/test/a-fork-f": 6, "https://github.com/test/b-fork-g": 4}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setupTestDB(t)
			ws := gitmsg.Workspace{RepoURL: workspace}
			var newestFirst []string
			for i := 0; i < 6; i++ {
				hash := fmt.Sprintf("a%d%010d", i, 0)
				processPM(t, workspace, hash, i, openIssue)
				newestFirst = append([]string{"w:" + hash[:4]}, newestFirst...)
			}
			for fork, mirrored := range tc.forks {
				ws.Forks = append(ws.Forks, protocol.RepoID(fork))
				for i := 0; i < mirrored; i++ {
					processPM(t, fork, fmt.Sprintf("a%d%010d", i, 0), i, openIssue)
				}
			}
			for _, limit := range []int{1, 4, 20} {
				issues, err := GetWorkspaceIssues(ws, PMQuery{States: []string{"open"}, Limit: limit})
				want := strings.Join(newestFirst[:min(limit, 6)], " ")
				if err != nil || listedRows(issues) != want {
					t.Errorf("limit %d: %s, %v; want %s", limit, listedRows(issues), err, want)
				}
			}
		})
	}
}

// TestGetWorkspaceIssues_workspaceRowWinsOverTheState lists an issue that the workspace closed and a fork has open as one closed row, and the counts of the two states hold each issue once.
func TestGetWorkspaceIssues_workspaceRowWinsOverTheState(t *testing.T) {
	setupTestDB(t)
	const workspace, fork = "https://github.com/test/state-w", "https://github.com/test/state-fork-f"
	for i := 0; i < 5; i++ {
		for _, repo := range []string{workspace, fork} {
			processPM(t, repo, fmt.Sprintf("a%d%010d", i, 0), i, openIssue)
		}
	}
	processPM(t, workspace, "e00000000000", 9, "Issue\n\n"+`GitMsg: ext="pm"; type="issue"; state="closed"; edits="#commit:a40000000000@gitmsg/pm"; v="0.1.0"`)
	ws := gitmsg.Workspace{RepoURL: workspace, Forks: []protocol.RepoID{fork}}
	for _, tc := range []struct {
		states []string
		want   string
	}{
		{[]string{"open"}, "w:a300 w:a200 w:a100 w:a000"},
		{[]string{"closed"}, "w:a400"},
		{nil, "w:a400 w:a300 w:a200 w:a100 w:a000"},
	} {
		issues, err := GetWorkspaceIssues(ws, PMQuery{States: tc.states, Limit: 20})
		if err != nil || listedRows(issues) != tc.want {
			t.Errorf("states %v: %s, %v; want %s", tc.states, listedRows(issues), err, tc.want)
		}
		if tc.states != nil && tc.states[0] == "closed" && (len(issues) != 1 || issues[0].State != StateClosed) {
			t.Errorf("the closed row = %+v, want the closed workspace row", issues)
		}
	}
	if open, closed := CountIssuesWithForks(ws, []string{"open"}), CountIssuesWithForks(ws, []string{"closed"}); open+closed != 5 {
		t.Errorf("counts %d open and %d closed, want 5 issues", open, closed)
	}
}

// TestGetWorkspaceIssues_staleOrRetractedWorkspaceRow lists the fork row of a hash whose workspace row is stale or retracted.
func TestGetWorkspaceIssues_staleOrRetractedWorkspaceRow(t *testing.T) {
	setupTestDB(t)
	const workspace, fork = "https://github.com/test/gone-w", "https://github.com/test/gone-fork-f"
	const stale, retracted = "a00000000000", "b00000000000"
	for i, hash := range []string{stale, retracted} {
		for _, repo := range []string{workspace, fork} {
			processPM(t, repo, hash, i, openIssue)
		}
	}
	processPM(t, workspace, "c00000000000", 5, testutil.Must(buildRetractContent("#commit:"+retracted+"@gitmsg/pm")))
	markStale(t, workspace, stale, PMBranch)
	ws := gitmsg.Workspace{RepoURL: workspace, Forks: []protocol.RepoID{fork}}
	issues, err := GetWorkspaceIssues(ws, PMQuery{States: []string{"open"}, Limit: 20})
	if want := "f:b000 f:a000"; err != nil || listedRows(issues) != want {
		t.Errorf("issues = %s, %v; want %s", listedRows(issues), err, want)
	}
}

// TestGetWorkspaceIssues_limitAfterTheDropsOfTheQuery fills the limit when the newest rows are adopted originals and one hash of two forks.
func TestGetWorkspaceIssues_limitAfterTheDropsOfTheQuery(t *testing.T) {
	setupTestDB(t)
	const workspace, forkF, forkG = "https://github.com/test/drops-w", "https://github.com/test/drops-fork-f", "https://github.com/test/drops-fork-g"
	processPM(t, workspace, "a00000000000", 0, openIssue)
	for i, original := range []string{"e10000000000", "e20000000000"} {
		processPM(t, forkF, original, 8+i, openIssue)
		processPM(t, workspace, fmt.Sprintf("c%d0000000000", i+1), 1+i, "Copy\n\n"+`GitMsg: ext="pm"; type="issue"; state="open"; adopts="`+forkF+`#commit:`+original+`@gitmsg/pm"; v="0.1.0"`)
	}
	for _, fork := range []string{forkF, forkG} {
		processPM(t, fork, "b00000000000", 7, openIssue)
	}
	ws := gitmsg.Workspace{RepoURL: workspace, Forks: []protocol.RepoID{forkF, forkG}}
	hashes := func(issues []Issue) string {
		out := make([]string, 0, len(issues))
		for _, issue := range issues {
			out = append(out, protocol.RefHash(issue.ID)[:2])
		}
		return strings.Join(out, " ")
	}
	for limit, want := range map[int]string{2: "b0 c2", 3: "b0 c2 c1", 20: "b0 c2 c1 a0"} {
		issues, err := GetWorkspaceIssues(ws, PMQuery{States: []string{"open"}, Limit: limit})
		if err != nil || hashes(issues) != want {
			t.Errorf("limit %d: %s, %v; want %s", limit, hashes(issues), err, want)
		}
	}
}

// TestAdoptedOriginals_hintThatParseRefRefuses collapses a fork original into the workspace copy whose adopts reference has a hint that protocol.ParseRef refuses, such as @feature+x.
func TestAdoptedOriginals_hintThatParseRefRefuses(t *testing.T) {
	setupTestDB(t)
	const workspace, fork = "https://github.com/test/hint-w", "https://github.com/test/hint-fork-f"
	processPM(t, fork, "e10000000000", 1, openIssue)
	processPM(t, workspace, "c10000000000", 2, "Copy\n\n"+`GitMsg: ext="pm"; type="issue"; state="open"; adopts="`+fork+`#commit:e10000000000@feature+x"; v="0.1.0"`)
	ws := gitmsg.Workspace{RepoURL: workspace, Forks: []protocol.RepoID{fork}}
	issues, err := GetWorkspaceIssues(ws, PMQuery{States: []string{"open"}, Limit: 20})
	if want := "w:c100"; err != nil || listedRows(issues) != want {
		t.Errorf("issues = %s, %v; want %s", listedRows(issues), err, want)
	}
	if copied := findAdoptedCopy(ws, protocol.CommitKey{RepoURL: fork, Hash: "e10000000000"}); copied == nil || copied.Hash != "c10000000000" {
		t.Errorf("findAdoptedCopy = %+v, want the copy c10000000000", copied)
	}
}
