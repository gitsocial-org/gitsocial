// fetch_test.go - The fetch command: the errors of the fork fetch
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/gitsocial-org/gitsocial/library/core/fetch"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

// forkFetchWorkspace makes a workspace with two registered forks, one with an issue and one at an address that does not exist, and gives the identity of the second.
func forkFetchWorkspace(t *testing.T) (string, string, string) {
	t.Helper()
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
	return dir, cacheDir, string(protocol.NormalizeURL(absent))
}

// TestFetch_forkErrors: a fork that cannot be fetched gives one stderr line and a key of the JSON, and the exit code stays 0.
func TestFetch_forkErrors(t *testing.T) {
	if testing.Short() {
		t.Skip("real git")
	}
	dir, cacheDir, absentID := forkFetchWorkspace(t)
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
	checkForkErrorsJSON(t, dir, cacheDir, absentID, "fetch")
}

// TestSocialFetch_forkErrors: social fetch gives the stderr line of a fork that cannot be fetched and the key Forks of the JSON, as fetch does.
func TestSocialFetch_forkErrors(t *testing.T) {
	if testing.Short() {
		t.Skip("real git")
	}
	dir, cacheDir, absentID := forkFetchWorkspace(t)
	out, errOut, code := runInProcess(t, dir, cacheDir, "social", "fetch")
	if code != 0 {
		t.Fatalf("social fetch exit = %d, want 0\nstdout: %s\nstderr: %s", code, out, errOut)
	}
	if lines := strings.Count(errOut, "error: fork "); lines != 1 || !strings.Contains(errOut, "error: fork "+absentID+": ") {
		t.Errorf("stderr = %q, want one line for the fork %s", errOut, absentID)
	}
	checkForkErrorsJSON(t, dir, cacheDir, absentID, "social", "fetch")
}

// TestFetch_forkErrorIsOneLine: the git error of a fork, which has more than one line, is one stderr line and one line of the JSON.
func TestFetch_forkErrorIsOneLine(t *testing.T) {
	if testing.Short() {
		t.Skip("real git")
	}
	dir, cacheDir, absentID := forkFetchWorkspace(t)
	_, errOut, code := runInProcess(t, dir, cacheDir, "fetch")
	_, line, _ := strings.Cut(errOut, "error: fork "+absentID+": ")
	if code != 0 || strings.Count(line, "\n") != 1 || !strings.HasSuffix(line, "\n") || !strings.Contains(line, "Could not read from remote repository") {
		t.Errorf("fetch exit = %d, stderr = %q, want 0 and one line with each line of the git error", code, errOut)
	}
	jsonOut, _, _ := runInProcess(t, dir, cacheDir, "--json", "fetch")
	var got struct {
		Forks struct{ Errors []struct{ Error string } }
	}
	decodeCLIJSON(t, jsonOut, &got)
	if len(got.Forks.Errors) != 1 || strings.Contains(got.Forks.Errors[0].Error, "\n") || !strings.Contains(got.Forks.Errors[0].Error, "Could not read from remote repository") {
		t.Errorf("--json Forks.Errors = %+v, want one error of one line", got.Forks.Errors)
	}
}

// TestFetch_manyForkErrorsAreOneLine: two forks that cannot be fetched give one error line with their count and the repair, and the exit code stays 0.
func TestFetch_manyForkErrorsAreOneLine(t *testing.T) {
	if testing.Short() {
		t.Skip("real git")
	}
	dir, cacheDir, _ := forkFetchWorkspace(t)
	mustRunCLI(t, dir, cacheDir, "fork", "add", filepath.Join(t.TempDir(), "absent"))
	for _, args := range [][]string{{"fetch"}, {"social", "fetch"}} {
		out, errOut, code := runInProcess(t, dir, cacheDir, args...)
		var lines []string
		for _, line := range strings.Split(errOut, "\n") {
			if strings.HasPrefix(line, "error: ") {
				lines = append(lines, line)
			}
		}
		if code != 0 || len(lines) != 1 || !strings.Contains(lines[0], " 2 forks") || !strings.Contains(lines[0], "gitsocial fork remove") {
			t.Errorf("%v exit = %d\nstdout: %s\nerror lines: %q\nwant exit 0 and one error line for the two forks", args, code, out, lines)
		}
	}
}

// TestPrintForkErrors_firstByName: the line of two or more fork errors names the first fork by name, in each order of the errors.
func TestPrintForkErrors_firstByName(t *testing.T) {
	cmd := &cobra.Command{}
	var errOut strings.Builder
	cmd.SetErr(&errOut)
	printForkErrors(cmd, fetch.Stats{Errors: []fetch.Error{{Repository: "example.test/b/fork", Error: "second"}, {Repository: "example.test/a/fork", Error: "first"}}})
	if want := "error: cannot fetch 2 forks, the first is example.test/a/fork: first: "; !strings.HasPrefix(errOut.String(), want) {
		t.Errorf("printForkErrors = %q, want the prefix %q", errOut.String(), want)
	}
}

// checkForkErrorsJSON runs a fetch command with --json and checks the key Forks with the one error of the fork absentID, and no stderr line.
func checkForkErrorsJSON(t *testing.T, dir, cacheDir, absentID string, args ...string) {
	t.Helper()
	jsonOut, jsonErr, code := runInProcess(t, dir, cacheDir, append([]string{"--json"}, args...)...)
	if code != 0 || strings.Contains(jsonErr, "error: fork ") {
		t.Fatalf("%v --json exit = %d, stderr = %q, want 0 and no fork line", args, code, jsonErr)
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

// TestFetch_unreachableFollowedRepository: a followed repository whose remote is gone gives one error line and one error of the JSON with the exit code 0, and fetch <url> and social fetch <url> of it are exit code 1 with one error line.
func TestFetch_unreachableFollowedRepository(t *testing.T) {
	if testing.Short() {
		t.Skip("real git")
	}
	dir, cacheDir, _ := forkFetchWorkspace(t)
	src := filepath.Join(t.TempDir(), "followed")
	runGit(t, filepath.Dir(src), "init", "-b", "gitmsg/social", src)
	runGit(t, src, "config", "user.email", "followed@example.com")
	runGit(t, src, "config", "user.name", "Followed")
	runGit(t, src, "commit", "--allow-empty", "-m", "hello\n\nGitMsg: ext=\"social\"; type=\"post\"; v=\"0.1.0\"")
	id := string(protocol.NormalizeURL(src))
	mustRunCLI(t, dir, cacheDir, "social", "list", "create", "follow")
	mustRunCLI(t, dir, cacheDir, "social", "list", "add", "follow", src, "--branch", "gitmsg/social")
	if out, errOut, code := runInProcess(t, dir, cacheDir, "fetch"); code != 0 || strings.Contains(out, "✗") {
		t.Fatalf("first fetch exit = %d\nstdout: %s\nstderr: %s", code, out, errOut)
	}
	if err := os.RemoveAll(src); err != nil {
		t.Fatal(err)
	}
	out, errOut, code := runInProcess(t, dir, cacheDir, "fetch")
	if code != 0 {
		t.Fatalf("fetch exit = %d, want 0\nstdout: %s\nstderr: %s", code, out, errOut)
	}
	var failed []string
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "✗") {
			failed = append(failed, line)
		}
	}
	if len(failed) != 1 || !strings.HasPrefix(failed[0], "  ✗ "+id+" (") || !strings.HasSuffix(failed[0], "repository exists.)") || !strings.Contains(out, "Failed: 1 repositories") {
		t.Errorf("stdout = %q, want one error line for %s", out, id)
	}
	for _, args := range [][]string{{"fetch", src}, {"social", "fetch", src}} {
		one, oneErr, code := runInProcess(t, dir, cacheDir, args...)
		if code != 1 || !strings.HasPrefix(oneErr, "error: fetch repository: fetch: the remote did not answer: ") || strings.Count(oneErr, "\n") != 1 || strings.Contains(one, "✓") {
			t.Errorf("%v exit = %d\nstdout: %s\nstderr: %s\nwant exit 1 and one error line", args, code, one, oneErr)
		}
	}
	jsonOut, _, code := runInProcess(t, dir, cacheDir, "--json", "fetch")
	var got struct {
		Errors []struct{ Repository, Error string }
	}
	decodeCLIJSON(t, jsonOut, &got)
	if code != 0 || len(got.Errors) != 1 || got.Errors[0].Repository != id || got.Errors[0].Error == "" {
		t.Errorf("--json exit = %d, output = %s, want one error of %s", code, jsonOut, id)
	}
}

// cloneWorkspace makes a workspace with a bare origin and one commit, and gives the workspace and the origin.
func cloneWorkspace(t *testing.T) (string, string) {
	t.Helper()
	origin := t.TempDir()
	runGit(t, origin, "init", "--bare", "-b", "main")
	dir := t.TempDir()
	for _, args := range [][]string{
		{"clone", origin, "."},
		{"config", "user.email", "clone-test@example.com"},
		{"config", "user.name", "Clone Test"},
		{"commit", "--allow-empty", "-m", "init"},
		{"push", "origin", "main"},
	} {
		runGit(t, dir, args...)
	}
	return dir, origin
}

// TestFetch_memberThatIsAWorkspaceLine: a list member and a fork that are a workspace of the cache each give the = line with the clone directory, fetch <url> of it gives the = line in place of the ✓ line, and --json holds the key Clones, also in Forks.
func TestFetch_memberThatIsAWorkspaceLine(t *testing.T) {
	if testing.Short() {
		t.Skip("real git")
	}
	clone, cloneOrigin := cloneWorkspace(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, clone, cacheDir, "fetch")
	dir, _ := cloneWorkspace(t)
	mustRunCLI(t, dir, cacheDir, "social", "list", "create", "follow")
	mustRunCLI(t, dir, cacheDir, "social", "list", "add", "follow", cloneOrigin, "--branch", "main")
	mustRunCLI(t, dir, cacheDir, "fork", "add", cloneOrigin)
	id := string(protocol.NormalizeURL(cloneOrigin))
	commonDir := gitmsg.ReadWorkspace(clone).CommonDir
	line := "  = " + id + " (read from the clone at " + commonDir + " as of its last sync)\n"
	for _, args := range [][]string{{"fetch"}, {"social", "fetch"}} {
		out, errOut, code := runInProcess(t, dir, cacheDir, args...)
		if code != 0 || strings.Count(out, line) != 2 {
			t.Errorf("%v exit = %d\nstdout: %s\nstderr: %s\nwant two lines %q", args, code, out, errOut, line)
		}
	}
	for _, args := range [][]string{{"fetch", cloneOrigin}, {"social", "fetch", cloneOrigin}} {
		out, errOut, code := runInProcess(t, dir, cacheDir, args...)
		if want := "= " + cloneOrigin + " (read from the clone at " + commonDir + " as of its last sync)\n"; code != 0 || !strings.HasPrefix(out, want) || strings.Contains(out, "✓") {
			t.Errorf("%v exit = %d\nstdout: %s\nstderr: %s\nwant the line %q", args, code, out, errOut, want)
		}
	}
	jsonOut, _, code := runInProcess(t, dir, cacheDir, "--json", "fetch")
	var got struct {
		Clones map[string]string
		Forks  struct{ Clones map[string]string }
	}
	decodeCLIJSON(t, jsonOut, &got)
	if code != 0 || got.Clones[id] != commonDir || got.Forks.Clones[id] != commonDir {
		t.Errorf("--json exit = %d, output = %s, want the clone of %s in Clones and Forks.Clones", code, jsonOut, id)
	}
}

// TestFetch_unknownList: fetch --list and social fetch --list read the list by its ID or its name as explore and social timeline do, and a list that the workspace does not have is exit code 1 with list '<text>' not found, or the JSON error with --json.
func TestFetch_unknownList(t *testing.T) {
	if testing.Short() {
		t.Skip("real git")
	}
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	src := filepath.Join(t.TempDir(), "followed")
	runGit(t, filepath.Dir(src), "init", "-b", "gitmsg/social", src)
	runGit(t, src, "-c", "user.email=followed@example.com", "-c", "user.name=Followed", "commit", "--allow-empty", "-m", "hello\n\nGitMsg: ext=\"social\"; type=\"post\"; v=\"0.1.0\"")
	mustRunCLI(t, dir, cacheDir, "social", "init")
	mustRunCLI(t, dir, cacheDir, "social", "list", "create", "follow", "--name", "Readers")
	mustRunCLI(t, dir, cacheDir, "social", "list", "add", "follow", src, "--branch", "gitmsg/social")
	for _, args := range [][]string{{"fetch", "--list", "follow"}, {"fetch", "--list", "Readers"}, {"social", "fetch", "--list", "Readers"}} {
		if out, errOut, code := runInProcess(t, dir, cacheDir, args...); code != ExitSuccess || !strings.Contains(out, "from 1 repositories") {
			t.Errorf("%v: exit %d\n%s%s\nwant exit 0 and the member of the list", args, code, out, errOut)
		}
	}
	for _, args := range [][]string{{"fetch", "--list", "Readers"}, {"social", "fetch", "--list", "Readers"}} {
		if out, errOut, code := runInProcess(t, dir, t.TempDir(), args...); code != ExitSuccess || !strings.Contains(out, "from 1 repositories") {
			t.Errorf("%v with a new cache: exit %d\n%s%s\nwant exit 0 and the member of the list", args, code, out, errOut)
		}
	}
	for _, args := range [][]string{{"fetch", "--list", "nope"}, {"social", "fetch", "--list", "nope"}} {
		out, errOut, code := runInProcess(t, dir, cacheDir, args...)
		if code != ExitError || !strings.Contains(errOut, "list 'nope' not found") || strings.Contains(out, "Fetched") {
			t.Errorf("%v: exit %d\n%s%s\nwant exit %d and list 'nope' not found", args, code, out, errOut, ExitError)
		}
		jsonOut, _, code := runInProcess(t, dir, cacheDir, append([]string{"--json"}, args...)...)
		var got map[string]any
		decodeCLIJSON(t, jsonOut, &got)
		if code != ExitError || got["error"] != "list 'nope' not found" {
			t.Errorf("--json %v: exit %d, output %s, want exit %d and the JSON error", args, code, jsonOut, ExitError)
		}
	}
}
