// user_ref_test.go - Tests of the item that a reference from a user names when the workspace and a fork hold one hash
package main

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/protocol"
	"github.com/gitsocial-org/gitsocial/library/extensions/pm"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/extensions/review"
)

// userRefFork is a registered fork whose identity sorts before the workspace.
const userRefFork = "https://github.com/aaa/fork"

// userRefWorkspace creates an issue, a milestone, a release and a pull request in the workspace, and gives the fork an item of the same type under each hash.
func userRefWorkspace(t *testing.T) (dir, cacheDir string, hashes map[string]string) {
	t.Helper()
	dir, cacheDir = destructiveRepo(t), t.TempDir()
	for _, ext := range []string{"pm", "release", "review"} {
		mustRunCLI(t, dir, cacheDir, ext, "init")
	}
	hashes = map[string]string{
		"issue":     protocol.RefHash(createdID(t, dir, cacheDir, "pm", "issue", "create", "Workspace issue")),
		"milestone": protocol.RefHash(createdID(t, dir, cacheDir, "pm", "milestone", "create", "Workspace milestone")),
		"sprint":    protocol.RefHash(createdID(t, dir, cacheDir, "pm", "sprint", "create", "Workspace sprint", "--start", "2025-01-01", "--end", "2025-01-14")),
		"release":   protocol.RefHash(createdID(t, dir, cacheDir, "release", "create", "Release 1.0.0", "--version", "1.0.0", "--tag", "v1.0.0")),
		"pr":        protocol.RefHash(createdID(t, dir, cacheDir, "review", "pr", "create", "Workspace PR", "--base", "main", "--head", "feature-merge")),
	}
	mustRunCLI(t, dir, cacheDir, "fork", "add", userRefFork)
	cache.Reset()
	if err := cache.Open(cacheDir); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	insert := func(hash, branch, message string) {
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: userRefFork, Branch: branch, AuthorName: "Fork", AuthorEmail: "fork@example.com", Message: message, Timestamp: time.Now()}}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
	}
	insert(hashes["issue"], "gitmsg/pm", "Fork issue\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; v=\"0.1.0\"")
	insert(hashes["milestone"], "gitmsg/pm", "Fork milestone\n\nGitMsg: ext=\"pm\"; type=\"milestone\"; state=\"open\"; v=\"0.1.0\"")
	insert(hashes["sprint"], "gitmsg/pm", "Fork sprint\n\nGitMsg: ext=\"pm\"; type=\"sprint\"; state=\"planned\"; v=\"0.1.0\"")
	insert(hashes["release"], "gitmsg/release", "Fork release\n\nGitMsg: ext=\"release\"; tag=\"v9.0.0\"; v=\"0.1.0\"")
	insert(hashes["pr"], "gitmsg/review", "Fork PR\n\nGitMsg: ext=\"review\"; type=\"pull-request\"; state=\"open\"; v=\"0.1.0\"")
	for _, err := range []error{
		pm.InsertPMItem(pm.PMItem{RepoURL: userRefFork, Hash: hashes["issue"], Branch: "gitmsg/pm", Type: "issue", State: "open"}),
		pm.InsertPMItem(pm.PMItem{RepoURL: userRefFork, Hash: hashes["milestone"], Branch: "gitmsg/pm", Type: "milestone", State: "open"}),
		pm.InsertPMItem(pm.PMItem{RepoURL: userRefFork, Hash: hashes["sprint"], Branch: "gitmsg/pm", Type: "sprint", State: "planned"}),
		release.InsertReleaseItem(release.ReleaseItem{RepoURL: userRefFork, Hash: hashes["release"], Branch: "gitmsg/release", Tag: "v9.0.0"}),
		review.InsertReviewItem(review.ReviewItem{RepoURL: userRefFork, Hash: hashes["pr"], Branch: "gitmsg/review", Type: "pull-request", State: "open"}),
	} {
		if err != nil {
			t.Fatalf("insert a fork item: %v", err)
		}
	}
	cache.Reset()
	return dir, cacheDir, hashes
}

// TestCLI_userRefOrder checks what each command family shows for a hash that the workspace and a registered fork hold: the workspace item for a bare hash and for a short prefix, and the fork item for a reference with the URL of the fork.
func TestCLI_userRefOrder(t *testing.T) {
	dir, cacheDir, hashes := userRefWorkspace(t)
	const workspace = "https://github.com/test/cli-repo"
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"show of a bare hash gives the workspace pull request", []string{"show", hashes["pr"]}, workspace},
		{"show of the URL of the fork gives the fork pull request", []string{"show", userRefFork + "#commit:" + hashes["pr"]}, userRefFork},
		{"pm issue show of a bare hash gives the workspace issue", []string{"pm", "issue", "show", hashes["issue"]}, workspace},
		{"pm issue show of the URL of the fork gives the fork issue", []string{"pm", "issue", "show", userRefFork + "#commit:" + hashes["issue"]}, userRefFork},
		{"pm issue show of a short prefix gives the workspace issue", []string{"pm", "issue", "show", hashes["issue"][:8]}, workspace},
		{"show of a short prefix gives the workspace pull request", []string{"show", hashes["pr"][:8]}, workspace},
		{"pm issue edit of a short prefix edits the workspace issue", []string{"pm", "issue", "edit", hashes["issue"][:8], "--labels", "kind/x"}, workspace},
		{"pm milestone show of the URL of the fork gives the fork milestone", []string{"pm", "milestone", "show", userRefFork + "#commit:" + hashes["milestone"]}, userRefFork},
		{"review pr show of a bare hash gives the workspace pull request", []string{"review", "pr", "show", hashes["pr"]}, workspace},
		{"review pr show of #commit: gives the workspace pull request", []string{"review", "pr", "show", "#commit:" + hashes["pr"]}, workspace},
		{"review pr show of the URL of the fork gives the fork pull request", []string{"review", "pr", "show", userRefFork + "#commit:" + hashes["pr"]}, userRefFork},
		{"release show of a bare hash gives the workspace release", []string{"release", "show", hashes["release"]}, workspace},
		{"release show of the URL of the fork gives the fork release", []string{"release", "show", userRefFork + "#commit:" + hashes["release"]}, userRefFork},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, code := runInProcess(t, dir, cacheDir, append([]string{"--json"}, tc.args...)...)
			var got struct {
				Repository  string
				PullRequest struct{ Repository string } `json:"pull_request"`
			}
			if err := json.Unmarshal([]byte(stdout), &got); err != nil || code != ExitSuccess {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			if repo := got.Repository + got.PullRequest.Repository; repo != tc.want {
				t.Errorf("Repository = %q, want %q", repo, tc.want)
			}
		})
	}
}

// TestItemReaders_fullReferenceNamesItsRepository checks that each reader of an item gives the item of the fork for a reference with the URL of the fork, not the item of the workspace with the same hash.
func TestItemReaders_fullReferenceNamesItsRepository(t *testing.T) {
	dir, cacheDir, hashes := userRefWorkspace(t)
	cache.Reset()
	if err := cache.Open(cacheDir); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	t.Cleanup(cache.Reset)
	ws := gitmsg.ReadWorkspace(dir)
	ref := func(kind string) string { return userRefFork + "#commit:" + hashes[kind] }
	got := map[string]string{
		"issue":     string(pm.GetIssue(ws, ref("issue")).Data.Repository),
		"milestone": string(pm.GetMilestone(ws, ref("milestone")).Data.Repository),
		"sprint":    string(pm.GetSprint(ws, ref("sprint")).Data.Repository),
		"release":   string(release.GetSingleRelease(ws, ref("release")).Data.Repository),
		"pr":        string(review.GetPR(ws, ref("pr")).Data.Repository),
	}
	for kind, repo := range got {
		if repo != userRefFork {
			t.Errorf("the reader of a %s gives %q for the URL of the fork, want %q", kind, repo, userRefFork)
		}
	}
}

// TestCLI_showEachKind checks that show gives a feedback, a memo and a commit with no extension row as the base does, by the social reader, in plain and in --json output.
func TestCLI_showEachKind(t *testing.T) {
	dir, cacheDir := destructiveRepo(t), t.TempDir()
	for _, ext := range []string{"social", "review"} {
		mustRunCLI(t, dir, cacheDir, ext, "init")
	}
	mustRunCLI(t, dir, cacheDir, "memo", "project", "init")
	prID := createdID(t, dir, cacheDir, "review", "pr", "create", "A pull request", "--base", "main", "--head", "feature-merge")
	commit, err := exec.Command("git", "-C", dir, "rev-parse", "main").Output()
	if err != nil {
		t.Fatalf("rev-parse: %v", err)
	}
	hashes := map[string]string{
		"a feedback":                     protocol.RefHash(createdID(t, dir, cacheDir, "review", "feedback", "approve", prID, "-m", "LGTM")),
		"a memo":                         protocol.RefHash(createdID(t, dir, cacheDir, "memo", "create", "A memo", "--scope", "project", "--body", "text")),
		"a commit with no extension row": strings.TrimSpace(string(commit))[:12],
	}
	for kind, hash := range hashes {
		t.Run(kind, func(t *testing.T) {
			if stdout, stderr, code := runInProcess(t, dir, cacheDir, "show", hash); code != ExitSuccess || stdout == "" {
				t.Errorf("show %s: exit %d, stdout %q, stderr %q", hash, code, stdout, stderr)
			}
			stdout, stderr, code := runInProcess(t, dir, cacheDir, "--json", "show", hash)
			var got struct{ ID, Repository string }
			if err := json.Unmarshal([]byte(stdout), &got); err != nil || code != ExitSuccess || protocol.RefHash(got.ID) != hash {
				t.Errorf("show --json %s: exit %d, stdout %q, stderr %q", hash, code, stdout, stderr)
			}
		})
	}
}

// twoForkWorkspace is userRefWorkspace with a second registered fork, and an issue, a milestone, a sprint, a pull request and a release under one hash each in both forks and not in the workspace.
func twoForkWorkspace(t *testing.T) (dir, cacheDir string, hashes map[string]string) {
	t.Helper()
	dir, cacheDir, _ = userRefWorkspace(t)
	mustRunCLI(t, dir, cacheDir, "fork", "add", userRefSecondFork)
	cache.Reset()
	if err := cache.Open(cacheDir); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	hashes = map[string]string{"issue": "ab12cd34ef56", "milestone": "ab22cd34ef56", "sprint": "ab32cd34ef56", "pr": "ab42cd34ef56", "release": "ab52cd34ef56"}
	for _, repo := range []string{userRefFork, userRefSecondFork} {
		for kind, hash := range hashes {
			ext, fields := "pm", "type=\""+kind+"\"; state=\"open\""
			switch kind {
			case "pr":
				ext, fields = "review", "type=\"pull-request\"; state=\"open\""
			case "release":
				ext, fields = "release", "tag=\"v9.1.0\""
			}
			branch := "gitmsg/" + ext
			message := "Fork " + kind + "\n\nGitMsg: ext=\"" + ext + "\"; " + fields + "; v=\"0.1.0\""
			if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: protocol.RepoID(repo), Branch: branch, AuthorName: "Fork", AuthorEmail: "fork@example.com", Message: message, Timestamp: time.Now()}}); err != nil {
				t.Fatalf("InsertCommits: %v", err)
			}
			var err error
			switch kind {
			case "pr":
				err = review.InsertReviewItem(review.ReviewItem{RepoURL: protocol.RepoID(repo), Hash: hash, Branch: branch, Type: "pull-request", State: "open"})
			case "release":
				err = release.InsertReleaseItem(release.ReleaseItem{RepoURL: protocol.RepoID(repo), Hash: hash, Branch: branch, Tag: "v9.1.0"})
			default:
				err = pm.InsertPMItem(pm.PMItem{RepoURL: protocol.RepoID(repo), Hash: hash, Branch: branch, Type: kind, State: "open"})
			}
			if err != nil {
				t.Fatalf("insert a fork item: %v", err)
			}
		}
	}
	cache.Reset()
	return dir, cacheDir, hashes
}

// userRefSecondFork is the second registered fork of twoForkWorkspace.
const userRefSecondFork = "https://github.com/bbb/fork"

// TestCLI_userRefHint checks that a read of a hash that two forks hold and the workspace does not prints one gitsocial: hint on stderr with the other reference, also with --json.
func TestCLI_userRefHint(t *testing.T) {
	dir, cacheDir, hashes := twoForkWorkspace(t)
	hash := hashes["issue"]
	want := "gitsocial: the hash is in more than one repository, the first is used: " + userRefFork + "#commit:" + hash + ". To read another, give one of: " + userRefSecondFork + "#commit:" + hash + "\n"
	for _, args := range [][]string{{"show", hash}, {"pm", "issue", "show", hash}} {
		if stdout, stderr, code := runInProcess(t, dir, cacheDir, args...); code != ExitSuccess || stderr != want {
			t.Errorf("%v: exit %d, stdout %q, stderr %q, want the hint %q", args, code, stdout, stderr, want)
		}
		if _, stderr, code := runInProcess(t, dir, cacheDir, append([]string{"--json"}, args...)...); code != ExitSuccess || stderr != want {
			t.Errorf("%v --json: exit %d, stderr %q, want the hint %q", args, code, stderr, want)
		}
	}
}

// TestCLI_referenceFlagsInTwoForks checks that each write of an item and each reference flag of a write, as a bare hash and as #commit: with no repository, stops with the error that lists both references when two forks hold the hash, and writes no commit; a reference with a repository is written as given.
func TestCLI_referenceFlagsInTwoForks(t *testing.T) {
	dir, cacheDir, hashes := twoForkWorkspace(t)
	issue := createdID(t, dir, cacheDir, "pm", "issue", "create", "An issue to edit")
	commits := func() string {
		out, err := exec.Command("git", "-C", dir, "rev-list", "--all", "--count").Output()
		if err != nil {
			t.Fatalf("rev-list: %v", err)
		}
		return strings.TrimSpace(string(out))
	}
	before := commits()
	for _, args := range [][]string{
		{"pm", "issue", "create", "A child", "--parent", hashes["issue"]},
		{"pm", "issue", "create", "A child", "--parent", "#commit:" + hashes["issue"]},
		{"pm", "issue", "create", "In a milestone", "--milestone", hashes["milestone"]},
		{"pm", "issue", "create", "In a sprint", "--sprint", "#commit:" + hashes["sprint"]},
		{"pm", "issue", "create", "A blocker", "--blocks", hashes["issue"]},
		{"pm", "issue", "create", "A blocker", "--blocks", "#commit:" + hashes["issue"]},
		{"pm", "issue", "create", "Blocked", "--blocked-by", hashes["issue"]},
		{"pm", "issue", "create", "Related", "--related", "#commit:" + hashes["issue"]},
		{"pm", "issue", "edit", issue, "--blocked-by", hashes["issue"]},
		{"pm", "issue", "edit", issue, "--parent", "#commit:" + hashes["issue"]},
		{"review", "pr", "create", "A dependent", "--base", "main", "--head", "feature-close", "--depends-on", hashes["pr"]},
		{"review", "pr", "create", "A dependent", "--base", "main", "--head", "feature-close", "--depends-on", "#commit:" + hashes["pr"]},
		{"review", "pr", "create", "A closer", "--base", "main", "--head", "feature-close", "--closes", hashes["issue"]},
		{"review", "feedback", "approve", hashes["pr"]},
		{"review", "feedback", "request-changes", "#commit:" + hashes["pr"], "-m", "Needs work"},
		{"review", "feedback", "comment", "A note", "--pr", hashes["pr"], "--file", "a.go", "--commit", "abcdefabcdef", "--new-line", "1"},
		{"pm", "issue", "edit", hashes["issue"], "--labels", "kind/x"},
		{"pm", "issue", "close", hashes["issue"]},
		{"pm", "milestone", "edit", "#commit:" + hashes["milestone"], "--title", "Renamed"},
		{"review", "pr", "edit", hashes["pr"], "--title", "Renamed"},
		{"review", "feedback", "edit", hashes["pr"], "-m", "Renamed"},
		{"review", "feedback", "retract", "#commit:" + hashes["pr"]},
		{"review", "pr", "rebase-stack", hashes["pr"]},
		{"release", "edit", hashes["release"], "--body", "Notes"},
	} {
		stdout, stderr, code := runInProcess(t, dir, cacheDir, args...)
		if out := stdout + stderr; code == ExitSuccess || !strings.Contains(out, "names an item in more than one repository") || !strings.Contains(out, userRefFork+"#commit:ab") || !strings.Contains(out, userRefSecondFork+"#commit:ab") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q, want the error that lists both references", args, code, stdout, stderr)
		}
	}
	if after := commits(); after != before {
		t.Errorf("the refused writes made commits: %s before, %s after", before, after)
	}
	stdout := mustRunCLI(t, dir, cacheDir, "--json", "pm", "issue", "create", "A blocker of the second fork", "--blocks", userRefSecondFork+"#commit:"+hashes["issue"])
	var created struct{ Blocks []protocol.CommitKey }
	if err := json.Unmarshal([]byte(stdout), &created); err != nil || len(created.Blocks) != 1 || created.Blocks[0] != (protocol.CommitKey{RepoURL: userRefSecondFork, Hash: hashes["issue"]}) {
		t.Errorf("--blocks with a repository: stdout %q, want the issue of the second fork", stdout)
	}
}

// TestCLI_issueEditKeepsStoredHints checks that an edit of an issue carries each stored reference with its hint, with no hint for a stored hint out of the grammar of the spec, which protocol.ParseRef does not read, and carries no value that is no commit reference.
func TestCLI_issueEditKeepsStoredHints(t *testing.T) {
	dir, cacheDir := destructiveRepo(t), t.TempDir()
	mustRunCLI(t, dir, cacheDir, "pm", "init")
	milestone := protocol.RefHash(createdID(t, dir, cacheDir, "pm", "milestone", "create", "A milestone"))
	parent := protocol.RefHash(createdID(t, dir, cacheDir, "pm", "issue", "create", "A parent"))
	gitOut := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	fieldsOf := func(hint string) string {
		return `milestone="#commit:` + milestone + hint + `"; parent="#commit:` + parent + hint + `"; root="#commit:` + parent + hint + `"; blocks="#commit:` + parent + hint + `"`
	}
	var out []byte
	var err error
	for stored, want := range map[string]string{"@feature/x": "@feature/x", "@feature+x": ""} {
		message := "An issue with odd hints\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; " + fieldsOf(stored) + "; v=\"0.1.0\"\n"
		cmd := exec.Command("git", "-C", dir, "commit-tree", gitOut("rev-parse", "gitmsg/pm^{tree}"), "-p", "gitmsg/pm")
		cmd.Stdin = strings.NewReader(message)
		if out, err = cmd.Output(); err != nil {
			t.Fatalf("commit-tree: %v", err)
		}
		raw := strings.TrimSpace(string(out))
		gitOut("update-ref", "refs/heads/gitmsg/pm", raw)
		mustRunCLI(t, dir, cacheDir, "pm", "issue", "edit", raw[:12], "--labels", "kind/x")
		if edit := gitOut("log", "-1", "--format=%B", "gitmsg/pm"); !strings.Contains(edit, fieldsOf(want)) {
			t.Errorf("stored %s: the edit is %q, want the fields %q", stored, edit, fieldsOf(want))
		}
	}
	cmd := exec.Command("git", "-C", dir, "commit-tree", gitOut("rev-parse", "gitmsg/pm^{tree}"), "-p", "gitmsg/pm")
	odd := "An issue with values that are no reference\n\nGitMsg: ext=\"pm\"; type=\"issue\"; state=\"open\"; sprint=\"#branch:main\"; blocks=\"garbage\"; related=\"#tag:v1\"; v=\"0.1.0\"\n"
	cmd.Stdin = strings.NewReader(odd)
	if out, err = cmd.Output(); err != nil {
		t.Fatalf("commit-tree: %v", err)
	}
	raw := strings.TrimSpace(string(out))
	gitOut("update-ref", "refs/heads/gitmsg/pm", raw)
	mustRunCLI(t, dir, cacheDir, "pm", "issue", "edit", raw[:12], "--labels", "kind/y")
	if edit := gitOut("log", "-1", "--format=%B", "gitmsg/pm"); strings.Contains(edit, "sprint=") || strings.Contains(edit, "blocks=") || strings.Contains(edit, "related=") {
		t.Errorf("the edit is %q, want no field from a value that is no commit reference", edit)
	}
}

// TestHistory_relativeRefOfTheWorkspace checks that history reads a relative reference in the repository of the workspace.
func TestHistory_relativeRefOfTheWorkspace(t *testing.T) {
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	id := createdID(t, dir, cacheDir, "pm", "issue", "create", "First title")
	mustRunCLI(t, dir, cacheDir, "pm", "issue", "edit", id, "--subject", "Second title")
	out := mustRunCLI(t, dir, cacheDir, "history", "#commit:"+protocol.RefHash(id))
	if !strings.Contains(out, "First title") || !strings.Contains(out, "Second title") {
		t.Errorf("history of a relative reference:\n%s\nwant both versions", out)
	}
}

// TestHistory_userRef checks that history reads its reference as show does: a prefix of 7 characters, a hash of 40 characters, and a bare hash of an item that only two forks hold, with the hint on stderr.
func TestHistory_userRef(t *testing.T) {
	dir, cacheDir, hashes := twoForkWorkspace(t)
	id := createdID(t, dir, cacheDir, "pm", "issue", "create", "First title")
	mustRunCLI(t, dir, cacheDir, "pm", "issue", "edit", id, "--subject", "Second title")
	full, err := exec.Command("git", "-C", dir, "rev-parse", protocol.RefHash(id)).Output()
	if err != nil {
		t.Fatalf("rev-parse: %v", err)
	}
	for _, ref := range []string{protocol.RefHash(id)[:7], strings.TrimSpace(string(full))} {
		if stdout, stderr, code := runInProcess(t, dir, cacheDir, "history", ref); code != ExitSuccess || !strings.Contains(stdout, "First title") || !strings.Contains(stdout, "Second title") {
			t.Errorf("history %s: exit %d, stdout %q, stderr %q, want both versions", ref, code, stdout, stderr)
		}
	}
	hint := "gitsocial: the hash is in more than one repository, the first is used: " + userRefFork + "#commit:" + hashes["issue"] + ". To read another, give one of: " + userRefSecondFork + "#commit:" + hashes["issue"] + "\n"
	if stdout, stderr, code := runInProcess(t, dir, cacheDir, "history", hashes["issue"]); code != ExitSuccess || !strings.Contains(stdout, "Fork issue") || stderr != hint {
		t.Errorf("history of a fork item: exit %d, stdout %q, stderr %q, want the item and the hint", code, stdout, stderr)
	}
	stdout, stderr, code := runInProcess(t, dir, cacheDir, "--json", "history", hashes["issue"])
	var versions []gitmsg.MessageVersion
	if err := json.Unmarshal([]byte(stdout), &versions); err != nil || code != ExitSuccess || stderr != hint || len(versions) != 1 || versions[0].RepoURL != userRefFork {
		t.Errorf("history --json of a fork item: exit %d, stdout %q, stderr %q, want the one version of the first fork and the hint", code, stdout, stderr)
	}
}

// TestCLI_referenceOfNoItem checks the text and the exit code of show and history for a hash of no item and for a text that is no reference, in plain and in --json output.
func TestCLI_referenceOfNoItem(t *testing.T) {
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	createdID(t, dir, cacheDir, "pm", "issue", "create", "An issue")
	for _, ref := range []string{"abcdef123456", "no#reference"} {
		for _, tc := range []struct{ verb, text string }{{"show", "item not found: " + ref}, {"history", "no edit history for " + ref}} {
			if stdout, stderr, code := runInProcess(t, dir, cacheDir, tc.verb, ref); code != ExitError || stdout != "" || stderr != "error: "+tc.text+"\n" {
				t.Errorf("%s %s: exit %d, stdout %q, stderr %q, want exit %d and the error %q", tc.verb, ref, code, stdout, stderr, ExitError, tc.text)
			}
			stdout, stderr, code := runInProcess(t, dir, cacheDir, "--json", tc.verb, ref)
			var got struct{ Error string }
			if err := json.Unmarshal([]byte(stdout), &got); err != nil || code != ExitError || stderr != "" || got.Error != tc.text {
				t.Errorf("--json %s %s: exit %d, stdout %q, stderr %q, want exit %d and the error %q", tc.verb, ref, code, stdout, stderr, ExitError, tc.text)
			}
		}
	}
}

// TestUserRef_noUserInformationInTheMessage: a reference that the user types with user information in its repository part is written with the identity, in each reference field of pm, review and social; git may use no network protocol.
func TestUserRef_noUserInformationInTheMessage(t *testing.T) {
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	dir, cacheDir := destructiveRepo(t), t.TempDir()
	runGit(t, dir, "remote", "set-url", "origin", "https://example.invalid/o/r.git")
	for _, ext := range []string{"pm", "review"} {
		mustRunCLI(t, dir, cacheDir, ext, "init")
	}
	post := protocol.RefHash(createdID(t, dir, cacheDir, "social", "post", "a post"))
	other := "https://user:tok@example.invalid/other/r.git#commit:abcdef012345"
	own := "https://User:ToK@example.invalid/o/r.git"
	mustRunCLI(t, dir, cacheDir, "pm", "issue", "create", "an issue", "--blocks", other, "--blocked-by", other, "--related", other, "--milestone", other, "--sprint", other)
	mustRunCLI(t, dir, cacheDir, "review", "pr", "create", "a pull request", "--base", own+"#branch:main", "--head", "feature-merge", "--depends-on", other, "--closes", other)
	mustRunCLI(t, dir, cacheDir, "social", "comment", own+"#commit:"+post, "a comment")
	mustRunCLI(t, dir, cacheDir, "social", "repost", own+"#commit:"+post)
	out, err := exec.Command("git", "-C", dir, "log", "--all", "--format=%B").CombinedOutput()
	if err != nil || strings.Contains(strings.ToLower(string(out)), "tok@") {
		t.Errorf("a message holds the user information: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "https://example.invalid/other/r#commit:abcdef012345") {
		t.Errorf("no message names the identity of the other repository:\n%s", out)
	}
}

// TestFeedbackRetract_feedbackOfAFork checks that feedback retract of a feedback of a registered fork fails with the error of another repository and writes no commit.
func TestFeedbackRetract_feedbackOfAFork(t *testing.T) {
	dir, cacheDir, hashes := userRefWorkspace(t)
	if err := cache.Open(cacheDir); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	const feedback = "fb12cd34ef56"
	message := "Fork feedback\n\nGitMsg: ext=\"review\"; type=\"feedback\"; pull-request=\"#commit:" + hashes["pr"] + "\"; review-state=\"approved\"; v=\"0.1.0\""
	if err := cache.InsertCommits([]cache.Commit{{Hash: feedback, RepoURL: userRefFork, Branch: "gitmsg/review", AuthorName: "Fork", AuthorEmail: "fork@example.com", Message: message, Timestamp: time.Now()}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if err := review.InsertReviewItem(review.ReviewItem{RepoURL: userRefFork, Hash: feedback, Branch: "gitmsg/review", Type: "feedback", PullRequest: protocol.ResolvedRef{RepoURL: userRefFork, Hash: hashes["pr"]}, ReviewStateField: "approved"}); err != nil {
		t.Fatalf("insert the fork feedback: %v", err)
	}
	cache.Reset()
	tip := gitOutput(t, dir, "rev-parse", "gitmsg/review")
	stdout, stderr, code := runInProcess(t, dir, cacheDir, "review", "feedback", "retract", feedback)
	if code != ExitError || !strings.Contains(stderr, "cannot retract a feedback owned by another repository") {
		t.Errorf("feedback retract of a fork feedback: exit %d, want %d and the error of another repository\n%s%s", code, ExitError, stdout, stderr)
	}
	if now := gitOutput(t, dir, "rev-parse", "gitmsg/review"); now != tip {
		t.Errorf("a refused feedback retract wrote a commit on gitmsg/review")
	}
}

// TestFeedbackEdit_feedbackOfAFork checks that feedback edit of a feedback of a registered fork fails with the error of another repository, writes no commit and keeps the text, and that a feedback of the workspace is edited.
func TestFeedbackEdit_feedbackOfAFork(t *testing.T) {
	dir, cacheDir, hashes := userRefWorkspace(t)
	if err := cache.Open(cacheDir); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	const feedback = "fb12cd34ef56"
	message := "Fork feedback\n\nGitMsg: ext=\"review\"; type=\"feedback\"; pull-request=\"#commit:" + hashes["pr"] + "\"; review-state=\"approved\"; v=\"0.1.0\""
	if err := cache.InsertCommits([]cache.Commit{{Hash: feedback, RepoURL: userRefFork, Branch: "gitmsg/review", AuthorName: "Fork", AuthorEmail: "fork@example.com", Message: message, Timestamp: time.Now()}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if err := review.InsertReviewItem(review.ReviewItem{RepoURL: userRefFork, Hash: feedback, Branch: "gitmsg/review", Type: "feedback", PullRequest: protocol.ResolvedRef{RepoURL: userRefFork, Hash: hashes["pr"]}, ReviewStateField: "approved"}); err != nil {
		t.Fatalf("insert the fork feedback: %v", err)
	}
	cache.Reset()
	ref := userRefFork + "#commit:" + feedback + "@gitmsg/review"
	tip := gitOutput(t, dir, "rev-parse", "gitmsg/review")
	stdout, stderr, code := runInProcess(t, dir, cacheDir, "review", "feedback", "edit", ref, "-m", "New text")
	if code != ExitError || !strings.Contains(stderr, "cannot edit a feedback owned by another repository") {
		t.Errorf("feedback edit of a fork feedback: exit %d, want %d and the error of another repository\n%s%s", code, ExitError, stdout, stderr)
	}
	if now := gitOutput(t, dir, "rev-parse", "gitmsg/review"); now != tip {
		t.Errorf("a refused feedback edit wrote a commit on gitmsg/review")
	}
	cache.Reset()
	if err := cache.Open(cacheDir); err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	if fb := review.GetFeedback(gitmsg.Workspace{}, ref); !fb.Success || strings.TrimSpace(fb.Data.Content) != "Fork feedback" {
		t.Errorf("the fork feedback after a refused edit = %+v, want Fork feedback", fb)
	}
	cache.Reset()
	own := createdID(t, dir, cacheDir, "review", "feedback", "approve", hashes["pr"], "-m", "LGTM")
	if out := mustRunCLI(t, dir, cacheDir, "review", "feedback", "edit", own, "-m", "Own new text"); !strings.Contains(out, "Feedback edited") || !strings.Contains(out, "Own new text") {
		t.Errorf("feedback edit of a feedback of the workspace = %q, want the new text", out)
	}
}

// TestRetract_itemOfAnotherRepositoryOrAuthor checks the exit code and the text of each retract command: an item of a registered fork fails with the error of another repository and writes no commit, and an item of the workspace by another author is retracted.
func TestRetract_itemOfAnotherRepositoryOrAuthor(t *testing.T) {
	dir, cacheDir, hashes := userRefWorkspace(t)
	cases := []struct {
		kind, branch string
		args         []string
	}{
		{"milestone", "gitmsg/pm", []string{"pm", "milestone", "delete"}},
		{"sprint", "gitmsg/pm", []string{"pm", "sprint", "delete"}},
		{"release", "gitmsg/release", []string{"release", "retract"}},
	}
	for _, tc := range append(cases, struct {
		kind, branch string
		args         []string
	}{"pr", "gitmsg/review", []string{"review", "pr", "retract"}}) {
		ref := userRefFork + "#commit:" + hashes[tc.kind] + "@" + tc.branch
		tip := gitOutput(t, dir, "rev-parse", tc.branch)
		stdout, stderr, code := runInProcess(t, dir, cacheDir, append(tc.args, ref)...)
		if code != ExitError || !strings.Contains(stderr, "cannot retract a ") || !strings.Contains(stderr, " owned by another repository") || strings.Contains(stderr, "author") {
			t.Errorf("%s of a fork %s: exit %d, want %d and the error of another repository\n%s%s", strings.Join(tc.args, " "), tc.kind, code, ExitError, stdout, stderr)
		}
		if now := gitOutput(t, dir, "rev-parse", tc.branch); now != tip {
			t.Errorf("a refused retraction of a %s wrote a commit on %s", tc.kind, tc.branch)
		}
	}
	own := gitOutput(t, dir, "config", "user.email")
	runGit(t, dir, "config", "user.email", "other@example.com")
	others := map[string]string{
		"milestone": createdID(t, dir, cacheDir, "pm", "milestone", "create", "Milestone of another author"),
		"sprint":    createdID(t, dir, cacheDir, "pm", "sprint", "create", "Sprint of another author", "--start", "2025-02-01", "--end", "2025-02-14"),
		"release":   createdID(t, dir, cacheDir, "release", "create", "Release 2.0.0", "--version", "2.0.0", "--tag", "v2.0.0"),
	}
	runGit(t, dir, "config", "user.email", own)
	for _, tc := range cases {
		if stdout, stderr, code := runInProcess(t, dir, cacheDir, append(tc.args, others[tc.kind])...); code != ExitSuccess {
			t.Errorf("%s of a %s of another author of the workspace: exit %d, want %d\n%s%s", strings.Join(tc.args, " "), tc.kind, code, ExitSuccess, stdout, stderr)
		}
	}
}
