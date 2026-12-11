// group_test.go - Tests for the search query and result grouping over a seeded cache
package search

import (
	"database/sql"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// The search package sits under core and cannot import an extension, so the
// tables it LEFT JOINs are declared here from each extension's schema.go.
const pmSchemaForSearchTest = `
CREATE TABLE IF NOT EXISTS pm_items (
    repo_url TEXT NOT NULL, hash TEXT NOT NULL, branch TEXT NOT NULL,
    type TEXT NOT NULL, state TEXT NOT NULL DEFAULT 'open',
    assignees TEXT, due TEXT, start_date TEXT, end_date TEXT,
    milestone_repo_url TEXT, milestone_hash TEXT, milestone_branch TEXT,
    sprint_repo_url TEXT, sprint_hash TEXT, sprint_branch TEXT,
    parent_repo_url TEXT, parent_hash TEXT, parent_branch TEXT,
    root_repo_url TEXT, root_hash TEXT, root_branch TEXT, labels TEXT,
    PRIMARY KEY (repo_url, hash, branch)
);
CREATE TABLE IF NOT EXISTS pm_assignees (
    repo_url TEXT NOT NULL, hash TEXT NOT NULL, branch TEXT NOT NULL, email TEXT NOT NULL,
    PRIMARY KEY (repo_url, hash, branch, email)
);
`

const reviewSchemaForSearchTest = `
CREATE TABLE IF NOT EXISTS review_items (
    repo_url TEXT NOT NULL, hash TEXT NOT NULL, branch TEXT NOT NULL,
    type TEXT NOT NULL, state TEXT, draft INTEGER DEFAULT 0,
    base TEXT, base_tip TEXT, head TEXT, head_tip TEXT,
    depends_on TEXT, closes TEXT, reviewers TEXT,
    pull_request_repo_url TEXT, pull_request_hash TEXT, pull_request_branch TEXT,
    commit_ref TEXT, file TEXT,
    old_line INTEGER, new_line INTEGER, old_line_end INTEGER, new_line_end INTEGER,
    review_state TEXT, suggestion INTEGER DEFAULT 0,
    PRIMARY KEY (repo_url, hash, branch)
);
CREATE TABLE IF NOT EXISTS review_reviewers (
    repo_url TEXT NOT NULL, hash TEXT NOT NULL, branch TEXT NOT NULL, email TEXT NOT NULL,
    PRIMARY KEY (repo_url, hash, branch, email)
);
`

const releaseSchemaForSearchTest = `
CREATE TABLE IF NOT EXISTS release_items (
    repo_url TEXT NOT NULL, hash TEXT NOT NULL, branch TEXT NOT NULL,
    tag TEXT, version TEXT, prerelease INTEGER DEFAULT 0,
    artifacts TEXT, artifact_url TEXT, checksums TEXT, signed_by TEXT, sbom TEXT,
    PRIMARY KEY (repo_url, hash, branch)
);
`

const socialSchemaForSearchTest = `
CREATE TABLE IF NOT EXISTS social_items (
    repo_url TEXT NOT NULL, hash TEXT NOT NULL, branch TEXT NOT NULL,
    type TEXT NOT NULL,
    original_repo_url TEXT, original_hash TEXT, original_branch TEXT,
    reply_to_repo_url TEXT, reply_to_hash TEXT, reply_to_branch TEXT,
    PRIMARY KEY (repo_url, hash, branch)
);
`

// testRepoURL is the repository every seeded row belongs to.
const testRepoURL = "https://github.com/u/r"

// execTestSQL runs one statement against the open test cache.
func execTestSQL(t *testing.T, query string, args ...interface{}) {
	t.Helper()
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(query, args...)
		return err
	}); err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

// seedCommit writes one commit through cache.InsertCommits, the path that fills
// core_commits.labels and the core_labels linking table from the GitMsg header.
func seedCommit(t *testing.T, hash, authorName, authorEmail, subject, ext string, fields map[string]string, minutesAgo int) {
	t.Helper()
	message := testutil.Must(protocol.FormatMessage(subject, protocol.Header{Ext: ext, V: "1", Fields: fields}, nil))
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: hash, RepoURL: testRepoURL, Branch: "main",
		AuthorName: authorName, AuthorEmail: authorEmail,
		Message:   message,
		Timestamp: time.Date(2026, 3, 14, 12, 0, 0, 0, time.UTC).Add(-time.Duration(minutesAgo) * time.Minute),
	}}); err != nil {
		t.Fatalf("InsertCommits %s: %v", hash, err)
	}
}

// Corpus hashes, one per seeded item. Ordered newest first by timestamp.
const (
	hashIssueOpen   = "aaaaaaaaaaaa1111"
	hashIssueClosed = "bbbbbbbbbbbb2222"
	hashPullRequest = "cccccccccccc3333"
	hashRelease     = "dddddddddddd4444"
	hashPost        = "eeeeeeeeeeee5555"
	hashMilestone   = "ffffffffffff6666"
)

// seedCorpus fills a temp cache with one item per extension: two issues, a pull
// request, a release, a post and a milestone. Labels are authored on the commit
// header, so every item type carries them the way the fetch path writes them.
func seedCorpus(t *testing.T) {
	t.Helper()
	cache.RegisterSchema("pm", pmSchemaForSearchTest)
	cache.RegisterSchema("review", reviewSchemaForSearchTest)
	cache.RegisterSchema("release", releaseSchemaForSearchTest)
	cache.RegisterSchema("social", socialSchemaForSearchTest)
	testutil.OpenTempCache(t, "")

	seedCommit(t, hashMilestone, "Alice", "alice@test.com", "Release 1.0\n\nThe first stable cut.", "pm",
		map[string]string{"type": "milestone", "state": "open"}, 0)
	execTestSQL(t, `INSERT INTO pm_items (repo_url, hash, branch, type, state) VALUES (?, ?, 'main', 'milestone', 'open')`,
		testRepoURL, hashMilestone)

	seedCommit(t, hashIssueOpen, "Alice", "alice@test.com", "Broken parser", "pm",
		map[string]string{"type": "issue", "state": "open", "labels": "bug,ui"}, 1)
	execTestSQL(t, `INSERT INTO pm_items (repo_url, hash, branch, type, state, assignees, labels,
		milestone_repo_url, milestone_hash, milestone_branch)
		VALUES (?, ?, 'main', 'issue', 'open', 'alice@test.com,bob@test.com', 'bug,ui', ?, ?, 'main')`,
		testRepoURL, hashIssueOpen, testRepoURL, hashMilestone)
	seedLinkRows(t, "pm_assignees", hashIssueOpen, "alice@test.com", "bob@test.com")

	seedCommit(t, hashIssueClosed, "Bob", "bob@test.com", "Slow startup", "pm",
		map[string]string{"type": "issue", "state": "closed", "labels": "bug"}, 2)
	execTestSQL(t, `INSERT INTO pm_items (repo_url, hash, branch, type, state, assignees, labels)
		VALUES (?, ?, 'main', 'issue', 'closed', 'bob@test.com', 'bug')`, testRepoURL, hashIssueClosed)
	seedLinkRows(t, "pm_assignees", hashIssueClosed, "bob@test.com")

	seedCommit(t, hashPullRequest, "Alice", "alice@test.com", "Add the parser", "review",
		map[string]string{"type": "pull-request", "state": "open", "base": "main", "labels": "ui"}, 3)
	execTestSQL(t, `INSERT INTO review_items (repo_url, hash, branch, type, state, reviewers, base, head)
		VALUES (?, ?, 'main', 'pull-request', 'open', 'carol@test.com', 'main', 'feature')`, testRepoURL, hashPullRequest)
	seedLinkRows(t, "review_reviewers", hashPullRequest, "carol@test.com")

	seedCommit(t, hashRelease, "Bob", "bob@test.com", "Cut v1.0.0", "release",
		map[string]string{"tag": "v1.0.0", "labels": "ui"}, 4)
	execTestSQL(t, `INSERT INTO release_items (repo_url, hash, branch, tag, version)
		VALUES (?, ?, 'main', 'v1.0.0', '1.0.0')`, testRepoURL, hashRelease)

	seedCommit(t, hashPost, "Carol", "carol@test.com", "Hello world", "social",
		map[string]string{"type": "post", "labels": "bug"}, 5)
	execTestSQL(t, `INSERT INTO social_items (repo_url, hash, branch, type) VALUES (?, ?, 'main', 'post')`,
		testRepoURL, hashPost)
}

// seedLinkRows writes the email rows of one item into a linking table, as the extension does beside its CSV column.
func seedLinkRows(t *testing.T, table, hash string, emails ...string) {
	t.Helper()
	for _, email := range emails {
		execTestSQL(t, `INSERT INTO `+table+` (repo_url, hash, branch, email) VALUES (?, ?, 'main', ?)`, testRepoURL, hash, email)
	}
}

// corpusGroups runs the seeded corpus through the search query and groups it.
func corpusGroups(t *testing.T, field string) []Group {
	t.Helper()
	items, err := queryItems(searchQuery{RepoURLs: []protocol.RepoID{testRepoURL}})
	if err != nil {
		t.Fatalf("queryItems: %v", err)
	}
	if len(items) != 6 {
		t.Fatalf("queryItems returned %d rows, want the 6 seeded items", len(items))
	}
	scored := make([]ScoredItem, len(items))
	for i := range items {
		scored[i] = ScoredItem{Item: items[i], Score: 1}
	}
	return groupBy(scored, field, 0, false)
}

// keysAndCounts flattens groups to "key=count" pairs in the order returned.
func keysAndCounts(groups []Group) []string {
	out := make([]string, 0, len(groups))
	for _, g := range groups {
		out = append(out, g.Key+"="+strconv.Itoa(g.Count))
	}
	return out
}

// TestGroupByFields pins the --group-by fields to the set and the order that CLI.md documents.
func TestGroupByFields(t *testing.T) {
	documented := []string{"state", "author", "type", "extension", "repo", "label", "assignee", "reviewer", "milestone", "base"}
	if got := GroupByFields(); !reflect.DeepEqual(got, documented) {
		t.Errorf("GroupByFields() = %q, CLI.md documents %q", got, documented)
	}
}

// TestTypeNames: each type name other than the four social types maps to an extension filter.
func TestTypeNames(t *testing.T) {
	for _, name := range TypeNames() {
		social := name == "post" || name == "comment" || name == "repost" || name == "quote"
		if got := extFilterFromType(name); (got == nil) != social {
			t.Errorf("extFilterFromType(%q) = %v, social type %v", name, got, social)
		}
	}
}

// TestSplitCSVOrNone covers empty, absent and whitespace-only CSV fields, which
// all collapse to the single "(none)" bucket.
func TestSplitCSVOrNone(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []string
	}{
		{"empty", "", []string{"(none)"}},
		{"single", "bug", []string{"bug"}},
		{"two", "bug,ui", []string{"bug", "ui"}},
		{"padded", " bug , ui ", []string{"bug", "ui"}},
		{"empty middle element", "bug,,ui", []string{"bug", "ui"}},
		{"trailing comma", "bug,", []string{"bug"}},
		{"only separators", ",,,", []string{"(none)"}},
		{"only whitespace", "   ", []string{"(none)"}},
		{"whitespace between separators", " , ", []string{"(none)"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := splitCSVOrNone(tt.input); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("splitCSVOrNone(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

// TestExtractGroupKeys checks that every field reads the column the search query
// already carries on the row, with "(none)" when the row does not carry it.
func TestExtractGroupKeys(t *testing.T) {
	full := ScoredItem{Item: Item{
		RepoURL:     testRepoURL,
		AuthorName:  "Alice Smith",
		AuthorEmail: "alice@test.com",
		Type:        "issue",
		Extension:   "pm",
		State:       "open",
		Labels:      "bug, ui",
		Assignees:   "alice@test.com,bob@test.com",
		Reviewers:   "carol@test.com",
		Base:        "main",
	}}
	tests := []struct {
		field string
		want  []string
	}{
		{"state", []string{"open"}},
		{"author", []string{"alice@test.com"}},
		{"type", []string{"issue"}},
		{"extension", []string{"pm"}},
		{"repo", []string{testRepoURL}},
		{"label", []string{"bug", "ui"}},
		{"assignee", []string{"alice@test.com", "bob@test.com"}},
		{"reviewer", []string{"carol@test.com"}},
		{"base", []string{"main"}},
	}
	for _, tt := range tests {
		t.Run(tt.field, func(t *testing.T) {
			if got := extractGroupKeys(full, tt.field); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("extractGroupKeys(%q) = %v, want %v", tt.field, got, tt.want)
			}
		})
	}

	t.Run("field the item does not carry", func(t *testing.T) {
		empty := ScoredItem{}
		for _, field := range []string{"state", "author", "type", "extension", "repo", "label", "assignee", "reviewer", "milestone", "base"} {
			if got := extractGroupKeys(empty, field); !reflect.DeepEqual(got, []string{"(none)"}) {
				t.Errorf("extractGroupKeys(empty, %q) = %v, want [(none)]", field, got)
			}
		}
	})

	t.Run("unknown field buckets everything under (none)", func(t *testing.T) {
		if got := extractGroupKeys(full, "sprint"); !reflect.DeepEqual(got, []string{"(none)"}) {
			t.Errorf("got %v, want [(none)]", got)
		}
	})

	t.Run("author groups by email not display name", func(t *testing.T) {
		item := ScoredItem{Item: Item{AuthorName: "Alice Smith"}}
		if got := extractGroupKeys(item, "author"); !reflect.DeepEqual(got, []string{"(none)"}) {
			t.Errorf("got %v, want [(none)]: grouping keys on AuthorEmail", got)
		}
	})
}

// TestGroupByEveryField walks every --group-by mode over one seeded corpus and
// pins the keys, the counts and the order the CLI prints them in.
func TestGroupByEveryField(t *testing.T) {
	seedCorpus(t)
	tests := []struct {
		field string
		want  []string
	}{
		{"label", []string{"bug=3", "ui=3", "(none)=1"}},
		{"state", []string{"open=3", "(none)=2", "closed=1"}},
		{"author", []string{"alice@test.com=3", "bob@test.com=2", "carol@test.com=1"}},
		{"type", []string{"issue=2", "milestone=1", "post=1", "pull-request=1", "v1.0.0=1"}},
		{"extension", []string{"pm=3", "release=1", "review=1", "social=1"}},
		{"repo", []string{testRepoURL + "=6"}},
		{"assignee", []string{"(none)=4", "bob@test.com=2", "alice@test.com=1"}},
		{"reviewer", []string{"(none)=5", "carol@test.com=1"}},
		{"base", []string{"(none)=5", "main=1"}},
		{"milestone", []string{"(none)=5", "Release 1.0=1"}},
	}
	for _, tt := range tests {
		t.Run(tt.field, func(t *testing.T) {
			if got := keysAndCounts(corpusGroups(t, tt.field)); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("group-by %s = %v, want %v", tt.field, got, tt.want)
			}
		})
	}
}

// TestGroupByLabelReachesEveryItemType checks that a release and a post carrying
// labels group under those labels instead of falling into "(none)".
func TestGroupByLabelReachesEveryItemType(t *testing.T) {
	seedCorpus(t)
	groups := corpusGroups(t, "label")
	members := make(map[string][]string)
	for _, g := range groups {
		for _, item := range g.Items {
			members[g.Key] = append(members[g.Key], item.Hash)
		}
	}
	if !containsHash(members["ui"], hashRelease) {
		t.Errorf("release is not in the ui group: %v", members["ui"])
	}
	if !containsHash(members["bug"], hashPost) {
		t.Errorf("post is not in the bug group: %v", members["bug"])
	}
	if containsHash(members["(none)"], hashRelease) || containsHash(members["(none)"], hashPost) {
		t.Errorf("a labeled item fell into (none): %v", members["(none)"])
	}
}

// containsHash reports whether the short hashes hold the given full hash.
func containsHash(short []string, full string) bool {
	for _, s := range short {
		if s == full[:12] {
			return true
		}
	}
	return false
}

// TestGroupByTieBreakIsStable checks that groups of equal count come back in
// name order, and in the same order on a second run.
func TestGroupByTieBreakIsStable(t *testing.T) {
	seedCorpus(t)
	first := keysAndCounts(corpusGroups(t, "label"))
	second := keysAndCounts(corpusGroups(t, "label"))
	if !reflect.DeepEqual(first, second) {
		t.Errorf("two runs disagree: %v then %v", first, second)
	}
	if !reflect.DeepEqual(first, []string{"bug=3", "ui=3", "(none)=1"}) {
		t.Errorf("label groups = %v, want bug and ui tied in name order", first)
	}

	t.Run("ties among many groups", func(t *testing.T) {
		items := []ScoredItem{
			{Item: Item{Hash: "aaaaaaaaaaaaaaaa", Type: "zulu"}},
			{Item: Item{Hash: "bbbbbbbbbbbbbbbb", Type: "alpha"}},
			{Item: Item{Hash: "cccccccccccccccc", Type: "mike"}},
			{Item: Item{Hash: "dddddddddddddddd", Type: "alpha"}},
			{Item: Item{Hash: "eeeeeeeeeeeeeeee", Type: "bravo"}},
		}
		want := []string{"alpha=2", "bravo=1", "mike=1", "zulu=1"}
		for run := 0; run < 3; run++ {
			if got := keysAndCounts(groupBy(items, "type", 0, true)); !reflect.DeepEqual(got, want) {
				t.Fatalf("run %d = %v, want %v", run, got, want)
			}
		}
	})

	t.Run("(none) sorts by name like any other key", func(t *testing.T) {
		items := []ScoredItem{
			{Item: Item{Hash: "aaaaaaaaaaaaaaaa", Type: "zulu"}},
			{Item: Item{Hash: "bbbbbbbbbbbbbbbb"}},
		}
		want := []string{"(none)=1", "zulu=1"}
		if got := keysAndCounts(groupBy(items, "type", 0, true)); !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})
}

// TestGroupByEmptyInput checks that no items produce no groups.
func TestGroupByEmptyInput(t *testing.T) {
	if groups := groupBy(nil, "state", 0, false); len(groups) != 0 {
		t.Errorf("got %d groups for no items, want 0", len(groups))
	}
}

// TestGroupByMultiValued checks that a multi-label item is counted in every
// group it belongs to, so group counts can exceed the result total.
func TestGroupByMultiValued(t *testing.T) {
	items := []ScoredItem{
		{Item: Item{Hash: "aaaaaaaaaaaaaaaa", Labels: "bug,ui"}},
		{Item: Item{Hash: "bbbbbbbbbbbbbbbb", Labels: "bug"}},
		{Item: Item{Hash: "cccccccccccccccc"}},
	}
	got := keysAndCounts(groupBy(items, "label", 0, false))
	want := []string{"bug=2", "(none)=1", "ui=1"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("groups = %v, want %v", got, want)
	}
}

// TestGroupByTop checks that --top caps the items rendered per group while the
// group count still reports every member.
func TestGroupByTop(t *testing.T) {
	items := []ScoredItem{
		{Item: Item{Type: "issue", Hash: "aaaaaaaaaaaaaaaa", Content: "first"}},
		{Item: Item{Type: "issue", Hash: "bbbbbbbbbbbbbbbb", Content: "second"}},
		{Item: Item{Type: "issue", Hash: "cccccccccccccccc", Content: "third"}},
	}
	groups := groupBy(items, "type", 2, false)
	if len(groups) != 1 {
		t.Fatalf("got %d groups, want 1", len(groups))
	}
	if groups[0].Count != 3 {
		t.Errorf("Count = %d, want 3, the full membership", groups[0].Count)
	}
	if len(groups[0].Items) != 2 {
		t.Fatalf("got %d items, want 2", len(groups[0].Items))
	}
	if groups[0].Items[0].Subject != "first" || groups[0].Items[1].Subject != "second" {
		t.Errorf("kept %q,%q; want the first two in input order", groups[0].Items[0].Subject, groups[0].Items[1].Subject)
	}

	t.Run("top above membership keeps everything", func(t *testing.T) {
		g := groupBy(items, "type", 10, false)
		if len(g[0].Items) != 3 {
			t.Errorf("got %d items, want 3", len(g[0].Items))
		}
	})
	t.Run("top zero means unlimited", func(t *testing.T) {
		g := groupBy(items, "type", 0, false)
		if len(g[0].Items) != 3 {
			t.Errorf("got %d items, want 3", len(g[0].Items))
		}
	})
}

// TestGroupByCountOnly checks that --count-only reports counts with no items.
func TestGroupByCountOnly(t *testing.T) {
	items := []ScoredItem{
		{Item: Item{Type: "issue", Hash: "aaaaaaaaaaaaaaaa"}},
		{Item: Item{Type: "issue", Hash: "bbbbbbbbbbbbbbbb"}},
	}
	groups := groupBy(items, "type", 0, true)
	if len(groups) != 1 || groups[0].Count != 2 {
		t.Fatalf("groups = %+v, want one group of 2", groups)
	}
	if groups[0].Items != nil {
		t.Errorf("Items = %+v, want nil under --count-only", groups[0].Items)
	}
}

// TestToGroupedItem checks the compact per-item projection: short hash, subject
// line, date, and the context fields dropped when they are the group key.
func TestToGroupedItem(t *testing.T) {
	ts := time.Date(2026, 3, 14, 9, 30, 0, 0, time.UTC)
	item := ScoredItem{Item: Item{
		RepoURL:    testRepoURL,
		Hash:       "0123456789abcdef0123456789abcdef01234567",
		AuthorName: "Alice Smith",
		Content:    "  Fix the parser\n\nBody line that must not appear.  ",
		Timestamp:  ts,
		State:      "open",
		Labels:     "bug,ui",
	}}

	gi := toGroupedItem(item, "type")
	if gi.Hash != "0123456789ab" {
		t.Errorf("Hash = %q, want the 12-char prefix", gi.Hash)
	}
	if gi.Subject != "Fix the parser" {
		t.Errorf("Subject = %q, want the trimmed first line only", gi.Subject)
	}
	if gi.Timestamp != "2026-03-14" {
		t.Errorf("Timestamp = %q, want 2026-03-14", gi.Timestamp)
	}
	if gi.Author != "Alice Smith" || gi.State != "open" || gi.Labels != "bug,ui" || gi.RepoURL != testRepoURL {
		t.Errorf("context fields = %+v, want all four populated when grouping by type", gi)
	}

	t.Run("group field omitted from context", func(t *testing.T) {
		if got := toGroupedItem(item, "author"); got.Author != "" {
			t.Errorf("Author = %q, want empty when grouping by author", got.Author)
		}
		if got := toGroupedItem(item, "state"); got.State != "" {
			t.Errorf("State = %q, want empty when grouping by state", got.State)
		}
		if got := toGroupedItem(item, "label"); got.Labels != "" {
			t.Errorf("Labels = %q, want empty when grouping by label", got.Labels)
		}
		if got := toGroupedItem(item, "repo"); got.RepoURL != "" {
			t.Errorf("RepoURL = %q, want empty when grouping by repo", got.RepoURL)
		}
	})

	t.Run("long subject truncated at 100", func(t *testing.T) {
		long := ScoredItem{Item: Item{
			Hash: "0123456789abcdef", Timestamp: ts,
			Content: strings.Repeat("x", 120),
		}}
		got := toGroupedItem(long, "type").Subject
		if len(got) != 103 {
			t.Errorf("len(Subject) = %d, want 103, 100 chars plus the ellipsis", len(got))
		}
		if got[100:] != "..." {
			t.Errorf("Subject tail = %q, want ...", got[100:])
		}
	})
}

// TestSearch_movedItemOnce checks that an item with a stale and a live row of one hash is one result, from the live row.
func TestSearch_movedItemOnce(t *testing.T) {
	cache.RegisterSchema("social", socialSchemaForSearchTest)
	testutil.OpenTempCache(t, "")
	const hash = "abcabcabcabc"
	for _, branch := range []string{"feature/x", "main"} {
		if err := cache.InsertCommits([]cache.Commit{{
			Hash: hash, RepoURL: testRepoURL, Branch: branch, AuthorName: "Alice", AuthorEmail: "alice@test.com",
			Message: "Moved post", Timestamp: time.Date(2026, 3, 14, 12, 0, 0, 0, time.UTC),
		}}); err != nil {
			t.Fatalf("InsertCommits(%s): %v", branch, err)
		}
		execTestSQL(t, `INSERT INTO social_items (repo_url, hash, branch, type) VALUES (?, ?, ?, 'post')`, testRepoURL, hash, branch)
	}
	execTestSQL(t, `UPDATE core_commits SET stale_since = '2026-03-14T13:00:00Z' WHERE repo_url = ? AND hash = ? AND branch = 'feature/x'`, testRepoURL, hash)

	items, err := queryItems(searchQuery{RepoURLs: []protocol.RepoID{testRepoURL}})
	if err != nil {
		t.Fatalf("queryItems: %v", err)
	}
	if len(items) != 1 || items[0].Branch != "main" || items[0].Extension != "social" {
		t.Errorf("items = %+v, want one social item from the live row under main", items)
	}
}

// TestSearch_editedMovedItem checks that the search finds the edited text of a moved item once, from the live row, and not the old text.
func TestSearch_editedMovedItem(t *testing.T) {
	cache.RegisterSchema("social", socialSchemaForSearchTest)
	testutil.OpenTempCache(t, "")
	const hash, editHash = "abcabcabcabc", "defdefdefdef"
	edit := "Rewritten words\n\nGitMsg: ext=\"social\"; type=\"post\"; edits=\"#commit:" + hash + "@feature/x\"; v=\"0.1.0\""
	for _, branch := range []string{"feature/x", "main"} {
		if err := cache.InsertCommits([]cache.Commit{
			{Hash: hash, RepoURL: testRepoURL, Branch: branch, AuthorName: "Alice", AuthorEmail: "alice@test.com",
				Message: "Moved post", Timestamp: time.Date(2026, 3, 14, 12, 0, 0, 0, time.UTC)},
			{Hash: editHash, RepoURL: testRepoURL, Branch: branch, AuthorName: "Alice", AuthorEmail: "alice@test.com",
				Message: edit, Timestamp: time.Date(2026, 3, 14, 13, 0, 0, 0, time.UTC)},
		}); err != nil {
			t.Fatalf("InsertCommits(%s): %v", branch, err)
		}
		execTestSQL(t, `INSERT INTO social_items (repo_url, hash, branch, type) VALUES (?, ?, ?, 'post')`, testRepoURL, hash, branch)
	}
	execTestSQL(t, `UPDATE core_commits SET stale_since = '2026-03-14T14:00:00Z' WHERE repo_url = ? AND branch = 'feature/x'`, testRepoURL)

	items, err := queryItems(searchQuery{RepoURLs: []protocol.RepoID{testRepoURL}, TextSearch: "Rewritten"})
	if err != nil {
		t.Fatalf("queryItems: %v", err)
	}
	if len(items) != 1 || items[0].Hash != hash || items[0].Branch != "main" {
		t.Errorf("items for the edited text = %+v, want the item once from the live row under main", items)
	}
	old, err := queryItems(searchQuery{RepoURLs: []protocol.RepoID{testRepoURL}, TextSearch: "Moved"})
	if err != nil {
		t.Fatalf("queryItems: %v", err)
	}
	if len(old) != 0 {
		t.Errorf("items for the old text = %+v, want none", old)
	}
}

// TestSearch_stateOfLatestEditByHash checks that the state of an item comes from its latest edit by time, matched by repository and hash, when the edits arrive out of order and name another branch.
func TestSearch_stateOfLatestEditByHash(t *testing.T) {
	cache.RegisterSchema("pm", pmSchemaForSearchTest)
	cache.RegisterSchema("review", reviewSchemaForSearchTest)
	testutil.OpenTempCache(t, "")
	const issue, older, newer = "abcabcabcabc", "bcdbcdbcdbcd", "cdecdecdecde"
	edit := func(state string) string {
		return "Issue\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"" + state + "\"; edits=\"#commit:" + issue + "@feature/x\"; v=\"0.1.0\""
	}
	at := func(hour int) time.Time { return time.Date(2026, 3, 14, hour, 0, 0, 0, time.UTC) }
	for _, c := range []cache.Commit{
		{Hash: issue, Message: "Issue\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; v=\"0.1.0\"", Timestamp: at(12)},
		{Hash: newer, Message: edit("closed"), Timestamp: at(14)},
		{Hash: older, Message: edit("open"), Timestamp: at(13)},
	} {
		c.RepoURL, c.Branch, c.AuthorName, c.AuthorEmail = testRepoURL, "main", "Alice", "alice@test.com"
		if err := cache.InsertCommits([]cache.Commit{c}); err != nil {
			t.Fatalf("InsertCommits(%s): %v", c.Hash, err)
		}
	}
	openState, closedState := "open", "closed"
	fetchRows(t, testRepoURL, "pm_items", "issue", []string{issue, older, newer}, []*string{&openState, &openState, &closedState})

	items, err := queryItems(searchQuery{RepoURLs: []protocol.RepoID{testRepoURL}})
	if err != nil {
		t.Fatalf("queryItems: %v", err)
	}
	if len(items) != 1 || items[0].State != "closed" {
		t.Errorf("items = %+v, want the issue once with the state of the newer edit", items)
	}
	closed, err := queryItems(searchQuery{RepoURLs: []protocol.RepoID{testRepoURL}, State: "closed"})
	if err != nil {
		t.Fatalf("queryItems: %v", err)
	}
	if len(closed) != 1 || closed[0].Hash != issue {
		t.Errorf("items in state closed = %+v, want the issue through its edit", closed)
	}
}

// TestSearch_countWithTypeFilterEqualsListLength checks that the count of a search with a social type filter matches its list, so a limit reports the total and has_more.
func TestSearch_countWithTypeFilterEqualsListLength(t *testing.T) {
	seedCorpus(t)
	const hashSecondPost = "0000000000007777"
	seedCommit(t, hashSecondPost, "Carol", "carol@test.com", "Hello again", "social", map[string]string{"type": "post"}, 6)
	execTestSQL(t, `INSERT INTO social_items (repo_url, hash, branch, type) VALUES (?, ?, 'main', 'post')`, testRepoURL, hashSecondPost)

	q := searchQuery{RepoURLs: []protocol.RepoID{testRepoURL}, Types: []string{"post"}}
	items, err := queryItems(q)
	if err != nil {
		t.Fatalf("queryItems: %v", err)
	}
	count, err := queryCount(q)
	if err != nil {
		t.Fatalf("queryCount: %v", err)
	}
	if count != len(items) || count != 2 {
		t.Errorf("count = %d, list has %d items, want 2 and 2", count, len(items))
	}

	result, err := Search(gitmsg.ReadWorkspace(t.TempDir()), Params{Query: "type:post", Repos: []protocol.RepoID{testRepoURL}, Limit: 1})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(result.Results) != 1 || result.Total != 2 || !result.HasMore {
		t.Errorf("Search with limit 1 = %d results, total %d, has_more %v; want 1, 2, true", len(result.Results), result.Total, result.HasMore)
	}
}

// TestSearch_stateFilterReadsResolvedState checks that an issue closed by an edit is not in state open and is in state closed.
func TestSearch_stateFilterReadsResolvedState(t *testing.T) {
	cache.RegisterSchema("pm", pmSchemaForSearchTest)
	cache.RegisterSchema("review", reviewSchemaForSearchTest)
	testutil.OpenTempCache(t, "")
	workdir := t.TempDir()
	repoURL := gitmsg.ReadWorkspace(workdir).RepoURL
	const issue, closing = "abcabcabcabc", "bcdbcdbcdbcd"
	for _, c := range []cache.Commit{
		{Hash: issue, Message: "Issue\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; v=\"0.1.0\"", Timestamp: time.Date(2026, 3, 14, 12, 0, 0, 0, time.UTC)},
		{Hash: closing, Message: "Issue\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"closed\"; edits=\"#commit:" + issue + "\"; v=\"0.1.0\"", Timestamp: time.Date(2026, 3, 14, 13, 0, 0, 0, time.UTC)},
	} {
		c.RepoURL, c.Branch, c.AuthorName, c.AuthorEmail = repoURL, "main", "Alice", "alice@test.com"
		if err := cache.InsertCommits([]cache.Commit{c}); err != nil {
			t.Fatalf("InsertCommits(%s): %v", c.Hash, err)
		}
	}
	openState, closedState := "open", "closed"
	fetchRows(t, repoURL, "pm_items", "issue", []string{issue, closing}, []*string{&openState, &closedState})

	open, err := Search(gitmsg.ReadWorkspace(workdir), Params{Type: "issue", State: "open"})
	if err != nil {
		t.Fatalf("Search open: %v", err)
	}
	if len(open.Results) != 0 || open.Total != 0 {
		t.Errorf("state open = %d results, total %d; want none for an issue closed by an edit", len(open.Results), open.Total)
	}
	closed, err := Search(gitmsg.ReadWorkspace(workdir), Params{Type: "issue", State: "closed"})
	if err != nil {
		t.Fatalf("Search closed: %v", err)
	}
	if len(closed.Results) != 1 || closed.Results[0].Hash != issue || closed.Results[0].State != "closed" || closed.Total != 1 {
		t.Errorf("state closed = %+v, total %d; want the issue once in state closed", closed.Results, closed.Total)
	}
}

// TestSearch_stateCanceledMatchesBothSpellings checks that a search in state canceled matches each spelling of the canceled state (resolve.IsCanceled).
func TestSearch_stateCanceledMatchesBothSpellings(t *testing.T) {
	cache.RegisterSchema("pm", pmSchemaForSearchTest)
	cache.RegisterSchema("review", reviewSchemaForSearchTest)
	testutil.OpenTempCache(t, "")
	workdir := t.TempDir()
	repoURL := gitmsg.ReadWorkspace(workdir).RepoURL
	states := map[string]string{"abcabcabca01": "canceled", "abcabcabca02": "cancel" + "led", "abcabcabca03": "closed"}
	for hash, state := range states {
		c := cache.Commit{Hash: hash, Message: "Issue\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"" + state + "\"; v=\"0.1.0\"", Timestamp: time.Date(2026, 3, 14, 12, 0, 0, 0, time.UTC)}
		c.RepoURL, c.Branch, c.AuthorName, c.AuthorEmail = repoURL, "main", "Alice", "alice@test.com"
		if err := cache.InsertCommits([]cache.Commit{c}); err != nil {
			t.Fatalf("InsertCommits(%s): %v", hash, err)
		}
		execTestSQL(t, `INSERT INTO pm_items (repo_url, hash, branch, type, state) VALUES (?, ?, 'main', 'issue', ?)`, repoURL, hash, state)
	}
	for _, state := range []string{"canceled", "cancel" + "led"} {
		got, err := Search(gitmsg.ReadWorkspace(workdir), Params{Type: "issue", State: state})
		if err != nil {
			t.Fatalf("Search %s: %v", state, err)
		}
		if len(got.Results) != 2 || got.Total != 2 {
			t.Errorf("state %s = %d results, total %d; want the two canceled issues", state, len(got.Results), got.Total)
		}
	}
}

// TestSearch_groupOfTheCanceledState checks that a group by state puts each spelling of the canceled state in one group, canceled (resolve.IsCanceled), and that each result keeps its stored state.
func TestSearch_groupOfTheCanceledState(t *testing.T) {
	cache.RegisterSchema("pm", pmSchemaForSearchTest)
	cache.RegisterSchema("review", reviewSchemaForSearchTest)
	testutil.OpenTempCache(t, "")
	workdir := t.TempDir()
	repoURL := gitmsg.ReadWorkspace(workdir).RepoURL
	states := map[string]string{"abcabcabcd01": "canceled", "abcabcabcd02": "cancel" + "led", "abcabcabcd03": "closed"}
	for hash, state := range states {
		c := cache.Commit{Hash: hash, Message: "Issue\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"" + state + "\"; v=\"0.1.0\"", Timestamp: time.Date(2026, 3, 14, 12, 0, 0, 0, time.UTC)}
		c.RepoURL, c.Branch, c.AuthorName, c.AuthorEmail = repoURL, "main", "Alice", "alice@test.com"
		if err := cache.InsertCommits([]cache.Commit{c}); err != nil {
			t.Fatalf("InsertCommits(%s): %v", hash, err)
		}
		execTestSQL(t, `INSERT INTO pm_items (repo_url, hash, branch, type, state) VALUES (?, ?, 'main', 'issue', ?)`, repoURL, hash, state)
	}
	got, err := Search(gitmsg.ReadWorkspace(workdir), Params{Type: "issue", GroupBy: "state"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if keys := strings.Join(keysAndCounts(got.Groups), " "); keys != "canceled=2 closed=1" {
		t.Errorf("groups = %s, want canceled=2 closed=1", keys)
	}
	listed, err := Search(gitmsg.ReadWorkspace(workdir), Params{Type: "issue", State: "canceled"})
	if err != nil {
		t.Fatalf("Search canceled: %v", err)
	}
	for _, item := range listed.Results {
		if item.State != states[item.Hash] {
			t.Errorf("state of %s = %q, want the stored %q", item.Hash, item.State, states[item.Hash])
		}
	}
}

// TestSearch_stateOpenMatchesPullRequestWithNoState asserts that state:open finds a pull request with no state, and no feedback, which has no state either.
func TestSearch_stateOpenMatchesPullRequestWithNoState(t *testing.T) {
	cache.RegisterSchema("pm", pmSchemaForSearchTest)
	cache.RegisterSchema("review", reviewSchemaForSearchTest)
	testutil.OpenTempCache(t, "")
	workdir := t.TempDir()
	repoURL := gitmsg.ReadWorkspace(workdir).RepoURL
	for hash, typ := range map[string]string{"abcabcabcb01": "pull-request", "abcabcabcb02": "feedback"} {
		c := cache.Commit{Hash: hash, Message: "Change\n\nGitMsg: ext=\"review\"; type=\"" + typ + "\"; v=\"0.1.0\"", Timestamp: time.Date(2026, 3, 14, 12, 0, 0, 0, time.UTC)}
		c.RepoURL, c.Branch, c.AuthorName, c.AuthorEmail = repoURL, "main", "Alice", "alice@test.com"
		if err := cache.InsertCommits([]cache.Commit{c}); err != nil {
			t.Fatalf("InsertCommits(%s): %v", hash, err)
		}
		execTestSQL(t, `INSERT INTO review_items (repo_url, hash, branch, type) VALUES (?, ?, 'main', ?)`, repoURL, hash, typ)
	}
	got, err := Search(gitmsg.ReadWorkspace(workdir), Params{State: "open"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(got.Results) != 1 || got.Results[0].Hash != "abcabcabcb01" {
		t.Errorf("state open = %+v, want the pull request with no state alone", got.Results)
	}
}

// seedVersions writes an item and its edits in the order of one fetch batch, the newest first (fetchRows); a nil state is a version with no state field.
func seedVersions(t *testing.T, repoURL protocol.RepoID, ext, table, typ string, states []*string) string {
	t.Helper()
	const item = "abcabcabcc00"
	hashes := make([]string, len(states))
	for i, state := range states {
		hash, fields := item, map[string]string{"type": typ}
		if i > 0 {
			hash = "abcabcabcc0" + strconv.Itoa(i)
			fields["edits"] = "#commit:" + item
		}
		if state != nil {
			fields["state"] = *state
		}
		hashes[i] = hash
		message := testutil.Must(protocol.FormatMessage("Item", protocol.Header{Ext: ext, V: "0.1.0", Fields: fields}, nil))
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: repoURL, Branch: "main", AuthorName: "Alice", AuthorEmail: "alice@test.com",
			Message: message, Timestamp: time.Date(2026, 3, 14, 12+i, 0, 0, 0, time.UTC)}}); err != nil {
			t.Fatalf("InsertCommits(%s): %v", hash, err)
		}
	}
	fetchRows(t, repoURL, table, typ, hashes, states)
	return item
}

// fetchRows writes the extension row of each version and syncs its key, from the last version to the first, as the processors of one fetch batch do after the insert of its commits.
func fetchRows(t *testing.T, repoURL protocol.RepoID, table, typ string, hashes []string, states []*string) {
	t.Helper()
	for i := len(hashes) - 1; i >= 0; i-- {
		execTestSQL(t, `INSERT INTO `+table+` (repo_url, hash, branch, type, state) VALUES (?, ?, 'main', ?, ?)`, repoURL, hashes[i], typ, states[i])
		cache.SyncEditExtensionFields([]protocol.CommitKey{{RepoURL: repoURL, Hash: hashes[i]}})
	}
}

// TestSearch_stateOfTheLatestEdit checks that the search gives an item the state of its latest version, open when that version has no state, as the list and show do.
func TestSearch_stateOfTheLatestEdit(t *testing.T) {
	open, closed := "open", "closed"
	for _, tc := range []struct {
		name, ext, table, typ string
		states                []*string
	}{
		{"pull request", "review", "review_items", "pull-request", []*string{&open, &closed, nil}},
		{"issue", "pm", "pm_items", "issue", []*string{&open, &closed, &open}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cache.RegisterSchema("pm", pmSchemaForSearchTest)
			cache.RegisterSchema("review", reviewSchemaForSearchTest)
			testutil.OpenTempCache(t, "")
			ws := gitmsg.ReadWorkspace(t.TempDir())
			item := seedVersions(t, ws.RepoURL, tc.ext, tc.table, tc.typ, tc.states)
			got, err := Search(ws, Params{State: "open"})
			if err != nil {
				t.Fatalf("Search open: %v", err)
			}
			if len(got.Results) != 1 || got.Results[0].Hash != item || got.Results[0].State != "open" {
				t.Errorf("state open = %+v, want the item in state open", got.Results)
			}
			none, err := Search(ws, Params{State: "closed"})
			if err != nil {
				t.Fatalf("Search closed: %v", err)
			}
			if len(none.Results) != 0 {
				t.Errorf("state closed = %+v, want none: the latest version has no state", none.Results)
			}
		})
	}
}

// TestSearch_pmTableWithNoReviewTable checks that a search and its state filter work on a cache with the pm table and no review table.
func TestSearch_pmTableWithNoReviewTable(t *testing.T) {
	cache.RegisterSchema("pm", pmSchemaForSearchTest)
	testutil.OpenTempCache(t, "")
	execTestSQL(t, `DROP TABLE IF EXISTS review_items`)
	ws := gitmsg.ReadWorkspace(t.TempDir())
	open, closed := "open", "closed"
	item := seedVersions(t, ws.RepoURL, "pm", "pm_items", "issue", []*string{&open, &closed})
	for state, want := range map[string]int{"": 1, "closed": 1, "open": 0} {
		got, err := Search(ws, Params{State: state})
		if err != nil {
			t.Fatalf("Search %q: %v", state, err)
		}
		if len(got.Results) != want || (want == 1 && (got.Results[0].Hash != item || got.Results[0].State != "closed")) {
			t.Errorf("state %q = %+v, want %d result in state closed", state, got.Results, want)
		}
	}
}

// TestSearch_hashPrefixRange pins invariant 4: a hash filter matches the hashes that start with the prefix, in any case, and a LIKE wildcard in it matches nothing.
func TestSearch_hashPrefixRange(t *testing.T) {
	testutil.OpenTempCache(t, "")
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: "abcdef123456", RepoURL: testRepoURL, Branch: "main", AuthorName: "Alice", AuthorEmail: "alice@test.com",
		Message: "Prefixed", Timestamp: time.Date(2026, 3, 14, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	for prefix, want := range map[string]int{"abcdef": 1, "ABCDEF": 1, "abcdef123456": 1, "abcdef_": 0, "abcdeg": 0} {
		items, err := queryItems(searchQuery{RepoURLs: []protocol.RepoID{testRepoURL}, HashPrefix: prefix})
		if err != nil {
			t.Fatalf("queryItems(%q): %v", prefix, err)
		}
		if len(items) != want {
			t.Errorf("hash prefix %q matched %d items, want %d", prefix, len(items), want)
		}
	}
	items, err := queryItems(searchQuery{RepoURLs: []protocol.RepoID{testRepoURL}, HashTerms: []string{"ABCDEF12"}})
	if err != nil || len(items) != 1 {
		t.Errorf("hash term in upper case matched %d items, %v, want 1", len(items), err)
	}
}

// TestSearchGroup_personByKey checks that two spellings of one email are one group of an author, an assignee and a reviewer, with the first email as it is written, and that an item counts one time in it.
func TestSearchGroup_personByKey(t *testing.T) {
	items := []ScoredItem{
		{Item: Item{Hash: "aaaaaaaaaaaaaaaa", AuthorEmail: "Bob@Example.com", Assignees: "Bob@Example.com, carol@example.com", Reviewers: "Bob@Example.com"}},
		{Item: Item{Hash: "bbbbbbbbbbbbbbbb", AuthorEmail: "bob@example.com", Assignees: "bob@example.com, BOB@example.com", Reviewers: "bob@example.com"}},
	}
	for field, want := range map[string][]string{
		"author":   {"Bob@Example.com=2"},
		"assignee": {"Bob@Example.com=2", "carol@example.com=1"},
		"reviewer": {"Bob@Example.com=2"},
	} {
		if got := keysAndCounts(groupBy(items, field, 0, false)); !reflect.DeepEqual(got, want) {
			t.Errorf("group by %s = %v, want %v", field, got, want)
		}
	}
}

// TestSearch_tieByHash checks that results of one score and one time come in the order of the hash descending, for each insert order, by score, by date, after the SQL limit and in a group.
func TestSearch_tieByHash(t *testing.T) {
	hashes := []string{"333333333333", "999999999999", "111111111111", "777777777777", "555555555555"}
	want := []string{"999999999999", "777777777777", "555555555555", "333333333333", "111111111111"}
	for _, order := range [][]string{hashes, {hashes[4], hashes[3], hashes[2], hashes[1], hashes[0]}} {
		cache.RegisterSchema("social", socialSchemaForSearchTest)
		testutil.OpenTempCache(t, "")
		for _, hash := range order {
			seedCommit(t, hash, "Carol", "carol@test.com", "Same post", "social", map[string]string{"type": "post"}, 0)
			execTestSQL(t, `INSERT INTO social_items (repo_url, hash, branch, type) VALUES (?, ?, 'main', 'post')`, testRepoURL, hash)
		}
		ws := gitmsg.ReadWorkspace(t.TempDir())
		for _, params := range []Params{{Repos: []protocol.RepoID{testRepoURL}, Query: "same"}, {Repos: []protocol.RepoID{testRepoURL}, Sort: "date"}, {Repos: []protocol.RepoID{testRepoURL}, Limit: 2}, {Repos: []protocol.RepoID{testRepoURL}, GroupBy: "type"}} {
			result, err := Search(ws, params)
			if err != nil {
				t.Fatalf("Search(%+v): %v", params, err)
			}
			var got []string
			for _, r := range result.Results {
				got = append(got, r.Hash)
			}
			for _, g := range result.Groups {
				for _, item := range g.Items {
					got = append(got, item.Hash)
				}
			}
			expected := want
			if params.Limit > 0 {
				expected = want[:params.Limit]
			}
			if !reflect.DeepEqual(got, expected) {
				t.Errorf("insert order %v, Search(%+v) = %v, want %v", order, params, got, expected)
			}
		}
	}
}

// TestToGroupedItem_shortHash: an item whose hash has fewer than 12 characters keeps its hash in a group and gives no panic.
func TestToGroupedItem_shortHash(t *testing.T) {
	var gi GroupedItem
	func() {
		defer func() {
			if p := recover(); p != nil {
				t.Fatalf("toGroupedItem panicked: %v", p)
			}
		}()
		gi = toGroupedItem(ScoredItem{Item: Item{Hash: "abc1234", Content: "x"}}, "state")
	}()
	if gi.Hash != "abc1234" {
		t.Errorf("Hash = %q, want abc1234", gi.Hash)
	}
	if long := toGroupedItem(ScoredItem{Item: Item{Hash: "0123456789abcdef"}}, "state"); long.Hash != "0123456789ab" {
		t.Errorf("Hash = %q, want the 12 characters 0123456789ab", long.Hash)
	}
}
