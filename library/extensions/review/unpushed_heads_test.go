// unpushed_heads_test.go - Tests of the mark of a head that is not pushed
package review

import (
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestIsHeadUnpushed_eachCase holds the mark of IsHeadUnpushed and of UnpushedHeads for the list, for a head that is pushed, not pushed, with no local branch, with no observation, of a fork, and of a merged and a closed pull request.
func TestIsHeadUnpushed_eachCase(t *testing.T) {
	setupTestDB(t)
	alice := cloneAs(t, initBareOrigin(t), "alice", "alice@test.com")
	gitDo := func(args ...string) string {
		t.Helper()
		out, err := git.ExecGit(alice, args)
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(out.Stdout)
	}
	tip := func(branch string) string { return gitDo("rev-parse", "refs/heads/"+branch)[:12] }
	commit := func() string {
		if _, err := git.CreateCommit(alice, git.CommitOptions{Message: "more work", AllowEmpty: true}); err != nil {
			t.Fatalf("commit: %v", err)
		}
		return gitDo("rev-parse", "HEAD")[:12]
	}
	pushBranch(t, alice, "pushed")
	pushedOld := tip("pushed")
	pushedNew := commit()
	gitDo("push", "origin", "pushed")
	gitDo("checkout", "main")
	pushBranch(t, alice, "unpushed")
	unpushedRemote := tip("unpushed")
	unpushedLocal := commit()
	gitDo("checkout", "main")
	pushBranch(t, alice, "gone")
	goneRemote := tip("gone")
	goneLocal := commit()
	gitDo("checkout", "main")
	gitDo("branch", "-D", "gone")
	gitDo("fetch", "origin")
	ws := gitmsg.ReadWorkspace(alice)
	const fork = protocol.RepoID("https://forge.example/fork/app")
	cases := []struct {
		name, state, head, headTip, observed string
		repo                                 protocol.RepoID
		want                                 bool
	}{
		{"a pushed head", "open", "pushed", pushedOld, pushedNew, ws.RepoURL, false},
		{"a head that is not pushed", "open", "unpushed", unpushedLocal, unpushedRemote, ws.RepoURL, true},
		{"a head with no local branch", "open", "gone", goneLocal, goneRemote, ws.RepoURL, false},
		{"a head with no observation", "open", "local", unpushedLocal, "", ws.RepoURL, false},
		{"a head of a fork", "open", "feature", "aaaaaaaaaaaa", "bbbbbbbbbbbb", fork, true},
		{"a merged pull request", "merged", "unpushed", unpushedLocal, unpushedRemote, ws.RepoURL, false},
		{"a closed pull request", "closed", "unpushed", unpushedLocal, unpushedRemote, ws.RepoURL, false},
	}
	var observations []branchObservation
	prs := make([]PullRequest, len(cases))
	for i, tc := range cases {
		hash := strings.Repeat(string(rune('a'+i)), 6) + "000000"
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: tc.repo, Branch: ReviewBranch, AuthorName: "A", AuthorEmail: "a@test.com", Message: tc.name, Timestamp: time.Date(2026, 1, 1, 0, 0, i, 0, time.UTC)}}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
		if err := InsertReviewItem(ReviewItem{RepoURL: tc.repo, Hash: hash, Branch: ReviewBranch, Type: "pull-request", State: tc.state, Base: "#branch:main", Head: "#branch:" + tc.head, HeadTip: tc.headTip}); err != nil {
			t.Fatalf("InsertReviewItem: %v", err)
		}
		if tc.observed != "" {
			observations = append(observations, branchObservation{RepoURL: tc.repo, Branch: tc.head, Tip: tc.observed, Exists: true, ObservedAt: ws.Now})
		}
		prs[i] = GetPR(ws, protocol.CreateRef(protocol.RefTypeCommit, hash, tc.repo, ReviewBranch)).Data
	}
	if err := upsertBranchObservations(observations); err != nil {
		t.Fatalf("upsertBranchObservations: %v", err)
	}
	list := UnpushedHeads(ws, prs)
	for i, tc := range cases {
		if got := IsHeadUnpushed(ws, prs[i]); got != tc.want {
			t.Errorf("%s: IsHeadUnpushed = %v, want %v", tc.name, got, tc.want)
		}
		if list[prs[i].ID] != tc.want {
			t.Errorf("%s: UnpushedHeads = %v, want %v", tc.name, list[prs[i].ID], tc.want)
		}
	}
}

// TestUnpushedHeads_tipOnTheTrackingRefOfAnotherBranch holds the known limit of the batch: a head tip that only the tracking ref of another listed branch has is pushed for the list and not pushed for IsHeadUnpushed.
func TestUnpushedHeads_tipOnTheTrackingRefOfAnotherBranch(t *testing.T) {
	setupTestDB(t)
	alice := cloneAs(t, initBareOrigin(t), "alice", "alice@test.com")
	gitDo := func(args ...string) string {
		t.Helper()
		out, err := git.ExecGit(alice, args)
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(out.Stdout)
	}
	commit := func() string {
		if _, err := git.CreateCommit(alice, git.CommitOptions{Message: "more work", AllowEmpty: true}); err != nil {
			t.Fatalf("commit: %v", err)
		}
		return gitDo("rev-parse", "HEAD")[:12]
	}
	pushBranch(t, alice, "first")
	firstRemote := gitDo("rev-parse", "refs/heads/first")[:12]
	firstLocal := commit()
	gitDo("checkout", "-b", "second")
	gitDo("push", "origin", "second")
	gitDo("fetch", "origin")
	secondLocal := commit()
	ws := gitmsg.ReadWorkspace(alice)
	heads := []struct{ branch, headTip, observed string }{{"first", firstLocal, firstRemote}, {"second", secondLocal, firstLocal}}
	prs := make([]PullRequest, len(heads))
	observations := make([]branchObservation, 0, len(heads))
	for i, h := range heads {
		hash := strings.Repeat(string(rune('a'+i)), 6) + "000000"
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: ws.RepoURL, Branch: ReviewBranch, AuthorName: "A", AuthorEmail: "a@test.com", Message: h.branch, Timestamp: time.Date(2026, 1, 1, 0, 0, i, 0, time.UTC)}}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
		if err := InsertReviewItem(ReviewItem{RepoURL: ws.RepoURL, Hash: hash, Branch: ReviewBranch, Type: "pull-request", State: "open", Base: "#branch:main", Head: "#branch:" + h.branch, HeadTip: h.headTip}); err != nil {
			t.Fatalf("InsertReviewItem: %v", err)
		}
		observations = append(observations, branchObservation{RepoURL: ws.RepoURL, Branch: h.branch, Tip: h.observed, Exists: true, ObservedAt: ws.Now})
		prs[i] = GetPR(ws, protocol.CreateRef(protocol.RefTypeCommit, hash, ws.RepoURL, ReviewBranch)).Data
	}
	if err := upsertBranchObservations(observations); err != nil {
		t.Fatalf("upsertBranchObservations: %v", err)
	}
	list := UnpushedHeads(ws, prs)
	if one := IsHeadUnpushed(ws, prs[0]); !one || list[prs[0].ID] {
		t.Errorf("the head of first: IsHeadUnpushed = %v, UnpushedHeads = %v, want true and false, as the known limit says", one, list[prs[0].ID])
	}
	if !list[prs[1].ID] {
		t.Errorf("the head of second: UnpushedHeads = false, want true")
	}
}
