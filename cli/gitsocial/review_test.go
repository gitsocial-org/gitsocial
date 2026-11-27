// review_test.go - Tests for CLI review helpers
package main

import (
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
