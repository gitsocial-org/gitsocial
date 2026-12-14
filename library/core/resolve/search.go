// search.go - The grammar of a search query: its terms, its filters and the dates of its bounds, and the word rule of the search index
package resolve

import (
	"slices"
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

// SearchWords returns the words of a text by the rule of the search index: a run of letters and numbers, each code point in lower case and the final sigma as the sigma; a mark of U+0300 to U+036F is dropped and does not end a word, and each other character ends a word.
func SearchWords(text string) []string {
	words := []string{}
	var word []rune
	for _, r := range text {
		switch {
		case r >= 0x300 && r <= 0x36f:
		case unicode.IsLetter(r) || unicode.IsNumber(r):
			if r = unicode.ToLower(r); r == 'ς' {
				r = 'σ'
			}
			word = append(word, r)
		case len(word) > 0:
			words, word = append(words, string(word)), nil
		}
	}
	if len(word) > 0 {
		words = append(words, string(word))
	}
	return words
}

// MatchWords tells if each word of a query, split at each space character, matches in one column: the column has the words of the query word (SearchWords) as adjacent words in order, the last one as the start of a word; a query word with no word is ignored, and a query with no word matches nothing.
func MatchWords(query string, columns []string) bool {
	words := make([][]string, len(columns))
	for i, column := range columns {
		words[i] = SearchWords(column)
	}
	matched := false
	for _, part := range strings.Fields(query) {
		phrase := SearchWords(part)
		if len(phrase) == 0 {
			continue
		}
		if !slices.ContainsFunc(words, func(column []string) bool { return hasPhrase(column, phrase) }) {
			return false
		}
		matched = true
	}
	return matched
}

// hasPhrase tells if the words of a column hold the words of a phrase as adjacent words in order, the last one as the start of a word.
func hasPhrase(column, phrase []string) bool {
	last := len(phrase) - 1
	for i := 0; i+last < len(column); i++ {
		if slices.Equal(column[i:i+last], phrase[:last]) && strings.HasPrefix(column[i+last], phrase[last]) {
			return true
		}
	}
	return false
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
