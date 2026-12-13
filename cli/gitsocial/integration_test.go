// integration_test.go - CLI tests: JSON output shape, exit codes, flag validation
package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
)

// runCLI executes the binary in dir with a per-call cache dir, returning
// stdout, stderr, and the exit code. It inherits the environment TestMain
// isolated.
func runCLI(t *testing.T, dir, cacheDir string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(cliBinary(t), append([]string{"-C", dir, "--cache-dir", cacheDir}, args...)...)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if exitErr, ok := err.(*exec.ExitError); ok {
		code = exitErr.ExitCode()
	} else if err != nil {
		t.Fatalf("run %v: %v", args, err)
	}
	return stdout.String(), stderr.String(), code
}

// initCLITestRepo creates a git repo with an initial commit and origin remote.
func initCLITestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.email", "cli-test@test.com"},
		{"config", "user.name", "CLI Test"},
		{"commit", "--allow-empty", "-m", "init"},
		{"remote", "add", "origin", "https://github.com/test/cli-repo.git"},
	} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir
}

func TestCLI_notARepo_exitCode(t *testing.T) {
	dir := t.TempDir()
	_, _, code := runInProcess(t, dir, t.TempDir(), "pm", "init")
	if code != ExitNotRepo {
		t.Errorf("pm init outside a repo: exit %d, want %d", code, ExitNotRepo)
	}
}

func TestCLI_unknownCommand_exitCode(t *testing.T) {
	_, stderr, code := runInProcess(t, t.TempDir(), t.TempDir(), "no-such-command")
	if code == 0 {
		t.Error("unknown command should exit non-zero")
	}
	if !strings.Contains(stderr, "unknown command") {
		t.Errorf("stderr = %q, want mention of unknown command", stderr)
	}
}

func TestCLI_pmIssueRoundTrip_JSON(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()

	stdout, stderr, code := runInProcess(t, dir, cacheDir, "--json", "pm", "init")
	if code != 0 {
		t.Fatalf("pm init: exit %d\n%s%s", code, stdout, stderr)
	}
	var initOut map[string]string
	if err := json.Unmarshal([]byte(stdout), &initOut); err != nil {
		t.Fatalf("pm init --json output is not JSON: %v\n%s", err, stdout)
	}
	if initOut["status"] != "initialized" || initOut["branch"] != "gitmsg/pm" {
		t.Errorf("pm init JSON = %v", initOut)
	}

	stdout, stderr, code = runInProcess(t, dir, cacheDir, "--json", "pm", "issue", "create", "Test issue subject", "--labels", "kind/bug")
	if code != 0 {
		t.Fatalf("issue create: exit %d\n%s%s", code, stdout, stderr)
	}
	var created struct {
		ID      string
		Subject string
		State   string
	}
	if err := json.Unmarshal([]byte(stdout), &created); err != nil {
		t.Fatalf("issue create --json output is not JSON: %v\n%s", err, stdout)
	}
	if created.ID == "" || created.Subject != "Test issue subject" || created.State != "open" {
		t.Errorf("issue create JSON = %+v", created)
	}

	stdout, stderr, code = runInProcess(t, dir, cacheDir, "--json", "pm", "issue", "list")
	if code != 0 {
		t.Fatalf("issue list: exit %d\n%s%s", code, stdout, stderr)
	}
	var issues []struct {
		ID      string
		Subject string
		State   string
		Labels  []struct{ Scope, Value string }
	}
	if err := json.Unmarshal([]byte(stdout), &issues); err != nil {
		t.Fatalf("issue list --json output is not a JSON array: %v\n%s", err, stdout)
	}
	if len(issues) != 1 {
		t.Fatalf("issue list returned %d issues, want 1\n%s", len(issues), stdout)
	}
	if issues[0].Subject != "Test issue subject" || issues[0].State != "open" {
		t.Errorf("listed issue = %+v", issues[0])
	}
	if len(issues[0].Labels) != 1 || issues[0].Labels[0].Scope != "kind" || issues[0].Labels[0].Value != "bug" {
		t.Errorf("listed labels = %+v, want kind/bug", issues[0].Labels)
	}

	stdout, stderr, code = runInProcess(t, dir, cacheDir, "--json", "pm", "issue", "show", created.ID)
	if code != 0 {
		t.Fatalf("issue show: exit %d\n%s%s", code, stdout, stderr)
	}
	var shown struct{ ID, Subject string }
	if err := json.Unmarshal([]byte(stdout), &shown); err != nil {
		t.Fatalf("issue show --json output is not JSON: %v\n%s", err, stdout)
	}
	if shown.Subject != "Test issue subject" {
		t.Errorf("shown issue = %+v", shown)
	}
}

func TestCLI_pmIssueShow_notFound(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()
	runInProcess(t, dir, cacheDir, "pm", "init")
	_, stderr, code := runInProcess(t, dir, cacheDir, "pm", "issue", "show", "#commit:000000000000")
	if code != ExitError {
		t.Errorf("issue show missing: exit %d, want %d", code, ExitError)
	}
	if !strings.Contains(stderr, "not found") {
		t.Errorf("stderr = %q, want mention of not found", stderr)
	}
}

func TestCLI_socialPostRoundTrip_JSON(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()

	if _, stderr, code := runInProcess(t, dir, cacheDir, "social", "init"); code != 0 {
		t.Fatalf("social init: exit %d\n%s", code, stderr)
	}
	stdout, stderr, code := runInProcess(t, dir, cacheDir, "--json", "social", "post", "Hello from the integration test")
	if code != 0 {
		t.Fatalf("social post: exit %d\n%s%s", code, stdout, stderr)
	}
	if !json.Valid([]byte(stdout)) {
		t.Errorf("social post --json output is not JSON:\n%s", stdout)
	}
}

// TestCLI_createJSON_authorKeys: the --json output of a create command of each extension prints the author with the keys Name and Email.
func TestCLI_createJSON_authorKeys(t *testing.T) {
	dir := destructiveRepo(t)
	cacheDir := t.TempDir()
	for _, ext := range []string{"social", "pm", "review", "release"} {
		mustRunCLI(t, dir, cacheDir, ext, "init")
	}
	mustRunCLI(t, dir, cacheDir, "memo", "project", "init")
	const author = "\n  \"Author\": {\n    \"Name\": \"CLI Test\",\n    \"Email\": \"cli-test@test.com\"\n  },\n"
	for _, args := range [][]string{
		{"social", "post", "Hello"},
		{"pm", "issue", "create", "An issue"},
		{"review", "pr", "create", "A pull request", "--base", "main", "--head", "feature-merge"},
		{"release", "create", "A release", "--version", "1.0.0", "--tag", "v1.0.0"},
		{"memo", "create", "A memo", "--scope", "project", "--body", "text"},
	} {
		if stdout := mustRunCLI(t, dir, cacheDir, append([]string{"--json"}, args...)...); !strings.Contains(stdout, author) {
			t.Errorf("%v --json:\n%s\nwant the author object%s", args, stdout, author)
		}
	}
}

// TestCLI_createJSON_refKeys: the --json output prints the root of a pm issue and the pull request of a feedback with the keys RepoURL, Hash and Branch in that order.
func TestCLI_createJSON_refKeys(t *testing.T) {
	dir := destructiveRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "pm", "init")
	mustRunCLI(t, dir, cacheDir, "review", "init")
	parentID := createdID(t, dir, cacheDir, "pm", "issue", "create", "A parent")
	prID := createdID(t, dir, cacheDir, "review", "pr", "create", "A pull request", "--base", "main", "--head", "feature-merge")
	refObject := func(key, id, branch string) string {
		return "\n  \"" + key + "\": {\n    \"RepoURL\": \"https://github.com/test/cli-repo\",\n    \"Hash\": \"" + protocol.ParseRef(id).Value + "\",\n    \"Branch\": \"" + branch + "\"\n  },\n"
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"pm", "issue", "create", "A child", "--parent", parentID}, refObject("Root", parentID, "gitmsg/pm")},
		{[]string{"review", "feedback", "approve", prID}, refObject("PullRequest", prID, "gitmsg/review")},
	} {
		if stdout := mustRunCLI(t, dir, cacheDir, append([]string{"--json"}, c.args...)...); !strings.Contains(stdout, c.want) {
			t.Errorf("%v --json:\n%s\nwant the reference object%s", c.args, stdout, c.want)
		}
	}
}

func TestCLI_importInvalidFlags(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()

	cases := []struct {
		args    []string
		wantMsg string
	}{
		{[]string{"import", "--labels", "bogus", "https://github.com/test/x"}, "--labels"},
		{[]string{"import", "--state", "opened", "https://github.com/test/x"}, "--state"},
		{[]string{"import", "--host", "guthib", "https://github.com/test/x"}, "--host"},
	}
	for _, c := range cases {
		_, stderr, code := runInProcess(t, dir, cacheDir, c.args...)
		if code == 0 {
			t.Errorf("%v: exit 0, want non-zero", c.args)
		}
		if !strings.Contains(stderr, c.wantMsg) || !strings.Contains(stderr, "use ") {
			t.Errorf("%v: stderr = %q, want invalid-flag error naming %s and valid values", c.args, stderr, c.wantMsg)
		}
	}
}

func TestCLI_statusJSON(t *testing.T) {
	dir := initCLITestRepo(t)
	stdout, stderr, code := runInProcess(t, dir, t.TempDir(), "--json", "status")
	if code != 0 {
		t.Fatalf("status: exit %d\n%s%s", code, stdout, stderr)
	}
	var status map[string]any
	if err := json.Unmarshal([]byte(stdout), &status); err != nil {
		t.Fatalf("status --json output is not JSON: %v\n%s", err, stdout)
	}
	if len(status) == 0 {
		t.Error("status --json returned an empty object")
	}
}

func TestCLI_remoteDefault_setAndShow(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()

	// No config yet: reports the heuristic resolution (origin here).
	stdout, stderr, code := runInProcess(t, dir, cacheDir, "remote", "default")
	if code != 0 {
		t.Fatalf("remote default (show): exit %d\n%s%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "heuristic: origin") {
		t.Errorf("remote default show = %q, want mention of heuristic: origin", stdout)
	}

	// Add a second remote and set it as the default.
	cmd := exec.Command("git", "-C", dir, "remote", "add", "backup", "s3://s3.example.com/bucket/repo")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git remote add backup: %v\n%s", err, out)
	}
	_, stderr, code = runInProcess(t, dir, cacheDir, "remote", "default", "backup")
	if code != 0 {
		t.Fatalf("remote default backup: exit %d\n%s", code, stderr)
	}

	// Now it reports the configured name (not the heuristic).
	stdout, _, code = runInProcess(t, dir, cacheDir, "remote", "default")
	if code != 0 {
		t.Fatalf("remote default (show configured): exit %d", code)
	}
	if strings.TrimSpace(stdout) != "backup" {
		t.Errorf("remote default show = %q, want backup", strings.TrimSpace(stdout))
	}
}

func TestCLI_remoteDefault_missingRemoteErrors(t *testing.T) {
	dir := initCLITestRepo(t)
	_, stderr, code := runInProcess(t, dir, t.TempDir(), "remote", "default", "ghost")
	if code == 0 {
		t.Error("remote default with a nonexistent remote should exit non-zero")
	}
	if !strings.Contains(stderr, "ghost") {
		t.Errorf("stderr = %q, want mention of the missing remote", stderr)
	}
}

// initCLIRepoWithBareRemote creates a git repo whose "origin" points at a fresh
// local bare remote (a non-s3 path, so the site step is skipped), with the
// initial commit already pushed. Returns the work dir.
func initCLIRepoWithBareRemote(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	bare := t.TempDir()
	for _, args := range [][]string{
		{"init", "--bare", "-b", "main", bare},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.email", "cli-test@test.com"},
		{"config", "user.name", "CLI Test"},
		{"commit", "--allow-empty", "-m", "init"},
		{"remote", "add", "origin", bare},
		{"push", "origin", "main"},
	} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir
}

// TestCLI_push_noSiteOnNonS3Remote: `push --no-site` to a non-s3 remote reports
// the site as skipped and exits 0.
func TestCLI_push_noSiteOnNonS3Remote(t *testing.T) {
	t.Parallel()
	dir := initCLIRepoWithBareRemote(t)
	cacheDir := t.TempDir()
	if _, stderr, code := runCLI(t, dir, cacheDir, "social", "init"); code != 0 {
		t.Fatalf("social init: exit %d\n%s", code, stderr)
	}
	if _, stderr, code := runCLI(t, dir, cacheDir, "social", "post", "hello"); code != 0 {
		t.Fatalf("social post: exit %d\n%s", code, stderr)
	}

	stdout, stderr, code := runCLI(t, dir, cacheDir, "push", "--no-site")
	if code != 0 {
		t.Fatalf("push --no-site: exit %d\n%s%s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "Site: skipped (--no-site)") {
		t.Errorf("push stdout = %q, want Site: skipped (--no-site)", stdout)
	}
}

// TestCLI_push_dryRunJSON: `push --dry-run --json` emits the combined result and
// touches nothing.
func TestCLI_push_dryRunJSON(t *testing.T) {
	t.Parallel()
	dir := initCLIRepoWithBareRemote(t)
	cacheDir := t.TempDir()
	if _, stderr, code := runCLI(t, dir, cacheDir, "social", "init"); code != 0 {
		t.Fatalf("social init: exit %d\n%s", code, stderr)
	}
	if _, stderr, code := runCLI(t, dir, cacheDir, "social", "post", "hello"); code != 0 {
		t.Fatalf("social post: exit %d\n%s", code, stderr)
	}

	stdout, stderr, code := runCLI(t, dir, cacheDir, "--json", "push", "--dry-run")
	if code != 0 {
		t.Fatalf("push --dry-run --json: exit %d\n%s%s", code, stdout, stderr)
	}
	var res struct {
		Push struct {
			Remote string `json:"remote"`
		} `json:"push"`
		Site struct {
			Published bool `json:"published"`
		} `json:"site"`
	}
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatalf("push --dry-run --json output is not JSON: %v\n%s", err, stdout)
	}
	if res.Push.Remote != "origin" {
		t.Errorf("push.remote = %q, want origin", res.Push.Remote)
	}
	if res.Site.Published {
		t.Error("dry-run should not publish a site")
	}
}

// TestCLI_push_multiRemote_oneFailingContinues: `push broken good` reports the
// failing remote and exits non-zero, but the healthy remote still receives the
// data (a failed remote must not block the others).
func TestCLI_push_multiRemote_oneFailingContinues(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	good := t.TempDir()
	if out, err := exec.Command("git", "init", "--bare", "-b", "main", good).CombinedOutput(); err != nil {
		t.Fatalf("init good bare: %v\n%s", err, out)
	}
	broken := t.TempDir() // an empty dir, not a git repo → pushes to it fail
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.email", "cli-test@test.com"},
		{"config", "user.name", "CLI Test"},
		{"commit", "--allow-empty", "-m", "init"},
		{"remote", "add", "good", good},
		{"remote", "add", "broken", broken},
		{"push", "good", "main"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	cacheDir := t.TempDir()
	if _, stderr, code := runCLI(t, dir, cacheDir, "social", "init"); code != 0 {
		t.Fatalf("social init: exit %d\n%s", code, stderr)
	}
	if _, stderr, code := runCLI(t, dir, cacheDir, "social", "post", "hello"); code != 0 {
		t.Fatalf("social post: exit %d\n%s", code, stderr)
	}

	// broken first: it must fail, yet the good remote still gets the push.
	stdout, stderr, code := runCLI(t, dir, cacheDir, "push", "--no-site", "broken", "good")
	if code == 0 {
		t.Errorf("a failing remote must make push exit non-zero\n%s%s", stdout, stderr)
	}
	if out, err := exec.Command("git", "-C", good, "rev-parse", "--verify", "refs/heads/gitmsg/social").CombinedOutput(); err != nil {
		t.Errorf("good remote did not receive the push despite a failing peer: %v\n%s", err, out)
	}
}

// TestCLI_pmIssueCreate_bodyFromStdin: a `-` subject reads the command's stdin,
// not the process's.
func TestCLI_pmIssueCreate_bodyFromStdin(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()
	if _, stderr, code := runInProcess(t, dir, cacheDir, "pm", "init"); code != 0 {
		t.Fatalf("pm init: exit %d\n%s", code, stderr)
	}

	stdin := "Subject from stdin\n\nBody from stdin\n"
	stdout, stderr, code := runInProcessStdin(t, dir, cacheDir, stdin, "--json", "pm", "issue", "create", "-")
	if code != 0 {
		t.Fatalf("issue create -: exit %d\n%s%s", code, stdout, stderr)
	}
	var created struct{ Subject, Body string }
	if err := json.Unmarshal([]byte(stdout), &created); err != nil {
		t.Fatalf("issue create --json output is not JSON: %v\n%s", err, stdout)
	}
	if created.Subject != "Subject from stdin" || created.Body != "Body from stdin" {
		t.Errorf("created issue = %+v, want the subject and body from stdin", created)
	}
}

// TestCLI_stdinLongLine: a `-` argument takes an input line of 70,000 characters, and the commit of the item holds it, for one command of each file that reads stdin.
func TestCLI_stdinLongLine(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()
	runGit(t, dir, "branch", "feature-long")
	mustRunCLI(t, dir, cacheDir, "review", "init")
	mustRunCLI(t, dir, cacheDir, "release", "init")
	long := strings.Repeat("x", 70000)
	for _, tt := range []struct {
		branch string
		args   []string
	}{
		{"gitmsg/review", []string{"review", "pr", "create", "-", "--base", "main", "--head", "feature-long"}},
		{"gitmsg/pm", []string{"pm", "issue", "create", "-"}},
		{"gitmsg/release", []string{"release", "create", "-", "--tag", "v9.0.0", "--version", "9.0.0"}},
		{"gitmsg/social", []string{"social", "post", "-"}},
	} {
		if _, stderr, code := runInProcessStdin(t, dir, cacheDir, "A subject\n\n"+long+"\n", tt.args...); code != 0 {
			t.Errorf("%v: exit %d, stderr %q", tt.args, code, stderr)
			continue
		}
		if body, err := exec.Command("git", "-C", dir, "log", "-1", "--format=%B", tt.branch).Output(); err != nil || !strings.Contains(string(body), long) {
			t.Errorf("%v: the commit body holds no line of 70,000 characters", tt.args)
		}
	}
}

// TestPMInit_keepsConfig checks that a second init keeps the config and that --framework changes only the framework.
func TestPMInit_keepsConfig(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "pm", "init", "--framework", "scrum")
	if err := pm.SetBoardConfig(gitmsg.ReadWorkspace(dir), resolve.Board{ID: "team", Name: "Team"}); err != nil {
		t.Fatalf("SetBoardConfig: %v", err)
	}
	if out := mustRunCLI(t, dir, cacheDir, "pm", "init"); !strings.Contains(out, "framework: scrum") {
		t.Errorf("second pm init output = %q, want framework: scrum", out)
	}
	if got := pm.GetPMConfig(gitmsg.ReadWorkspace(dir)); got.Framework != "scrum" || len(got.Boards) != 1 || got.Boards[0].ID != "team" {
		t.Errorf("config after second init = %+v, want scrum and the board team", got)
	}
	if out := mustRunCLI(t, dir, cacheDir, "pm", "init", "--framework", "kanban"); !strings.Contains(out, "framework: kanban") {
		t.Errorf("pm init --framework kanban output = %q, want framework: kanban", out)
	}
	if got := pm.GetPMConfig(gitmsg.ReadWorkspace(dir)); got.Framework != "kanban" || len(got.Boards) != 1 || got.Boards[0].ID != "team" {
		t.Errorf("config after init --framework = %+v, want kanban and the board team", got)
	}
}

// TestSocialInit_keepsConfig checks that a second social init keeps the config and that --branch changes only the branch.
func TestSocialInit_keepsConfig(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "social", "init", "--branch", "gitmsg/posts")
	mustRunCLI(t, dir, cacheDir, "social", "config", "set", "note", "kept")
	if out := mustRunCLI(t, dir, cacheDir, "social", "init"); !strings.Contains(out, "gitmsg/posts") {
		t.Errorf("second social init output = %q, want the branch gitmsg/posts", out)
	}
	if branch, _ := gitmsg.GetExtConfigValue(dir, "social", "branch"); branch != "gitmsg/posts" {
		t.Errorf("branch after a second init = %q, want gitmsg/posts", branch)
	}
	if out := mustRunCLI(t, dir, cacheDir, "social", "init", "--branch", "gitmsg/notes"); !strings.Contains(out, "gitmsg/notes") {
		t.Errorf("social init --branch gitmsg/notes output = %q, want the branch gitmsg/notes", out)
	}
	branch, _ := gitmsg.GetExtConfigValue(dir, "social", "branch")
	if note, _ := gitmsg.GetExtConfigValue(dir, "social", "note"); branch != "gitmsg/notes" || note != "kept" {
		t.Errorf("config after init --branch = branch %q, note %q, want gitmsg/notes and kept", branch, note)
	}
}

// TestSocialFollowers_ofTheWorkspace checks that social followers lists a repository that follows the workspace.
func TestSocialFollowers_ofTheWorkspace(t *testing.T) {
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	const follower = "https://github.com/test/follower"
	cache.Reset()
	if err := cache.Open(cacheDir); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO social_followers (repo_url, workspace_url, detected_at) VALUES (?, ?, '2025-10-21T12:00:00Z')`, follower, "https://github.com/test/cli-repo")
		return err
	}); err != nil {
		t.Fatalf("insert follower: %v", err)
	}
	out := mustRunCLI(t, dir, cacheDir, "social", "followers")
	if !strings.Contains(out, "  "+follower+"\n") || !strings.Contains(out, "Total: 1") {
		t.Errorf("social followers:\n%s\nwant the follower %s", out, follower)
	}
}

// TestConfigSet_refusesTheSiteObject: config set of the site key is refused with the command of the site keys, and the site object is equal after.
// TestConfigList_sortedKeys: config list prints the keys of an extension in sorted order, as text and as JSON.
func TestConfigList_sortedKeys(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()
	config := map[string]interface{}{"branch": "gitmsg/social"}
	for i := 0; i < 40; i++ {
		config[fmt.Sprintf("key%02d", i)] = fmt.Sprintf("value%d", i)
	}
	if err := gitmsg.WriteExtConfig(dir, "social", config); err != nil {
		t.Fatalf("WriteExtConfig() error = %v", err)
	}
	text := strings.Split(strings.TrimSpace(mustRunCLI(t, dir, cacheDir, "social", "config", "list")), "\n")
	lines := make([]string, 0, len(text))
	for _, line := range text {
		lines = append(lines, strings.SplitN(line, " = ", 2)[0])
	}
	var items []gitmsg.ConfigKeyValue
	if err := json.Unmarshal([]byte(mustRunCLI(t, dir, cacheDir, "--json", "social", "config", "list")), &items); err != nil {
		t.Fatalf("config list --json: %v", err)
	}
	keys := make([]string, 0, len(items))
	for _, item := range items {
		keys = append(keys, item.Key)
	}
	for name, got := range map[string][]string{"text": lines, "json": keys} {
		if len(got) != 42 || !sort.StringsAreSorted(got) {
			t.Errorf("config list %s keys = %v, want the 42 keys with version in sorted order", name, got)
		}
	}
}

func TestConfigSet_refusesTheSiteObject(t *testing.T) {
	dir := initCLITestRepo(t)
	cacheDir := t.TempDir()
	mustRunCLI(t, dir, cacheDir, "config", "site", "set", "title", "A title")
	before := mustRunCLI(t, dir, cacheDir, "--json", "config", "site", "list")
	_, stderr, code := runInProcess(t, dir, cacheDir, "config", "set", "site", "x")
	if code == 0 || !strings.Contains(stderr, "gitsocial config site set") {
		t.Errorf("config set site x: exit %d, stderr %q, want a refusal that names gitsocial config site set", code, stderr)
	}
	if after := mustRunCLI(t, dir, cacheDir, "--json", "config", "site", "list"); after != before || !strings.Contains(after, "A title") {
		t.Errorf("site after the refused set = %s, want %s", after, before)
	}
}

// TestCLI_remoteDefault_lineOfEachRemote checks the error line of a remote that does not exist, and that a remote whose URL has a space is a remote.
func TestCLI_remoteDefault_lineOfEachRemote(t *testing.T) {
	dir := initCLITestRepo(t)
	runGit(t, dir, "remote", "add", "space", "/path with space/repo")
	if _, stderr, code := runInProcess(t, dir, t.TempDir(), "remote", "default", "ghost"); code != 1 || stderr != "error: remote \"ghost\" does not exist\n" {
		t.Errorf("remote default ghost = exit %d, stderr %q", code, stderr)
	}
	if _, stderr, code := runInProcess(t, dir, t.TempDir(), "remote", "default", "space"); code != 0 {
		t.Errorf("remote default space = exit %d, stderr %q, want exit 0", code, stderr)
	}
}

// TestRemoteAdd_lineOfARemoteThatExists checks the error line of remote add for a name that exists, with no user information of the URL.
func TestRemoteAdd_lineOfARemoteThatExists(t *testing.T) {
	dir := initCLITestRepo(t)
	_, stderr, code := runInProcess(t, dir, t.TempDir(), "remote", "add", "origin", "https://user:tok@example.invalid/x.git")
	if want := "error: add remote \"origin\": git remote add origin https://example.invalid/x.git: error: remote origin already exists.\n"; code != 1 || stderr != want {
		t.Errorf("remote add origin = exit %d, stderr %q, want exit 1, stderr %q", code, stderr, want)
	}
	if _, stderr, code := runInProcess(t, dir, t.TempDir(), "remote", "add", "other", "https://example.invalid/y.git"); code != 0 || gitOutput(t, dir, "config", "remote.other.url") != "https://example.invalid/y.git" {
		t.Errorf("remote add other = exit %d, stderr %q, want the remote added", code, stderr)
	}
}

// TestStatus_repositoryOfTheOrigin checks the repository of status: the origin with no user information, a URL with a space, and no origin.
func TestStatus_repositoryOfTheOrigin(t *testing.T) {
	for url, want := range map[string]string{
		"https://user:tok@example.invalid/o/r.git": "https://example.invalid/o/r.git",
		"/path with space/repo":                    "/path with space/repo",
		"":                                         "(no remote)",
	} {
		dir := initCLITestRepo(t)
		runGit(t, dir, "remote", "remove", "origin")
		if url != "" {
			runGit(t, dir, "remote", "add", "origin", url)
		}
		if got := getRemoteURL(dir); got != want {
			t.Errorf("origin %q: getRemoteURL() = %q, want %q", url, got, want)
		}
	}
}
