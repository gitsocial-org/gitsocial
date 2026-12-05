// fetch_test.go - The fetch command: the errors of the fork fetch
package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// TestFetch_forkErrors: a fork that cannot be fetched gives one stderr line and a key of the JSON, and the exit code stays 0.
func TestFetch_forkErrors(t *testing.T) {
	if testing.Short() {
		t.Skip("real git")
	}
	origin := t.TempDir()
	runGit(t, origin, "init", "--bare", "-b", "main")
	dir := t.TempDir()
	for _, args := range [][]string{
		{"clone", origin, "."},
		{"config", "user.email", "fetch-test@example.com"},
		{"config", "user.name", "Fetch Test"},
		{"commit", "--allow-empty", "-m", "init"},
		{"push", "origin", "main"},
	} {
		runGit(t, dir, args...)
	}
	good := t.TempDir()
	runGit(t, good, "init", "-b", "main")
	runGit(t, good, "config", "user.email", "fork@example.com")
	runGit(t, good, "config", "user.name", "Fork")
	runGit(t, good, "checkout", "-b", "gitmsg/pm")
	runGit(t, good, "commit", "--allow-empty", "-m", "fork issue\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; v=\"0.1.0\"")
	absent := filepath.Join(t.TempDir(), "absent")
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "fork", "add", good)
	mustRunCLI(t, dir, cacheDir, "fork", "add", absent)
	absentID := string(protocol.NormalizeURL(absent))

	out, errOut, code := runInProcess(t, dir, cacheDir, "fetch")
	if code != 0 {
		t.Fatalf("fetch exit = %d, want 0\nstdout: %s\nstderr: %s", code, out, errOut)
	}
	if lines := strings.Count(errOut, "error: fork "); lines != 1 || !strings.Contains(errOut, "error: fork "+absentID+": ") {
		t.Errorf("stderr = %q, want one line for the fork %s", errOut, absentID)
	}
	if !strings.Contains(out, "from 2 forks") {
		t.Errorf("stdout = %q, want the count of the two registered forks", out)
	}

	jsonOut, jsonErr, code := runInProcess(t, dir, cacheDir, "--json", "fetch")
	if code != 0 || strings.Contains(jsonErr, "error: fork ") {
		t.Fatalf("fetch --json exit = %d, stderr = %q, want 0 and no fork line", code, jsonErr)
	}
	var got struct {
		Repositories *int
		Forks        *struct {
			Repositories int
			Items        int
			Errors       []struct{ Repository, Error string }
		}
	}
	decodeCLIJSON(t, jsonOut, &got)
	if got.Repositories == nil {
		t.Errorf("--json = %s, want the present key Repositories", jsonOut)
	}
	if got.Forks == nil || got.Forks.Repositories != 2 || len(got.Forks.Errors) != 1 || got.Forks.Errors[0].Repository != absentID || got.Forks.Errors[0].Error == "" {
		t.Errorf("--json = %s, want Forks with 2 repositories and the one error of %s", jsonOut, absentID)
	}
}
