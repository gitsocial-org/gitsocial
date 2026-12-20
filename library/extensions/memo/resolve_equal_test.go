// resolve_equal_test.go - The memo readers give the memos and the expired memos of resolve for each memo case of the corpus, in each order of arrival
package memo

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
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

// equalCase is one case of the corpus that starts from messages.
type equalCase struct {
	Name string `json:"name"`
	In   struct {
		Commits []struct {
			SHA     string `json:"sha"`
			Author  string `json:"author"`
			Email   string `json:"email"`
			Time    int64  `json:"time"`
			Message string `json:"message"`
		} `json:"commits"`
	} `json:"in"`
}

// equalToday is the date the equality test reads the expiry on.
const equalToday = "2026-11-28"

// equalMemos is what a reader gives: the hashes of the memos, of those that are not expired and of those that are.
type equalMemos struct {
	Listed, Live, Expired []string
}

// readEqualMemos reads the memos of a repository through GetMemos with the expired ones, with none and with them alone.
func readEqualMemos(t *testing.T, repo string) equalMemos {
	t.Helper()
	read := func(q MemoQuery) []string {
		q.RepoURL, q.Branch = protocol.RepoID(repo), MemoBranch
		res := GetMemos(gitmsg.Workspace{Today: equalToday}, q)
		if !res.Success {
			t.Fatalf("GetMemos(%+v) failed: %s", q, res.Error.Message)
		}
		out := make([]string, 0, len(res.Data))
		for _, m := range res.Data {
			out = append(out, protocol.ParseRef(m.ID).Value)
		}
		slices.Sort(out)
		return out
	}
	return equalMemos{Listed: read(MemoQuery{IncludeExpired: true}), Live: read(MemoQuery{}), Expired: read(MemoQuery{OnlyExpired: true})}
}

// resolveEqualMemos returns what resolve gives for the memos of the entries of a case.
func resolveEqualMemos(entries []resolve.Entry, repo string) equalMemos {
	out := equalMemos{Listed: []string{}, Live: []string{}, Expired: []string{}}
	for _, it := range resolve.Items(entries, protocol.RepoID(repo)) {
		first := entries[it.Versions[0]]
		if first.Ext != "memo" || resolve.ItemType(first.Ext, it.Fields["type"]) != "memo" || it.Retracted {
			continue
		}
		out.Listed = append(out.Listed, first.Hash)
		if resolve.Expired(resolve.Labels(it.Fields["labels"]), equalToday) {
			out.Expired = append(out.Expired, first.Hash)
		} else {
			out.Live = append(out.Live, first.Hash)
		}
	}
	slices.Sort(out.Listed)
	slices.Sort(out.Live)
	slices.Sort(out.Expired)
	return out
}

// TestCacheEqualsResolve_memo: for each memo case of items.json, in each order of testutil.ArrivalOrders through the fetch path with the memo processors, GetMemos gives the memos of resolve.ItemType, and its expiry filter on a given date the memos that resolve.Expired names.
func TestCacheEqualsResolve_memo(t *testing.T) {
	raw, err := os.ReadFile("../../core/resolve/testdata/corpus/items.json")
	if err != nil {
		t.Fatalf("read the corpus: %v", err)
	}
	var cases []equalCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatalf("parse the corpus: %v", err)
	}
	const repo = "https://example.com/acme/memo-equal"
	ran := 0
	for _, c := range cases {
		if !strings.HasPrefix(c.Name, "memo: ") {
			continue
		}
		ran++
		entries := make([]resolve.Entry, len(c.In.Commits))
		for i, commit := range c.In.Commits {
			entries[i] = resolve.Entry{Hash: commit.SHA[:12], Author: commit.Author, Email: commit.Email, Time: commit.Time, Fields: map[string]string{}}
			if msg := protocol.ParseMessage(commit.Message); msg != nil {
				entries[i].Ext, entries[i].Fields = msg.Header.Ext, msg.Header.Fields
			}
		}
		want := resolveEqualMemos(entries, repo)
		times, branches := make([]int64, len(entries)), make([]string, len(entries))
		for i, e := range entries {
			times[i], branches[i] = e.Time, MemoBranch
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
					if _, err := fetch.ProcessCommits("", commits, repo, MemoBranch, Processors()); err != nil {
						t.Fatalf("ProcessCommits() error = %v", err)
					}
				}
				if _, err := cache.ReconcileVersions(); err != nil {
					t.Fatalf("ReconcileVersions() error = %v", err)
				}
				if got, wantText := fmt.Sprintf("%+v", readEqualMemos(t, repo)), fmt.Sprintf("%+v", want); got != wantText {
					t.Errorf("\ncache   %s\nresolve %s", got, wantText)
				}
			})
		}
	}
	if ran == 0 {
		t.Fatal("no memo case in items.json")
	}
}

// TestCacheMemoFromCommit_typeRule: the local write path caches a memo message with no type as a memo and one with another type as none.
func TestCacheMemoFromCommit_typeRule(t *testing.T) {
	setupTestDB(t)
	workdir := initTestRepo(t)
	const repo = "https://example.com/memo/local"
	want := ""
	for _, fields := range []string{``, `type="note"; `} {
		hash, err := git.CreateCommitOnBranch(workdir, git.BranchCommit{Branch: MemoBranch, Message: "subject\n\nGitMsg: ext=\"memo\"; " + fields + "v=\"0.1.0\"", Signing: git.Unsigned})
		if err != nil {
			t.Fatalf("CreateCommitOnBranch() error = %v", err)
		}
		if err := cacheMemoFromCommit(workdir, cache.RowKey{CommitKey: protocol.CommitKey{RepoURL: repo, Hash: hash}, Branch: MemoBranch}, TierProject, git.Unsigned); err != nil {
			t.Fatalf("cacheMemoFromCommit() error = %v", err)
		}
		if want == "" {
			want = hash
		}
	}
	if got := readEqualMemos(t, repo).Listed; !slices.Equal(got, []string{want}) {
		t.Errorf("memos = %v, want the memo with no type alone, %s", got, want)
	}
}
