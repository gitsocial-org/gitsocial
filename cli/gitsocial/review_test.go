// review_test.go - Tests for CLI review helpers
package main

import (
	"bytes"
	"strings"
	"testing"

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
		printPRDetails(&out, dir, review.PullRequest{ID: c.repo + "#commit:abcdef012345@gitmsg/review", Repository: c.repo, State: review.PRStateClosed,
			Base: "https://github.com/test/cli-repo#branch:main", Head: "#branch:feature"})
		if got := out.String(); c.want != "" && !strings.Contains(got, c.want) || c.want == "" && strings.Contains(got, "Fork:") {
			t.Errorf("pr show of a pull request of %s:\n%s\nwant the line %q", c.repo, got, c.want)
		}
	}
}
