// parse_test.go - Tests for search query parsing, the text it keeps and the workspace of a search
package search

import (
	"slices"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

func TestParseSearchQuery(t *testing.T) {
	tests := []struct {
		name  string
		input string
		check func(t *testing.T, q parsedQuery)
	}{
		{
			name:  "empty query",
			input: "",
			check: func(t *testing.T, q parsedQuery) {
				if q.Terms != "" {
					t.Errorf("Terms = %q, want empty", q.Terms)
				}
			},
		},
		{
			name:  "text only",
			input: "hello world",
			check: func(t *testing.T, q parsedQuery) {
				if q.Terms != "hello world" {
					t.Errorf("Terms = %q, want %q", q.Terms, "hello world")
				}
			},
		},
		{
			name:  "author filter",
			input: "author:alice@test.com hello",
			check: func(t *testing.T, q parsedQuery) {
				if q.Author != "alice@test.com" {
					t.Errorf("Author = %q, want alice@test.com", q.Author)
				}
				if q.Terms != "hello" {
					t.Errorf("Terms = %q, want hello", q.Terms)
				}
			},
		},
		{
			name:  "repo filter",
			input: "repo:github.com/user/repo",
			check: func(t *testing.T, q parsedQuery) {
				if q.Repo != "github.com/user/repo" {
					t.Errorf("Repo = %q", q.Repo)
				}
			},
		},
		{
			name:  "type filter",
			input: "type:comment",
			check: func(t *testing.T, q parsedQuery) {
				if q.Type != "comment" {
					t.Errorf("Type = %q, want comment", q.Type)
				}
			},
		},
		{
			name:  "multiple filters",
			input: "author:alice type:post search terms",
			check: func(t *testing.T, q parsedQuery) {
				if q.Author != "alice" {
					t.Errorf("Author = %q", q.Author)
				}
				if q.Type != "post" {
					t.Errorf("Type = %q", q.Type)
				}
				if q.Terms != "search terms" {
					t.Errorf("Terms = %q", q.Terms)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseSearchQuery(tt.input)
			tt.check(t, got)
		})
	}
}

func TestParseSearchQuery_hashFilter(t *testing.T) {
	q := parseSearchQuery("hash:abc123")
	if q.Hash != "abc123" {
		t.Errorf("Hash = %q, want abc123", q.Hash)
	}
}

func TestParseSearchQuery_commitFilter(t *testing.T) {
	q := parseSearchQuery("commit:def456")
	if q.Hash != "def456" {
		t.Errorf("Hash = %q, want def456", q.Hash)
	}
}

func TestParseSearchQuery_listFilter(t *testing.T) {
	q := parseSearchQuery("list:my-list")
	if q.List != "my-list" {
		t.Errorf("List = %q, want my-list", q.List)
	}
}

func TestParseSearchQuery_repositoryAlias(t *testing.T) {
	q := parseSearchQuery("repository:github.com/a/b")
	if q.Repo != "github.com/a/b" {
		t.Errorf("Repo = %q, want github.com/a/b", q.Repo)
	}
}

func TestParseSearchQuery_invalidDate(t *testing.T) {
	q := parseSearchQuery("after:not-a-date before:also-not")
	if q.After != nil {
		t.Error("After should be nil for invalid date")
	}
	if q.Before != nil {
		t.Error("Before should be nil for invalid date")
	}
}

// TestParseSearchQuery_unknownKeyStaysInText checks a token with an unknown prefix reaches the free text.
func TestParseSearchQuery_unknownKeyStaysInText(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "state", input: "state:open", want: "state:open"},
		{name: "priority", input: "priority:high", want: "priority:high"},
		{name: "prose colon", input: "error: timeout", want: "error: timeout"},
		{name: "bare url", input: "https://github.com/user/repo", want: "https://github.com/user/repo"},
		{name: "beside a known prefix", input: "author:alice state:open", want: "state:open"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseSearchQuery(tt.input)
			if got.Terms != tt.want {
				t.Errorf("parseSearchQuery(%q).Terms = %q, want %q", tt.input, got.Terms, tt.want)
			}
		})
	}
}

// TestParseSearchQuery_knownPrefixesFillTheirFields checks every prefix the parser lists fills its own field.
func TestParseSearchQuery_knownPrefixesFillTheirFields(t *testing.T) {
	fieldOf := map[string]string{"repository": "repo", "commit": "hash", "labels": "label"}
	for _, prefix := range filterPrefixes {
		t.Run(prefix, func(t *testing.T) {
			// One value serves every prefix: it reads as a date and as plain text.
			query := prefix + ":2026-01-02"
			got := parseSearchQuery(query)
			if got.Terms != "" {
				t.Errorf("parseSearchQuery(%q).Terms = %q, want empty", query, got.Terms)
			}
			field := prefix
			if canonical, ok := fieldOf[prefix]; ok {
				field = canonical
			}
			if value := filterValue(field, got); value != "2026-01-02" {
				t.Errorf("parseSearchQuery(%q) %s = %q, want 2026-01-02", query, field, value)
			}
			if filled := filledFields(got); len(filled) != 1 {
				t.Errorf("parseSearchQuery(%q) filled %v, want %s alone", query, filled, field)
			}
		})
	}
}

// TestParseSearchQuery_unicodeSpaceSplitsTokens checks every space character ends a filter value.
func TestParseSearchQuery_unicodeSpaceSplitsTokens(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		wantRepo  string
		wantTerms string
	}{
		{name: "vertical tab", input: "repo:x\vy", wantRepo: "x", wantTerms: "y"},
		{name: "form feed", input: "repo:x\fy", wantRepo: "x", wantTerms: "y"},
		{name: "no-break space", input: "repo:x y", wantRepo: "x", wantTerms: "y"},
		{name: "ideographic space", input: "repo:x　y", wantRepo: "x", wantTerms: "y"},
		{name: "value alone", input: "repo:\vterm", wantRepo: "", wantTerms: "repo: term"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseSearchQuery(tt.input)
			if got.Repo != protocol.RepoID(tt.wantRepo) {
				t.Errorf("parseSearchQuery(%q).Repo = %q, want %q", tt.input, got.Repo, tt.wantRepo)
			}
			if got.Terms != tt.wantTerms {
				t.Errorf("parseSearchQuery(%q).Terms = %q, want %q", tt.input, got.Terms, tt.wantTerms)
			}
		})
	}
}

// filledFields names the filter fields a parsed query carries.
func filledFields(q parsedQuery) []string {
	var names []string
	for _, field := range canonicalKeys {
		if filterValue(field, q) != "" {
			names = append(names, field)
		}
	}
	return names
}

// seedTextCommit writes one social commit with the given subject into the open test cache.
func seedTextCommit(t *testing.T, repoURL, hash, subject string) {
	t.Helper()
	message := testutil.Must(protocol.FormatMessage(subject, protocol.Header{Ext: "social", V: "1", Fields: map[string]string{"type": "post"}}, nil))
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: hash, RepoURL: protocol.RepoID(repoURL), Branch: "main",
		AuthorName: "Alice", AuthorEmail: "alice@test.com",
		Message:   message,
		Timestamp: time.Date(2026, 3, 14, 12, 0, 0, 0, time.UTC),
	}}); err != nil {
		t.Fatalf("InsertCommits %s: %v", hash, err)
	}
}

// TestSearch_unknownKeySearchesAsText checks an unknown prefix fills no filter and matches as text.
func TestSearch_unknownKeySearchesAsText(t *testing.T) {
	testutil.OpenTempCache(t, "")
	workdir := t.TempDir()
	repoURL := gitmsg.ReadWorkspace(workdir).RepoURL
	const carriesTokens = "aaaaaaaaaaaa1111"
	seedTextCommit(t, string(repoURL), carriesTokens, "Filters state:open and priority:high read as text")
	seedTextCommit(t, string(repoURL), "bbbbbbbbbbbb2222", "Nothing to filter here")

	for _, query := range []string{"state:open", "priority:high"} {
		result, err := Search(gitmsg.ReadWorkspace(workdir), Params{Query: query})
		if err != nil {
			t.Fatalf("Search(%q): %v", query, err)
		}
		if len(result.Results) != 1 {
			t.Fatalf("Search(%q) returned %d items, want the one item spelling it", query, len(result.Results))
		}
		if result.Results[0].Hash != carriesTokens {
			t.Errorf("Search(%q) matched %s, want %s", query, result.Results[0].Hash, carriesTokens)
		}
	}
}

func TestParseSearchQuery_dateFilters(t *testing.T) {
	q := parseSearchQuery("after:2025-01-01 before:2025-12-31")
	if q.After == nil {
		t.Fatal("After should not be nil")
	}
	if q.Before == nil {
		t.Fatal("Before should not be nil")
	}
	if q.After.Year() != 2025 || q.After.Month() != 1 || q.After.Day() != 1 {
		t.Errorf("After = %v, want 2025-01-01", q.After)
	}
	if q.Before.Year() != 2025 || q.Before.Month() != 12 || q.Before.Day() != 31 {
		t.Errorf("Before = %v, want 2025-12-31", q.Before)
	}
}

// TestParseSearchQuery_resolveGrammar: the cache reads the grammar of resolve.ParseSearch; a filter that only the site app applies and a filter in upper case stay text in their place, and a date that does not parse is no bound and no text.
func TestParseSearchQuery_resolveGrammar(t *testing.T) {
	q := parseSearchQuery("dark state:open @ada Type:issue after:2026-13-01 before:2026-11-28 commit:abc1234 labels:a,b mode")
	if q.Terms != "dark state:open @ada Type:issue mode" {
		t.Errorf("Terms = %q", q.Terms)
	}
	if q.After != nil || q.Before == nil || !q.Before.Equal(time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("After = %v, Before = %v, want no after bound and the start of 2026-11-28", q.After, q.Before)
	}
	if q.Hash != "abc1234" || q.Labels != "a,b" || q.Type != "" {
		t.Errorf("Hash = %q, Labels = %q, Type = %q", q.Hash, q.Labels, q.Type)
	}
}

// TestSearch_timelineHasTheForksOfTheValue: the timeline search holds the workspace and the forks of the value, and no other repository.
func TestSearch_timelineHasTheForksOfTheValue(t *testing.T) {
	testutil.OpenTempCache(t, "")
	const workspace, fork, other = "https://example.com/team/app", "https://example.com/bob/app", "https://example.com/carol/lib"
	seedTextCommit(t, workspace, "aaaaaaaaaaaa1111", "A needle of the workspace")
	seedTextCommit(t, fork, "bbbbbbbbbbbb2222", "A needle of the fork")
	seedTextCommit(t, other, "cccccccccccc3333", "A needle of another repository")
	for _, tt := range []struct {
		name  string
		forks []protocol.RepoID
		want  []string
	}{
		{"with a fork", []protocol.RepoID{fork}, []string{fork, workspace}},
		{"with no fork", nil, []string{workspace}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			result, err := Search(gitmsg.Workspace{Dir: dir, Root: dir, CommonDir: dir, RepoURL: workspace, Forks: tt.forks}, Params{Query: "needle"})
			if err != nil {
				t.Fatalf("Search: %v", err)
			}
			var got []string
			for _, r := range result.Results {
				got = append(got, string(r.RepoURL))
			}
			slices.Sort(got)
			if !slices.Equal(got, tt.want) {
				t.Errorf("repositories of the timeline search = %v, want %v", got, tt.want)
			}
		})
	}
}
