// resolve_equal_test.go - The social readers give the members, parents, counts and timeline entries of resolve for each social case of the corpus, in each order of arrival
package social

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// equalRepo is the repository of a case that names none.
const equalRepo = "https://example.com/team/equal"

// equalCase is one case of the corpus that starts from messages.
type equalCase struct {
	Name string `json:"name"`
	In   struct {
		Repo    string `json:"repo"`
		Commits []struct {
			SHA     string `json:"sha"`
			Author  string `json:"author"`
			Email   string `json:"email"`
			Time    int64  `json:"time"`
			Message string `json:"message"`
		} `json:"commits"`
	} `json:"in"`
}

// readEqualCases reads the cases of the social files of the corpus.
func readEqualCases(t *testing.T) []equalCase {
	t.Helper()
	files := []string{"threads.json", "interaction_counts.json", "timeline.json"}
	all := make([]equalCase, 0, 16*len(files))
	for _, file := range files {
		raw, err := os.ReadFile("../../core/resolve/testdata/corpus/" + file)
		if err != nil {
			t.Fatalf("read the corpus: %v", err)
		}
		var cases []equalCase
		if err := json.Unmarshal(raw, &cases); err != nil {
			t.Fatalf("parse %s: %v", file, err)
		}
		all = append(all, cases...)
	}
	return all
}

// equalState is what the social readers give for the items of a case.
type equalState struct {
	Members  map[string][]string
	Parents  map[string]string
	Chains   map[string][]string
	Thread   map[string][]string
	Replies  map[string][]string
	Counts   map[string]resolve.Counts
	Timeline []string
}

// shownParents maps each reply of a reader to the reply before it at one depth less, "" at the first depth.
func shownParents(posts []Post, parents map[string]string) {
	for k, p := range posts {
		parent := ""
		for j := k - 1; j >= 0 && p.Depth > 1; j-- {
			if posts[j].Depth == p.Depth-1 {
				parent = posts[j].Display.CommitHash
				break
			}
		}
		parents[p.Display.CommitHash] = parent
	}
}

// readEqualCounts reads the counts of each item from social_interactions.
func readEqualCounts(t *testing.T, repo string, hashes []string) map[string]resolve.Counts {
	t.Helper()
	out := map[string]resolve.Counts{}
	for _, hash := range hashes {
		counts, err := RefreshInteractionCounts(protocol.CommitKey{RepoURL: protocol.RepoID(repo), Hash: hash})
		if err != nil {
			t.Fatalf("RefreshInteractionCounts(%s) error = %v", hash, err)
		}
		if c := (resolve.Counts{Comments: counts.Comments, Reposts: counts.Reposts, Quotes: counts.Quotes}); c != (resolve.Counts{}) {
			out[hash] = c
		}
	}
	return out
}

// threadReplies returns the replies of the thread reader under a root, the rows below its depth.
func threadReplies(t *testing.T, root string) []Post {
	t.Helper()
	thread := GetThread(gitmsg.Workspace{Dir: t.TempDir()}, root)
	if !thread.Success {
		t.Fatalf("GetThread(%s) failed: %s", root, thread.Error.Message)
	}
	var replies []Post
	for _, p := range thread.Data {
		if p.Depth > 0 {
			replies = append(replies, p)
		}
	}
	return replies
}

// readEqualState reads the members and the shown parents of GetComments, the reply chain and the replies of the thread reader of each live item in a thread, the members of the thread reader for each item in no thread, the counts and the timeline from the cache.
func readEqualState(t *testing.T, repo string, hashes, branches []string, inThread, live []bool) equalState {
	t.Helper()
	s := equalState{Members: map[string][]string{}, Parents: map[string]string{}, Chains: map[string][]string{}, Thread: map[string][]string{}, Replies: map[string][]string{}}
	for i, hash := range hashes {
		root := protocol.CreateRef(protocol.RefTypeCommit, hash, protocol.RepoID(repo), branches[i])
		posts, err := GetComments(protocol.CommitKey{RepoURL: protocol.RepoID(repo), Hash: hash}, root)
		if err != nil {
			t.Fatalf("GetComments(%s) error = %v", hash, err)
		}
		for _, p := range posts {
			s.Members[hash] = append(s.Members[hash], p.Display.CommitHash)
		}
		slices.Sort(s.Members[hash])
		shownParents(posts, s.Parents)
		if inThread[i] {
			s.Chains[hash] = parentChainHashes(t, repo, hash)
			if live[i] {
				for _, p := range threadReplies(t, root) {
					s.Replies[hash] = append(s.Replies[hash], p.Display.CommitHash)
				}
				slices.Sort(s.Replies[hash])
			}
			continue
		}
		replies := threadReplies(t, root)
		for _, p := range replies {
			s.Thread[hash] = append(s.Thread[hash], p.Display.CommitHash)
		}
		slices.Sort(s.Thread[hash])
		threadParents := map[string]string{}
		shownParents(replies, threadParents)
		for h, parent := range threadParents {
			if s.Parents[h] != parent {
				t.Errorf("the thread reader shows %s under %q, GetComments under %q", h, parent, s.Parents[h])
			}
		}
	}
	s.Counts = readEqualCounts(t, repo, hashes)
	items, err := getTimeline(gitmsg.Workspace{RepoURL: protocol.RepoID(repo)}, nil, protocol.RepoID(repo), 0, "")
	if err != nil {
		t.Fatalf("getTimeline() error = %v", err)
	}
	for _, it := range items {
		s.Timeline = append(s.Timeline, it.Hash+" "+it.Action)
	}
	slices.Sort(s.Timeline)
	return s
}

// TestCacheEqualsResolve_social: for each social case of the corpus, in each order of testutil.ArrivalOrders through the fetch path with the social processors, the counters of the incremental recount give resolve.InteractionCounts in the given order, and after the reconcile and the full recount of the close of a fetch GetComments and the thread reader give the live members of resolve.Threads and the parents it shows, the thread reader of a comment gives the replies below it, the counters give resolve.InteractionCounts, and the timeline gives the entries of resolve.Timeline.
func TestCacheEqualsResolve_social(t *testing.T) {
	for _, c := range readEqualCases(t) {
		repo := protocol.NormalizeURL(c.In.Repo)
		if repo == "" {
			repo = equalRepo
		}
		entries := make([]resolve.Entry, len(c.In.Commits))
		branches := make([]string, len(c.In.Commits))
		for i, commit := range c.In.Commits {
			entries[i] = resolve.Entry{Hash: commit.SHA[:12], Author: commit.Author, Email: commit.Email, Time: commit.Time, Fields: map[string]string{}}
			branches[i] = "gitmsg/social"
			if msg := protocol.ParseMessage(commit.Message); msg != nil {
				entries[i].Ext, entries[i].Fields, branches[i] = msg.Header.Ext, msg.Header.Fields, "gitmsg/"+msg.Header.Ext
			}
		}
		items := resolve.Items(entries, repo)
		want := equalState{Members: map[string][]string{}, Parents: map[string]string{}, Chains: map[string][]string{}, Thread: map[string][]string{}, Replies: map[string][]string{}, Counts: map[string]resolve.Counts{}}
		hashes := make([]string, len(items))
		itemBranches := make([]string, len(items))
		inThread, live := make([]bool, len(items)), make([]bool, len(items))
		for i, it := range items {
			hashes[i], itemBranches[i], live[i] = entries[it.Versions[0]].Hash, branches[it.Versions[0]], !it.Retracted
		}
		members := resolve.Threads(entries, items, repo)
		// chainOf is the reply chain of an item, the root first: the chain of its root, the root, then its parents.
		var chainOf func(i int) []string
		chainOf = func(i int) []string {
			if members[i].Root < 0 {
				return nil
			}
			var parents []string
			for p := members[i].Parent; p >= 0; p = members[p].Parent {
				parents = append([]string{hashes[p]}, parents...)
			}
			return append(append(chainOf(members[i].Root), hashes[members[i].Root]), parents...)
		}
		// The readers leave a retracted row out, so a reply under a retracted parent shows at the first depth.
		for i, m := range members {
			inThread[i] = m.Root >= 0
			if inThread[i] {
				want.Chains[hashes[i]] = chainOf(i)
			}
			if m.Root < 0 || items[i].Retracted {
				continue
			}
			want.Members[hashes[m.Root]] = append(want.Members[hashes[m.Root]], hashes[i])
			want.Parents[hashes[i]] = ""
			if m.Parent >= 0 && !items[m.Parent].Retracted {
				want.Parents[hashes[i]] = hashes[m.Parent]
			}
		}
		// The replies of a live comment are the live comments that name it and those below it in its thread; the thread reader also lists a comment whose reply-to chain of comments reaches it from another thread or through a cycle, the known limit.
		isComment := func(i int) bool {
			e := entries[items[i].Versions[0]]
			return e.Ext == "social" && resolve.ItemType(e.Ext, e.Fields["type"]) == "comment"
		}
		replyTo := make([]int, len(items))
		for i, it := range items {
			replyTo[i] = slices.Index(hashes, resolve.RefTarget(entries[it.Versions[0]].Fields["reply-to"], repo))
		}
		below := func(k, j int) bool {
			for p, n := members[j].Parent, 0; p >= 0 && n < len(items); p, n = members[p].Parent, n+1 {
				if p == k {
					return true
				}
			}
			return false
		}
		reaches := func(k, j int) bool {
			for p, n := replyTo[j], 0; p >= 0 && n < len(items) && j != k && isComment(j); p, n = replyTo[p], n+1 {
				if p == k {
					return true
				}
				if !isComment(p) {
					return false
				}
			}
			return false
		}
		for k, m := range members {
			if m.Root < 0 || !live[k] {
				continue
			}
			for j := range items {
				if live[j] && (members[j].Root == k || (members[j].Root == m.Root && below(k, j)) || reaches(k, j)) {
					want.Replies[hashes[k]] = append(want.Replies[hashes[k]], hashes[j])
				}
			}
			slices.Sort(want.Replies[hashes[k]])
		}
		for root, members := range want.Members {
			slices.Sort(members)
			if i := slices.Index(hashes, root); !inThread[i] {
				want.Thread[root] = members
			}
		}
		for i, counts := range resolve.InteractionCounts(entries, items, repo) {
			if counts != (resolve.Counts{}) {
				want.Counts[hashes[i]] = counts
			}
		}
		for _, e := range resolve.Timeline(entries, items, repo) {
			want.Timeline = append(want.Timeline, entries[items[e.Item].Versions[e.Version]].Hash+" "+e.Action)
		}
		slices.Sort(want.Timeline)
		times := make([]int64, len(entries))
		for i, e := range entries {
			times[i] = e.Time
		}
		for _, order := range testutil.ArrivalOrders {
			t.Run(c.Name+"/"+order, func(t *testing.T) {
				setupTestDB(t)
				for _, batch := range testutil.ArrivalBatches(order, times, branches) {
					commits := make([]git.Commit, 0, len(batch))
					for _, i := range batch {
						commit := c.In.Commits[i]
						commits = append(commits, git.Commit{Hash: entries[i].Hash, Author: commit.Author, Email: commit.Email, Message: commit.Message, Timestamp: time.Unix(commit.Time, 0)})
					}
					if _, err := fetch.ProcessCommits("", commits, repo, branches[batch[0]], Processors()); err != nil {
						t.Fatalf("ProcessCommits() error = %v", err)
					}
				}
				if got := readEqualCounts(t, string(repo), hashes); order == "given" && fmt.Sprint(got) != fmt.Sprint(want.Counts) {
					t.Errorf("\nincremental counts %v\nresolve            %v", got, want.Counts)
				}
				if _, err := cache.ReconcileVersions(); err != nil {
					t.Fatalf("ReconcileVersions() error = %v", err)
				}
				if err := RecountAllInteractions(); err != nil {
					t.Fatalf("RecountAllInteractions() error = %v", err)
				}
				got := readEqualState(t, string(repo), hashes, itemBranches, inThread, live)
				if gotJSON, wantJSON := fmt.Sprintf("%v", got), fmt.Sprintf("%v", want); gotJSON != wantJSON {
					t.Errorf("\ncache   %s\nresolve %s", gotJSON, wantJSON)
				}
			})
		}
	}
}
