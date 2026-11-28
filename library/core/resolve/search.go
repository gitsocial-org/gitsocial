// search.go - The grammar of a search query: its terms, its filters and the dates of its bounds
package resolve

import (
	"strings"
	"unicode"
)

// SearchToken is one token of a search query: the token as written, the key of the filter it names, "" for a term, and the value of the filter.
type SearchToken struct {
	Text  string `json:"text"`
	Key   string `json:"key"`
	Value string `json:"value"`
}

// SearchQuery is a search query as ParseSearch reads it: its tokens in order, and the date of its last after: and before: filter whose value is a date (DueDate), "" for none.
type SearchQuery struct {
	Tokens []SearchToken `json:"tokens"`
	After  string        `json:"after"`
	Before string        `json:"before"`
}

// searchKey returns the filter key of a prefix of a search token, "" for a prefix that names no filter; a prefix is compared in its case.
func searchKey(prefix string) string {
	switch prefix {
	case "author", "repo", "type", "hash", "list", "after", "before", "assignee", "reviewer", "label", "state":
		return prefix
	case "repository":
		return "repo"
	case "commit":
		return "hash"
	case "labels":
		return "label"
	}
	return ""
}

// ParseSearch returns the tokens of a search query, split at each space character (unicode.IsSpace): a token <prefix>:<value> with a value is a filter of the key of its prefix (author, repo or repository, type, hash or commit, list, after, before, assignee, reviewer, label or labels, state), a token @<name> is a filter of the key @, and each other token is a term; an after: or before: filter whose value is no date gives no bound. A quote and a minus are text.
func ParseSearch(query string) SearchQuery {
	q := SearchQuery{Tokens: []SearchToken{}}
	for _, text := range strings.FieldsFunc(query, unicode.IsSpace) {
		token := SearchToken{Text: text}
		prefix, value, found := strings.Cut(text, ":")
		switch key := searchKey(prefix); {
		case found && value != "" && key != "":
			token.Key, token.Value = key, value
		case len(text) > 1 && text[0] == '@':
			token.Key, token.Value = "@", text[1:]
		}
		if DueDate(token.Value) && token.Key == "after" {
			q.After = token.Value
		}
		if DueDate(token.Value) && token.Key == "before" {
			q.Before = token.Value
		}
		q.Tokens = append(q.Tokens, token)
	}
	return q
}
