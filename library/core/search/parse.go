// parse.go - Search query parsing and filter extraction
package search

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

var hashPattern = regexp.MustCompile(`^[0-9a-fA-F]{7,40}$`)

// filterPrefixes lists every inline prefix the cache applies, in the order of documentation/CLI.md; the grammar is resolve.ParseSearch.
var filterPrefixes = []string{"author", "repo", "repository", "type", "hash", "commit", "list", "after", "before", "assignee", "reviewer", "label", "labels"}

type parsedQuery struct {
	Terms    string
	Author   string
	Repo     protocol.RepoID
	Type     string
	Hash     string
	List     string
	After    *time.Time
	Before   *time.Time
	Assignee string
	Reviewer string
	Labels   string
}

// parseSearchQuery reads a search query through resolve.ParseSearch: a filter whose prefix filterPrefixes lists sets its field, the bounds are the dates of resolve, and each other token, a filter that only the site app applies included, is text.
func parseSearchQuery(query string) parsedQuery {
	q := resolve.ParseSearch(query)
	result := parsedQuery{After: parseFilterDate(q.After), Before: parseFilterDate(q.Before)}
	var terms []string
	for _, token := range q.Tokens {
		prefix, _, _ := strings.Cut(token.Text, ":")
		if token.Key != "" && slices.Contains(filterPrefixes, prefix) {
			applyFilter(&result, token.Key, token.Value)
			continue
		}
		terms = append(terms, token.Text)
	}
	result.Terms = strings.Join(terms, " ")
	return result
}

// applyFilter fills the field of a filter key of resolve.ParseSearch; the bounds are read from the dates of the query.
func applyFilter(q *parsedQuery, key, value string) {
	switch key {
	case "author":
		q.Author = value
	case "repo":
		q.Repo = protocol.NormalizeURL(value)
	case "type":
		q.Type = value
	case "hash":
		q.Hash = value
	case "list":
		q.List = value
	case "assignee":
		q.Assignee = value
	case "reviewer":
		q.Reviewer = value
	case "label":
		q.Labels = value
	}
}

// parseFilterDate reads a YYYY-MM-DD filter value, or returns nil.
func parseFilterDate(value string) *time.Time {
	t, err := time.Parse("2006-01-02", value)
	if err != nil {
		return nil
	}
	return &t
}
