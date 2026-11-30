// item.go - The items of a set of messages: which edits count, the versions of each item and its resolved fields (GITMSG.md 1.5)
package resolve

import (
	"slices"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// Entry is one commit as a rule reads it: its hash, git author, author time, extension, header fields and the original of an adopted copy.
type Entry struct {
	Hash, Author, Email, Ext string
	Time                     int64
	Fields                   map[string]string
	// AdoptedAuthor, AdoptedEmail and AdoptedTime come from the GitMsg-Ref that the adopts field names.
	AdoptedAuthor, AdoptedEmail, AdoptedTime string
}

// Item is one item of a set of entries; Versions are indexes into the entries, the first version first and then each edit that counts, from the earliest to the latest.
type Item struct {
	Versions  []int             `json:"versions"`
	Fields    map[string]string `json:"fields"`
	Actions   []string          `json:"actions"`
	Edited    bool              `json:"edited"`
	Retracted bool              `json:"retracted"`
}

// RefTarget returns the 12-character hash of the commit of repoURL that a commit reference names: a relative reference, or one whose repository part normalizes to the identity of repoURL and not to ""; the hash has 12 or more lower-case hex characters, and the branch after @ is an address and is not read.
func RefTarget(ref string, repoURL protocol.RepoID) string {
	key, ok := RefKey(ref, repoURL)
	if !ok {
		return ""
	}
	if !strings.HasPrefix(ref, "#") {
		if repoURL == "" || key.RepoURL != repoURL {
			return ""
		}
	}
	return key.Hash
}

// RefKey returns the commit key that a commit reference of a message of messageRepo names, with the text after @ as its hint: a relative reference names messageRepo, a full reference the identity of its repository part, and the hash rule is that of RefTarget; ok is false for a repository part that normalizes to nothing and for each reference that RefTarget reads in no repository.
func RefKey(ref string, messageRepo protocol.RepoID) (protocol.ResolvedRef, bool) {
	part, rest, ok := strings.Cut(ref, "#")
	if !ok {
		return protocol.ResolvedRef{}, false
	}
	value, ok := strings.CutPrefix(rest, "commit:")
	if !ok {
		return protocol.ResolvedRef{}, false
	}
	hash, hint, _ := strings.Cut(value, "@")
	if len(hash) < 12 || strings.Trim(hash, "0123456789abcdef") != "" {
		return protocol.ResolvedRef{}, false
	}
	repo := messageRepo
	if part != "" {
		if repo = protocol.NormalizeURL(part); repo == "" {
			return protocol.ResolvedRef{}, false
		}
	}
	return protocol.ResolvedRef{RepoURL: repo, Hash: hash[:12], Branch: hint}, true
}

// Fields returns the resolved fields of a version: its own, with the fixed fields of the first version in place of its own.
func Fields(first, latest map[string]string) map[string]string {
	out := make(map[string]string, len(latest))
	for k, v := range latest {
		out[k] = v
	}
	for _, key := range FixedFields {
		if v, ok := first[key]; ok {
			out[key] = v
		} else {
			delete(out, key)
		}
	}
	return out
}

// entryKey is the 12-character hash that a reference names an entry by.
func entryKey(e Entry) string {
	return strings.ToLower(e.Hash[:min(len(e.Hash), 12)])
}

// Items returns the items of the entries of one repository, in the order of their first versions; an edit is never an item, and an edit whose original is absent is in no item.
func Items(entries []Entry, repoURL protocol.RepoID) []Item {
	editsOf := map[string][]int{}
	var firsts []int
	seen := map[string]bool{}
	for i, e := range entries {
		if ref := e.Fields["edits"]; ref != "" {
			if target := RefTarget(ref, repoURL); target != "" {
				editsOf[target] = append(editsOf[target], i)
			}
			continue
		}
		if key := entryKey(e); !seen[key] {
			seen[key] = true
			firsts = append(firsts, i)
		}
	}
	items := make([]Item, 0, len(firsts))
	for _, first := range firsts {
		versions := []int{first}
		seenEdit := map[string]bool{}
		for _, i := range editsOf[entryKey(entries[first])] {
			if key := entryKey(entries[i]); !seenEdit[key] {
				seenEdit[key] = true
				versions = append(versions, i)
			}
		}
		slices.SortStableFunc(versions[1:], func(a, b int) int {
			ea, eb := entries[a], entries[b]
			switch {
			case LaterVersion(ea.Time, ea.Hash, eb.Time, eb.Hash):
				return 1
			case LaterVersion(eb.Time, eb.Hash, ea.Time, ea.Hash):
				return -1
			}
			return 0
		})
		own := make([]map[string]string, len(versions))
		for i, v := range versions {
			own[i] = entries[v].Fields
		}
		latest := entries[versions[len(versions)-1]]
		edited := len(versions) > 1
		items = append(items, Item{
			Versions:  versions,
			Fields:    Fields(entries[first].Fields, latest.Fields),
			Actions:   Actions(own),
			Edited:    edited,
			Retracted: edited && latest.Fields["retracted"] == "true",
		})
	}
	return items
}
