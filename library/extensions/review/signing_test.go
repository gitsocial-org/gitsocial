// signing_test.go - Tests of the signature of the commits of a merge and a sync, and of a locked key before a write of several steps
package review

import (
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
)

// allRefs returns each ref of a repository with its object, one per line.
func allRefs(t *testing.T, dir string) string {
	t.Helper()
	out, err := git.ExecGit(dir, []string{"for-each-ref", "--format=%(refname) %(objectname)"})
	if err != nil {
		t.Fatalf("for-each-ref: %v", err)
	}
	return out.Stdout
}

// wantSignError fails the test unless a write failed with the error of a signature, nil for a success.
func wantSignError(t *testing.T, what string, err *result.Error) {
	t.Helper()
	if err == nil || !strings.Contains(err.Message, git.ErrSign.Error()) {
		t.Fatalf("%s with a locked key gave the error %+v, want the error of the signature", what, err)
	}
}

// TestMergePR_lockedKeyMovesNothing: with a locked key, pr merge with the fast-forward strategy and of a fork pull request moves no ref and writes no item.
func TestMergePR_lockedKeyMovesNothing(t *testing.T) {
	setupTestDB(t)
	t.Run("fast-forward", func(t *testing.T) {
		dir, _ := pushedFeatureRepo(t)
		created := CreatePR(gitmsg.ReadWorkspace(dir), "Add feature", "", CreatePROptions{Base: "main", Head: "feature"})
		if !created.Success {
			t.Fatalf("CreatePR: %s", created.Error.Message)
		}
		testutil.SSHSigner(t, dir, "secret")
		before := allRefs(t, dir)
		res := MergePR(gitmsg.ReadWorkspace(dir), created.Data.ID, MergeStrategyFF)
		wantSignError(t, "MergePR", res.Error)
		if after := allRefs(t, dir); after != before {
			t.Errorf("the refs changed:\nbefore\n%s\nafter\n%s", before, after)
		}
	})
	t.Run("fork", func(t *testing.T) {
		alice, bob, upstreamURL, forkURL := forkPRFixture(t)
		if err := gitmsg.AddFork(alice, forkURL); err != nil {
			t.Fatalf("AddFork: %v", err)
		}
		created := CreatePR(gitmsg.ReadWorkspace(bob), "Fix the bug", "", CreatePROptions{Base: upstreamURL + "#branch:main", Head: "feature"})
		if !created.Success {
			t.Fatalf("CreatePR: %s", created.Error.Message)
		}
		testutil.SSHSigner(t, alice, "secret")
		before := allRefs(t, alice)
		res := MergePR(gitmsg.ReadWorkspace(alice), created.Data.ID, MergeStrategyFF)
		wantSignError(t, "MergePR", res.Error)
		if after := allRefs(t, alice); after != before {
			t.Errorf("the refs changed:\nbefore\n%s\nafter\n%s", before, after)
		}
	})
}

// TestSyncPRBranch_lockedKeyMovesNothing: with a locked key, pr sync with each strategy moves no ref and writes no item.
func TestSyncPRBranch_lockedKeyMovesNothing(t *testing.T) {
	setupTestDB(t)
	for _, strategy := range []string{"rebase", "merge"} {
		t.Run(strategy, func(t *testing.T) {
			dir, _, _ := initDivergedPRRepo(t)
			pr := CreatePR(gitmsg.ReadWorkspace(dir), "Add feature", "", CreatePROptions{Base: "main", Head: "feature"})
			if !pr.Success {
				t.Fatalf("CreatePR: %s", pr.Error.Message)
			}
			testutil.SSHSigner(t, dir, "secret")
			before := allRefs(t, dir)
			res := SyncPRBranch(gitmsg.ReadWorkspace(dir), pr.Data.ID, strategy)
			wantSignError(t, "SyncPRBranch", res.Error)
			if after := allRefs(t, dir); after != before {
				t.Errorf("the refs changed:\nbefore\n%s\nafter\n%s", before, after)
			}
		})
	}
}

// behindPRRepo gives a workspace with a pull request of feature on main whose head is behind its base, so a sync fast-forwards the head and writes no commit.
func behindPRRepo(t *testing.T) (dir, prID string) {
	t.Helper()
	dir = initTestRepo(t)
	git.ExecGit(dir, []string{"checkout", "feature"})
	commitFile(t, dir, "feature.txt", "one\n", "feature one")
	publish(t, dir, "feature")
	git.ExecGit(dir, []string{"checkout", "main"})
	if _, err := git.ExecGit(dir, []string{"merge", "--ff-only", "feature"}); err != nil {
		t.Fatalf("merge: %v", err)
	}
	commitFile(t, dir, "main.txt", "more\n", "main moves on")
	publish(t, dir, "main")
	pr := CreatePR(gitmsg.ReadWorkspace(dir), "Add feature", "", CreatePROptions{Base: "main", Head: "feature"})
	if !pr.Success {
		t.Fatalf("CreatePR: %s", pr.Error.Message)
	}
	return dir, pr.Data.ID
}

// TestSyncPRBranch_fastForwardWithALockedKeyMovesNothing: with a locked key, a pr sync of a head that is behind its base, which only fast-forwards, moves no ref and writes no item for each strategy.
func TestSyncPRBranch_fastForwardWithALockedKeyMovesNothing(t *testing.T) {
	setupTestDB(t)
	for _, strategy := range []string{"rebase", "merge"} {
		t.Run(strategy, func(t *testing.T) {
			dir, prID := behindPRRepo(t)
			testutil.SSHSigner(t, dir, "secret")
			before := allRefs(t, dir)
			res := SyncPRBranch(gitmsg.ReadWorkspace(dir), prID, strategy)
			wantSignError(t, "SyncPRBranch", res.Error)
			if after := allRefs(t, dir); after != before {
				t.Errorf("the refs changed:\nbefore\n%s\nafter\n%s", before, after)
			}
		})
	}
}

// TestStackSync_fastForwardWithALockedKeyMovesNothing: with a locked key, pr rebase-stack of a dependent whose head is behind the head of the lower pull request moves no ref and writes no item.
func TestStackSync_fastForwardWithALockedKeyMovesNothing(t *testing.T) {
	setupTestDB(t)
	dir := initTestRepo(t)
	git.ExecGit(dir, []string{"checkout", "feature"})
	commitFile(t, dir, "feature.txt", "one\n", "feature one")
	publish(t, dir, "feature")
	git.ExecGit(dir, []string{"checkout", "-b", "feature2"})
	publish(t, dir, "feature2")
	git.ExecGit(dir, []string{"checkout", "feature"})
	commitFile(t, dir, "feature-more.txt", "more\n", "feature moves on")
	publish(t, dir, "feature")
	git.ExecGit(dir, []string{"checkout", "main"})
	prA := CreatePR(gitmsg.ReadWorkspace(dir), "Feature A", "", CreatePROptions{Base: "main", Head: "feature"})
	if !prA.Success {
		t.Fatalf("CreatePR(A): %s", prA.Error.Message)
	}
	if prB := CreatePR(gitmsg.ReadWorkspace(dir), "Feature B", "", CreatePROptions{Base: "feature", Head: "feature2", DependsOn: []string{prA.Data.ID}}); !prB.Success {
		t.Fatalf("CreatePR(B): %s", prB.Error.Message)
	}
	testutil.SSHSigner(t, dir, "secret")
	before := allRefs(t, dir)
	res := RebaseStack(gitmsg.ReadWorkspace(dir), prA.Data.ID)
	wantSignError(t, "RebaseStack", res.Error)
	if after := allRefs(t, dir); after != before {
		t.Errorf("the refs changed:\nbefore\n%s\nafter\n%s", before, after)
	}
}

// stackRepo gives a workspace with pull request A of feature on main and pull request B of feature2 on feature, where feature has a commit that feature2 does not have.
func stackRepo(t *testing.T) (dir, lower string) {
	t.Helper()
	dir = initTestRepo(t)
	git.ExecGit(dir, []string{"checkout", "feature"})
	commitFile(t, dir, "feature.txt", "one\n", "feature one")
	publish(t, dir, "feature")
	git.ExecGit(dir, []string{"checkout", "-b", "feature2"})
	commitFile(t, dir, "feature2.txt", "two\n", "feature two")
	publish(t, dir, "feature2")
	git.ExecGit(dir, []string{"checkout", "feature"})
	commitFile(t, dir, "feature-more.txt", "more\n", "feature moves on")
	publish(t, dir, "feature")
	git.ExecGit(dir, []string{"checkout", "main"})
	prA := CreatePR(gitmsg.ReadWorkspace(dir), "Feature A", "", CreatePROptions{Base: "main", Head: "feature"})
	if !prA.Success {
		t.Fatalf("CreatePR(A): %s", prA.Error.Message)
	}
	prB := CreatePR(gitmsg.ReadWorkspace(dir), "Feature B", "", CreatePROptions{Base: "feature", Head: "feature2", DependsOn: []string{prA.Data.ID}})
	if !prB.Success {
		t.Fatalf("CreatePR(B): %s", prB.Error.Message)
	}
	return dir, prA.Data.ID
}

// TestStackSync_lockedKeyMovesNothing: with a locked key, pr rebase-stack moves no ref and writes no item.
func TestStackSync_lockedKeyMovesNothing(t *testing.T) {
	setupTestDB(t)
	dir, lower := stackRepo(t)
	testutil.SSHSigner(t, dir, "secret")
	before := allRefs(t, dir)
	res := RebaseStack(gitmsg.ReadWorkspace(dir), lower)
	wantSignError(t, "RebaseStack", res.Error)
	if after := allRefs(t, dir); after != before {
		t.Errorf("the refs changed:\nbefore\n%s\nafter\n%s", before, after)
	}
}

// newCommitKinds returns the signature kind of each commit of a range.
func newCommitKinds(t *testing.T, dir, from, to string) []git.SignatureKind {
	t.Helper()
	out, err := git.ExecGit(dir, []string{"rev-list", from + ".." + to})
	if err != nil {
		t.Fatalf("rev-list: %v", err)
	}
	hashes := strings.Fields(out.Stdout)
	if len(hashes) == 0 {
		t.Fatalf("no new commit in %s..%s", from, to)
	}
	raws, err := git.ReadRawCommits(dir, hashes)
	if err != nil {
		t.Fatalf("read the raw commits: %v", err)
	}
	kinds := make([]git.SignatureKind, len(raws))
	for i, raw := range raws {
		kinds[i] = raw.Kind
	}
	return kinds
}

// TestMergePR_signsItsCommits: with commit.gpgsign on, the commit of a squash, each commit of a rebase and the merge commit on the base, the merge record, the retarget of a dependent, and the commits of pr sync and pr rebase-stack have a signature.
func TestMergePR_signsItsCommits(t *testing.T) {
	setupTestDB(t)
	for _, strategy := range []MergeStrategy{MergeStrategySquash, MergeStrategyRebase, MergeStrategyMerge} {
		t.Run(string(strategy), func(t *testing.T) {
			dir, mainTip, _ := initDivergedPRRepo(t)
			pr := CreatePR(gitmsg.ReadWorkspace(dir), "Add feature", "", CreatePROptions{Base: "main", Head: "feature"})
			if !pr.Success {
				t.Fatalf("CreatePR: %s", pr.Error.Message)
			}
			dependent := CreatePR(gitmsg.ReadWorkspace(dir), "On top", "", CreatePROptions{Base: "feature", Head: "feature", DependsOn: []string{pr.Data.ID}})
			if !dependent.Success {
				t.Fatalf("CreatePR(dependent): %s", dependent.Error.Message)
			}
			testutil.SSHSigner(t, dir, "")
			reviewTip, _ := git.ReadRef(dir, ReviewBranch)
			res := MergePR(gitmsg.ReadWorkspace(dir), pr.Data.ID, strategy)
			if !res.Success {
				t.Fatalf("MergePR: %s", res.Error.Message)
			}
			base := newCommitKinds(t, dir, mainTip, "main")
			if strategy == MergeStrategyMerge {
				base = base[:1]
			}
			for name, kinds := range map[string][]git.SignatureKind{
				"base":   base,
				"review": newCommitKinds(t, dir, reviewTip, ReviewBranch),
			} {
				if name == "review" && len(kinds) != 2 {
					t.Errorf("the review branch has %d new commits, want the merge record and the retarget", len(kinds))
				}
				for i, kind := range kinds {
					if kind != git.SSHSignature {
						t.Errorf("new commit %d of %s has the signature kind %d, want an SSH signature", i, name, kind)
					}
				}
			}
		})
	}
	for _, strategy := range []string{"rebase", "merge"} {
		t.Run("sync_"+strategy, func(t *testing.T) {
			dir, _, _ := initDivergedPRRepo(t)
			pr := CreatePR(gitmsg.ReadWorkspace(dir), "Add feature", "", CreatePROptions{Base: "main", Head: "feature"})
			if !pr.Success {
				t.Fatalf("CreatePR: %s", pr.Error.Message)
			}
			testutil.SSHSigner(t, dir, "")
			if res := SyncPRBranch(gitmsg.ReadWorkspace(dir), pr.Data.ID, strategy); !res.Success {
				t.Fatalf("SyncPRBranch: %s", res.Error.Message)
			}
			kinds := newCommitKinds(t, dir, "main", "feature")
			if strategy == "merge" {
				kinds = kinds[:1]
			}
			for i, kind := range kinds {
				if kind != git.SSHSignature {
					t.Errorf("new commit %d of feature has the signature kind %d, want an SSH signature", i, kind)
				}
			}
		})
	}
	t.Run("rebase-stack", func(t *testing.T) {
		dir, lower := stackRepo(t)
		testutil.SSHSigner(t, dir, "")
		if res := RebaseStack(gitmsg.ReadWorkspace(dir), lower); !res.Success {
			t.Fatalf("RebaseStack: %s", res.Error.Message)
		}
		for i, kind := range newCommitKinds(t, dir, "feature", "feature2") {
			if kind != git.SSHSignature {
				t.Errorf("rebased commit %d of feature2 has the signature kind %d, want an SSH signature", i, kind)
			}
		}
	})
}
