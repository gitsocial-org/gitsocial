// social.go - The threads, the interaction counts, the thread order of the site and the timeline entries of a set of items (GITSOCIAL.md 1.3)
package resolve

import (
	"cmp"
	"slices"
	"sort"
	"strings"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// ThreadMaxDepth caps the depth at which the site shows a reply.
const ThreadMaxDepth = 4

// Member is the place of an item in a thread: Root is the index of the item whose thread it is in, Parent the index of the member it answers, -1 when it answers the root; Root is -1 for an item that is in no thread.
type Member struct{ Root, Parent int }

// Counts are the live comments, reposts and quotes of an item.
type Counts struct {
	Comments int `json:"comments"`
	Reposts  int `json:"reposts"`
	Quotes   int `json:"quotes"`
}

// ThreadNode is one member of a thread as the order reads it: its hash, its display time and the index of its parent among the nodes, -1 for none.
type ThreadNode struct {
	Hash   string
	Time   int64
	Parent int
}

// Placed is one node of an ordered thread: its index among the nodes and the depth the site shows it at.
type Placed struct{ Node, Depth int }

// TimelineEntry is one entry of the timeline: the index of an item, the index of the version among its versions and the action of that version.
type TimelineEntry struct {
	Item, Version int
	Action        string
}

// itemTargets returns, for each item, the index of the item that its field names through RefTarget, -1 for none.
func itemTargets(entries []Entry, items []Item, field string, repoURL protocol.RepoID) []int {
	byKey := make(map[string]int, len(items))
	for i, it := range items {
		byKey[entryKey(entries[it.Versions[0]])] = i
	}
	targets := make([]int, len(items))
	for i, it := range items {
		targets[i] = -1
		if key := RefTarget(it.Fields[field], repoURL); key != "" {
			if target, ok := byKey[key]; ok && target != i {
				targets[i] = target
			}
		}
	}
	return targets
}

// isSocial reports whether the first version of an item is a social message of the type.
func isSocial(entries []Entry, it Item, typ string) bool {
	return entries[it.Versions[0]].Ext == "social" && it.Fields["type"] == typ
}

// Threads returns the place of each item (GITSOCIAL.md 1.3): a social comment is in the thread of the item its original names; its parent is the member of that thread that its reply-to names, a retracted one included, and a reply-to chain that comes back to the item ends at the root.
func Threads(entries []Entry, items []Item, repoURL protocol.RepoID) []Member {
	originals := itemTargets(entries, items, "original", repoURL)
	replyTos := itemTargets(entries, items, "reply-to", repoURL)
	members := make([]Member, len(items))
	for i, it := range items {
		members[i] = Member{Root: -1, Parent: -1}
		if isSocial(entries, it, "comment") {
			members[i].Root = originals[i]
		}
	}
	parents := make([]int, len(items))
	for i := range items {
		parents[i] = -1
		if p := replyTos[i]; members[i].Root >= 0 && p >= 0 && members[p].Root == members[i].Root {
			parents[i] = p
		}
	}
	for i := range items {
		p := parents[i]
		for steps := 0; p >= 0 && p != i && steps < len(items); steps++ {
			p = parents[p]
		}
		if p != i {
			members[i].Parent = parents[i]
		}
	}
	return members
}

// InteractionCounts returns the counts of each item: a live social comment counts for the item its original names and for each item up its reply-to chain, which passes through a retracted item; a live repost or quote counts for the item its original names.
func InteractionCounts(entries []Entry, items []Item, repoURL protocol.RepoID) []Counts {
	originals := itemTargets(entries, items, "original", repoURL)
	replyTos := itemTargets(entries, items, "reply-to", repoURL)
	counts := make([]Counts, len(items))
	for i, it := range items {
		if it.Retracted || entries[it.Versions[0]].Ext != "social" {
			continue
		}
		target := originals[i]
		switch it.Fields["type"] {
		case "repost":
			if target >= 0 {
				counts[target].Reposts++
			}
		case "quote":
			if target >= 0 {
				counts[target].Quotes++
			}
		case "comment":
			for up := range countedFor(i, target, replyTos) {
				counts[up].Comments++
			}
		}
	}
	return counts
}

// countedFor returns the items a comment counts for: the item its original names and each item up its reply-to chain, which ends at an item seen before; the comment itself is not one.
func countedFor(i, original int, replyTos []int) map[int]bool {
	out := map[int]bool{}
	if original >= 0 {
		out[original] = true
	}
	walked := map[int]bool{i: true}
	for up := replyTos[i]; up >= 0 && !walked[up]; up = replyTos[up] {
		walked[up] = true
		out[up] = true
	}
	return out
}

// OrderThread returns the nodes of one thread in the order the site shows them: a reply follows the reply it answers, siblings run oldest first and then by hash, and the depth is capped at ThreadMaxDepth; a node in a cycle of parents starts at the first level.
func OrderThread(nodes []ThreadNode) []Placed {
	children := make([][]int, len(nodes))
	var tops []int
	for i, n := range nodes {
		if n.Parent >= 0 && n.Parent < len(nodes) && n.Parent != i {
			children[n.Parent] = append(children[n.Parent], i)
		} else {
			tops = append(tops, i)
		}
	}
	byTime := func(a, b int) int {
		return cmp.Or(cmp.Compare(nodes[a].Time, nodes[b].Time), strings.Compare(nodes[a].Hash, nodes[b].Hash))
	}
	out := make([]Placed, 0, len(nodes))
	placed := make([]bool, len(nodes))
	var walk func(list []int, depth int)
	walk = func(list []int, depth int) {
		sorted := slices.Clone(list)
		slices.SortStableFunc(sorted, byTime)
		for _, i := range sorted {
			if placed[i] {
				continue
			}
			placed[i] = true
			out = append(out, Placed{Node: i, Depth: min(depth, ThreadMaxDepth)})
			walk(children[i], depth+1)
		}
	}
	walk(tops, 0)
	var rest []int
	for i := range nodes {
		if !placed[i] {
			rest = append(rest, i)
		}
	}
	walk(rest, 0)
	return out
}

// Timeline returns the entries of the timeline in the order of the items: each item that is not retracted at its first version, and each later version of it that has an action; a closed entry is hidden when a merge hides it.
func Timeline(entries []Entry, items []Item, repoURL protocol.RepoID) []TimelineEntry {
	var merges []Entry
	for _, it := range items {
		for k, v := range it.Versions {
			if it.Actions[k] == "merged" {
				merges = append(merges, entries[v])
			}
		}
	}
	times, groups := mergeIndex(merges)
	var out []TimelineEntry
	for i, it := range items {
		if it.Retracted {
			continue
		}
		hash := entryKey(entries[it.Versions[0]])
		for k, v := range it.Versions {
			action := it.Actions[k]
			if k > 0 && action == "" {
				continue
			}
			if action == "closed" && slices.ContainsFunc(mergeCandidates(entries[v], times, groups), func(m int) bool {
				return mergeHidesClose(entries[v], merges[m], protocol.CommitKey{RepoURL: repoURL, Hash: hash})
			}) {
				continue
			}
			out = append(out, TimelineEntry{Item: i, Version: k, Action: action})
		}
	}
	return out
}

// mergeIndex returns the actor time of each merge and the indexes of the merges of each key of a person (Actor, PersonKey), each group in the order of the actor time.
func mergeIndex(merges []Entry) ([]int64, map[string][]int) {
	times := make([]int64, len(merges))
	groups := map[string][]int{}
	for i, m := range merges {
		merger, mergedAt := Actor(m)
		times[i] = mergedAt
		key := PersonKey(merger.Email)
		groups[key] = append(groups[key], i)
	}
	for _, group := range groups {
		slices.SortStableFunc(group, func(a, b int) int { return cmp.Compare(times[a], times[b]) })
	}
	return times, groups
}

// mergeCandidates returns the merges that can hide a close (mergeHidesClose): those of the key of the person of its actor with an actor time 0 to 60 seconds before the close.
func mergeCandidates(closed Entry, times []int64, groups map[string][]int) []int {
	closer, closedAt := Actor(closed)
	group := groups[PersonKey(closer.Email)]
	from := sort.Search(len(group), func(i int) bool { return times[group[i]] >= closedAt-60 })
	to := sort.Search(len(group), func(i int) bool { return times[group[i]] > closedAt })
	return group[from:to]
}

// mergeHidesClose reports whether a merge hides the close of an item: the same key of the email of the actor (Actor, PersonKey), the close at most 60 seconds after the merge by the time of the actor and not before it, and a closes reference of the merge that names the item.
func mergeHidesClose(closed, merged Entry, item protocol.CommitKey) bool {
	closer, closedAt := Actor(closed)
	merger, mergedAt := Actor(merged)
	if PersonKey(closer.Email) != PersonKey(merger.Email) {
		return false
	}
	if gap := closedAt - mergedAt; gap < 0 || gap > 60 {
		return false
	}
	return slices.ContainsFunc(strings.Split(merged.Fields["closes"], ","), func(ref string) bool {
		return RefTarget(strings.TrimSpace(ref), item.RepoURL) == item.Hash
	})
}
