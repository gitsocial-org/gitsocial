// members_test.go - Tests for the members and the progress of a milestone by repository, and for the canceled state in the pm readers
package pm

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// processPM puts one pm commit of a repository into the cache through the fetch path.
func processPM(t *testing.T, repoURL, hash string, at int, message string) {
	t.Helper()
	gc := git.Commit{Hash: hash, Author: "Bob", Email: "bob@x.com", Message: message, Timestamp: time.Date(2025, 10, 21, 12, at, 0, 0, time.UTC)}
	if _, err := fetch.ProcessCommits("", []git.Commit{gc}, protocol.RepoID(repoURL), PMBranch, Processors()); err != nil {
		t.Fatalf("ProcessCommits(%s) error = %v", hash, err)
	}
}

// TestMemberProgress_repositoryOfTheMilestone checks that the progress and the members of a milestone are those of its repository: a fork mirror with the same hashes and an issue that names the milestone of another repository by URL do not count.
func TestMemberProgress_repositoryOfTheMilestone(t *testing.T) {
	setupTestDB(t)
	const workspace, fork = "https://github.com/test/members", "https://github.com/test/members-fork"
	const ms = "f1a2c3d4e5f6"
	for _, repo := range []string{workspace, fork} {
		processPM(t, repo, ms, 0, "v1\n\n"+`GitMsg: ext="pm"; type="milestone"; state="open"; v="0.1.0"`)
		processPM(t, repo, "a1a2c3d4e5f6", 1, "Open\n\n"+`GitMsg: ext="pm"; type="issue"; state="open"; milestone="#commit:`+ms+`@gitmsg/pm"; v="0.1.0"`)
		processPM(t, repo, "a2a2c3d4e5f6", 2, "Closed\n\n"+`GitMsg: ext="pm"; type="issue"; state="closed"; milestone="#commit:`+ms+`@gitmsg/pm"; v="0.1.0"`)
	}
	processPM(t, workspace, "a3a2c3d4e5f6", 3, "Other\n\n"+`GitMsg: ext="pm"; type="issue"; state="closed"; milestone="`+fork+`#commit:`+ms+`@gitmsg/pm"; v="0.1.0"`)
	for _, repo := range []string{workspace, fork} {
		listed := GetMilestones(gitmsg.Workspace{}, protocol.RepoID(repo), PMBranch, nil, "", 0)
		if !listed.Success || len(listed.Data) != 1 {
			t.Fatalf("GetMilestones(%s) = %+v, want one milestone", repo, listed)
		}
		if m := listed.Data[0]; m.IssueCount != 2 || m.ClosedCount != 1 {
			t.Errorf("GetMilestones(%s) progress = %d of %d closed, want 1 of 2", repo, m.ClosedCount, m.IssueCount)
		}
		members := GetMilestoneIssues(gitmsg.Workspace{}, listed.Data[0].ID, nil)
		var got []string
		for _, issue := range members.Data {
			got = append(got, string(issue.Repository)+" "+protocol.ParseRef(issue.ID).Value)
		}
		slices.Sort(got)
		if want := []string{repo + " a1a2c3d4e5f6", repo + " a2a2c3d4e5f6"}; !slices.Equal(got, want) {
			t.Errorf("GetMilestoneIssues(%s) = %v, want %v", repo, got, want)
		}
	}
}

// TestMemberIssues_olderThanTheNewestThousand checks that the members of a milestone and of a sprint are each member issue of the repository, also one that is older than its newest 1,000 issues, so the list has the length of the progress count.
func TestMemberIssues_olderThanTheNewestThousand(t *testing.T) {
	setupTestDB(t)
	const repo = "https://github.com/test/members-many"
	const ms, sp = "f1b2c3d4e5f6", "f2b2c3d4e5f6"
	commit := func(hash string, minute int, message string) git.Commit {
		return git.Commit{Hash: hash, Author: "Bob", Email: "bob@x.com", Message: message, Timestamp: time.Date(2025, 10, 21, 12, minute, 0, 0, time.UTC)}
	}
	commits := make([]git.Commit, 0, 1003)
	commits = append(commits,
		commit(ms, 0, "v1\n\n"+`GitMsg: ext="pm"; type="milestone"; state="open"; v="0.1.0"`),
		commit(sp, 1, "Sprint\n\n"+`GitMsg: ext="pm"; type="sprint"; state="active"; v="0.1.0"`),
		commit("a1b2c3d4e5f6", 2, "Old member\n\n"+`GitMsg: ext="pm"; type="issue"; state="open"; milestone="#commit:`+ms+`@gitmsg/pm"; sprint="#commit:`+sp+`@gitmsg/pm"; v="0.1.0"`),
	)
	for i := range 1000 {
		commits = append(commits, commit(fmt.Sprintf("b%011x", i), 3+i, "Other\n\n"+`GitMsg: ext="pm"; type="issue"; state="open"; v="0.1.0"`))
	}
	if _, err := fetch.ProcessCommits("", commits, protocol.RepoID(repo), PMBranch, Processors()); err != nil {
		t.Fatalf("ProcessCommits() error = %v", err)
	}
	milestones := GetMilestones(gitmsg.Workspace{}, protocol.RepoID(repo), PMBranch, nil, "", 0)
	sprints := GetSprints(gitmsg.Workspace{}, protocol.RepoID(repo), PMBranch, nil, "", 0)
	if !milestones.Success || len(milestones.Data) != 1 || !sprints.Success || len(sprints.Data) != 1 {
		t.Fatalf("GetMilestones() = %+v, GetSprints() = %+v, want one of each", milestones, sprints)
	}
	if members := GetMilestoneIssues(gitmsg.Workspace{}, milestones.Data[0].ID, nil); len(members.Data) != 1 || milestones.Data[0].IssueCount != 1 {
		t.Errorf("GetMilestoneIssues() = %d issues, progress count %d, want 1 and 1", len(members.Data), milestones.Data[0].IssueCount)
	}
	if members := GetSprintIssues(gitmsg.Workspace{}, sprints.Data[0].ID, nil); len(members.Data) != 1 || sprints.Data[0].IssueCount != 1 {
		t.Errorf("GetSprintIssues() = %d issues, progress count %d, want 1 and 1", len(members.Data), sprints.Data[0].IssueCount)
	}
}

// TestCanceledState_pmReaders checks that a filter by state and the notification of a state change match each spelling of the canceled state (resolve.IsCanceled).
func TestCanceledState_pmReaders(t *testing.T) {
	setupTestDB(t)
	const repo = "https://github.com/test/canceled"
	for i, state := range []string{"canceled", "cancel" + "led", "open"} {
		hash := []string{"b1a2c3d4e5f6", "b2a2c3d4e5f6", "b3a2c3d4e5f6"}[i]
		processPM(t, repo, hash, i, "Issue "+state+"\n\n"+`GitMsg: ext="pm"; type="issue"; state="open"; assignees="me@x.com"; v="0.1.0"`)
		processPM(t, repo, "e"+hash[1:], 10+i, "Issue "+state+"\n\n"+`GitMsg: ext="pm"; type="issue"; state="`+state+`"; assignees="me@x.com"; edits="#commit:`+hash+`@gitmsg/pm"; v="0.1.0"`)
	}
	for _, filter := range []string{"state:canceled", "state:cancel" + "led"} {
		items, err := GetPMItems(gitmsg.Workspace{}, ItemQuery{RepoURL: repo, FilterStr: filter})
		if err != nil || len(items) != 2 {
			t.Errorf("GetPMItems(%s) = %d items (error %v), want the two canceled issues", filter, len(items), err)
		}
	}
	if items, err := GetPMItems(gitmsg.Workspace{}, ItemQuery{RepoURL: repo, FilterStr: "-state:canceled"}); err != nil || len(items) != 1 {
		t.Errorf("GetPMItems(-state:canceled) = %d items (error %v), want the open issue", len(items), err)
	}
	got, err := getIssueStateChangeNotifications(gitmsg.Workspace{Email: "me@x.com"}, false, 0)
	if err != nil {
		t.Fatalf("getIssueStateChangeNotifications() error = %v", err)
	}
	phrases := make([]string, 0, len(got))
	for _, n := range got {
		phrases = append(phrases, n.Phrase)
	}
	if want := []string{"canceled an issue of yours", "canceled an issue of yours"}; !slices.Equal(phrases, want) {
		t.Errorf("state-change phrases = %q, want %q: one for each spelling of the canceled state", phrases, want)
	}
}

// TestAssigneesFilter_memberByKey checks that assignees:<email> finds each issue that has the person as an assignee, in any case of the email and with other assignees, also after an edit, and that the negation finds the others.
func TestAssigneesFilter_memberByKey(t *testing.T) {
	setupTestDB(t)
	const repo = "https://github.com/test/assignee-filter"
	issue := func(assignees string) string {
		return "Issue\n\n" + `GitMsg: ext="pm"; type="issue"; state="open"; assignees="` + assignees + `"; v="0.1.0"`
	}
	processPM(t, repo, "c1a2c3d4e5f6", 1, issue("Bob@Example.com"))
	processPM(t, repo, "c2a2c3d4e5f6", 2, issue("carol@x.com, bob@example.com"))
	processPM(t, repo, "c3a2c3d4e5f6", 3, issue("carol@x.com"))
	processPM(t, repo, "c4a2c3d4e5f6", 4, issue("carol@x.com"))
	processPM(t, repo, "e4a2c3d4e5f6", 5, "Issue\n\n"+`GitMsg: ext="pm"; type="issue"; state="open"; assignees="BOB@example.com, dave@x.com"; edits="#commit:c4a2c3d4e5f6@gitmsg/pm"; v="0.1.0"`)
	processPM(t, repo, "c5a2c3d4e5f6", 6, "Issue\n\n"+`GitMsg: ext="pm"; type="issue"; state="open"; v="0.1.0"`)
	hashes := func(filter string) []string {
		items, err := GetPMItems(gitmsg.Workspace{}, ItemQuery{RepoURL: repo, FilterStr: filter})
		if err != nil {
			t.Fatalf("GetPMItems(%s) error = %v", filter, err)
		}
		out := make([]string, 0, len(items))
		for _, it := range items {
			out = append(out, it.Hash)
		}
		slices.Sort(out)
		return out
	}
	for _, filter := range []string{"assignees:bob@example.com", "assignees:Bob@Example.COM"} {
		if got, want := hashes(filter), []string{"c1a2c3d4e5f6", "c2a2c3d4e5f6", "c4a2c3d4e5f6"}; !slices.Equal(got, want) {
			t.Errorf("GetPMItems(%s) = %v, want %v", filter, got, want)
		}
	}
	if got, want := hashes("-assignees:bob@example.com"), []string{"c3a2c3d4e5f6", "c5a2c3d4e5f6"}; !slices.Equal(got, want) {
		t.Errorf("GetPMItems(-assignees:bob@example.com) = %v, want %v", got, want)
	}
}

// TestAssigneesFilter_commaText checks that assignees:<a>,<b> finds each issue that has each entry as an assignee, by the key and in each order, and that the negation finds the others.
func TestAssigneesFilter_commaText(t *testing.T) {
	setupTestDB(t)
	const repo = "https://github.com/test/assignee-comma"
	issue := func(assignees string) string {
		return "Issue\n\n" + `GitMsg: ext="pm"; type="issue"; state="open"; assignees="` + assignees + `"; v="0.1.0"`
	}
	processPM(t, repo, "d1a2c3d4e5f6", 1, issue("carol@example.com,Bob@Example.com"))
	processPM(t, repo, "d2a2c3d4e5f6", 2, issue("Bob@Example.com"))
	processPM(t, repo, "d3a2c3d4e5f6", 3, issue("carol@example.com, bob@example.com, dave@example.com"))
	processPM(t, repo, "d4a2c3d4e5f6", 4, "Issue\n\n"+`GitMsg: ext="pm"; type="issue"; state="open"; v="0.1.0"`)
	tests := []struct {
		filter string
		want   []string
	}{
		{"assignees:carol@example.com", []string{"d1a2c3d4e5f6", "d3a2c3d4e5f6"}},
		{"assignees:carol@example.com,Bob@Example.com", []string{"d1a2c3d4e5f6", "d3a2c3d4e5f6"}},
		{"assignees:bob@example.com,CAROL@example.com", []string{"d1a2c3d4e5f6", "d3a2c3d4e5f6"}},
		{"assignees:carol@example.com,erin@example.com", []string{}},
		{"-assignees:carol@example.com,Bob@Example.com", []string{"d2a2c3d4e5f6", "d4a2c3d4e5f6"}},
	}
	for _, tt := range tests {
		items, err := GetPMItems(gitmsg.Workspace{}, ItemQuery{RepoURL: repo, FilterStr: tt.filter})
		if err != nil {
			t.Fatalf("GetPMItems(%s) error = %v", tt.filter, err)
		}
		got := []string{}
		for _, it := range items {
			got = append(got, it.Hash)
		}
		slices.Sort(got)
		if !slices.Equal(got, tt.want) {
			t.Errorf("GetPMItems(%s) = %v, want %v", tt.filter, got, tt.want)
		}
	}
}
