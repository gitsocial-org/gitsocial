// state.go - The state refs of lists and forks: the shape of a ref name, a live tip, the live lists with their members and the live forks (GITMSG.md 2)
package resolve

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// StateTip is a state ref and the message of its tip.
type StateTip struct {
	Ref     string `json:"ref"`
	Message string `json:"message"`
}

// StateRefName is what a state ref name names: its kind, list for the metadata of a list, member, fork, inherit or "" for any other shape, its extension, its list and the key of its element.
type StateRefName struct {
	Kind string `json:"kind"`
	Ext  string `json:"ext"`
	List string `json:"list"`
	Key  string `json:"key"`
}

// List is a live list: its extension, its ID, its metadata object and the address of each live member, in the order of the code points.
type List struct {
	Ext     string         `json:"ext"`
	ID      string         `json:"id"`
	Meta    map[string]any `json:"meta"`
	Members []string       `json:"members"`
}

// StateRef returns what a state ref name names: refs/gitmsg/<ext>/lists/<list>/_meta, refs/gitmsg/<ext>/lists/<list>/items/<key>, refs/gitmsg/core/forks/<key> and refs/gitmsg/memo/inherits/<key>, each part one segment.
func StateRef(ref string) StateRefName {
	rest, ok := strings.CutPrefix(ref, "refs/gitmsg/")
	parts := strings.Split(rest, "/")
	if !ok || slices.Contains(parts, "") {
		return StateRefName{}
	}
	switch {
	case len(parts) == 4 && parts[1] == "lists" && parts[3] == "_meta":
		return StateRefName{Kind: "list", Ext: parts[0], List: parts[2]}
	case len(parts) == 5 && parts[1] == "lists" && parts[3] == "items":
		return StateRefName{Kind: "member", Ext: parts[0], List: parts[2], Key: parts[4]}
	case len(parts) == 3 && parts[0] == "core" && parts[1] == "forks":
		return StateRefName{Kind: "fork", Ext: "core", Key: parts[2]}
	case len(parts) == 3 && parts[0] == "memo" && parts[1] == "inherits":
		return StateRefName{Kind: "inherit", Ext: "memo", Key: parts[2]}
	}
	return StateRefName{}
}

// StateLive reports whether the tip of a state ref holds a live element: its message has text other than spaces; a tombstone has none (GITMSG.md 2).
func StateLive(message string) bool {
	return strings.TrimSpace(message) != ""
}

// Lists returns the live lists of a set of state tips, by extension and then ID in the order of the code points: a list is live when the tip of its _meta ref is a JSON object; a list with no _meta ref, with a tombstone or with any other text there is no list, and its members are not listed; a member is the message of a live member tip with no outer spaces.
func Lists(tips []StateTip) []List {
	type key struct{ ext, id string }
	lists := map[key]*List{}
	members := map[key][]string{}
	for _, tip := range tips {
		name := StateRef(tip.Ref)
		k := key{name.Ext, name.List}
		switch name.Kind {
		case "list":
			var meta map[string]any
			if err := json.Unmarshal([]byte(strings.TrimSpace(tip.Message)), &meta); err == nil && meta != nil {
				lists[k] = &List{Ext: name.Ext, ID: name.List, Meta: meta, Members: []string{}}
			}
		case "member":
			if StateLive(tip.Message) {
				members[k] = append(members[k], strings.TrimSpace(tip.Message))
			}
		}
	}
	out := make([]List, 0, len(lists))
	for k, l := range lists {
		l.Members = append(l.Members, members[k]...)
		slices.Sort(l.Members)
		out = append(out, *l)
	}
	slices.SortFunc(out, func(a, b List) int {
		if c := strings.Compare(a.Ext, b.Ext); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// Forks returns the address of each live fork of a set of state tips, in the order of the tips: the first line of the message of a fork tip with no outer spaces; a tombstone is no fork, an address whose identity (protocol.NormalizeURL) is empty is skipped, and of two addresses with one identity the first stays.
func Forks(tips []StateTip) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, tip := range tips {
		if StateRef(tip.Ref).Kind != "fork" {
			continue
		}
		line, _, _ := strings.Cut(strings.TrimSpace(tip.Message), "\n")
		address := strings.TrimSpace(line)
		if identity := protocol.NormalizeURL(address); identity != "" && !seen[string(identity)] {
			seen[string(identity)] = true
			out = append(out, address)
		}
	}
	return out
}
