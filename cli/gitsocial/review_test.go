// review_test.go - Tests for CLI review helpers
package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
)

func TestFormatTipStaleMarker(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		side      string
		storedTip string
		obs       *review.PRObservation
		want      string
	}{
		{
			name: "no observation → no marker",
			side: "head", storedTip: "abc123def456", obs: nil,
			want: "",
		},
		{
			name: "observation matches stored → no marker",
			side: "head", storedTip: "abc123def456",
			obs:  &review.PRObservation{HeadTip: "abc123def456", HeadExists: true, BaseExists: true},
			want: "",
		},
		{
			name: "observation diverges from stored → updated marker",
			side: "head", storedTip: "abc123def456",
			obs:  &review.PRObservation{HeadTip: "def456789012", HeadExists: true, BaseExists: true},
			want: "⚠ updated to #def456789012",
		},
		{
			name: "head deleted → deletion marker",
			side: "head", storedTip: "abc123def456",
			obs:  &review.PRObservation{HeadTip: "", HeadExists: false, BaseExists: true},
			want: "⚠ deleted on origin",
		},
		{
			name: "base side independent of head state",
			side: "base", storedTip: "111222333444",
			obs:  &review.PRObservation{BaseTip: "555666777888", BaseExists: true, HeadExists: true},
			want: "⚠ updated to #555666777888",
		},
		{
			name: "unknown side → no marker",
			side: "feet", storedTip: "abc",
			obs:  &review.PRObservation{HeadExists: true, BaseExists: true},
			want: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := formatTipStaleMarker(tt.side, tt.storedTip, tt.obs)
			if tt.want == "" {
				if got != "" {
					t.Errorf("got %q, want empty", got)
				}
				return
			}
			if !strings.Contains(got, tt.want) {
				t.Errorf("got %q, want contains %q", got, tt.want)
			}
		})
	}
}

// TestMergePR_requireReviewFromConfigSet checks that config set turns the merge gate on.
func TestMergePR_requireReviewFromConfigSet(t *testing.T) {
	dir := destructiveRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "review", "init")
	mustRunCLI(t, dir, cacheDir, "review", "config", "set", "require-review", "true")
	prID := createdID(t, dir, cacheDir, "review", "pr", "create", "Needs a review", "--base", "main", "--head", "feature-merge")
	stdout, stderr, code := runInProcess(t, dir, cacheDir, "review", "pr", "merge", prID)
	if code != ExitError {
		t.Fatalf("pr merge with no review: exit %d, want %d\n%s%s", code, ExitError, stdout, stderr)
	}
	if !strings.Contains(stderr, "require-review is on") {
		t.Errorf("pr merge stderr = %q, want the require-review refusal", stderr)
	}
}

// TestPRMerge_staleApprovalText checks the text of the refusal of an approval of an older head-tip, on stderr, and only in the JSON error on stdout with --json.
func TestPRMerge_staleApprovalText(t *testing.T) {
	dir := destructiveRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "review", "init")
	mustRunCLI(t, dir, cacheDir, "review", "config", "set", "require-review", "true")
	t.Setenv("GIT_AUTHOR_DATE", "2025-10-21T12:00:00Z")
	prID := createdID(t, dir, cacheDir, "review", "pr", "create", "Needs a review", "--base", "main", "--head", "feature-merge")
	t.Setenv("GIT_AUTHOR_DATE", "2025-10-21T12:00:01Z")
	mustRunCLI(t, dir, cacheDir, "review", "feedback", "approve", prID, "-m", "LGTM")
	t.Setenv("GIT_AUTHOR_DATE", "2025-10-21T12:00:02Z")
	runGit(t, dir, "checkout", "feature-merge")
	if err := os.WriteFile(filepath.Join(dir, "more.txt"), []byte("more work\n"), 0o600); err != nil {
		t.Fatalf("write more.txt: %v", err)
	}
	runGit(t, dir, "add", "more.txt")
	runGit(t, dir, "commit", "-m", "more work")
	runGit(t, dir, "checkout", "main")
	runGit(t, dir, "update-ref", "refs/remotes/origin/feature-merge", gitOutput(t, dir, "rev-parse", "feature-merge"))
	mustRunCLI(t, dir, cacheDir, "review", "pr", "update", prID)
	const want = "the approval of cli-test@test.com is of an older version of the code: each must approve again"
	stdout, stderr, code := runInProcess(t, dir, cacheDir, "review", "pr", "merge", prID)
	if code != ExitError || !strings.Contains(stderr, "error: cannot merge: "+want) || strings.Contains(stdout, want) {
		t.Errorf("pr merge with a stale approval: exit %d\nstdout %q\nstderr %q\nwant the refusal on stderr", code, stdout, stderr)
	}
	stdout, stderr, code = runInProcess(t, dir, cacheDir, "--json", "review", "pr", "merge", prID)
	if code != ExitError || !strings.Contains(stdout, `"error"`) || !strings.Contains(stdout, want) || strings.Contains(stderr, want) {
		t.Errorf("pr merge --json with a stale approval: exit %d\nstdout %q\nstderr %q\nwant the refusal in the JSON error alone", code, stdout, stderr)
	}
}

// TestReviewInit_keepsConfig checks that a second init keeps the keys of the config.
func TestReviewInit_keepsConfig(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "review", "init")
	mustRunCLI(t, dir, cacheDir, "review", "config", "set", "require-review", "true")
	mustRunCLI(t, dir, cacheDir, "review", "init")
	if got := strings.TrimSpace(mustRunCLI(t, dir, cacheDir, "review", "config", "get", "require-review")); got != "true" {
		t.Errorf("review config get require-review = %q, want true", got)
	}
}

// TestPRShow_detailReader checks that pr show and show print the state, the review summary and the closer from review.GetPRDetail, and that a closed pull request that kept draft shows closed in pr show and pr list.
func TestPRShow_detailReader(t *testing.T) {
	dir := destructiveRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "review", "init")
	prID := createdID(t, dir, cacheDir, "review", "pr", "create", "Draft work", "--base", "main", "--head", "feature-merge", "--draft", "--reviewers", "carol@example.com")
	mustRunCLI(t, dir, cacheDir, "review", "feedback", "approve", prID, "-m", "LGTM")
	mustRunCLI(t, dir, cacheDir, "review", "pr", "close", prID)
	for _, args := range [][]string{{"review", "pr", "show", prID}, {"show", prID}} {
		out := mustRunCLI(t, dir, cacheDir, args...)
		for _, want := range []string{"State: closed\n", "Closed by: ", "Review: 1 approved, 0 changes requested, 1 pending"} {
			if !strings.Contains(out, want) {
				t.Errorf("%v output does not contain %q:\n%s", args, want, out)
			}
		}
	}
	if out := mustRunCLI(t, dir, cacheDir, "review", "pr", "list", "--state", "closed"); !strings.Contains(out, "[closed]") || strings.Contains(out, "[draft]") {
		t.Errorf("pr list = %q, want the closed draft as closed", out)
	}
}

// TestPRWriters_refuseFeedbackID checks that pr close and pr draft refuse the ID of a feedback and keep its approval, and that pr edit of a closed pull request prints its closer.
func TestPRWriters_refuseFeedbackID(t *testing.T) {
	dir := destructiveRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "review", "init")
	prID := createdID(t, dir, cacheDir, "review", "pr", "create", "Reviewed work", "--base", "main", "--head", "feature-merge")
	fbID := createdID(t, dir, cacheDir, "review", "feedback", "approve", prID, "-m", "LGTM")
	for _, verb := range []string{"close", "draft"} {
		stdout, stderr, code := runInProcess(t, dir, cacheDir, "review", "pr", verb, fbID)
		if code != ExitError || !strings.Contains(stderr, "not a pull request") {
			t.Errorf("pr %s <feedback>: exit %d, want %d and not a pull request\n%s%s", verb, code, ExitError, stdout, stderr)
		}
	}
	if out := mustRunCLI(t, dir, cacheDir, "review", "pr", "show", prID); !strings.Contains(out, "Review: 1 approved") {
		t.Errorf("pr show after the refused writes does not keep the approval:\n%s", out)
	}
	mustRunCLI(t, dir, cacheDir, "review", "pr", "close", prID)
	if out := mustRunCLI(t, dir, cacheDir, "review", "pr", "edit", prID, "--title", "Closed work"); !strings.Contains(out, "Closed by: ") {
		t.Errorf("pr edit of a closed pull request does not print its closer:\n%s", out)
	}
}

// TestPRCreate_needsBaseAndHead holds pr create with no --base or no --head to exit 2, an error that names the field, and no commit.
func TestPRCreate_needsBaseAndHead(t *testing.T) {
	dir := destructiveRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "review", "init")
	for _, c := range []struct {
		args  []string
		field string
	}{{[]string{"--head", "feature-merge"}, "base"}, {[]string{"--base", "main"}, "head"}, {nil, "base"}} {
		stdout, stderr, code := runInProcess(t, dir, cacheDir, append([]string{"review", "pr", "create", "No branch"}, c.args...)...)
		if code != ExitInvalidArgs || !strings.Contains(stderr, "field "+c.field+" is empty") {
			t.Errorf("pr create %v: exit %d, want %d and the field %s\n%s%s", c.args, code, ExitInvalidArgs, c.field, stdout, stderr)
		}
	}
	if out := gitOutput(t, dir, "log", "--all", "--format=%s"); strings.Contains(out, "No branch") {
		t.Errorf("a refused create wrote a commit:\n%s", out)
	}
}

// TestPRShow_forkLine prints the Fork line for a relative head of a pull request of another repository, and none for a relative head of the workspace.
func TestPRShow_forkLine(t *testing.T) {
	dir := initCLITestRepo(t)
	const fork = "https://example.com/fork/cli-repo"
	cases := []struct {
		repo, want string
	}{
		{fork, "Fork: " + fork + "\n"},
		{"https://github.com/test/cli-repo", ""},
	}
	for _, c := range cases {
		var out bytes.Buffer
		printPRDetails(&out, gitmsg.ReadWorkspace(dir), review.PullRequest{ItemHead: resolve.ItemHead{ID: c.repo + "#commit:abcdef012345@gitmsg/review", Repository: protocol.RepoID(c.repo)}, State: review.PRStateClosed,
			Base: "https://github.com/test/cli-repo#branch:main", Head: "#branch:feature"}, false)
		if got := out.String(); c.want != "" && !strings.Contains(got, c.want) || c.want == "" && strings.Contains(got, "Fork:") {
			t.Errorf("pr show of a pull request of %s:\n%s\nwant the line %q", c.repo, got, c.want)
		}
	}
}

// createdPR runs pr create with --json in dir and returns the pull request it reports.
func createdPR(t *testing.T, dir, cacheDir string, args ...string) review.PullRequest {
	t.Helper()
	var pr review.PullRequest
	decodeCLIJSON(t, mustRunCLI(t, dir, cacheDir, append([]string{"--json", "review", "pr", "create"}, args...)...), &pr)
	return pr
}

// upstreamTracking adds a git remote and points its tracking main at a new commit that the local main does not have, and returns that commit.
func upstreamTracking(t *testing.T, dir, name, url string) string {
	t.Helper()
	runGit(t, dir, "remote", "add", name, url)
	tip := gitOutput(t, dir, "commit-tree", "-p", "main", "-m", "upstream work", "main^{tree}")
	runGit(t, dir, "update-ref", "refs/remotes/"+name+"/main", tip)
	return tip
}

// TestPRCreate_remoteForm writes --base <remote>:<branch> as the identity of the remote with no user information and the tip of that repository, also in pr edit, and keeps every other value as it is.
func TestPRCreate_remoteForm(t *testing.T) {
	dir := destructiveRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "review", "init")
	tip := upstreamTracking(t, dir, "upstream", "https://user:secret-token@forge.invalid/team/cli-repo.git")
	pr := createdPR(t, dir, cacheDir, "For upstream", "--base", "upstream:main", "--head", "feature-merge")
	if want := "https://forge.invalid/team/cli-repo#branch:main"; pr.Base != want {
		t.Errorf("base = %q, want %q", pr.Base, want)
	}
	if pr.BaseTip != tip[:12] {
		t.Errorf("base-tip = %q, want the tip of the upstream %s", pr.BaseTip, tip[:12])
	}
	if msg := gitOutput(t, dir, "log", "-1", "--format=%B", "gitmsg/review"); strings.Contains(msg, "secret-token") || strings.Contains(msg, "user:") {
		t.Errorf("the commit carries the user information of the remote:\n%s", msg)
	}
	if pr := createdPR(t, dir, cacheDir, "For origin", "--base", "origin:main", "--head", "feature-merge"); pr.Base != "#branch:main" {
		t.Errorf("base of origin:main = %q, want #branch:main", pr.Base)
	}
	if pr := createdPR(t, dir, cacheDir, "Head of origin", "--base", "main", "--head", "origin:feature-close"); pr.Head != "#branch:feature-close" {
		t.Errorf("head of origin:feature-close = %q, want #branch:feature-close", pr.Head)
	}
	stdout, stderr, code := runInProcess(t, dir, cacheDir, "review", "pr", "create", "No remote", "--base", "nosuch:main", "--head", "feature-merge")
	if code != ExitInvalidArgs || !strings.Contains(stderr, `"nosuch"`) || !strings.Contains(stderr, "#branch:main") {
		t.Errorf("--base nosuch:main: exit %d, want %d and an error that names the full reference\n%s%s", code, ExitInvalidArgs, stdout, stderr)
	}
	prID := createdID(t, dir, cacheDir, "review", "pr", "create", "To edit", "--base", "main", "--head", "feature-merge")
	var edited review.PullRequest
	decodeCLIJSON(t, mustRunCLI(t, dir, cacheDir, "--json", "review", "pr", "edit", prID, "--base", "upstream:main"), &edited)
	if want := "https://forge.invalid/team/cli-repo#branch:main"; edited.Base != want || edited.BaseTip != tip[:12] {
		t.Errorf("pr edit --base upstream:main: base = %q at %q, want %q at the tip of the upstream %s", edited.Base, edited.BaseTip, want, tip[:12])
	}
	if out := mustRunCLI(t, dir, cacheDir, "review", "pr", "show", prID); strings.Contains(out, "updated to") {
		t.Errorf("pr show after the edit of base has an updated marker:\n%s", out)
	}
}

// TestPRCreate_fullFormsUnchanged keeps each base that works without the short form as it is.
func TestPRCreate_fullFormsUnchanged(t *testing.T) {
	dir := destructiveRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "review", "init")
	runGit(t, dir, "remote", "add", "git@forge.invalid", "https://forge.invalid/team/other.git")
	for _, c := range []struct{ base, want string }{
		{"main", "#branch:main"},
		{"#branch:main", "#branch:main"},
		{"https://forge.invalid/team/cli-repo#branch:main", "https://forge.invalid/team/cli-repo#branch:main"},
		{"git@forge.invalid:team/cli-repo#branch:main", "git@forge.invalid:team/cli-repo#branch:main"},
	} {
		if pr := createdPR(t, dir, cacheDir, "Base "+c.base, "--base", c.base, "--head", "feature/x", "--allow-unpublished-head"); pr.Base != c.want || pr.Head != "#branch:feature/x" {
			t.Errorf("--base %q: base = %q, head = %q, want %q and #branch:feature/x", c.base, pr.Base, pr.Head, c.want)
		}
	}
}

// TestPRCreate_targetLines prints the For line on each create and on pr show of a pull request for another repository, and the upstream hint for a relative base when the clone has an upstream remote, also with --json on stderr.
func TestPRCreate_targetLines(t *testing.T) {
	dir := destructiveRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "review", "init")
	const hint = "--base upstream:main"
	stdout, stderr, _ := runInProcess(t, dir, cacheDir, "review", "pr", "create", "Own work", "--base", "main", "--head", "feature-merge")
	if !strings.Contains(stdout, "For: https://github.com/test/cli-repo\n") || strings.Contains(stderr, hint) {
		t.Errorf("pr create with no upstream remote:\n%s%s\nwant the For line of this repository and no hint", stdout, stderr)
	}
	upstreamTracking(t, dir, "upstream", "https://forge.invalid/team/cli-repo.git")
	stdout, stderr, _ = runInProcess(t, dir, cacheDir, "review", "pr", "create", "Own work again", "--base", "main", "--head", "feature-merge")
	if !strings.Contains(stdout, "For: https://github.com/test/cli-repo\n") || !strings.Contains(stderr, "gitsocial: ") || !strings.Contains(stderr, hint) {
		t.Errorf("pr create of a relative base with an upstream remote:\n%s%s\nwant the For line and the hint", stdout, stderr)
	}
	stdout, stderr, _ = runInProcess(t, dir, cacheDir, "--json", "review", "pr", "create", "Own work in JSON", "--base", "main", "--head", "feature-merge")
	if !strings.Contains(stderr, hint) || strings.Contains(stdout, "For:") || jsonDocuments(t, stdout) != 1 {
		t.Errorf("pr create --json:\n%s%s\nwant one document and the hint on stderr", stdout, stderr)
	}
	ownID := protocol.RefHash(createdPR(t, dir, cacheDir, "Own work last", "--base", "main", "--head", "feature-merge").ID)
	stdout, stderr, _ = runInProcess(t, dir, cacheDir, "review", "pr", "create", "For upstream", "--base", "upstream:main", "--head", "feature-merge")
	if !strings.Contains(stdout, "For: https://forge.invalid/team/cli-repo\n") || strings.Contains(stderr, hint) {
		t.Errorf("pr create for the upstream:\n%s%s\nwant the For line of the upstream and no hint", stdout, stderr)
	}
	upstreamID := protocol.RefHash(createdPR(t, dir, cacheDir, "For upstream in JSON", "--base", "upstream:main", "--head", "feature-merge").ID)
	if out := mustRunCLI(t, dir, cacheDir, "review", "pr", "show", upstreamID); !strings.Contains(out, "For: https://forge.invalid/team/cli-repo\n") {
		t.Errorf("pr show of a pull request for the upstream has no For line:\n%s", out)
	}
	if out := mustRunCLI(t, dir, cacheDir, "review", "pr", "show", ownID); strings.Contains(out, "For:") {
		t.Errorf("pr show of a pull request for this repository has a For line:\n%s", out)
	}
}

// TestPRList_notForThisRepository prints one line with the count of the open pull requests of registered forks that are for another repository, also with --json, not for a count of zero, with a count that does not depend on --limit, and with no pull request of the repository of the git remote upstream.
func TestPRList_notForThisRepository(t *testing.T) {
	dir := destructiveRepo(t)
	fork := destructiveRepo(t)
	runGit(t, fork, "remote", "set-url", "origin", "https://github.com/test/cli-fork.git")
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "review", "init")
	mustRunCLI(t, fork, cacheDir, "review", "init")
	mustRunCLI(t, dir, cacheDir, "review", "fork", "add", "https://github.com/test/cli-fork")
	const line = "not for this repository"
	if _, stderr, _ := runInProcess(t, dir, cacheDir, "review", "pr", "list"); strings.Contains(stderr, line) {
		t.Errorf("pr list with no fork pull request prints the line:\n%s", stderr)
	}
	upstreamTracking(t, fork, "up", "https://github.com/test/cli-repo.git")
	t.Setenv("GIT_AUTHOR_DATE", "2025-10-21T12:00:00Z")
	mustRunCLI(t, fork, cacheDir, "review", "pr", "create", "For the upstream", "--base", "up:main", "--head", "feature-merge")
	t.Setenv("GIT_AUTHOR_DATE", "2025-10-21T12:00:01Z")
	mustRunCLI(t, fork, cacheDir, "review", "pr", "create", "Fork work", "--base", "main", "--head", "feature-merge")
	t.Setenv("GIT_AUTHOR_DATE", "2025-10-21T12:00:02Z")
	mustRunCLI(t, fork, cacheDir, "review", "pr", "create", "More fork work", "--base", "main", "--head", "feature-close")
	const count = "gitsocial: 2 open pull requests of registered forks are " + line
	for _, args := range [][]string{{"review", "pr", "list"}, {"review", "pr", "list", "--limit", "1"}} {
		stdout, stderr, _ := runInProcess(t, dir, cacheDir, args...)
		if !strings.Contains(stdout, "For the upstream") || strings.Contains(stdout, "Fork work") {
			t.Errorf("%v lists:\n%s\nwant the fork pull request for this repository alone", args, stdout)
		}
		if !strings.Contains(stderr, count) || !strings.Contains(stderr, "gitsocial review pr list --repo <fork-url>") {
			t.Errorf("%v:\n%s%s\nwant the line with the count 2", args, stdout, stderr)
		}
	}
	stdout, stderr, _ := runInProcess(t, dir, cacheDir, "--json", "review", "pr", "list")
	if !strings.Contains(stderr, count) || strings.Contains(stdout, line) || jsonDocuments(t, stdout) != 1 {
		t.Errorf("pr list --json:\n%s%s\nwant one document and the line on stderr", stdout, stderr)
	}
	runGit(t, dir, "remote", "add", "upstream", "https://github.com/test/cli-fork.git")
	if _, stderr, _ := runInProcess(t, dir, cacheDir, "review", "pr", "list"); strings.Contains(stderr, line) {
		t.Errorf("pr list counts the pull requests of the repository of the upstream remote:\n%s", stderr)
	}
}

// TestReviewStatus_countsOfTheWorkspace checks that review status counts the pull requests of the workspace and its registered forks.
func TestReviewStatus_countsOfTheWorkspace(t *testing.T) {
	dir, cacheDir := destructiveRepo(t), t.TempDir()
	if err := gitmsg.AddFork(dir, "https://example.com/fork/cli-repo"); err != nil {
		t.Fatalf("AddFork: %v", err)
	}
	createdPR(t, dir, cacheDir, "Own work", "--base", "main", "--head", "feature-merge")
	out := mustRunCLI(t, dir, cacheDir, "review", "status")
	if !strings.Contains(out, "Pull Requests: 1 (1 open)") || !strings.Contains(out, "Forks: 1") {
		t.Errorf("review status:\n%s\nwant one open pull request and one fork", out)
	}
}

// TestPRList_baseInAnotherRepository prints the branch name of a base in this repository, and the identity with no scheme and the branch of a base in another repository.
func TestPRList_baseInAnotherRepository(t *testing.T) {
	dir := destructiveRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "review", "init")
	t.Setenv("GIT_AUTHOR_DATE", "2025-10-21T12:00:00Z")
	mustRunCLI(t, dir, cacheDir, "review", "pr", "create", "Own work", "--base", "main", "--head", "feature-merge")
	t.Setenv("GIT_AUTHOR_DATE", "2025-10-21T12:00:01Z")
	mustRunCLI(t, dir, cacheDir, "review", "pr", "create", "Work for elsewhere", "--base", "https://forge.invalid/team/other#branch:main", "--head", "feature-merge")
	out := mustRunCLI(t, dir, cacheDir, "review", "pr", "list")
	for _, want := range []string{"Own work  main ← feature-merge  [open]", "Work for elsewhere  forge.invalid/team/other:main ← feature-merge  [open]"} {
		if !strings.Contains(out, want) {
			t.Errorf("pr list:\n%s\nwant a line with %q", out, want)
		}
	}
}

// TestPRUpdate_headTipMovedBack prints one line on stderr when pr update moves head-tip to an ancestor of the stored one, also with --json, and none for a move forward.
func TestPRUpdate_headTipMovedBack(t *testing.T) {
	dir := destructiveRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "review", "init")
	local := gitOutput(t, dir, "rev-parse", "feature-merge")
	older := gitOutput(t, dir, "rev-parse", "main")
	textID := protocol.RefHash(createdPR(t, dir, cacheDir, "Text", "--base", "main", "--head", "feature-merge").ID)
	jsonID := protocol.RefHash(createdPR(t, dir, cacheDir, "JSON", "--base", "main", "--head", "feature-merge").ID)
	const line = "head-tip moved back"
	if _, stderr, _ := runInProcess(t, dir, cacheDir, "review", "pr", "update", textID); strings.Contains(stderr, line) {
		t.Errorf("pr update with no change prints the line:\n%s", stderr)
	}
	runGit(t, dir, "update-ref", "refs/remotes/origin/feature-merge", older)
	want := "gitsocial: head-tip moved back from " + local[:12] + " to " + older[:12] + "\n"
	if _, stderr, code := runInProcess(t, dir, cacheDir, "review", "pr", "update", textID); code != ExitSuccess || !strings.Contains(stderr, want) {
		t.Errorf("pr update to an ancestor: exit %d\n%s\nwant %q", code, stderr, want)
	}
	if stdout, stderr, code := runInProcess(t, dir, cacheDir, "--json", "review", "pr", "update", jsonID); code != ExitSuccess || jsonDocuments(t, stdout) != 1 || !strings.Contains(stderr, want) {
		t.Errorf("pr update --json to an ancestor: exit %d\n%s%s\nwant one document and %q", code, stdout, stderr, want)
	}
	runGit(t, dir, "update-ref", "refs/remotes/origin/feature-merge", local)
	if _, stderr, _ := runInProcess(t, dir, cacheDir, "review", "pr", "update", textID); strings.Contains(stderr, line) {
		t.Errorf("pr update forward prints the line:\n%s", stderr)
	}
}

// TestFeedbackEdit_changesTheText: feedback edit by a prefix changes the text, keeps the verdict and the pull request, and pr show shows the new text; --json prints the feedback, and - reads the text from stdin.
func TestFeedbackEdit_changesTheText(t *testing.T) {
	dir := destructiveRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "review", "init")
	prID := createdID(t, dir, cacheDir, "review", "pr", "create", "Reviewed work", "--base", "main", "--head", "feature-merge")
	fbID := createdID(t, dir, cacheDir, "review", "feedback", "approve", prID, "-m", "LGTM")
	if out := mustRunCLI(t, dir, cacheDir, "review", "feedback", "edit", protocol.RefHash(fbID)[:7], "-m", "Good after all"); !strings.Contains(out, "Feedback edited") {
		t.Errorf("feedback edit output = %q, want Feedback edited", out)
	}
	out := mustRunCLI(t, dir, cacheDir, "review", "pr", "show", prID)
	if !strings.Contains(out, "Good after all") || strings.Contains(out, "LGTM") || !strings.Contains(out, "Review: 1 approved") {
		t.Errorf("pr show after the edit does not show the new text with the approval:\n%s", out)
	}
	stdout, stderr, code := runInProcessStdin(t, dir, cacheDir, "Text from stdin\n", "--json", "review", "feedback", "edit", fbID, "-m", "-")
	if code != 0 {
		t.Fatalf("feedback edit --json: exit %d\n%s%s", code, stdout, stderr)
	}
	var fb review.Feedback
	decodeCLIJSON(t, stdout, &fb)
	if strings.TrimSpace(fb.Content) != "Text from stdin" || fb.ReviewState != review.ReviewStateApproved || fb.PullRequest.Hash != protocol.RefHash(prID) {
		t.Errorf("feedback edit --json = %+v, want the new text, the approval and the pull request %s", fb, prID)
	}
}

// TestFeedbackRetract_leavesNoVerdict: feedback retract removes the feedback from pr show and from the review summary; --json prints the retraction.
func TestFeedbackRetract_leavesNoVerdict(t *testing.T) {
	dir := destructiveRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "review", "init")
	prID := createdID(t, dir, cacheDir, "review", "pr", "create", "Reviewed work", "--base", "main", "--head", "feature-merge")
	fbID := createdID(t, dir, cacheDir, "review", "feedback", "request-changes", prID, "-m", "Fix the name")
	if out := mustRunCLI(t, dir, cacheDir, "--json", "review", "feedback", "retract", fbID); !strings.Contains(out, `"retracted": true`) {
		t.Errorf("feedback retract --json = %q, want the retraction", out)
	}
	out := mustRunCLI(t, dir, cacheDir, "review", "pr", "show", prID)
	if strings.Contains(out, "Fix the name") {
		t.Errorf("pr show after the retraction still shows the feedback:\n%s", out)
	}
	var pr review.PullRequest
	decodeCLIJSON(t, mustRunCLI(t, dir, cacheDir, "--json", "review", "pr", "show", prID), &pr)
	if pr.ReviewSummary.ChangesRequested != 0 {
		t.Errorf("review summary after the retraction = %+v, want no change request", pr.ReviewSummary)
	}
}

// TestFeedbackWriters_refusePullRequestRef: feedback edit and feedback retract of a pull request fail with not feedback and write no commit.
func TestFeedbackWriters_refusePullRequestRef(t *testing.T) {
	dir := destructiveRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "review", "init")
	prID := createdID(t, dir, cacheDir, "review", "pr", "create", "Reviewed work", "--base", "main", "--head", "feature-merge")
	tip := gitOutput(t, dir, "rev-parse", "gitmsg/review")
	for _, args := range [][]string{{"review", "feedback", "edit", prID, "-m", "Not a feedback"}, {"review", "feedback", "retract", prID}} {
		stdout, stderr, code := runInProcess(t, dir, cacheDir, args...)
		if code != ExitError || !strings.Contains(stderr, "not feedback") {
			t.Errorf("%v: exit %d, want %d and not feedback\n%s%s", args, code, ExitError, stdout, stderr)
		}
	}
	if now := gitOutput(t, dir, "rev-parse", "gitmsg/review"); now != tip {
		t.Errorf("a refused feedback writer wrote a commit on gitmsg/review")
	}
}

// TestMergePR_refusesAnUnreadableReviewConfig checks that pr merge over a review config that cannot be read, with require-review on and no approval, is refused and writes nothing.
func TestMergePR_refusesAnUnreadableReviewConfig(t *testing.T) {
	dir := destructiveRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "review", "init")
	mustRunCLI(t, dir, cacheDir, "review", "config", "set", "require-review", "true")
	prID := createdID(t, dir, cacheDir, "review", "pr", "create", "Needs a review", "--base", "main", "--head", "feature-merge")
	damageConfig(t, dir, "review")
	refs := func() string {
		out, err := git.ExecGit(dir, []string{"for-each-ref", "--format=%(refname) %(objectname)"})
		if err != nil {
			t.Fatal(err)
		}
		return out.Stdout
	}
	before := refs()
	_, stderr, code := runInProcess(t, dir, cacheDir, "review", "pr", "merge", prID)
	if code != ExitError || !strings.Contains(stderr, "refs/gitmsg/review/config") {
		t.Errorf("pr merge over an unreadable review config: exit %d, stderr %q, want a refusal that names the ref", code, stderr)
	}
	if after := refs(); after != before {
		t.Errorf("pr merge moved refs:\nbefore %s\nafter  %s", before, after)
	}
}

// TestPRMerge_oneJSONDocument: when the push of the merged base fails, merge with --json prints the merged pull request as one JSON document, the push error is one gitsocial: line on stderr in both modes, and the exit code is 0.
func TestPRMerge_oneJSONDocument(t *testing.T) {
	dir, cacheDir, ids := flagFixture(t)
	runGit(t, dir, "remote", "set-url", "--push", "origin", filepath.Join(t.TempDir(), "none.git"))
	stdout, stderr, code := runInProcess(t, dir, cacheDir, "--json", "review", "pr", "merge", ids["pr"])
	var merged review.PullRequest
	if code != ExitSuccess || jsonDocuments(t, stdout) != 1 || json.Unmarshal([]byte(stdout), &merged) != nil || merged.State != review.PRStateMerged || !strings.HasPrefix(stderr, "gitsocial: push the merged base branch: ") {
		t.Errorf("--json review pr merge with a failed push: exit %d, want 0, one document of the merged pull request and the push error on stderr\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	other := protocol.RefHash(createdID(t, dir, cacheDir, "review", "pr", "create", "Second PR", "--base", "main", "--head", "feature-close", "--allow-unpublished-head"))
	stdout, stderr, code = runInProcess(t, dir, cacheDir, "review", "pr", "merge", other, "--strategy", "merge")
	if code != ExitSuccess || stdout != "✓ Pull request merged\n" || !strings.HasPrefix(stderr, "gitsocial: push the merged base branch: ") {
		t.Errorf("review pr merge with a failed push: exit %d, want 0, the merge line and the push error on stderr\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
}

// TestPRList_printsTheReference: a row of review pr list and a feedback line of pr show and feedback edit print the reference of the item, as the pm lists do.
func TestPRList_printsTheReference(t *testing.T) {
	dir, cacheDir, ids := flagFixture(t)
	for _, row := range []struct {
		args []string
		ref  string
	}{
		{[]string{"review", "pr", "list"}, "#commit:" + ids["pr"] + "@gitmsg/review Flag PR"},
		{[]string{"review", "pr", "show", ids["pr"]}, "#commit:" + ids["feedback"] + "@gitmsg/review CLI Test"},
		{[]string{"review", "feedback", "edit", ids["feedback"], "-m", "Edited"}, "#commit:" + ids["feedback"] + "@gitmsg/review CLI Test"},
	} {
		if stdout := mustRunCLI(t, dir, cacheDir, row.args...); !strings.Contains(stdout, row.ref) {
			t.Errorf("%v = %q, want a line with %q", row.args, stdout, row.ref)
		}
	}
}
