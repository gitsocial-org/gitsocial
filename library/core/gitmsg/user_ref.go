// user_ref.go - The one reading of a reference that a user types: the commit key of an item, in the order of the groups of repositories
package gitmsg

import (
	"cmp"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/log"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// UserRefGroups returns the standard order of the groups of repositories for a reference with no repository: the workspace, the registered forks in their order, then the followed repositories by identity, read from the lists of the root of the workspace; each other repository of the cache is the last group.
func UserRefGroups(ws Workspace) [][]string {
	root, err := git.GetRootDir(ws.Dir)
	if err != nil || root == "" {
		root = ws.Dir
	}
	lists, err := cache.GetLists(root)
	if err != nil {
		log.Debug("read the followed repositories", "error", err)
	}
	var followed []string
	for _, list := range lists {
		for _, r := range list.Repositories {
			if url := protocol.NormalizeURL(r.RepoURL); url != "" && !slices.Contains(followed, url) {
				followed = append(followed, url)
			}
		}
	}
	slices.Sort(followed)
	return [][]string{{ws.RepoURL}, ws.Forks, followed}
}

// UserRef returns the commit key of the item that a reference from a user names, and for a read the keys of the other repositories of its group that hold it. A reference with a repository names that repository alone. With no repository, a bare hash, a prefix and #commit:<hash> read the same. A prefix shorter than 12 characters first selects the item hashes that start with it in all groups: two or more are an error, and one is read as that full hash. A full hash takes the first group that has a match. For each length, an item with a live or a virtual row counts before one with only stale rows, and the hash of an edit gives the item of the edit. When one hash is in two repositories of one group, a read takes the first and returns the others, and a write stops with an error that lists them. candidates gives the keys of the reader whose hash starts with prefix, in repo or in each repository for "", by their items: those with a live or a virtual row, and those with only stale rows.
func UserRef(groups [][]string, text string, write bool, candidates func(repo, prefix string) (live, stale []protocol.CommitKey, err error)) (protocol.CommitKey, []protocol.CommitKey, error) {
	repo, prefix, ok := userRefParts(text)
	if !ok {
		return protocol.CommitKey{}, nil, sql.ErrNoRows
	}
	if len(prefix) < 12 {
		live, stale, err := candidates(repo, prefix)
		if err != nil {
			return protocol.CommitKey{}, nil, err
		}
		if prefix, err = prefixItemHash(prefix, live, stale); err != nil {
			return protocol.CommitKey{}, nil, err
		}
	}
	live, stale, err := candidates(repo, prefix)
	if err != nil {
		return protocol.CommitKey{}, nil, err
	}
	if len(live) == 0 {
		live = stale
	}
	matches := canonicalKeys(live)
	if len(matches) == 0 {
		return protocol.CommitKey{}, nil, sql.ErrNoRows
	}
	rank := func(key protocol.CommitKey) (int, int) {
		for g, group := range groups {
			if i := slices.Index(group, key.RepoURL); i >= 0 {
				return g, i
			}
		}
		return len(groups), 0
	}
	slices.SortStableFunc(matches, func(a, b protocol.CommitKey) int {
		ga, ia := rank(a)
		gb, ib := rank(b)
		return cmp.Or(ga-gb, ia-ib, strings.Compare(a.RepoURL, b.RepoURL), strings.Compare(a.Hash, b.Hash))
	})
	first, _ := rank(matches[0])
	end := 1
	for end < len(matches) {
		if g, _ := rank(matches[end]); g != first {
			break
		}
		end++
	}
	matches = matches[:end]
	if len(matches) > 1 && write {
		refs := make([]string, len(matches))
		for i, m := range matches {
			refs[i] = protocol.CreateRef(protocol.RefTypeCommit, m.Hash, m.RepoURL, "")
		}
		return protocol.CommitKey{}, nil, fmt.Errorf("reference %q names an item in more than one repository: use one of %s", text, strings.Join(refs, ", "))
	}
	return matches[0], matches[1:], nil
}

// prefixItemHash returns the full hash that a prefix shorter than 12 characters names, from the candidates of the prefix: the hash of its one item in all groups, or the hash of an edit when only the edit matched; an item with a live or a virtual row counts before one with only stale rows, and two or more items are an error that names each with the hash that matched.
func prefixItemHash(prefix string, live, stale []protocol.CommitKey) (string, error) {
	keys := live
	if len(keys) == 0 {
		keys = stale
	}
	slices.SortFunc(keys, func(a, b protocol.CommitKey) int { return strings.Compare(a.Hash, b.Hash) })
	var items, matched []string
	for _, key := range keys {
		item := key.Hash
		if canonical, err := cache.ResolveToCanonical(key); err == nil {
			item = canonical.Hash
		}
		if !slices.Contains(items, item) {
			items, matched = append(items, item), append(matched, key.Hash)
		}
	}
	if len(items) == 0 {
		return "", sql.ErrNoRows
	}
	if len(items) > 1 {
		name := func(i int) string {
			if matched[i] == items[i] {
				return items[i]
			}
			return matched[i] + " that edits " + items[i]
		}
		return "", fmt.Errorf("hash %q is ambiguous between %s and %s: use a longer prefix", prefix, name(0), name(1))
	}
	if slices.ContainsFunc(keys, func(key protocol.CommitKey) bool { return key.Hash == items[0] }) {
		return items[0], nil
	}
	return matched[0], nil
}

// userRefParts returns the repository and the hash or prefix of a reference from a user: a bare hex text, #commit:<hash> or <repository>#commit:<hash>, with any text after @; a hash of more than 12 characters is cut to 12.
func userRefParts(text string) (repo, prefix string, ok bool) {
	text = strings.TrimSpace(text)
	if part, value, found := strings.Cut(text, "#commit:"); found {
		if part != "" {
			if repo = protocol.NormalizeURL(part); repo == "" {
				return "", "", false
			}
		}
		text = value
	} else if strings.Contains(text, "#") {
		return "", "", false
	}
	prefix, _, _ = strings.Cut(text, "@")
	prefix = strings.ToLower(prefix)
	if prefix == "" || strings.Trim(prefix, "0123456789abcdef") != "" {
		return "", "", false
	}
	return repo, prefix[:min(len(prefix), 12)], true
}

// canonicalKeys returns the canonical of each key, the key of an edit read as the key of its item, each key once in its first place.
func canonicalKeys(keys []protocol.CommitKey) []protocol.CommitKey {
	var out []protocol.CommitKey
	for _, key := range keys {
		if canonical, err := cache.ResolveToCanonical(key); err == nil {
			key = canonical
		}
		if !slices.Contains(out, key) {
			out = append(out, key)
		}
	}
	return out
}
