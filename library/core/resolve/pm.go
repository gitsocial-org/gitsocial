// pm.go - The states, the hierarchy, the links, the members and the progress, the label scopes and the due date of pm items (GITPM.md)
package resolve

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// HierarchyNode is the place of an item in the issue hierarchy: the index of its parent, -1 for none, and the count of its sub-issues that are not retracted.
type HierarchyNode struct{ Parent, SubIssues int }

// LinkSet is the links of an issue: each target by its 12-character hash in this repository, else by its reference as written.
type LinkSet struct {
	Blocks    []string `json:"blocks"`
	BlockedBy []string `json:"blockedBy"`
	Related   []string `json:"related"`
}

// Membership is the place of an item among the milestones and sprints: the index of the milestone and of the sprint of an issue, -1 for none; for a milestone or a sprint, its member issues that are not retracted and those of them in state closed.
type Membership struct {
	Milestone, Sprint int
	Total, Closed     int
}

// IsCanceled reports whether a state is the canceled state; the prefix cancel matches both spellings.
func IsCanceled(state string) bool {
	return strings.HasPrefix(state, "cancel")
}

// ItemState returns the state of a pm item: its state field, open when it has none.
func ItemState(state string) string {
	return cmp.Or(state, "open")
}

// IsOpen reports whether a pm item of a type is open: a sprint that is planned, active or open, an item of another type that is open; an absent state is open.
func IsOpen(typ, state string) bool {
	switch s := ItemState(state); typ {
	case "sprint":
		return s == "planned" || s == "active" || s == "open"
	default:
		return s == "open"
	}
}

// pmType returns the type of a pm item, the default of pm when its header names none, and "" for an item of another extension.
func pmType(entries []Entry, it Item) string {
	if entries[it.Versions[0]].Ext != "pm" {
		return ""
	}
	return cmp.Or(it.Fields["type"], DefaultType("pm"))
}

// Hierarchy returns the place of each item (GITPM.md 1.7): the parent of an issue is the item its parent field names, else the item its root field names when protocol.ParseRef reads no value from the parent field (an empty field, or a reference whose value does not parse); a parent value that is no reference names an absent parent, an absent item or the issue itself is no parent, and a cycle of parents stays.
func Hierarchy(entries []Entry, items []Item, repoURL protocol.RepoID) []HierarchyNode {
	parents := itemTargets(entries, items, "parent", repoURL)
	roots := itemTargets(entries, items, "root", repoURL)
	out := make([]HierarchyNode, len(items))
	for i := range out {
		out[i].Parent = -1
	}
	for i, it := range items {
		if pmType(entries, it) != "issue" {
			continue
		}
		p := parents[i]
		if protocol.ParseRef(it.Fields["parent"]).Value == "" {
			p = roots[i]
		}
		out[i].Parent = p
		if p >= 0 && !it.Retracted {
			out[p].SubIssues++
		}
	}
	return out
}

// RefTargets returns the target of each reference of a field of references that names a value: its RefTarget hash, else the reference as written; a commit reference names a value when RefTarget reads it in its own repository, so the text after @ is not read.
func RefTargets(value string, repoURL protocol.RepoID) []string {
	keys := []string{}
	for _, ref := range Labels(value) {
		part, _, _ := strings.Cut(ref, "#")
		if RefTarget(ref, protocol.NormalizeURL(part)) == "" && protocol.ParseRef(ref).Value == "" {
			continue
		}
		keys = append(keys, cmp.Or(RefTarget(ref, repoURL), ref))
	}
	return keys
}

// Links returns the links of each pm item (GITPM.md 1.6): the targets its own fields name, then the inverse of the links of each other pm item that is not retracted: a blocks link gives blocked-by, a blocked-by link gives blocks, and related goes both ways; each target once.
func Links(entries []Entry, items []Item, repoURL protocol.RepoID) []LinkSet {
	out := make([]LinkSet, len(items))
	byKey := make(map[string]int, len(items))
	for i, it := range items {
		byKey[entryKey(entries[it.Versions[0]])] = i
		if pmType(entries, it) != "" {
			out[i] = LinkSet{Blocks: RefTargets(it.Fields["blocks"], repoURL), BlockedBy: RefTargets(it.Fields["blocked-by"], repoURL), Related: RefTargets(it.Fields["related"], repoURL)}
		}
	}
	add := func(list []string, key string) []string {
		if slices.Contains(list, key) {
			return list
		}
		return append(list, key)
	}
	for i, it := range items {
		if pmType(entries, it) == "" || it.Retracted {
			continue
		}
		self := entryKey(entries[it.Versions[0]])
		inverse := func(keys []string, apply func(target int)) {
			for _, key := range keys {
				if target, ok := byKey[key]; ok && target != i && pmType(entries, items[target]) != "" {
					apply(target)
				}
			}
		}
		inverse(out[i].Blocks, func(t int) { out[t].BlockedBy = add(out[t].BlockedBy, self) })
		inverse(out[i].BlockedBy, func(t int) { out[t].Blocks = add(out[t].Blocks, self) })
		inverse(out[i].Related, func(t int) { out[t].Related = add(out[t].Related, self) })
	}
	for i := range out {
		out[i] = LinkSet{Blocks: dedupe(out[i].Blocks), BlockedBy: dedupe(out[i].BlockedBy), Related: dedupe(out[i].Related)}
	}
	return out
}

// LinkFields returns the fields of a pm item in a new map, with each target of its links that its blocks, blocked-by or related field does not name appended to that field, as a reference of gitmsg/pm.
func LinkFields(fields map[string]string, links LinkSet) map[string]string {
	out := map[string]string{}
	maps.Copy(out, fields)
	targets := map[string][]string{"blocks": links.Blocks, "blocked-by": links.BlockedBy, "related": links.Related}
	for _, key := range []string{"blocks", "blocked-by", "related"} {
		refs := Labels(fields[key])
		added := false
		for _, target := range targets[key] {
			if !slices.ContainsFunc(refs, func(ref string) bool { return cmp.Or(RefTarget(ref, ""), ref) == target }) {
				refs, added = append(refs, "#commit:"+target+"@gitmsg/pm"), true
			}
		}
		if added {
			out[key] = strings.Join(refs, ",")
		}
	}
	return out
}

// dedupe keeps the first of each equal value, in order.
func dedupe(values []string) []string {
	out := []string{}
	for _, v := range values {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// Members returns the place of each item among the milestones and sprints (GITPM.md 1.3): an issue is a member of the items its milestone and sprint fields name, in any state; the total and the closed count of a milestone or a sprint count its members that are not retracted, closed by the state closed alone.
func Members(entries []Entry, items []Item, repoURL protocol.RepoID) []Membership {
	milestones := itemTargets(entries, items, "milestone", repoURL)
	sprints := itemTargets(entries, items, "sprint", repoURL)
	out := make([]Membership, len(items))
	for i := range out {
		out[i].Milestone, out[i].Sprint = -1, -1
	}
	for i, it := range items {
		if pmType(entries, it) != "issue" {
			continue
		}
		out[i].Milestone, out[i].Sprint = milestones[i], sprints[i]
		if it.Retracted {
			continue
		}
		for _, target := range []int{milestones[i], sprints[i]} {
			if target >= 0 {
				out[target].Total++
				if ItemState(it.Fields["state"]) == "closed" {
					out[target].Closed++
				}
			}
		}
	}
	return out
}

// LabelValue returns the value of the first label of a scope in a labels field (GITPM.md 1.2): the text after the first slash, when the slash is not the first character; ok is false when no label has the scope.
func LabelValue(labels, scope string) (string, bool) {
	for _, label := range Labels(labels) {
		if idx := strings.Index(label, "/"); idx > 0 && label[:idx] == scope {
			return label[idx+1:], true
		}
	}
	return "", false
}

// DueDate reports whether a due field is a date of the calendar in the form YYYY-MM-DD.
func DueDate(value string) bool {
	_, err := time.Parse(time.DateOnly, value)
	return err == nil
}

// Overdue reports whether an open item with a due date is overdue on the date today, in the form YYYY-MM-DD: its due date is a date and is before today.
func Overdue(state, due, today string) bool {
	return ItemState(state) == "open" && DueDate(due) && due < today
}
