// match_words_test.go - Tests that the word rule of resolve.SearchWords and resolve.MatchWords equals the FTS5 index of the cache
package search

import (
	"database/sql"
	"encoding/json"
	"os"
	"slices"
	"testing"
	"unicode"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// readResolveCorpus reads the cases of a corpus file of core/resolve into out.
func readResolveCorpus(t *testing.T, file string, out any) {
	t.Helper()
	raw, err := os.ReadFile("../resolve/testdata/corpus/" + file)
	if err != nil {
		t.Fatalf("read %s: %v", file, err)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatalf("parse %s: %v", file, err)
	}
}

// indexRows replaces the rows of core_fts with the given content and author of each row number.
func indexRows(t *testing.T, rows map[int64][2]string) {
	t.Helper()
	execTestSQL(t, "DELETE FROM core_fts")
	for rowid, cols := range rows {
		execTestSQL(t, "INSERT INTO core_fts(rowid, content, author) VALUES (?, ?, ?)", rowid, cols[0], cols[1])
	}
}

// indexMatches returns the row numbers of core_fts that a MATCH expression finds.
func indexMatches(t *testing.T, expr string) map[int64]bool {
	t.Helper()
	found, err := cache.QueryLocked(func(db *sql.DB) (map[int64]bool, error) {
		rows, err := db.Query("SELECT rowid FROM core_fts WHERE core_fts MATCH ?", expr)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := map[int64]bool{}
		for rows.Next() {
			var rowid int64
			if err := rows.Scan(&rowid); err != nil {
				return nil, err
			}
			out[rowid] = true
		}
		return out, rows.Err()
	})
	if err != nil {
		t.Fatalf("MATCH %q: %v", expr, err)
	}
	return found
}

// indexWords returns the words of the content column of each row of core_fts, in their order, through the fts5vocab table words_vocab.
func indexWords(t *testing.T) map[int64][]string {
	t.Helper()
	words, err := cache.QueryLocked(func(db *sql.DB) (map[int64][]string, error) {
		rows, err := db.Query("SELECT doc, term FROM words_vocab WHERE col = 'content' ORDER BY doc, offset")
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := map[int64][]string{}
		for rows.Next() {
			var doc int64
			var term string
			if err := rows.Scan(&doc, &term); err != nil {
				return nil, err
			}
			out[doc] = append(out[doc], term)
		}
		return out, rows.Err()
	})
	if err != nil {
		t.Fatalf("read the words of the index: %v", err)
	}
	return words
}

// TestMatchWords_equalsTheIndex: each case of search_words.json and match_words.json, and a sweep of ASCII words and signs, gives in core_fts with ftsQuery the result of resolve.SearchWords and resolve.MatchWords, in the plain form and in the author:(...) form; a case with an index field gives that result, and the field differs from the function.
func TestMatchWords_equalsTheIndex(t *testing.T) {
	testutil.OpenTempCache(t, "")
	execTestSQL(t, "CREATE VIRTUAL TABLE words_vocab USING fts5vocab(core_fts, instance)")
	var wordCases []struct {
		Name string
		In   struct {
			Text  string
			Index []string
		}
	}
	readResolveCorpus(t, "search_words.json", &wordCases)
	for _, c := range wordCases {
		want := resolve.SearchWords(c.In.Text)
		if c.In.Index != nil {
			if slices.Equal(c.In.Index, want) {
				t.Errorf("search_words.json %s: the index field equals SearchWords %q", c.Name, want)
			}
			want = c.In.Index
		}
		indexRows(t, map[int64][2]string{1: {c.In.Text, ""}})
		if got := indexWords(t)[1]; !slices.Equal(got, want) && len(got)+len(want) > 0 {
			t.Errorf("search_words.json %s: the index has the words %q, want %q", c.Name, got, want)
		}
	}
	var matchCases []struct {
		Name string
		In   struct {
			Query   string
			Columns []string
			Index   *bool
		}
	}
	readResolveCorpus(t, "match_words.json", &matchCases)
	for _, c := range matchCases {
		cols := c.In.Columns
		if len(cols) == 0 || len(cols) > 2 || c.In.Index != nil && len(cols) != 1 {
			t.Fatalf("match_words.json %s: a case has one or two columns, and an index field needs one", c.Name)
		}
		plain, author := resolve.MatchWords(c.In.Query, cols), resolve.MatchWords(c.In.Query, cols[len(cols)-1:])
		if c.In.Index != nil {
			if *c.In.Index == plain {
				t.Errorf("match_words.json %s: the index field equals MatchWords %v", c.Name, plain)
			}
			plain, author = *c.In.Index, *c.In.Index
		}
		row := [2]string{cols[0], ""}
		if len(cols) == 2 {
			row[1] = cols[1]
		}
		indexRows(t, map[int64][2]string{1: row, 2: {"", cols[len(cols)-1]}})
		if got := indexMatches(t, ftsQuery(c.In.Query))[1]; got != plain {
			t.Errorf("match_words.json %s: the index gives %v for %q, want %v", c.Name, got, c.In.Query, plain)
		}
		if got := indexMatches(t, "author:("+ftsQuery(c.In.Query)+")")[2]; got != author {
			t.Errorf("match_words.json %s: the index gives %v for author:%q, want %v", c.Name, got, c.In.Query, author)
		}
	}
	var signs []string
	for r := rune(1); r < 128; r++ {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			signs = append(signs, string(r))
		}
	}
	texts, queries := make([]string, 0, 16*len(signs)), make([]string, 0, 12*len(signs))
	for _, first := range []string{"ab", "b", "a1", "Ab"} {
		for _, sign := range signs {
			for _, last := range []string{"ab", "b", "a1", "Ab"} {
				texts = append(texts, first+sign+last)
			}
			for _, last := range []string{"a", "b", "1"} {
				queries = append(queries, first+sign+last)
			}
		}
	}
	n := int64(len(texts))
	rows := map[int64][2]string{}
	for i, text := range texts {
		rows[int64(i)+1], rows[n+int64(i)+1] = [2]string{text, ""}, [2]string{"", text}
	}
	indexRows(t, rows)
	words := indexWords(t)
	for i, text := range texts {
		if got, want := words[int64(i)+1], resolve.SearchWords(text); !slices.Equal(got, want) && len(got)+len(want) > 0 {
			t.Errorf("the index has the words %q for %q, SearchWords %q", got, text, want)
		}
	}
	for _, query := range queries {
		inPlain, inAuthor := indexMatches(t, ftsQuery(query)), indexMatches(t, "author:("+ftsQuery(query)+")")
		for i, text := range texts {
			want := resolve.MatchWords(query, []string{text})
			content, author := int64(i)+1, n+int64(i)+1
			if inPlain[content] != want || inPlain[author] != want || inAuthor[content] || inAuthor[author] != want {
				t.Errorf("the index gives %v %v for %q in the content and %v %v in the author, MatchWords %v for %q", inPlain[content], inAuthor[content], query, inPlain[author], inAuthor[author], want, text)
			}
		}
	}
}
