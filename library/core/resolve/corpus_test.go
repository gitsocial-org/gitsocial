// corpus_test.go - The corpus: each case of testdata/corpus through the Go function its fn names
package resolve

import (
	"bytes"
	"cmp"
	"encoding/json"
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

var updateCorpus = flag.Bool("update", false, "write the result of each corpus case")

const corpusDir = "testdata/corpus"

// corpusCase is one case of a corpus file: a person writes name, fn and in, and the Go test writes want.
type corpusCase struct {
	Name string          `json:"name"`
	Fn   string          `json:"fn"`
	In   json.RawMessage `json:"in"`
	Want json.RawMessage `json:"want,omitempty"`
}

// verdictCase is a review of a LatestVerdicts case.
type verdictCase struct {
	Email string `json:"email"`
	State string `json:"state"`
	Time  int64  `json:"time"`
	Hash  string `json:"hash"`
}

// corpusMessage is one commit of a case that starts from messages.
type corpusMessage struct {
	SHA     string `json:"sha"`
	Author  string `json:"author"`
	Email   string `json:"email"`
	Time    int64  `json:"time"`
	Message string `json:"message"`
}

// messageEntry parses a commit of the corpus into an Entry as the cache does, the adopted original through Adopted.
func messageEntry(c corpusMessage) Entry {
	e := Entry{Hash: c.SHA, Author: c.Author, Email: c.Email, Time: c.Time, Fields: map[string]string{}}
	msg := protocol.ParseMessage(c.Message)
	if msg == nil {
		return e
	}
	e.Ext, e.Fields = msg.Header.Ext, msg.Header.Fields
	if ref, ok := Adopted(msg.Header.Fields, msg.References); ok {
		e.AdoptedAuthor, e.AdoptedEmail, e.AdoptedTime = ref.Author, ref.Email, ref.Time
	}
	return e
}

// corpusAuthor returns an Author with the keys name and email of the corpus.
func corpusAuthor(a Author) map[string]string {
	return map[string]string{"name": a.Name, "email": a.Email}
}

// corpusItem is an Item with the sha of each version in place of its index.
type corpusItem struct {
	Versions  []string          `json:"versions"`
	Fields    map[string]string `json:"fields"`
	Actions   []string          `json:"actions"`
	Edited    bool              `json:"edited"`
	Retracted bool              `json:"retracted"`
}

// itemsOf runs Items on the commits of a case and names each version by its sha.
func itemsOf(commits []corpusMessage, repo string) []corpusItem {
	entries := make([]Entry, len(commits))
	for i, c := range commits {
		entries[i] = messageEntry(c)
	}
	items := Items(entries, protocol.RepoID(repo))
	out := make([]corpusItem, 0, len(items))
	for _, it := range items {
		shas := make([]string, len(it.Versions))
		for i, v := range it.Versions {
			shas[i] = commits[v].SHA
		}
		out = append(out, corpusItem{Versions: shas, Fields: it.Fields, Actions: it.Actions, Edited: it.Edited, Retracted: it.Retracted})
	}
	return out
}

// corpusSet is the input of a case that starts from the messages of one repository.
type corpusSet struct {
	Repo    string          `json:"repo"`
	Commits []corpusMessage `json:"commits"`
}

// corpusItems parses the commits of a set and runs Items on them; the sha of the first version names each item.
func corpusItems(raw json.RawMessage) (corpusSet, []Entry, []Item, []string, error) {
	var in corpusSet
	err := json.Unmarshal(raw, &in)
	entries := make([]Entry, len(in.Commits))
	for i, c := range in.Commits {
		entries[i] = messageEntry(c)
	}
	items := Items(entries, protocol.RepoID(in.Repo))
	names := make([]string, len(items))
	for i, it := range items {
		names[i] = in.Commits[it.Versions[0]].SHA
	}
	return in, entries, items, names, err
}

// corpusThreads names the root and the parent of each member by sha, "" for a member that answers the root.
func corpusThreads(raw json.RawMessage) (any, error) {
	in, entries, items, names, err := corpusItems(raw)
	out := map[string]map[string]string{}
	for i, m := range Threads(entries, items, protocol.RepoID(in.Repo)) {
		if m.Root < 0 {
			continue
		}
		parent := ""
		if m.Parent >= 0 {
			parent = names[m.Parent]
		}
		out[names[i]] = map[string]string{"root": names[m.Root], "parent": parent}
	}
	return out, err
}

// corpusCounts names the counts of each item that has one by sha.
func corpusCounts(raw json.RawMessage) (any, error) {
	in, entries, items, names, err := corpusItems(raw)
	out := map[string]Counts{}
	for i, c := range InteractionCounts(entries, items, protocol.RepoID(in.Repo)) {
		if c != (Counts{}) {
			out[names[i]] = c
		}
	}
	return out, err
}

// corpusTimeline names each entry by the sha of its version and its action.
func corpusTimeline(raw json.RawMessage) (any, error) {
	in, entries, items, _, err := corpusItems(raw)
	timeline := Timeline(entries, items, protocol.RepoID(in.Repo))
	out := make([]map[string]string, 0, len(timeline))
	for _, e := range timeline {
		out = append(out, map[string]string{"sha": in.Commits[items[e.Item].Versions[e.Version]].SHA, "action": e.Action})
	}
	return out, err
}

// corpusOrder names each placed node by its hash.
func corpusOrder(raw json.RawMessage) (any, error) {
	var in struct {
		Nodes []struct {
			Hash   string `json:"hash"`
			Time   int64  `json:"time"`
			Parent int    `json:"parent"`
		} `json:"nodes"`
	}
	err := json.Unmarshal(raw, &in)
	nodes := make([]ThreadNode, len(in.Nodes))
	for i, n := range in.Nodes {
		nodes[i] = ThreadNode(n)
	}
	order := OrderThread(nodes)
	out := make([]map[string]any, 0, len(order))
	for _, p := range order {
		out = append(out, map[string]any{"hash": nodes[p.Node].Hash, "depth": p.Depth})
	}
	return out, err
}

// corpusName names an item by its sha, "" for -1.
func corpusName(names []string, i int) string {
	if i < 0 {
		return ""
	}
	return names[i]
}

// corpusHierarchy names the parent and the sub-issue count of each item that has one by sha.
func corpusHierarchy(raw json.RawMessage) (any, error) {
	in, entries, items, names, err := corpusItems(raw)
	out := map[string]map[string]any{}
	for i, n := range Hierarchy(entries, items, protocol.RepoID(in.Repo)) {
		if n.Parent >= 0 || n.SubIssues > 0 {
			out[names[i]] = map[string]any{"parent": corpusName(names, n.Parent), "subIssues": n.SubIssues}
		}
	}
	return out, err
}

// corpusLinks names the links of each item that has one by sha, a target of the set by its sha too.
func corpusLinks(raw json.RawMessage) (any, error) {
	in, entries, items, names, err := corpusItems(raw)
	byKey := map[string]string{}
	for i, it := range items {
		byKey[entryKey(entries[it.Versions[0]])] = names[i]
	}
	named := func(keys []string) []string {
		out := make([]string, len(keys))
		for i, k := range keys {
			out[i] = cmp.Or(byKey[k], k)
		}
		return out
	}
	out := map[string]LinkSet{}
	for i, l := range Links(entries, items, protocol.RepoID(in.Repo)) {
		if len(l.Blocks)+len(l.BlockedBy)+len(l.Related) > 0 {
			out[names[i]] = LinkSet{Blocks: named(l.Blocks), BlockedBy: named(l.BlockedBy), Related: named(l.Related)}
		}
	}
	return out, err
}

// corpusMembers names the milestone, the sprint and the progress of each item that has one by sha.
func corpusMembers(raw json.RawMessage) (any, error) {
	in, entries, items, names, err := corpusItems(raw)
	out := map[string]map[string]any{}
	for i, m := range Members(entries, items, protocol.RepoID(in.Repo)) {
		if m.Milestone >= 0 || m.Sprint >= 0 || m.Total > 0 {
			out[names[i]] = map[string]any{"milestone": corpusName(names, m.Milestone), "sprint": corpusName(names, m.Sprint), "total": m.Total, "closed": m.Closed}
		}
	}
	return out, err
}

// corpusPMAdapters maps the fn of a pm case to the call of its Go function on the input.
func corpusPMAdapters() map[string]func(json.RawMessage) (any, error) {
	return map[string]func(json.RawMessage) (any, error){
		"Hierarchy": corpusHierarchy,
		"Links":     corpusLinks,
		"Members":   corpusMembers,
		"LinkFields": func(raw json.RawMessage) (any, error) {
			var in struct {
				Fields map[string]string `json:"fields"`
				Links  LinkSet           `json:"links"`
			}
			err := json.Unmarshal(raw, &in)
			return LinkFields(in.Fields, in.Links), err
		},
		"IsCanceled": func(raw json.RawMessage) (any, error) {
			var in struct {
				State string `json:"state"`
			}
			err := json.Unmarshal(raw, &in)
			return IsCanceled(in.State), err
		},
		"ItemState": func(raw json.RawMessage) (any, error) {
			var in struct {
				State string `json:"state"`
			}
			err := json.Unmarshal(raw, &in)
			return ItemState(in.State), err
		},
		"IsOpen": func(raw json.RawMessage) (any, error) {
			var in struct {
				Type  string `json:"type"`
				State string `json:"state"`
			}
			err := json.Unmarshal(raw, &in)
			return IsOpen(in.Type, in.State), err
		},
		"LabelValue": func(raw json.RawMessage) (any, error) {
			var in struct {
				Labels string `json:"labels"`
				Scope  string `json:"scope"`
			}
			err := json.Unmarshal(raw, &in)
			if value, ok := LabelValue(in.Labels, in.Scope); ok {
				return value, err
			}
			return nil, err
		},
		"DueDate": func(raw json.RawMessage) (any, error) {
			var in struct {
				Value string `json:"value"`
			}
			err := json.Unmarshal(raw, &in)
			return DueDate(in.Value), err
		},
		"Overdue": func(raw json.RawMessage) (any, error) {
			var in struct {
				State string `json:"state"`
				Due   string `json:"due"`
				Today string `json:"today"`
			}
			err := json.Unmarshal(raw, &in)
			return Overdue(in.State, in.Due, in.Today), err
		},
		"Frameworks": func(json.RawMessage) (any, error) { return Frameworks(), nil },
		"ResolveBoard": func(raw json.RawMessage) (any, error) {
			var in struct {
				Framework string  `json:"framework"`
				Boards    []Board `json:"boards"`
				BoardID   string  `json:"boardId"`
			}
			err := json.Unmarshal(raw, &in)
			return ResolveBoard(in.Framework, in.Boards, in.BoardID), err
		},
		"BoardColumn": func(raw json.RawMessage) (any, error) {
			var in struct {
				Fields  map[string]string `json:"fields"`
				Filters []string          `json:"filters"`
			}
			err := json.Unmarshal(raw, &in)
			return BoardColumn(in.Fields, in.Filters), err
		},
		"SwimlaneFields": func(json.RawMessage) (any, error) { return SwimlaneFields(), nil },
		"LaneValue": func(raw json.RawMessage) (any, error) {
			var in struct {
				Fields map[string]string `json:"fields"`
				Author Author            `json:"author"`
				Field  string            `json:"field"`
			}
			err := json.Unmarshal(raw, &in)
			return LaneValue(in.Fields, in.Author, in.Field), err
		},
		"LaneOrder": func(raw json.RawMessage) (any, error) {
			var in struct {
				Values []string `json:"values"`
				Field  string   `json:"field"`
			}
			err := json.Unmarshal(raw, &in)
			return LaneOrder(in.Values, in.Field), err
		},
	}
}

// corpusFeedback names the pull request of each feedback that has one by sha.
func corpusFeedback(raw json.RawMessage) (any, error) {
	in, entries, items, names, err := corpusItems(raw)
	out := map[string]string{}
	for i, pr := range Feedback(entries, items, protocol.RepoID(in.Repo)) {
		if pr >= 0 {
			out[names[i]] = names[pr]
		}
	}
	return out, err
}

// corpusReviewAdapters maps the fn of a review case to the call of its Go function on the input.
func corpusReviewAdapters() map[string]func(json.RawMessage) (any, error) {
	return map[string]func(json.RawMessage) (any, error){
		"Feedback": corpusFeedback,
		"PullRequestRef": func(raw json.RawMessage) (any, error) {
			var in struct {
				Ref string `json:"ref"`
			}
			err := json.Unmarshal(raw, &in)
			return PullRequestRef(in.Ref), err
		},
		"BranchTarget": func(raw json.RawMessage) (any, error) {
			var in struct {
				Ref  string `json:"ref"`
				Repo string `json:"repo"`
			}
			err := json.Unmarshal(raw, &in)
			repo, branch := BranchTarget(in.Ref, protocol.RepoID(in.Repo))
			return map[string]string{"repo": string(repo), "branch": branch}, err
		},
		"BranchLabel": func(raw json.RawMessage) (any, error) {
			var in struct {
				Ref  string `json:"ref"`
				Repo string `json:"repo"`
			}
			err := json.Unmarshal(raw, &in)
			return BranchLabel(in.Ref, protocol.RepoID(in.Repo)), err
		},
		"IsVerdict": func(raw json.RawMessage) (any, error) {
			var in struct {
				State string `json:"state"`
			}
			err := json.Unmarshal(raw, &in)
			return IsVerdict(in.State), err
		},
		"CanReview": func(raw json.RawMessage) (any, error) {
			var in struct {
				FeedbackRepo string            `json:"feedbackRepo"`
				PRRepo       string            `json:"prRepo"`
				Trusted      []protocol.RepoID `json:"trusted"`
			}
			err := json.Unmarshal(raw, &in)
			return CanReview(protocol.RepoID(in.FeedbackRepo), protocol.RepoID(in.PRRepo), in.Trusted), err
		},
		"IsDraft": func(raw json.RawMessage) (any, error) {
			var in struct {
				State string `json:"state"`
				Draft string `json:"draft"`
			}
			err := json.Unmarshal(raw, &in)
			return IsDraft(in.State, in.Draft), err
		},
		"ReviewSummary": func(raw json.RawMessage) (any, error) {
			var in struct {
				Feedback  []verdictCase `json:"feedback"`
				Reviewers []string      `json:"reviewers"`
			}
			err := json.Unmarshal(raw, &in)
			verdicts := make([]Verdict, len(in.Feedback))
			for i, v := range in.Feedback {
				verdicts[i] = Verdict(v)
			}
			return ReviewSummary(verdicts, in.Reviewers), err
		},
		"RefTargets": func(raw json.RawMessage) (any, error) {
			var in struct {
				Value string `json:"value"`
				Repo  string `json:"repo"`
			}
			err := json.Unmarshal(raw, &in)
			return RefTargets(in.Value, protocol.RepoID(in.Repo)), err
		},
		"Anchor": func(raw json.RawMessage) (any, error) {
			var in struct {
				Fields map[string]string `json:"fields"`
			}
			err := json.Unmarshal(raw, &in)
			return Anchor(in.Fields), err
		},
		"DiffLineKeys": func(raw json.RawMessage) (any, error) {
			var in struct {
				Old int `json:"old"`
				New int `json:"new"`
			}
			err := json.Unmarshal(raw, &in)
			return DiffLineKeys(in.Old, in.New), err
		},
		"Suggestion": func(raw json.RawMessage) (any, error) {
			var in struct {
				Body string `json:"body"`
			}
			err := json.Unmarshal(raw, &in)
			if code, ok := Suggestion(in.Body); ok {
				return code, err
			}
			return nil, err
		},
	}
}

// corpusAdapters maps the fn of a case to the call of its Go function on the input.
func corpusAdapters() map[string]func(json.RawMessage) (any, error) {
	adapters := corpusPMAdapters()
	maps.Copy(adapters, corpusCoreAdapters())
	maps.Copy(adapters, corpusReviewAdapters())
	maps.Copy(adapters, corpusReleaseAdapters())
	maps.Copy(adapters, corpusProtocolAdapters())
	return adapters
}

// corpusRef is a reference section as ParseMessage gives it, with no FieldOrder.
func corpusRef(r protocol.Ref) map[string]any {
	return map[string]any{"Ext": r.Ext, "Ref": r.Ref, "V": r.V, "Author": r.Author, "Email": r.Email, "Time": r.Time, "Fields": r.Fields, "Metadata": r.Metadata}
}

// corpusProtocolAdapters maps the fn of a case of the message parser to the call of its core/protocol function on the input.
func corpusProtocolAdapters() map[string]func(json.RawMessage) (any, error) {
	type input struct {
		Message  string `json:"message"`
		Metadata string `json:"metadata"`
	}
	return map[string]func(json.RawMessage) (any, error){
		"ParseMessage": func(raw json.RawMessage) (any, error) {
			var in input
			err := json.Unmarshal(raw, &in)
			msg := protocol.ParseMessage(in.Message)
			if msg == nil {
				return nil, err
			}
			refs := make([]map[string]any, len(msg.References))
			for i, r := range msg.References {
				refs[i] = corpusRef(r)
			}
			return map[string]any{"Content": msg.Content, "Header": map[string]any{"Ext": msg.Header.Ext, "V": msg.Header.V, "Fields": msg.Header.Fields}, "References": refs}, err
		},
		"ExtractCleanContent": func(raw json.RawMessage) (any, error) {
			var in input
			err := json.Unmarshal(raw, &in)
			return protocol.ExtractCleanContent(in.Message), err
		},
		"UnquoteContent": func(raw json.RawMessage) (any, error) {
			var in input
			err := json.Unmarshal(raw, &in)
			return protocol.UnquoteContent(in.Metadata), err
		},
		"ExtractTrailers": func(raw json.RawMessage) (any, error) {
			var in input
			err := json.Unmarshal(raw, &in)
			trailers := protocol.ExtractTrailers(in.Message)
			out := make([]map[string]string, 0, len(trailers))
			for _, t := range trailers {
				out = append(out, map[string]string{"key": t.Key, "value": t.Value})
			}
			return out, err
		},
	}
}

// corpusReleaseAdapters maps the fn of a case of release, memo, state and search to the call of its Go function on the input.
func corpusReleaseAdapters() map[string]func(json.RawMessage) (any, error) {
	return map[string]func(json.RawMessage) (any, error){
		"ItemType": func(raw json.RawMessage) (any, error) {
			var in struct {
				Ext  string `json:"ext"`
				Type string `json:"type"`
			}
			err := json.Unmarshal(raw, &in)
			return ItemType(in.Ext, in.Type), err
		},
		"LatestRelease": func(raw json.RawMessage) (any, error) {
			var in struct {
				Releases []ReleaseVersion `json:"releases"`
			}
			err := json.Unmarshal(raw, &in)
			return LatestRelease(in.Releases), err
		},
		"VersionOf": func(raw json.RawMessage) (any, error) {
			var in struct {
				Tag     string `json:"tag"`
				Version string `json:"version"`
			}
			err := json.Unmarshal(raw, &in)
			return VersionOf(in.Tag, in.Version), err
		},
		"VersionLabel": func(raw json.RawMessage) (any, error) {
			var in struct {
				Version string `json:"version"`
			}
			err := json.Unmarshal(raw, &in)
			return VersionLabel(in.Version), err
		},
		"AssetURL": func(raw json.RawMessage) (any, error) {
			var in struct {
				Base string `json:"base"`
				Name string `json:"name"`
			}
			err := json.Unmarshal(raw, &in)
			return AssetURL(in.Base, in.Name), err
		},
		"TagBase": func(raw json.RawMessage) (any, error) {
			var in struct {
				Name string `json:"name"`
			}
			err := json.Unmarshal(raw, &in)
			return TagBase(in.Name), err
		},
		"CompareTags": func(raw json.RawMessage) (any, error) {
			var in struct {
				A string `json:"a"`
				B string `json:"b"`
			}
			err := json.Unmarshal(raw, &in)
			return CompareTags(in.A, in.B), err
		},
		"TagOrder": func(raw json.RawMessage) (any, error) {
			var in struct {
				Tags []struct {
					Name string `json:"name"`
					Time int64  `json:"time"`
				} `json:"tags"`
			}
			err := json.Unmarshal(raw, &in)
			names, times := make([]string, len(in.Tags)), make([]int64, len(in.Tags))
			for i, tag := range in.Tags {
				names[i], times[i] = tag.Name, tag.Time
			}
			out := make([]string, 0, len(names))
			for _, i := range TagOrder(names, times) {
				out = append(out, names[i])
			}
			return out, err
		},
		"Expired": func(raw json.RawMessage) (any, error) {
			var in struct {
				Labels []string `json:"labels"`
				Today  string   `json:"today"`
			}
			err := json.Unmarshal(raw, &in)
			return Expired(in.Labels, in.Today), err
		},
		"StateRef": func(raw json.RawMessage) (any, error) {
			var in struct {
				Ref string `json:"ref"`
			}
			err := json.Unmarshal(raw, &in)
			return StateRef(in.Ref), err
		},
		"StateLive": func(raw json.RawMessage) (any, error) {
			var in struct {
				Message string `json:"message"`
			}
			err := json.Unmarshal(raw, &in)
			return StateLive(in.Message), err
		},
		"Lists": func(raw json.RawMessage) (any, error) {
			var in struct {
				Tips []StateTip `json:"tips"`
			}
			err := json.Unmarshal(raw, &in)
			return Lists(in.Tips), err
		},
		"Forks": func(raw json.RawMessage) (any, error) {
			var in struct {
				Tips []StateTip `json:"tips"`
			}
			err := json.Unmarshal(raw, &in)
			return Forks(in.Tips), err
		},
		"ParseSearch": func(raw json.RawMessage) (any, error) {
			var in struct {
				Query string `json:"query"`
			}
			err := json.Unmarshal(raw, &in)
			return ParseSearch(in.Query), err
		},
		"SearchWords": func(raw json.RawMessage) (any, error) {
			var in struct {
				Text string `json:"text"`
			}
			err := json.Unmarshal(raw, &in)
			return SearchWords(in.Text), err
		},
		"MatchWords": func(raw json.RawMessage) (any, error) {
			var in struct {
				Query   string   `json:"query"`
				Columns []string `json:"columns"`
			}
			err := json.Unmarshal(raw, &in)
			return MatchWords(in.Query, in.Columns), err
		},
	}
}

// corpusCoreAdapters maps the fn of a case of the rules of one message and of social to the call of its Go function on the input.
func corpusCoreAdapters() map[string]func(json.RawMessage) (any, error) {
	return map[string]func(json.RawMessage) (any, error){
		"Items": func(raw json.RawMessage) (any, error) {
			var in struct {
				Repo    string          `json:"repo"`
				Commits []corpusMessage `json:"commits"`
			}
			err := json.Unmarshal(raw, &in)
			return itemsOf(in.Commits, in.Repo), err
		},
		"RefTarget": func(raw json.RawMessage) (any, error) {
			var in struct {
				Ref  string `json:"ref"`
				Repo string `json:"repo"`
			}
			err := json.Unmarshal(raw, &in)
			return RefTarget(in.Ref, protocol.RepoID(in.Repo)), err
		},
		"RefKey": func(raw json.RawMessage) (any, error) {
			var in struct {
				Ref  string `json:"ref"`
				Repo string `json:"repo"`
			}
			err := json.Unmarshal(raw, &in)
			key, ok := RefKey(in.Ref, protocol.RepoID(in.Repo))
			if !ok {
				return nil, err
			}
			return map[string]string{"repo": string(key.RepoURL), "hash": key.Hash, "hint": key.Branch}, err
		},
		"Threads":           corpusThreads,
		"InteractionCounts": corpusCounts,
		"Timeline":          corpusTimeline,
		"OrderThread":       corpusOrder,
		"ThreadMaxDepth":    func(json.RawMessage) (any, error) { return ThreadMaxDepth, nil },
		"Fields": func(raw json.RawMessage) (any, error) {
			var in struct {
				First  map[string]string `json:"first"`
				Latest map[string]string `json:"latest"`
			}
			err := json.Unmarshal(raw, &in)
			return Fields(in.First, in.Latest), err
		},
		"DisplayAuthor": func(raw json.RawMessage) (any, error) {
			var in struct {
				Commit corpusMessage `json:"commit"`
			}
			err := json.Unmarshal(raw, &in)
			return corpusAuthor(DisplayAuthor(messageEntry(in.Commit))), err
		},
		"DisplayTime": func(raw json.RawMessage) (any, error) {
			var in struct {
				Commit corpusMessage `json:"commit"`
			}
			err := json.Unmarshal(raw, &in)
			return DisplayTime(messageEntry(in.Commit)), err
		},
		"Actor": func(raw json.RawMessage) (any, error) {
			var in struct {
				Commit corpusMessage `json:"commit"`
			}
			err := json.Unmarshal(raw, &in)
			a, unix := Actor(messageEntry(in.Commit))
			return map[string]any{"name": a.Name, "email": a.Email, "time": unix}, err
		},
		"ParseTime": func(raw json.RawMessage) (any, error) {
			var in struct {
				Value string `json:"value"`
			}
			err := json.Unmarshal(raw, &in)
			if unix, ok := ParseTime(in.Value); ok {
				return unix, err
			}
			return nil, err
		},
		"Adopted": func(raw json.RawMessage) (any, error) {
			var in struct {
				Commit corpusMessage `json:"commit"`
			}
			err := json.Unmarshal(raw, &in)
			if msg := protocol.ParseMessage(in.Commit.Message); msg != nil {
				if ref, ok := Adopted(msg.Header.Fields, msg.References); ok {
					return map[string]string{"author": ref.Author, "email": ref.Email, "time": ref.Time}, err
				}
			}
			return nil, err
		},
		"RefSection": func(raw json.RawMessage) (any, error) {
			var in struct {
				Value  string        `json:"value"`
				Repo   string        `json:"repo"`
				Commit corpusMessage `json:"commit"`
			}
			err := json.Unmarshal(raw, &in)
			if msg := protocol.ParseMessage(in.Commit.Message); msg != nil {
				if ref, ok := RefSection(in.Value, msg.References, protocol.RepoID(in.Repo)); ok {
					return map[string]string{"author": ref.Author, "ref": ref.Ref}, err
				}
			}
			return nil, err
		},
		"Editor": func(raw json.RawMessage) (any, error) {
			var in struct {
				First  corpusMessage `json:"first"`
				Latest corpusMessage `json:"latest"`
			}
			err := json.Unmarshal(raw, &in)
			if editor, ok := Editor(messageEntry(in.First), messageEntry(in.Latest)); ok {
				return corpusAuthor(editor), err
			}
			return nil, err
		},
		"Marks": func(raw json.RawMessage) (any, error) {
			first, shown, attested, err := marksInput(raw)
			author, editor, adopter := Marks(first, shown, attested)
			return map[string]bool{"author": author, "editor": editor, "adopter": adopter}, err
		},
		"DefaultType": func(raw json.RawMessage) (any, error) {
			var in struct {
				Ext string `json:"ext"`
			}
			err := json.Unmarshal(raw, &in)
			return DefaultType(in.Ext), err
		},
		"Labels": func(raw json.RawMessage) (any, error) {
			var in struct {
				Value string `json:"value"`
			}
			err := json.Unmarshal(raw, &in)
			return Labels(in.Value), err
		},
		"FixedFields": func(json.RawMessage) (any, error) { return FixedFields, nil },
		"LaterVersion": func(raw json.RawMessage) (any, error) {
			var in struct {
				ATime int64  `json:"aTime"`
				AHash string `json:"aHash"`
				BTime int64  `json:"bTime"`
				BHash string `json:"bHash"`
			}
			err := json.Unmarshal(raw, &in)
			return LaterVersion(in.ATime, in.AHash, in.BTime, in.BHash), err
		},
		"PersonKey": func(raw json.RawMessage) (any, error) {
			var in struct {
				Email string `json:"email"`
			}
			err := json.Unmarshal(raw, &in)
			return PersonKey(in.Email), err
		},
		"SamePerson": func(raw json.RawMessage) (any, error) {
			var in struct {
				A string `json:"a"`
				B string `json:"b"`
			}
			err := json.Unmarshal(raw, &in)
			return SamePerson(in.A, in.B), err
		},
		"HasPerson": func(raw json.RawMessage) (any, error) {
			var in struct {
				Emails []string `json:"emails"`
				Email  string   `json:"email"`
			}
			err := json.Unmarshal(raw, &in)
			return HasPerson(in.Emails, in.Email), err
		},
		"LatestVerdicts": func(raw json.RawMessage) (any, error) {
			var in struct {
				Reviews []verdictCase `json:"reviews"`
			}
			err := json.Unmarshal(raw, &in)
			return LatestVerdicts(in.Reviews, func(r verdictCase) Verdict { return Verdict(r) }), err
		},
		"Action": func(raw json.RawMessage) (any, error) {
			var in struct {
				Prev map[string]string `json:"prev"`
				Cur  map[string]string `json:"cur"`
			}
			err := json.Unmarshal(raw, &in)
			return Action(in.Prev, in.Cur), err
		},
		"Actions": func(raw json.RawMessage) (any, error) {
			var in struct {
				Versions []map[string]string `json:"versions"`
			}
			err := json.Unmarshal(raw, &in)
			return Actions(in.Versions), err
		},
		"HistoryLabels": func(raw json.RawMessage) (any, error) {
			var in struct {
				Proposal        []bool `json:"proposal"`
				FirstIsOriginal bool   `json:"firstIsOriginal"`
			}
			err := json.Unmarshal(raw, &in)
			return HistoryLabels(in.Proposal, in.FirstIsOriginal), err
		},
	}
}

// canonicalJSON returns a value as JSON with the keys of each object sorted.
func canonicalJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(generic); err != nil {
		t.Fatalf("encode: %v", err)
	}
	return bytes.TrimSpace(buf.Bytes())
}

// corpusFiles returns the paths of the corpus files.
func corpusFiles(t *testing.T) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(corpusDir, "*.json"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no corpus files in %s: %v", corpusDir, err)
	}
	return paths
}

// readCorpus reads the cases of one corpus file.
func readCorpus(t *testing.T, path string) []corpusCase {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var cases []corpusCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return cases
}

// writeCorpus writes the cases of one corpus file, one case on each line.
func writeCorpus(t *testing.T, path string, cases []corpusCase) {
	t.Helper()
	lines := make([]string, len(cases))
	for i, c := range cases {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(c); err != nil {
			t.Fatalf("encode %s: %v", c.Name, err)
		}
		lines[i] = "  " + strings.TrimSpace(buf.String())
	}
	if err := os.WriteFile(path, []byte("[\n"+strings.Join(lines, ",\n")+"\n]\n"), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// TestCorpus: the Go result of each corpus case is the stored result; -update writes it.
func TestCorpus(t *testing.T) {
	adapters := corpusAdapters()
	for _, path := range corpusFiles(t) {
		cases := readCorpus(t, path)
		for i := range cases {
			c := &cases[i]
			t.Run(filepath.Base(path)+"/"+c.Name, func(t *testing.T) {
				adapt, ok := adapters[c.Fn]
				if !ok {
					t.Fatalf("no adapter for fn %q", c.Fn)
				}
				got, err := adapt(c.In)
				if err != nil {
					t.Fatalf("read the input: %v", err)
				}
				gotJSON := canonicalJSON(t, got)
				if *updateCorpus {
					c.Want = gotJSON
					return
				}
				if len(c.Want) == 0 {
					t.Fatal("no stored result: run go test ./library/core/resolve -update")
				}
				var want any
				if err := json.Unmarshal(c.Want, &want); err != nil {
					t.Fatalf("parse want: %v", err)
				}
				if wantJSON := canonicalJSON(t, want); !bytes.Equal(gotJSON, wantJSON) {
					t.Errorf("%s = %s, want %s", c.Fn, gotJSON, wantJSON)
				}
			})
		}
		if *updateCorpus {
			writeCorpus(t, path, cases)
		}
	}
}

// packageFiles parses the non-test Go files of the package.
func packageFiles(t *testing.T, mode parser.Mode) []*ast.File {
	t.Helper()
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("list the package files: %v", err)
	}
	var files []*ast.File
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, mode)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		files = append(files, f)
	}
	return files
}

// TestCorpus_coversEachFunction: each exported function and variable of the package, and each function of core/protocol with a twin in gs-resolve.js, has an adapter and a corpus case.
func TestCorpus_coversEachFunction(t *testing.T) {
	var exported []string
	for _, f := range packageFiles(t, 0) {
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil && d.Name.IsExported() {
					exported = append(exported, d.Name.Name)
				}
			case *ast.GenDecl:
				if d.Tok != token.VAR && d.Tok != token.CONST {
					continue
				}
				for _, spec := range d.Specs {
					for _, name := range spec.(*ast.ValueSpec).Names {
						if name.IsExported() {
							exported = append(exported, name.Name)
						}
					}
				}
			}
		}
	}
	if len(exported) == 0 {
		t.Fatal("no exported names in the package")
	}
	exported = append(exported, "ParseMessage", "ExtractCleanContent", "UnquoteContent", "ExtractTrailers")
	adapters := corpusAdapters()
	var cased []string
	for _, path := range corpusFiles(t) {
		for _, c := range readCorpus(t, path) {
			cased = append(cased, c.Fn)
		}
	}
	for _, name := range exported {
		if _, ok := adapters[name]; !ok {
			t.Errorf("%s has no corpus adapter", name)
		}
		if !slices.Contains(cased, name) {
			t.Errorf("%s has no corpus case", name)
		}
	}
}

// TestResolve_pureImports: the package imports only protocol, text and pure standard packages, reads no clock under any import name, and declares no package variable outside the allowlist.
func TestResolve_pureImports(t *testing.T) {
	allowed := []string{
		"github.com/gitsocial-org/gitsocial/library/core/protocol",
		"github.com/gitsocial-org/gitsocial/library/core/text",
		"cmp", "encoding/json", "errors", "maps", "math", "regexp", "slices", "sort", "strconv", "strings", "time", "unicode", "unicode/utf8",
	}
	allowedVars := []string{"FixedFields"}
	for _, f := range packageFiles(t, 0) {
		timeName := ""
		for _, spec := range f.Imports {
			path, _ := strconv.Unquote(spec.Path.Value)
			if !slices.Contains(allowed, path) {
				t.Errorf("the package imports %s", path)
			}
			if path == "time" {
				timeName = "time"
				if spec.Name != nil {
					timeName = spec.Name.Name
				}
			}
		}
		if timeName == "." {
			t.Errorf("the package imports time with a dot")
		}
		for _, decl := range f.Decls {
			if d, ok := decl.(*ast.GenDecl); ok && d.Tok == token.VAR {
				for _, spec := range d.Specs {
					for _, name := range spec.(*ast.ValueSpec).Names {
						if !slices.Contains(allowedVars, name.Name) {
							t.Errorf("the package declares the variable %s", name.Name)
						}
					}
				}
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				if pkg, ok := sel.X.(*ast.Ident); ok && timeName != "" && pkg.Name == timeName && slices.Contains([]string{"Now", "Since", "Until"}, sel.Sel.Name) {
					t.Errorf("the package reads the clock: %s.%s", pkg.Name, sel.Sel.Name)
				}
			}
			return true
		})
	}
}
