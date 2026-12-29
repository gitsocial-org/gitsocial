// resolve_equal_test.go - The review readers give the pull requests, the feedback, the summaries, depends-on and closes of resolve for each review case of the corpus, in each order of arrival
package review

import (
	"cmp"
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

// equalPR is what a reader gives for one pull request: its state, its draft flag, its live feedback, its summary, depends-on and closes.
type equalPR struct {
	State, Draft string
	Feedback     []string
	Summary      ReviewSummary
	DependsOn    []string
	Closes       []string
}

// readEqualPRs reads the pull requests of a repository through GetPullRequests, GetFeedbackForPR and GetPRDetail with the repository as the trusted set, and checks that the open filter and the batch summary agree with them.
func readEqualPRs(t *testing.T, repo string) map[string]equalPR {
	t.Helper()
	trusted := []protocol.RepoID{protocol.RepoID(repo)}
	res := GetPullRequests(gitmsg.Workspace{}, protocol.RepoID(repo), "", nil, "", 0)
	if !res.Success {
		t.Fatalf("GetPullRequests() failed: %s", res.Error.Message)
	}
	out := map[string]equalPR{}
	keys := make([]PRKey, 0, len(res.Data))
	for _, pr := range res.Data {
		hash := protocol.RefHash(pr.ID)
		detail := GetPRDetail(trustedWorkspace(trusted), pr.ID)
		if !detail.Success {
			t.Fatalf("GetPRDetail(%s) failed: %s", pr.ID, detail.Error.Message)
		}
		got := equalPR{State: string(pr.State), Draft: fmt.Sprint(pr.IsDraft), Feedback: []string{}, Summary: detail.Data.ReviewSummary,
			DependsOn: resolve.RefTargets(strings.Join(pr.DependsOn, ","), protocol.RepoID(repo)), Closes: resolve.RefTargets(strings.Join(pr.Closes, ","), protocol.RepoID(repo))}
		feedback := GetFeedbackForPR(trustedWorkspace(trusted), protocol.CommitKey{RepoURL: pr.Repository, Hash: hash})
		if !feedback.Success {
			t.Fatalf("GetFeedbackForPR(%s) failed: %s", hash, feedback.Error.Message)
		}
		for _, f := range feedback.Data {
			got.Feedback = append(got.Feedback, protocol.RefHash(f.ID))
		}
		slices.Sort(got.Feedback)
		out[hash] = got
		keys = append(keys, PRKey{CommitKey: protocol.CommitKey{RepoURL: pr.Repository, Hash: hash}, Reviewers: pr.Reviewers})
	}
	for hash, s := range GetBatchReviewSummaries(trustedWorkspace(trusted), keys) {
		if s != out[hash].Summary {
			t.Errorf("the batch summary of %s is %+v, the detail summary %+v", hash, s, out[hash].Summary)
		}
	}
	open := GetPullRequests(gitmsg.Workspace{}, protocol.RepoID(repo), "", []string{string(PRStateOpen)}, "", 0)
	if !open.Success {
		t.Fatalf("GetPullRequests(open) failed: %s", open.Error.Message)
	}
	listed := map[string]bool{}
	for _, pr := range open.Data {
		listed[protocol.RefHash(pr.ID)] = true
	}
	for hash, pr := range out {
		if listed[hash] != (pr.State == string(PRStateOpen)) {
			t.Errorf("the open filter lists %s: %v, its state is %s", hash, listed[hash], pr.State)
		}
	}
	return out
}

// resolveEqualPRs returns what resolve gives for the pull requests of the entries of a case.
func resolveEqualPRs(entries []resolve.Entry, repo string) map[string]equalPR {
	items := resolve.Items(entries, protocol.RepoID(repo))
	targets := resolve.Feedback(entries, items, protocol.RepoID(repo))
	out := map[string]equalPR{}
	verdicts := map[int][]resolve.Verdict{}
	for i, it := range items {
		if pr := targets[i]; pr >= 0 && !it.Retracted && !items[pr].Retracted {
			first := entries[it.Versions[0]]
			verdicts[pr] = append(verdicts[pr], resolve.Verdict{Email: resolve.DisplayAuthor(first).Email, State: it.Fields["review-state"], Time: resolve.DisplayTime(first), Hash: first.Hash})
		}
	}
	for i, it := range items {
		if entries[it.Versions[0]].Ext != "review" || cmp.Or(it.Fields["type"], resolve.DefaultType("review")) != "pull-request" || it.Retracted {
			continue
		}
		pr := equalPR{State: resolve.ItemState(it.Fields["state"]), Draft: fmt.Sprint(resolve.IsDraft(it.Fields["state"], it.Fields["draft"])), Feedback: []string{},
			DependsOn: resolve.RefTargets(it.Fields["depends-on"], protocol.RepoID(repo)), Closes: resolve.RefTargets(it.Fields["closes"], protocol.RepoID(repo))}
		for _, v := range verdicts[i] {
			pr.Feedback = append(pr.Feedback, v.Hash)
		}
		slices.Sort(pr.Feedback)
		s := resolve.ReviewSummary(verdicts[i], resolve.Labels(it.Fields["reviewers"]))
		pr.Summary = ReviewSummary{Approved: s.Approved, ChangesRequested: s.ChangesRequested, Pending: s.Pending, IsBlocked: s.IsBlocked, IsApproved: s.IsApproved}
		out[entries[it.Versions[0]].Hash] = pr
	}
	return out
}

// TestCacheEqualsResolve_review: for each case of feedback.json, in each order of testutil.ArrivalOrders through the fetch path with the review processors, GetPullRequests gives the pull requests, states and draft flags of resolve.ItemState and resolve.IsDraft, its open filter the open ones, GetFeedbackForPR the feedback of resolve.Feedback, GetPRDetail and GetBatchReviewSummaries the summary of resolve.ReviewSummary, and depends-on and closes the targets of resolve.RefTargets; the list with a registered fork has the pull requests that resolve.BranchTarget gives for the workspace.
func TestCacheEqualsResolve_review(t *testing.T) {
	raw, err := os.ReadFile("../../core/resolve/testdata/corpus/feedback.json")
	if err != nil {
		t.Fatalf("read the corpus: %v", err)
	}
	var cases []equalCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatalf("parse the corpus: %v", err)
	}
	for _, c := range cases {
		repo := cmp.Or(c.In.Repo, reviewTestRepoURL)
		entries := make([]resolve.Entry, len(c.In.Commits))
		for i, commit := range c.In.Commits {
			entries[i] = resolve.Entry{Hash: commit.SHA[:12], Author: commit.Author, Email: commit.Email, Time: commit.Time, Fields: map[string]string{}}
			if msg := protocol.ParseMessage(commit.Message); msg != nil {
				entries[i].Ext, entries[i].Fields = msg.Header.Ext, msg.Header.Fields
			}
		}
		want := resolveEqualPRs(entries, repo)
		times, branches := make([]int64, len(entries)), make([]string, len(entries))
		for i, e := range entries {
			times[i], branches[i] = e.Time, ReviewBranch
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
					if _, err := fetch.ProcessCommits("", commits, protocol.RepoID(repo), ReviewBranch, Processors()); err != nil {
						t.Fatalf("ProcessCommits() error = %v", err)
					}
				}
				if _, err := cache.ReconcileVersions(); err != nil {
					t.Fatalf("ReconcileVersions() error = %v", err)
				}
				if got, wantText := fmt.Sprintf("%+v", readEqualPRs(t, repo)), fmt.Sprintf("%+v", want); got != wantText {
					t.Errorf("\ncache   %s\nresolve %s", got, wantText)
				}
			})
		}
	}
	cacheEqualsMembership(t)
}

// cacheEqualsMembership: in both orders of arrival, GetPullRequestsWithForks lists each pull request of the workspace and each pull request of a registered fork whose base resolve.BranchTarget reads as the workspace, for the base of each case of branch_target.json.
func cacheEqualsMembership(t *testing.T) {
	raw, err := os.ReadFile("../../core/resolve/testdata/corpus/branch_target.json")
	if err != nil {
		t.Fatalf("read the corpus: %v", err)
	}
	var cases []struct {
		In struct {
			Ref string `json:"ref"`
		} `json:"in"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatalf("parse the corpus: %v", err)
	}
	const workspace, fork = "https://example.com/team/app", "https://example.com/fork/app"
	type row struct {
		repo string
		gc   git.Commit
	}
	rows := []row{}
	want := map[string]bool{}
	add := func(repo, base string) {
		hash := fmt.Sprintf("%012x", len(rows)+1)
		header := protocol.Header{Ext: "review", V: "0.1.0", Fields: map[string]string{"type": "pull-request", "state": "open", "base": base, "head": "#branch:feature"}}
		message := testutil.Must(protocol.FormatMessage("Pull request "+hash, header, nil))
		parsed := protocol.ParseMessage(message).Header.Fields["base"]
		if target, _ := resolve.BranchTarget(parsed, protocol.RepoID(repo)); repo == workspace || target == workspace {
			want[hash] = true
		}
		rows = append(rows, row{repo, git.Commit{Hash: hash, Author: "Ada", Email: "ada@example.com", Message: message, Timestamp: time.Unix(int64(1000+len(rows)), 0)}})
	}
	add(workspace, "#branch:main")
	for _, c := range cases {
		add(fork, c.In.Ref)
		add(fork, strings.ReplaceAll(c.In.Ref, "/fork/", "/team/"))
	}
	for _, order := range []string{"given", "reverse"} {
		t.Run("membership/"+order, func(t *testing.T) {
			setupTestDB(t)
			indexes := make([]int, len(rows))
			for i := range indexes {
				indexes[i] = i
			}
			if order == "reverse" {
				slices.Reverse(indexes)
			}
			for _, i := range indexes {
				if _, err := fetch.ProcessCommits("", []git.Commit{rows[i].gc}, protocol.RepoID(rows[i].repo), ReviewBranch, Processors()); err != nil {
					t.Fatalf("ProcessCommits() error = %v", err)
				}
			}
			res := GetPullRequestsWithForks(gitmsg.Workspace{RepoURL: workspace, Forks: []protocol.RepoID{fork}}, ReviewBranch, nil, "", 0)
			if !res.Success {
				t.Fatalf("GetPullRequestsWithForks() failed: %s", res.Error.Message)
			}
			got := map[string]bool{}
			for _, pr := range res.Data {
				got[protocol.RefHash(pr.ID)] = true
			}
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("\ncache   %v\nresolve %v", got, want)
			}
			if len(want) < 4 {
				t.Errorf("the corpus gives %d pull requests for the workspace, want cases on both sides", len(want))
			}
		})
	}
}
