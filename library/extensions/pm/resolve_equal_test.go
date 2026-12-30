// resolve_equal_test.go - The pm readers give the items, the hierarchy, the links, the members, the progress and the board placement of resolve for each pm case of the corpus, in each order of arrival
package pm

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// equalCase is one case of the corpus that starts from messages.
type equalCase struct {
	Name string `json:"name"`
	In   struct {
		Commits []struct {
			SHA     string `json:"sha"`
			Author  string `json:"author"`
			Email   string `json:"email"`
			Time    int64  `json:"time"`
			Message string `json:"message"`
		} `json:"commits"`
	} `json:"in"`
}

// equalBoard is the board of the equality test: a label column between two state columns.
var equalBoard = resolve.Board{ID: "equal", Name: "Equal", Columns: []resolve.Column{{Name: "Open", Filter: "state:open"}, {Name: "Review", Filter: "status:review"}, {Name: "Closed", Filter: "state:closed"}}}

// readEqualCases reads the cases of the pm files of the corpus.
func readEqualCases(t *testing.T) []equalCase {
	t.Helper()
	files := []string{"hierarchy.json", "links.json", "members.json"}
	all := make([]equalCase, 0, 8*len(files))
	for _, file := range files {
		raw, err := os.ReadFile("../../core/resolve/testdata/corpus/" + file)
		if err != nil {
			t.Fatalf("read the corpus: %v", err)
		}
		var cases []equalCase
		if err := json.Unmarshal(raw, &cases); err != nil {
			t.Fatalf("parse %s: %v", file, err)
		}
		all = append(all, cases...)
	}
	return all
}

// equalState is what the pm readers give for the items of a case, each list sorted.
type equalState struct {
	Items    map[string]string
	Children map[string][]string
	Links    map[string][3][]string
	Members  map[string][]string
	Progress map[string][2]int
	Board    map[string]int
}

// sortedHashes returns the hashes of issue refs, sorted.
func sortedHashes(refs []protocol.ResolvedRef) []string {
	out := make([]string, 0, len(refs))
	for _, r := range refs {
		out = append(out, r.Hash)
	}
	slices.Sort(out)
	return out
}

// linkHashes returns the hashes of the keys of resolve.Links, sorted: a key that is not a hash of this repository by the value protocol.ParseRef gives.
func linkHashes(keys []string) []string {
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, protocol.ParseRef(k).Value)
	}
	slices.Sort(out)
	return out
}

// readEqualState reads the live items, the children, the links, the members, the progress and the board placement of the pm readers.
func readEqualState(t *testing.T, workdir, repo string) equalState {
	t.Helper()
	s := equalState{Items: map[string]string{}, Children: map[string][]string{}, Links: map[string][3][]string{}, Members: map[string][]string{}, Progress: map[string][2]int{}, Board: map[string]int{}}
	items, err := GetPMItems(gitmsg.Workspace{}, ItemQuery{RepoURL: protocol.RepoID(repo)})
	if err != nil {
		t.Fatalf("GetPMItems() error = %v", err)
	}
	for _, item := range items {
		s.Items[item.Hash] = item.Type + " " + item.State
		ref := protocol.CreateRef(protocol.RefTypeCommit, item.Hash, item.RepoURL, item.Branch)
		switch item.Type {
		case string(ItemTypeIssue):
			if children := GetChildIssues(gitmsg.Workspace{}, protocol.CommitKey{RepoURL: item.RepoURL, Hash: item.Hash}); !children.Success {
				t.Fatalf("GetChildIssues(%s) failed: %s", item.Hash, children.Error.Message)
			} else if len(children.Data) > 0 {
				for _, c := range children.Data {
					s.Children[item.Hash] = append(s.Children[item.Hash], protocol.ParseRef(c.ID).Value)
				}
				slices.Sort(s.Children[item.Hash])
			}
			if issue := PMItemToIssue(item); len(issue.Blocks)+len(issue.BlockedBy)+len(issue.Related) > 0 {
				s.Links[item.Hash] = [3][]string{sortedHashes(issue.Blocks), sortedHashes(issue.BlockedBy), sortedHashes(issue.Related)}
			}
		case string(ItemTypeMilestone), string(ItemTypeSprint):
			members := GetMilestoneIssues(gitmsg.Workspace{}, ref, nil)
			count, closed := 0, 0
			if item.Type == string(ItemTypeSprint) {
				members = GetSprintIssues(gitmsg.Workspace{}, ref, nil)
				if got := GetSprint(gitmsg.Workspace{}, ref); got.Success {
					count, closed = got.Data.IssueCount, got.Data.ClosedCount
				}
			} else if got := GetMilestone(gitmsg.Workspace{}, ref); got.Success {
				count, closed = got.Data.IssueCount, got.Data.ClosedCount
			}
			for _, m := range members.Data {
				s.Members[item.Hash] = append(s.Members[item.Hash], protocol.ParseRef(m.ID).Value)
			}
			slices.Sort(s.Members[item.Hash])
			if count > 0 {
				s.Progress[item.Hash] = [2]int{count, closed}
			}
		}
	}
	listed := map[string][2]int{}
	for _, m := range GetMilestones(gitmsg.Workspace{}, protocol.RepoID(repo), PMBranch, nil, "", 0).Data {
		listed[protocol.ParseRef(m.ID).Value] = [2]int{m.IssueCount, m.ClosedCount}
	}
	for _, sp := range GetSprints(gitmsg.Workspace{}, protocol.RepoID(repo), PMBranch, nil, "", 0).Data {
		listed[protocol.ParseRef(sp.ID).Value] = [2]int{sp.IssueCount, sp.ClosedCount}
	}
	for hash, p := range listed {
		if p != s.Progress[hash] {
			t.Errorf("the list progress of %s is %v, the detail progress %v", hash, p, s.Progress[hash])
		}
	}
	board := GetBoardViewByID(gitmsg.ReadWorkspace(workdir), equalBoard.ID)
	if !board.Success {
		t.Fatalf("GetBoardViewByID() failed: %s", board.Error.Message)
	}
	for col, c := range board.Data.Columns {
		for _, issue := range c.Issues {
			s.Board[protocol.ParseRef(issue.ID).Value] = col
		}
	}
	return s
}

// resolveEqualState returns what resolve gives for the entries of a case.
func resolveEqualState(entries []resolve.Entry) equalState {
	items := resolve.Items(entries, "")
	want := equalState{Items: map[string]string{}, Children: map[string][]string{}, Links: map[string][3][]string{}, Members: map[string][]string{}, Progress: map[string][2]int{}, Board: map[string]int{}}
	hashes := make([]string, len(items))
	for i, it := range items {
		hashes[i] = entries[it.Versions[0]].Hash
	}
	filters := make([]string, len(equalBoard.Columns))
	for i, c := range equalBoard.Columns {
		filters[i] = c.Filter
	}
	hierarchy, members, links := resolve.Hierarchy(entries, items, ""), resolve.Members(entries, items, ""), resolve.Links(entries, items, "")
	for i, it := range items {
		if it.Retracted || entries[it.Versions[0]].Ext != "pm" {
			continue
		}
		typ := cmpOr(it.Fields["type"], resolve.DefaultType("pm"))
		want.Items[hashes[i]] = typ + " " + resolve.ItemState(it.Fields["state"])
		if p := hierarchy[i].Parent; p >= 0 {
			want.Children[hashes[p]] = append(want.Children[hashes[p]], hashes[i])
		}
		if m := members[i]; m.Milestone >= 0 {
			want.Members[hashes[m.Milestone]] = append(want.Members[hashes[m.Milestone]], hashes[i])
		}
		if m := members[i]; m.Sprint >= 0 {
			want.Members[hashes[m.Sprint]] = append(want.Members[hashes[m.Sprint]], hashes[i])
		}
		if typ == string(ItemTypeIssue) {
			if l := links[i]; len(l.Blocks)+len(l.BlockedBy)+len(l.Related) > 0 {
				want.Links[hashes[i]] = [3][]string{linkHashes(l.Blocks), linkHashes(l.BlockedBy), linkHashes(l.Related)}
			}
			want.Board[hashes[i]] = resolve.BoardColumn(it.Fields, filters)
		}
		if m := members[i]; m.Total > 0 {
			want.Progress[hashes[i]] = [2]int{m.Total, m.Closed}
		}
	}
	for _, list := range []map[string][]string{want.Children, want.Members} {
		for k := range list {
			slices.Sort(list[k])
		}
	}
	return want
}

// cmpOr returns a, else b.
func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// TestCacheEqualsResolve_pm: for each pm case of the corpus, in each order of testutil.ArrivalOrders through the fetch path with the pm processors, GetPMItems gives the items and states of resolve, GetChildIssues the children of resolve.Hierarchy, the issue readers the links of resolve.Links with their inverse, GetMilestoneIssues and GetSprintIssues the members of resolve.Members, GetMilestone and GetSprint its progress, and GetBoardViewByID the columns of resolve.BoardColumn.
func TestCacheEqualsResolve_pm(t *testing.T) {
	workdir := cloneFixture(t)
	if err := SetBoardConfig(gitmsg.ReadWorkspace(workdir), equalBoard); err != nil {
		t.Fatalf("SetBoardConfig() error = %v", err)
	}
	repo := gitmsg.ReadWorkspace(workdir).RepoURL
	for _, c := range readEqualCases(t) {
		entries := make([]resolve.Entry, len(c.In.Commits))
		for i, commit := range c.In.Commits {
			entries[i] = resolve.Entry{Hash: commit.SHA[:12], Author: commit.Author, Email: commit.Email, Time: commit.Time, Fields: map[string]string{}}
			if msg := protocol.ParseMessage(commit.Message); msg != nil {
				entries[i].Ext, entries[i].Fields = msg.Header.Ext, msg.Header.Fields
			}
		}
		want := resolveEqualState(entries)
		times, branches := make([]int64, len(entries)), make([]string, len(entries))
		for i, e := range entries {
			times[i], branches[i] = e.Time, PMBranch
		}
		for _, order := range testutil.ArrivalOrders {
			t.Run(c.Name+"/"+order, func(t *testing.T) {
				setupTestDB(t)
				for _, batch := range testutil.ArrivalBatches(order, times, branches) {
					commits := make([]git.Commit, 0, len(batch))
					for _, i := range batch {
						commit := c.In.Commits[i]
						commits = append(commits, git.Commit{Hash: entries[i].Hash, Author: commit.Author, Email: commit.Email, Message: commit.Message, Timestamp: time.Unix(commit.Time, 0)})
					}
					if _, err := fetch.ProcessCommits("", commits, repo, PMBranch, Processors()); err != nil {
						t.Fatalf("ProcessCommits() error = %v", err)
					}
				}
				if _, err := cache.ReconcileVersions(); err != nil {
					t.Fatalf("ReconcileVersions() error = %v", err)
				}
				if got, wantText := fmt.Sprintf("%v", readEqualState(t, workdir, string(repo))), fmt.Sprintf("%v", want); got != wantText {
					t.Errorf("\ncache   %s\nresolve %s", got, wantText)
				}
			})
		}
	}
}
