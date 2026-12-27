// fetch_wait_test.go - The fetch commands and the remotes that wait: the one line, the JSON and --no-wait
package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// recordFacts stores for an identity a fact whose first failure is at since and whose last failure is one hour ago.
func recordFacts(t *testing.T, cacheDir, identity string, since time.Time) {
	t.Helper()
	cache.Reset()
	if err := cache.Open(cacheDir); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	t.Cleanup(cache.Reset)
	for _, at := range []time.Time{since, time.Now().Add(-time.Hour)} {
		if err := cache.RecordNoAnswer(protocol.RepoID(identity), "gone", at); err != nil {
			t.Fatalf("RecordNoAnswer: %v", err)
		}
	}
}

// waitingFetchWorkspace makes a workspace whose absent fork is also a list member and waits since the given time, and gives its identity.
func waitingFetchWorkspace(t *testing.T, since time.Time) (string, string, string) {
	t.Helper()
	if testing.Short() {
		t.Skip("real git")
	}
	dir, cacheDir, absentID := forkFetchWorkspace(t)
	mustRunCLI(t, dir, cacheDir, "social", "list", "create", "follow")
	mustRunCLI(t, dir, cacheDir, "social", "list", "add", "follow", absentID, "--branch", "main")
	recordFacts(t, cacheDir, absentID, since)
	return dir, cacheDir, absentID
}

// TestFetchCmd_oneLineForWaitingRemotes: fetch and social fetch print one line on stdout for all remotes that wait, a member that is also a fork one time, with the UTC date of the oldest first failure, after the Failed: line and before the unread line; no line names one as an error, and --json has each under Waiting and Forks.Waiting and no line.
func TestFetchCmd_oneLineForWaitingRemotes(t *testing.T) {
	east := time.FixedZone("east", 14*60*60)
	since := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -5).Add(20 * time.Hour)
	dir, cacheDir, absentID := waitingFetchWorkspace(t, since.In(east))
	commands := [][]string{{"fetch"}, {"social", "fetch"}}
	one := "\n1 repository does not answer since " + since.Format("2006-01-02") + " and was not asked: gitsocial fetch --no-wait asks it, gitsocial doctor names it\n"
	for _, args := range commands {
		out, errOut, code := runInProcess(t, dir, cacheDir, args...)
		if code != 0 || strings.Count(out, one) != 1 || strings.Contains(out, "✗") || strings.Contains(out, "Failed:") || strings.Contains(errOut, "error: ") {
			t.Errorf("%v exit = %d\nstdout: %s\nstderr: %s\nwant exit 0, the line %q and no error", args, code, out, errOut, one)
		}
		jsonOut, _, code := runInProcess(t, dir, cacheDir, append([]string{"--json"}, args...)...)
		type fact struct {
			Since, Last time.Time
			Count       int
			Error       string
		}
		var got struct {
			Errors  []any
			Waiting map[string]fact
			Forks   struct {
				Errors  []any
				Waiting map[string]fact
			}
		}
		decodeCLIJSON(t, jsonOut, &got)
		member, fork := got.Waiting[absentID], got.Forks.Waiting[absentID]
		if code != 0 || len(got.Waiting) != 1 || len(got.Forks.Waiting) != 1 || member != fork || !member.Since.Equal(since) || member.Count != 2 || member.Error != "gone" || len(got.Errors)+len(got.Forks.Errors) != 0 {
			t.Errorf("--json %v exit = %d, output = %s, want the fact of %s in Waiting and Forks.Waiting", args, code, jsonOut, absentID)
		}
		if strings.Contains(jsonOut, "Answered") || strings.Contains(jsonOut, "Unanswered") {
			t.Errorf("--json %v = %s, want no set of the answers", args, jsonOut)
		}
	}

	second := filepath.Join(t.TempDir(), "absent")
	mustRunCLI(t, dir, cacheDir, "fork", "add", second)
	older := since.AddDate(0, 0, -3)
	recordFacts(t, cacheDir, string(protocol.NormalizeURL(second)), older)
	two := "\n2 repositories do not answer, the first since " + older.Format("2006-01-02") + ", and were not asked: gitsocial fetch --no-wait asks them, gitsocial doctor names them\n"
	for _, args := range commands {
		if out, errOut, code := runInProcess(t, dir, cacheDir, args...); code != 0 || strings.Count(out, two) != 1 || strings.Contains(errOut, "error: ") {
			t.Errorf("%v exit = %d\nstdout: %s\nstderr: %s\nwant the line %q", args, code, out, errOut, two)
		}
	}

	mustRunCLI(t, dir, cacheDir, "social", "list", "add", "follow", filepath.Join(t.TempDir(), "failed"), "--branch", "main")
	for _, args := range commands {
		out, errOut, code := runInProcess(t, dir, cacheDir, args...)
		_, after, found := strings.Cut(out, "Failed: 1 repositories"+two)
		if code != 0 || !found || (args[0] == "fetch") != strings.HasPrefix(after, "You have ") {
			t.Errorf("%v exit = %d\nstdout: %s\nstderr: %s\nwant the line %q after the Failed: line and before the unread line of fetch", args, code, out, errOut, two)
		}
	}
}

// TestFetchCmd_noWait: fetch and social fetch with --no-wait ask a member and a fork that wait, so each gives its error and no line of the wait.
func TestFetchCmd_noWait(t *testing.T) {
	dir, cacheDir, absentID := waitingFetchWorkspace(t, time.Now().Add(-48*time.Hour))
	for _, args := range [][]string{{"fetch", "--no-wait"}, {"social", "fetch", "--no-wait"}} {
		out, errOut, code := runInProcess(t, dir, cacheDir, args...)
		if code != 0 || !strings.Contains(out, "✗ "+absentID+" (") || !strings.Contains(out, "Failed: 1 repositories") || !strings.Contains(errOut, "error: fork "+absentID+": ") || strings.Contains(out, "asked") {
			t.Errorf("%v exit = %d\nstdout: %s\nstderr: %s\nwant the errors of the member and the fork", args, code, out, errOut)
		}
	}
}
