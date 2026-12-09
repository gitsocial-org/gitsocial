// token_test.go - The token of an import reaches each gh child process
package github

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	importpkg "github.com/gitsocial-org/gitsocial/library/import"
)

// TestGH_tokenInTheEnvironmentOfTheChild: the token of the import is GH_TOKEN of each gh child, and in no argument.
func TestGH_tokenInTheEnvironmentOfTheChild(t *testing.T) {
	rec := &ghRecorder{}
	orig := execCommand
	execCommand = func(name string, args ...string) *exec.Cmd {
		rec.record(append([]string{name}, args...))
		return exec.Command("/bin/sh", "-c", `printf '[{"title":"%s","state":"open","number":1}]' "$GH_TOKEN"`)
	}
	t.Cleanup(func() { execCommand = orig })
	adapter := New("acme", "widgets", "tok-fixture")
	milestones, err := adapter.fetchMilestones(importpkg.FetchOptions{})
	if err != nil {
		t.Fatalf("fetchMilestones: %v", err)
	}
	if len(milestones) != 1 || milestones[0].Title != "tok-fixture" {
		t.Errorf("GH_TOKEN of the child = %+v, want the token of the import", milestones)
	}
	for _, call := range rec.calls {
		if ghArg(call, "tok-fixture") {
			t.Errorf("an argument of gh holds the token: %v", call)
		}
	}
}

// TestGH_tokenOfEachCall: each function of the adapter that runs gh, and CheckGH, give the token of the import to each child as GH_TOKEN.
func TestGH_tokenOfEachCall(t *testing.T) {
	const token = "tok-fixture"
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write gh: %v", err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	seen := filepath.Join(t.TempDir(), "tokens")
	orig := execCommand
	execCommand = func(name string, args ...string) *exec.Cmd {
		return exec.Command("/bin/sh", "-c", `printf '%s\n' "$GH_TOKEN" >> "$0"; printf '[]'`, seen)
	}
	t.Cleanup(func() { execCommand = orig })
	a := New("acme", "widgets", token)
	opts := importpkg.FetchOptions{}
	calls := map[string]func(){
		"FetchSocial":           func() { _, _ = a.FetchSocial(opts) },
		"FetchPM":               func() { _, _ = a.FetchPM(opts) },
		"fetchIssues":           func() { _, _, _ = a.fetchIssues(opts) },
		"FetchReview":           func() { _, _ = a.FetchReview(opts) },
		"FetchReleases":         func() { _, _ = a.FetchReleases(opts) },
		"CountItems":            func() { _, _ = a.CountItems(opts) },
		"lookupUser":            func() { a.lookupUser("octo") },
		"batchClosedBy":         func() { a.batchClosedBy([]int{1}) },
		"batchParents":          func() { a.batchParents([]int{1}) },
		"batchPRClosedBy":       func() { a.batchPRClosedBy([]int{1}) },
		"batchFetchComments":    func() { a.batchFetchComments("issue", []int{1}) },
		"fetchMoreItemComments": func() { _, _ = a.fetchMoreItemComments("issue", 1, "c1") },
		"fetchMoreComments":     func() { _, _ = a.fetchMoreComments(1, "c1") },
		"fetchMoreReplies":      func() { _, _ = a.fetchMoreReplies("r1", "c1") },
		"batchReleaseUpdatedAt": func() { a.batchReleaseUpdatedAt([]string{"v1"}) },
		"CheckGH":               func() { _ = CheckGH(token) },
	}
	for name, call := range calls {
		_ = os.Remove(seen)
		call()
		data, err := os.ReadFile(seen)
		if err != nil {
			t.Errorf("%s: no gh child ran: %v", name, err)
			continue
		}
		for _, got := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
			if got != token {
				t.Errorf("%s: GH_TOKEN of a child = %q, want the token of the import", name, got)
			}
		}
	}
}
