// signing_test.go - Tests of the signature of each write of the user and of the signer key that a signed write stores
package test

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/result"
	"github.com/gitsocial-org/gitsocial/library/extensions/memo"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
	"github.com/gitsocial-org/gitsocial/library/extensions/social"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/proposals"
)

// failed returns the message of a failed result, or "" for a success.
func failed[T any](r result.Result[T]) string {
	if r.Success {
		return ""
	}
	return resultErrMsg(r.Error)
}

// userWrite is one write of the user and the branch of the workspace that it moves.
type userWrite struct {
	name   string
	branch string
	write  func(ws gitmsg.Workspace) string
}

// userWrites returns each write of the user through an extension in an order where each write finds the item that an earlier one made; pass makes the names and the release tag of one pass unique.
func userWrites(f *Fixture, socialBranch, pass string) []userWrite {
	var postID, issueID, milestoneID, sprintID, prID, feedbackID, releaseID, memoID string
	fork := func() gitmsg.Workspace { return gitmsg.ReadWorkspace(f.ForkDir) }
	text := func(s string) *string { v := s + " " + pass; return &v }
	now := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	return []userWrite{
		{"post", socialBranch, func(ws gitmsg.Workspace) string {
			r := social.CreatePost(ws, "Signed post "+pass, nil)
			postID = r.Data.ID
			return failed(r)
		}},
		{"comment", socialBranch, func(ws gitmsg.Workspace) string {
			return failed(social.CreateComment(ws, postID, "A comment "+pass, nil))
		}},
		{"repost", socialBranch, func(ws gitmsg.Workspace) string { return failed(social.CreateRepost(ws, postID, nil)) }},
		{"quote", socialBranch, func(ws gitmsg.Workspace) string {
			return failed(social.CreateQuote(ws, postID, "A quote "+pass, nil))
		}},
		{"post edit", socialBranch, func(ws gitmsg.Workspace) string {
			return failed(social.EditPost(ws, postID, "Edited post "+pass, nil))
		}},
		{"post retraction", socialBranch, func(ws gitmsg.Workspace) string { return failed(social.RetractPost(ws, postID)) }},
		{"issue", pm.PMBranch, func(ws gitmsg.Workspace) string {
			r := pm.CreateIssue(ws, "Signed issue "+pass, "", pm.CreateIssueOptions{})
			issueID = r.Data.ID
			return failed(r)
		}},
		{"issue edit", pm.PMBranch, func(ws gitmsg.Workspace) string {
			return failed(pm.UpdateIssue(ws, issueID, pm.UpdateIssueOptions{Subject: text("Edited issue")}))
		}},
		{"issue close", pm.PMBranch, func(ws gitmsg.Workspace) string { return failed(pm.CloseIssue(ws, issueID)) }},
		{"issue retraction", pm.PMBranch, func(ws gitmsg.Workspace) string { return failed(pm.RetractIssue(ws, issueID)) }},
		{"milestone", pm.PMBranch, func(ws gitmsg.Workspace) string {
			r := pm.CreateMilestone(ws, "Signed milestone "+pass, "", pm.CreateMilestoneOptions{})
			milestoneID = r.Data.ID
			return failed(r)
		}},
		{"milestone edit", pm.PMBranch, func(ws gitmsg.Workspace) string {
			return failed(pm.UpdateMilestone(ws, milestoneID, pm.UpdateMilestoneOptions{Subject: text("Edited milestone")}))
		}},
		{"milestone retraction", pm.PMBranch, func(ws gitmsg.Workspace) string { return failed(pm.RetractMilestone(ws, milestoneID)) }},
		{"sprint", pm.PMBranch, func(ws gitmsg.Workspace) string {
			r := pm.CreateSprint(ws, "Signed sprint "+pass, "", pm.CreateSprintOptions{Start: now, End: now.Add(14 * 24 * time.Hour)})
			sprintID = r.Data.ID
			return failed(r)
		}},
		{"sprint edit", pm.PMBranch, func(ws gitmsg.Workspace) string {
			return failed(pm.UpdateSprint(ws, sprintID, pm.UpdateSprintOptions{Subject: text("Edited sprint")}))
		}},
		{"sprint retraction", pm.PMBranch, func(ws gitmsg.Workspace) string { return failed(pm.RetractSprint(ws, sprintID)) }},
		{"pull request", review.ReviewBranch, func(ws gitmsg.Workspace) string {
			r := review.CreatePR(ws, "Signed pull request "+pass, "", review.CreatePROptions{Base: "main", Head: "main"})
			prID = r.Data.ID
			return failed(r)
		}},
		{"pull request edit", review.ReviewBranch, func(ws gitmsg.Workspace) string {
			return failed(review.UpdatePR(ws, prID, review.UpdatePROptions{Subject: text("Edited pull request")}))
		}},
		{"feedback", review.ReviewBranch, func(ws gitmsg.Workspace) string {
			r := review.CreateFeedback(ws, "Looks good "+pass, review.CreateFeedbackOptions{PullRequest: prID, ReviewState: review.ReviewStateApproved})
			feedbackID = r.Data.ID
			return failed(r)
		}},
		{"feedback edit", review.ReviewBranch, func(ws gitmsg.Workspace) string {
			return failed(review.UpdateFeedback(ws, feedbackID, review.UpdateFeedbackOptions{Content: text("Still good")}))
		}},
		{"feedback retraction", review.ReviewBranch, func(ws gitmsg.Workspace) string { return failed(review.RetractFeedback(ws, feedbackID)) }},
		{"pull request retraction", review.ReviewBranch, func(ws gitmsg.Workspace) string { return failed(review.RetractPR(ws, prID)) }},
		{"release", release.ReleaseBranch, func(ws gitmsg.Workspace) string {
			r := release.CreateRelease(ws, "Signed release "+pass, "", release.CreateReleaseOptions{Tag: "v9.0." + pass, Version: "9.0." + pass})
			releaseID = r.Data.ID
			return failed(r)
		}},
		{"release edit", release.ReleaseBranch, func(ws gitmsg.Workspace) string {
			return failed(release.EditRelease(ws, releaseID, release.EditReleaseOptions{Subject: text("Edited release")}))
		}},
		{"artifact URL record", release.ReleaseBranch, func(ws gitmsg.Workspace) string {
			url := "https://example.test/releases/" + pass
			return failed(release.EditRelease(ws, releaseID, release.EditReleaseOptions{ArtifactURL: &url}))
		}},
		{"release retraction", release.ReleaseBranch, func(ws gitmsg.Workspace) string { return failed(release.RetractRelease(ws, releaseID)) }},
		{"issue adoption", pm.PMBranch, func(ws gitmsg.Workspace) string {
			forked := pm.CreateIssue(fork(), "Fork issue "+pass, "", pm.CreateIssueOptions{})
			if msg := failed(forked); msg != "" {
				return "fork issue: " + msg
			}
			return failed(pm.AdoptIssue(ws, forked.Data.ID))
		}},
		{"pull request adoption", review.ReviewBranch, func(ws gitmsg.Workspace) string {
			forked := review.CreatePR(fork(), "Fork pull request "+pass, "", review.CreatePROptions{Base: string(ws.RepoURL) + "#branch:main", Head: "main"})
			if msg := failed(forked); msg != "" {
				return "fork pull request: " + msg
			}
			return failed(review.AdoptPR(ws, forked.Data.ID))
		}},
		{"proposal accept", pm.PMBranch, func(ws gitmsg.Workspace) string {
			if msg := failed(pm.UpdateIssue(fork(), f.IssueID, pm.UpdateIssueOptions{Body: text("Proposed body")})); msg != "" {
				return "fork proposal: " + msg
			}
			tip, err := git.ReadRef(f.ForkDir, "refs/heads/"+pm.PMBranch)
			if err != nil {
				return err.Error()
			}
			return failed(proposals.Accept(ws, protocol.CreateRef(protocol.RefTypeCommit, tip, f.ForkURL, pm.PMBranch)))
		}},
		{"project memo", memo.MemoBranch, func(ws gitmsg.Workspace) string {
			r := memo.CreateMemo(ws, "Signed memo "+pass, "", memo.CreateMemoOptions{Tier: memo.TierProject})
			memoID = r.Data.ID
			return failed(r)
		}},
		{"project memo edit", memo.MemoBranch, func(ws gitmsg.Workspace) string {
			return failed(memo.EditMemo(ws, memoID, memo.EditMemoOptions{Subject: text("Edited memo")}))
		}},
		{"project memo retraction", memo.MemoBranch, func(ws gitmsg.Workspace) string { return failed(memo.RetractMemo(ws, memoID)) }},
		{"memo promote", memo.MemoBranch, func(ws gitmsg.Workspace) string {
			session := memo.CreateMemo(ws, "Session memo "+pass, "", memo.CreateMemoOptions{Tier: memo.TierSession})
			if msg := failed(session); msg != "" {
				return "session memo: " + msg
			}
			return failed(memo.PromoteMemo(ws, session.Data.ID, memo.TierProject))
		}},
	}
}

// tipKind returns the tip of a branch and the kind of its signature.
func tipKind(t *testing.T, dir, branch string) (string, git.SignatureKind) {
	t.Helper()
	tip, err := git.ReadRef(dir, "refs/heads/"+branch)
	if err != nil {
		return "", git.NoSignature
	}
	raws, err := git.ReadRawCommits(dir, []string{tip})
	if err != nil || len(raws) != 1 {
		t.Fatalf("read the raw commit %s: %v", tip, err)
	}
	return tip, raws[0].Kind
}

// signerKeyOf returns the signer key that the cache holds for a commit, "" for none.
func signerKeyOf(t *testing.T, repoURL protocol.RepoID, hash string) string {
	t.Helper()
	key, err := cache.QueryLocked(func(db *sql.DB) (string, error) {
		var k sql.NullString
		err := db.QueryRow(`SELECT signer_key FROM core_commits WHERE repo_url = ? AND hash = ? AND signer_key IS NOT NULL LIMIT 1`, repoURL, hash).Scan(&k)
		if err == sql.ErrNoRows {
			return "", nil
		}
		return k.String, err
	})
	if err != nil {
		t.Fatalf("read the signer key of %s: %v", hash, err)
	}
	return key
}

// TestItems_signedByTheConfig: each write of the user through an extension, an adoption copy, the accept of a proposal, the record of an artifact URL and a project memo and its promote have a signature with commit.gpgsign true, and none with it false.
func TestItems_signedByTheConfig(t *testing.T) {
	f := SetupFixture(t)
	testutil.SSHSigner(t, f.Workdir, "")
	for _, pass := range []struct {
		sign bool
		name string
	}{{true, "1"}, {false, "2"}} {
		if !pass.sign {
			if _, err := git.ExecGit(f.Workdir, []string{"config", "commit.gpgsign", "false"}); err != nil {
				t.Fatalf("git config: %v", err)
			}
		}
		ws := gitmsg.ReadWorkspace(f.Workdir)
		if ws.Sign != pass.sign {
			t.Fatalf("ws.Sign = %v, want %v", ws.Sign, pass.sign)
		}
		branch, err := social.WriteBranch(ws)
		if err != nil {
			t.Fatalf("WriteBranch() error = %v", err)
		}
		for _, w := range userWrites(f, branch, pass.name) {
			before, _ := tipKind(t, f.Workdir, w.branch)
			if msg := w.write(gitmsg.ReadWorkspace(f.Workdir)); msg != "" {
				t.Fatalf("commit.gpgsign %v: %s: %s", pass.sign, w.name, msg)
			}
			tip, kind := tipKind(t, f.Workdir, w.branch)
			if tip == before {
				t.Fatalf("commit.gpgsign %v: %s moved no tip of %s", pass.sign, w.name, w.branch)
			}
			if want := map[bool]git.SignatureKind{true: git.SSHSignature, false: git.NoSignature}[pass.sign]; kind != want {
				t.Errorf("commit.gpgsign %v: %s wrote a commit of signature kind %d, want %d", pass.sign, w.name, kind, want)
			}
		}
	}
}

// TestItems_storeTheSignerKey: a signed write of each extension stores the key of its new commit in the cache, with no fetch and no backfill.
func TestItems_storeTheSignerKey(t *testing.T) {
	f := SetupFixture(t)
	fingerprint := testutil.SSHSigner(t, f.Workdir, "")
	ws := gitmsg.ReadWorkspace(f.Workdir)
	branch, err := social.WriteBranch(ws)
	if err != nil {
		t.Fatalf("WriteBranch() error = %v", err)
	}
	for _, w := range userWrites(f, branch, "1") {
		if msg := w.write(gitmsg.ReadWorkspace(f.Workdir)); msg != "" {
			t.Fatalf("%s: %s", w.name, msg)
		}
		tip, _ := tipKind(t, f.Workdir, w.branch)
		if got := signerKeyOf(t, ws.RepoURL, tip); got != fingerprint {
			t.Errorf("%s: the cache has the signer key %q, want %q", w.name, got, fingerprint)
		}
	}
}

// TestItems_originIsNoImport: an adoption copy and a promoted memo keep an origin and are writes of the user, so they have a signature.
func TestItems_originIsNoImport(t *testing.T) {
	f := SetupFixture(t)
	testutil.SSHSigner(t, f.Workdir, "")
	ws := gitmsg.ReadWorkspace(f.Workdir)
	origin := &protocol.Origin{AuthorName: "Ann", AuthorEmail: "ann@example.test", Platform: "github", URL: "https://github.com/acme/widgets/issues/1"}
	forked := pm.CreateIssue(gitmsg.ReadWorkspace(f.ForkDir), "Imported fork issue", "", pm.CreateIssueOptions{Origin: origin})
	if msg := failed(forked); msg != "" {
		t.Fatalf("fork issue: %s", msg)
	}
	adopted := pm.AdoptIssue(ws, forked.Data.ID)
	if msg := failed(adopted); msg != "" {
		t.Fatalf("AdoptIssue: %s", msg)
	}
	session := memo.CreateMemo(ws, "Memo with an origin", "", memo.CreateMemoOptions{Tier: memo.TierSession, Origin: origin})
	if msg := failed(session); msg != "" {
		t.Fatalf("session memo: %s", msg)
	}
	promoted := memo.PromoteMemo(ws, session.Data.ID, memo.TierProject)
	if msg := failed(promoted); msg != "" {
		t.Fatalf("PromoteMemo: %s", msg)
	}
	for _, c := range []struct {
		name, branch string
	}{{"adoption copy", pm.PMBranch}, {"promoted memo", memo.MemoBranch}} {
		tip, kind := tipKind(t, f.Workdir, c.branch)
		msg := protocol.ParseMessage(commitMessage(t, f.Workdir, tip))
		if msg == nil || !strings.HasPrefix(msg.Header.Fields["origin-url"], "https://github.com/") {
			t.Fatalf("the %s has no origin", c.name)
		}
		if kind != git.SSHSignature {
			t.Errorf("the %s has the signature kind %d, want an SSH signature", c.name, kind)
		}
	}
}

// commitMessage returns the message of a commit.
func commitMessage(t *testing.T, dir, hash string) string {
	t.Helper()
	commit, err := git.GetCommit(dir, hash)
	if err != nil || commit == nil {
		t.Fatalf("read the commit %s: %v", hash, err)
	}
	return commit.Message
}
