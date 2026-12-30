// filter_terms_test.go - The terms of the pm filter on the list and on the count
package pm

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// filterTermsRepo is the repository of the issues that filterTermsFixture caches.
const filterTermsRepo = protocol.RepoID("https://forge.example/team/app")

// filterTermsFixture caches issues with labels, states, assignees and due dates at one hour apart, and returns the workspace of the date 2025-10-21.
func filterTermsFixture(t *testing.T) gitmsg.Workspace {
	t.Helper()
	at := time.Date(2025, 10, 21, 12, 0, 0, 0, time.UTC)
	rows := []struct{ hash, labels, state, assignees, due string }{
		{"f00000000001", "priority/high, kind/bug", "open", "amy@forge.example", "2025-10-01"},
		{"f00000000002", "priority/highest", "open", "", "2025-10-30"},
		{"f00000000003", "xpriority/high", "closed", "amy@forge.example", "2025-10-01"},
		{"f00000000004", "kind/bugfix", "canceled", "bo@forge.example", "2025-10-02"},
		{"f00000000005", "", "open", "", ""},
		{"f00000000006", "", "closed", "", ""},
	}
	for i, row := range rows {
		if err := cache.InsertCommits([]cache.Commit{{Hash: row.hash, RepoURL: filterTermsRepo, Branch: pmTestBranch, AuthorName: "A", AuthorEmail: "a@forge.example",
			Message:   fmt.Sprintf("Issue %d\n\nGitMsg: ext=\"pm\"; type=\"issue\"; labels=\"%s\"; v=\"0.1.0\"", i, row.labels),
			Timestamp: at.Add(time.Duration(i) * time.Hour)}}); err != nil {
			t.Fatal(err)
		}
		if err := InsertPMItem(PMItem{RepoURL: filterTermsRepo, Hash: row.hash, Branch: pmTestBranch, Type: "issue", State: row.state, Assignees: row.assignees, Due: row.due}); err != nil {
			t.Fatal(err)
		}
	}
	return gitmsg.Workspace{RepoURL: filterTermsRepo, Today: "2025-10-21"}
}

// filteredHashes lists the hashes of GetPMItems for a filter text over the fixture.
func filteredHashes(t *testing.T, ws gitmsg.Workspace, filter string) []string {
	t.Helper()
	items, err := GetPMItems(ws, ItemQuery{RepoURL: filterTermsRepo, FilterStr: filter})
	if err != nil {
		t.Fatalf("GetPMItems(%q): %v", filter, err)
	}
	hashes := make([]string, 0, len(items))
	for _, item := range items {
		hashes = append(hashes, item.Hash)
	}
	slices.Sort(hashes)
	return hashes
}

// TestPMFilter_labelTermIsTheWholeLabel: priority:high matches the label priority/high, not priority/highest or xpriority/high.
func TestPMFilter_labelTermIsTheWholeLabel(t *testing.T) {
	setupTestDB(t)
	ws := filterTermsFixture(t)
	if got := filteredHashes(t, ws, "priority:high"); !slices.Equal(got, []string{"f00000000001"}) {
		t.Errorf("priority:high = %v, want only the issue with priority/high", got)
	}
	if got := filteredHashes(t, ws, "-priority:high"); slices.Contains(got, "f00000000001") || len(got) != 5 {
		t.Errorf("-priority:high = %v, want each other issue", got)
	}
	if got := filteredHashes(t, ws, "kind:bug"); !slices.Equal(got, []string{"f00000000001"}) {
		t.Errorf("kind:bug = %v, want only the issue with kind/bug", got)
	}
}

// TestPMFilter_overdueIsOpen: due:overdue matches an open issue with a due date before today, as resolve.Overdue, and no closed or canceled issue.
func TestPMFilter_overdueIsOpen(t *testing.T) {
	setupTestDB(t)
	ws := filterTermsFixture(t)
	if got := filteredHashes(t, ws, "due:overdue"); !slices.Equal(got, []string{"f00000000001"}) {
		t.Errorf("due:overdue = %v, want only the open issue with a past due date", got)
	}
}

// TestGetPMItemsCount_equalsTheList: the count equals the length of the list for each term of the query.
func TestGetPMItemsCount_equalsTheList(t *testing.T) {
	setupTestDB(t)
	ws := filterTermsFixture(t)
	since, until := time.Date(2025, 10, 21, 13, 0, 0, 0, time.UTC), time.Date(2025, 10, 21, 14, 0, 0, 0, time.UTC)
	cases := map[string]ItemQuery{
		"none":      {},
		"types":     {Types: []string{"issue"}},
		"states":    {States: []string{"open"}},
		"branch":    {Branch: pmTestBranch},
		"workspace": {Workspace: filterTermsRepo},
		"labels":    {Labels: []string{"kind/bug"}},
		"assignee":  {Assignee: "amy@forge.example"},
		"since":     {Since: &since},
		"until":     {Until: &until},
		"filter":    {FilterStr: "state:open priority:high"},
		"due":       {FilterStr: "due:overdue"},
		"assignees": {FilterStr: "assignees:amy@forge.example"},
		"text":      {FilterStr: `"Issue 2"`},
	}
	for name, q := range cases {
		q.RepoURL = filterTermsRepo
		items, err := GetPMItems(ws, q)
		if err != nil {
			t.Fatalf("%s: GetPMItems: %v", name, err)
		}
		count, err := GetPMItemsCount(ws, q)
		if err != nil {
			t.Fatalf("%s: GetPMItemsCount: %v", name, err)
		}
		if count != len(items) {
			t.Errorf("%s: count = %d, list = %d", name, count, len(items))
		}
	}
}

// TestPMFilter_negatedTermIsTheRest: for each field term, the term and its negated form are a partition of the list, also for an item with no value in the field.
func TestPMFilter_negatedTermIsTheRest(t *testing.T) {
	setupTestDB(t)
	ws := filterTermsFixture(t)
	all := filteredHashes(t, ws, "")
	for _, term := range []string{"due:overdue", "due:today", "due:week", "due:7d", "due:2025-10-01", "state:open", "state:closed", "state:canceled", "milestone:f00000000009", "parent:f00000000009", "root:f00000000009", "assignees:amy@forge.example", "priority:high"} {
		plus, minus := filteredHashes(t, ws, term), filteredHashes(t, ws, "-"+term)
		union := slices.Sorted(slices.Values(append(slices.Clone(plus), minus...)))
		if !slices.Equal(union, all) {
			t.Errorf("%s = %v and -%s = %v, want a partition of %v", term, plus, term, minus, all)
		}
	}
}
