// review_versions_test.go - Tests of the versions of a pull request in pr diff, pr show --versions and the review lines
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// versionedPR gives a pull request with an approval of its first version and the count of versions that pr update records, with proposal also a newer pending proposal of a fork with other tips.
func versionedPR(t *testing.T, count int, proposal bool) (dir, cacheDir, prID string) {
	t.Helper()
	dir, cacheDir = destructiveRepo(t), t.TempDir()
	mustRunCLI(t, dir, cacheDir, "review", "init")
	t.Setenv("GIT_AUTHOR_DATE", "2025-10-21T12:00:00Z")
	prID = createdID(t, dir, cacheDir, "review", "pr", "create", "Versions", "--base", "main", "--head", "feature-merge")
	t.Setenv("GIT_AUTHOR_DATE", "2025-10-21T12:00:01Z")
	mustRunCLI(t, dir, cacheDir, "review", "feedback", "approve", prID, "-m", "LGTM")
	for i := 2; i <= count; i++ {
		t.Setenv("GIT_AUTHOR_DATE", fmt.Sprintf("2025-10-21T12:00:%02dZ", 2*i))
		runGit(t, dir, "checkout", "feature-merge")
		file := fmt.Sprintf("more%d.txt", i)
		if err := os.WriteFile(filepath.Join(dir, file), []byte("more work\n"), 0o600); err != nil {
			t.Fatalf("write %s: %v", file, err)
		}
		runGit(t, dir, "add", file)
		runGit(t, dir, "commit", "-m", "more work")
		runGit(t, dir, "checkout", "main")
		runGit(t, dir, "update-ref", "refs/remotes/origin/feature-merge", gitOutput(t, dir, "rev-parse", "feature-merge"))
		mustRunCLI(t, dir, cacheDir, "review", "pr", "update", prID)
	}
	if proposal {
		owner := gitmsg.ReadWorkspace(dir).RepoURL
		edits := string(owner) + "#commit:" + protocol.ParseRef(prID).Value + "@gitmsg/review"
		message := "Versions\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"open\"; base=\"#branch:main\"; head=\"#branch:feature-merge\"; base-tip=\"0e31000000aa\"; head-tip=\"0e31000000bb\"; edits=\"" + edits + "\"; v=\"0.1.0\""
		cache.Reset()
		if err := cache.Open(cacheDir); err != nil {
			t.Fatalf("cache.Open: %v", err)
		}
		if err := cache.InsertCommits([]cache.Commit{{Hash: "0e3100000001", RepoURL: "https://forge.example/fay/cli-repo", Branch: "gitmsg/review", AuthorName: "Fay", AuthorEmail: "fay@test.com", Message: message, Timestamp: time.Date(2025, 10, 21, 12, 1, 0, 0, time.UTC)}}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
		if _, err := cache.ReconcileVersions(); err != nil {
			t.Fatalf("ReconcileVersions: %v", err)
		}
		cache.Reset()
	}
	return dir, cacheDir, prID
}

// shownVersion is a row of the versions of the JSON of pr show --versions.
type shownVersion struct {
	Number     *int   `json:"number"`
	Label      string `json:"label"`
	CommitHash string `json:"commit_hash"`
	IsProposal bool   `json:"is_proposal"`
}

// prShowVersions gives the versions and the version-aware reviews of the JSON of pr show --versions.
func prShowVersions(t *testing.T, dir, cacheDir, prID string) ([]shownVersion, []map[string]any) {
	t.Helper()
	var shown struct {
		Versions []shownVersion   `json:"versions"`
		Reviews  []map[string]any `json:"version_aware_reviews"`
	}
	if err := json.Unmarshal([]byte(mustRunCLI(t, dir, cacheDir, "--json", "review", "pr", "show", prID, "--versions")), &shown); err != nil {
		t.Fatalf("pr show --versions --json: %v", err)
	}
	return shown.Versions, shown.Reviews
}

// TestCLI_prDiffDefaultPair checks that pr diff with no flags compares the last two versions also when the newest row is a proposal, with the hash of each row in --json, and that one version and one proposal are refused with the text.
func TestCLI_prDiffDefaultPair(t *testing.T) {
	dir, cacheDir, prID := versionedPR(t, 3, true)
	versions, _ := prShowVersions(t, dir, cacheDir, prID)
	var owned []string
	for _, v := range versions {
		if !v.IsProposal {
			owned = append(owned, v.CommitHash[:12])
		}
	}
	if len(owned) != 3 || len(versions) != 4 || !versions[3].IsProposal {
		t.Fatalf("versions = %+v, want three versions and a newer proposal", versions)
	}
	var diff struct {
		From any `json:"from"`
		To   any `json:"to"`
	}
	if err := json.Unmarshal([]byte(mustRunCLI(t, dir, cacheDir, "--json", "review", "pr", "diff", prID)), &diff); err != nil {
		t.Fatalf("pr diff --json: %v", err)
	}
	if diff.From != owned[1] || diff.To != owned[2] {
		t.Errorf("pr diff --json from %v to %v, want %s to %s", diff.From, diff.To, owned[1], owned[2])
	}
	dir, cacheDir, prID = versionedPR(t, 1, true)
	const want = "need two versions for a range-diff: name a proposal by its hash prefix with --from and --to"
	if stdout, stderr, code := runInProcess(t, dir, cacheDir, "review", "pr", "diff", prID); code != ExitError || !strings.Contains(stderr, want) {
		t.Errorf("pr diff of one version and one proposal: exit %d\nstdout %q\nstderr %q\nwant %q", code, stdout, stderr, want)
	}
}

// TestPRShow_versionsOfTheOneRule checks the number and the label of each row of pr show --versions, as text and as JSON, and the review line with its JSON fields.
func TestPRShow_versionsOfTheOneRule(t *testing.T) {
	dir, cacheDir, prID := versionedPR(t, 3, true)
	versions, reviews := prShowVersions(t, dir, cacheDir, prID)
	rows := make([]string, 0, len(versions))
	for _, v := range versions {
		number := "-"
		if v.Number != nil {
			number = fmt.Sprint(*v.Number)
		}
		rows = append(rows, number+" "+v.Label)
	}
	if got, want := strings.Join(rows, ", "), "1 original, 2 v2, 3 current, - proposal"; got != want {
		t.Errorf("pr show --versions --json rows = %q, want %q", got, want)
	}
	if len(reviews) != 1 || reviews[0]["reviewed_version"] != 1.0 || reviews[0]["reviewed_label"] != "original" || reviews[0]["current_version"] != 3.0 || reviews[0]["current_label"] != "current" || reviews[0]["stale"] != true {
		t.Errorf("version_aware_reviews = %v, want one stale review of version 1 original, current 3 current", reviews)
	}
	out := mustRunCLI(t, dir, cacheDir, "review", "pr", "show", prID, "--versions")
	for _, want := range []string{"approved (reviewed original, code changed) [stale]", "\n  1    original ", "\n  3    current ", "\n       proposal "} {
		if !strings.Contains(out, want) {
			t.Errorf("pr show --versions does not contain %q:\n%s", want, out)
		}
	}
}

// TestCLI_prDiffRefusesAFormOrOneFlag checks that pr diff refuses one flag alone and a value of a wrong form with exit 2, as text and with --json, before it reads the pull request.
func TestCLI_prDiffRefusesAFormOrOneFlag(t *testing.T) {
	dir, cacheDir, prID := versionedPR(t, 2, false)
	const oneFlag = "give --from and --to, or neither"
	const form = "give a version number or a hash prefix of 7 or more characters"
	for _, row := range []struct {
		args []string
		want string
	}{
		{[]string{"review", "pr", "diff", prID, "--from", "1"}, oneFlag},
		{[]string{"review", "pr", "diff", prID, "--to", "2"}, oneFlag},
		{[]string{"review", "pr", "diff", "0e97000000aa", "--from", "0", "--to", "2"}, form},
	} {
		if stdout, stderr, code := runInProcess(t, dir, cacheDir, row.args...); code != ExitInvalidArgs || !strings.Contains(stderr, row.want) {
			t.Errorf("%v: exit %d\nstdout %q\nstderr %q\nwant exit %d and %q", row.args, code, stdout, stderr, ExitInvalidArgs, row.want)
		}
		args := append([]string{"--json"}, row.args...)
		if stdout, stderr, code := runInProcess(t, dir, cacheDir, args...); code != ExitInvalidArgs || !strings.Contains(stdout, `"error"`) || !strings.Contains(stdout, row.want) {
			t.Errorf("%v: exit %d\nstdout %q\nstderr %q\nwant exit %d and %q in the JSON error", args, code, stdout, stderr, ExitInvalidArgs, row.want)
		}
	}
}
