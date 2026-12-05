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

// readEqualState reads the members and the shown parents of GetComments, the reply chain of each item in a thread, the members of the thread reader for each item in no thread, the counts and the timeline from the cache.
func readEqualState(t *testing.T, repo string, hashes, branches []string, inThread []bool) equalState {
	t.Helper()
	s := equalState{Members: map[string][]string{}, Parents: map[string]string{}, Chains: map[string][]string{}, Thread: map[string][]string{}}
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
			continue
		}
		thread := getThreadPosts(gitmsg.Workspace{Dir: t.TempDir()}, root)
		if !thread.Success {
			t.Fatalf("getThreadPosts(%s) failed: %s", hash, thread.Error.Message)
		}
		var replies []Post
		for _, p := range thread.Data {
			if p.Depth > 0 {
				replies = append(replies, p)
				s.Thread[hash] = append(s.Thread[hash], p.Display.CommitHash)
			}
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

// incrementalDiffers names the cases whose counts the incremental recount gives wrong until the next full recount: a retraction that arrives before its original, and a plain commit that arrives after its comments on another branch than they name.
var incrementalDiffers = map[string]bool{
	"a retracted comment stays a member with its flag, and its live reply answers it/reverse":             true,
	"a retracted comment does not count, and its live reply counts for the post and for it/reverse":       true,
	"a retracted repost and a retracted quote do not count/reverse":                                       true,
	"a chain through a retracted reply counts the live reply under it for each item up the chain/reverse": true,
	"posts, comments, reposts and quotes are entries, and a retracted comment is not/reverse":             true,
	"a reference with a branch that has + or a letter that is not ASCII names its target by hash/reverse": true,
}

// TestCacheEqualsResolve_social: for each social case of the corpus, in both orders of arrival through the fetch path with the social processors, GetComments and the thread reader give the live members of resolve.Threads and the parents it shows, the counters give resolve.InteractionCounts after the incremental recount and after the full recount, and the timeline gives the entries of resolve.Timeline.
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
		want := equalState{Members: map[string][]string{}, Parents: map[string]string{}, Chains: map[string][]string{}, Thread: map[string][]string{}, Counts: map[string]resolve.Counts{}}
		hashes := make([]string, len(items))
		itemBranches := make([]string, len(items))
		inThread := make([]bool, len(items))
		for i, it := range items {
			hashes[i], itemBranches[i] = entries[it.Versions[0]].Hash, branches[it.Versions[0]]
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
		for _, order := range []string{"given", "reverse"} {
			t.Run(c.Name+"/"+order, func(t *testing.T) {
				setupTestDB(t)
				indexes := make([]int, len(c.In.Commits))
				for i := range indexes {
					indexes[i] = i
				}
				if order == "reverse" {
					slices.Reverse(indexes)
				}
				for _, i := range indexes {
					commit := c.In.Commits[i]
					gc := git.Commit{Hash: entries[i].Hash, Author: commit.Author, Email: commit.Email, Message: commit.Message, Timestamp: time.Unix(commit.Time, 0)}
					if _, err := fetch.ProcessCommits("", []git.Commit{gc}, repo, branches[i], Processors()); err != nil {
						t.Fatalf("ProcessCommits() error = %v", err)
					}
				}
				if _, err := cache.ReconcileVersions(); err != nil {
					t.Fatalf("ReconcileVersions() error = %v", err)
				}
				if got := readEqualCounts(t, string(repo), hashes); !incrementalDiffers[c.Name+"/"+order] && fmt.Sprint(got) != fmt.Sprint(want.Counts) {
					t.Errorf("\nincremental counts %v\nresolve            %v", got, want.Counts)
				}
				if err := RecountAllInteractions(); err != nil {
					t.Fatalf("RecountAllInteractions() error = %v", err)
				}
				got := readEqualState(t, string(repo), hashes, itemBranches, inThread)
				if gotJSON, wantJSON := fmt.Sprintf("%v", got), fmt.Sprintf("%v", want); gotJSON != wantJSON {
					t.Errorf("\ncache   %s\nresolve %s", gotJSON, wantJSON)
				}
			})
		}
	}
}
