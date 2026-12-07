// push_test.go - Tests for push prompt / remote-picker construction helpers
package tui

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"

	"github.com/gitsocial-org/gitsocial/library/core/cache"
	"github.com/gitsocial-org/gitsocial/library/core/git"
	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/extensions/release"
	"github.com/gitsocial-org/gitsocial/library/internal/testutil"
	"github.com/gitsocial-org/gitsocial/library/tui/tuicore"
)

func TestBuildPushConfirmPrompt_NamesRemoteAndHost(t *testing.T) {
	p := &gitmsg.PushPreview{
		Branches: []gitmsg.BranchPushCount{{Branch: "gitmsg/social", Commits: 3}},
		Refs:     2,
	}
	got := buildPushConfirmPrompt(p, []string{pushTargetLabel("r2", "s3://acct.r2.cloudflarestorage.com/bucket")}, "configured")
	if !strings.Contains(got, "Push to [configured] r2 (acct.r2.cloudflarestorage.com)") {
		t.Errorf("prompt missing remote/host/source: %q", got)
	}
	if !strings.Contains(got, "3 social") || !strings.Contains(got, "2 refs") {
		t.Errorf("prompt missing counts: %q", got)
	}
	if !strings.Contains(got, "tags checked at push") {
		t.Errorf("prompt missing tags note: %q", got)
	}
}

func TestBuildPushConfirmPrompt_EmptyPreviewStillOffers(t *testing.T) {
	got := buildPushConfirmPrompt(&gitmsg.PushPreview{}, []string{pushTargetLabel("origin", "https://github.com/user/repo")}, "origin")
	if strings.Contains(got, "Nothing to push") {
		t.Errorf("empty preview must still offer a push, got %q", got)
	}
	if !strings.Contains(got, "no counted changes; tags checked at push") {
		t.Errorf("empty prompt missing the no-counts note: %q", got)
	}
	if !strings.Contains(got, "Push to [origin] origin") {
		t.Errorf("empty prompt should still name remote: %q", got)
	}
}

func TestBuildPushConfirmPrompt_CodeBranchesNamed(t *testing.T) {
	p := &gitmsg.PushPreview{Code: []gitmsg.BranchPushCount{{Branch: "feature/x", Commits: 2}}}
	got := buildPushConfirmPrompt(p, []string{pushTargetLabel("origin", "")}, "")
	if !strings.Contains(got, "code: feature/x (2)") {
		t.Errorf("prompt missing code branch: %q", got)
	}
	// No parseable host: prompt names the remote alone.
	if strings.Contains(got, "(") && !strings.Contains(got, "(2)") {
		t.Errorf("prompt should not show a host when URL is empty: %q", got)
	}
}

func TestBuildRemotePickerChoices_NumbersThenDefaultAndPersist(t *testing.T) {
	choices := buildRemotePickerChoices([]string{"backup", "r2"}, false)
	keys := make([]string, len(choices))
	for i, c := range choices {
		keys[i] = c.Key
	}
	want := []string{"1", "2", "enter", "D"}
	if len(keys) != len(want) {
		t.Fatalf("choices = %v, want keys %v", keys, want)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Errorf("choice %d key = %q, want %q", i, keys[i], want[i])
		}
	}
	if !strings.Contains(choices[0].Label, "backup") || !strings.Contains(choices[1].Label, "r2") {
		t.Errorf("choice labels lost remote names: %+v", choices)
	}
}

func TestPushRemoteHost(t *testing.T) {
	cases := map[string]string{
		"s3://acct.r2.cloudflarestorage.com/b/p": "acct.r2.cloudflarestorage.com",
		"https://github.com/user/repo":           "github.com",
		"":                                       "",
		"not a url":                              "",
	}
	for in, want := range cases {
		if got := pushRemoteHost(in); got != want {
			t.Errorf("pushRemoteHost(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBuildPushConfirmPrompt_NamesEveryRemote(t *testing.T) {
	p := &gitmsg.PushPreview{Branches: []gitmsg.BranchPushCount{{Branch: "gitmsg/social", Commits: 1}}}
	got := buildPushConfirmPrompt(p, []string{
		pushTargetLabel("r2", "s3://acct.r2.cloudflarestorage.com/bucket"),
		pushTargetLabel("backup", "s3://s3.example.com/bucket"),
	}, "all remotes")
	if !strings.Contains(got, "Push to [all remotes] r2 (acct.r2.cloudflarestorage.com), backup (s3.example.com)") {
		t.Errorf("prompt should name both remotes in order with the source: %q", got)
	}
}

func TestBuildRemotePickerChoices_PersistRoundDropsExtras(t *testing.T) {
	choices := buildRemotePickerChoices([]string{"backup", "r2"}, true)
	if len(choices) != 2 {
		t.Fatalf("persist choices = %+v, want the two remotes alone", choices)
	}
	if choices[0].Key != "1" || choices[1].Key != "2" {
		t.Errorf("persist choice keys = %q %q, want 1 2", choices[0].Key, choices[1].Key)
	}
}

// TestResolveRefLocation maps a ref through the cache: a pm hit opens the issue, a cached commit its post on the live row, a miss the raw commit.
// TestCountUnpushed_countsWhatAPushSends: the badge sums the extension branches and the default branch ahead of the remote.
func TestCountUnpushed_countsWhatAPushSends(t *testing.T) {
	dir := t.TempDir()
	if err := git.Init(dir, "main"); err != nil {
		t.Fatalf("git.Init() error = %v", err)
	}
	for _, args := range [][]string{{"config", "user.email", "t@t.com"}, {"config", "user.name", "T"}} {
		if _, err := git.ExecGit(dir, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	commit := func(message string) {
		if _, err := git.CreateCommit(dir, git.CommitOptions{Message: message, AllowEmpty: true}); err != nil {
			t.Fatalf("CreateCommit(%q) error = %v", message, err)
		}
	}
	commit("base")
	bare := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "--bare", bare}, {"remote", "add", "origin", bare}, {"push", "-q", "origin", "main"}} {
		if _, err := git.ExecGit(dir, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	if got := countUnpushed(dir); got != 0 {
		t.Fatalf("countUnpushed() after the push = %d, want 0", got)
	}
	commit("code one")
	commit("code two")
	if _, err := git.ExecGit(dir, []string{"checkout", "-q", "--orphan", "gitmsg/pm"}); err != nil {
		t.Fatalf("checkout: %v", err)
	}
	commit("an issue")
	if _, err := git.ExecGit(dir, []string{"checkout", "-q", "main"}); err != nil {
		t.Fatalf("checkout: %v", err)
	}
	if got := countUnpushed(dir); got != 3 {
		t.Errorf("countUnpushed() = %d, want 3 (two code commits and one issue)", got)
	}
}

func TestResolveRefLocation(t *testing.T) {
	testutil.OpenTempCache(t, "")
	hash := "cafe12345678"
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: hash, RepoURL: "https://example.com/r", Branch: "gitmsg/pm",
		AuthorName: "T", AuthorEmail: "t@t.com", Message: "an issue", Timestamp: time.Now(),
	}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO pm_items (repo_url, hash, branch, type, state) VALUES (?, ?, ?, 'issue', 'open')`,
			"https://example.com/r", hash, "gitmsg/pm")
		return err
	}); err != nil {
		t.Fatalf("insert pm item: %v", err)
	}
	got := resolveRefLocation("#commit:"+hash+"@gitmsg/pm", gitmsg.Workspace{RepoURL: "https://example.com/r"})
	want := tuicore.LocPMIssueDetail("https://example.com/r#commit:" + hash + "@gitmsg/pm")
	if got.Path != want.Path || got.Param("issueID") != want.Param("issueID") {
		t.Errorf("resolveRefLocation = %+v, want %+v", got, want)
	}
	branch := resolveRefLocation("#branch:feature/x", gitmsg.Workspace{RepoURL: "https://example.com/r"})
	wantBranch := tuicore.LocRepository("", "feature/x")
	if branch.Path != wantBranch.Path || branch.Param("url") != "" || branch.Param("branch") != "feature/x" {
		t.Errorf("branch ref = %+v, want the workspace Repository view on the branch %+v", branch, wantBranch)
	}
	if err := cache.InsertRepository(cache.Repository{URL: "https://example.com/other", Branch: "main"}); err != nil {
		t.Fatalf("InsertRepository: %v", err)
	}
	remote := resolveRefLocation("https://example.com/other#branch:main", gitmsg.Workspace{RepoURL: "https://example.com/r"})
	if remote.Param("url") != "https://example.com/other" || remote.Param("branch") != "main" {
		t.Errorf("remote branch ref = %+v, want the Repository view of that repository on main", remote)
	}
	uncached := resolveRefLocation("https://example.com/nowhere#branch:main", gitmsg.Workspace{RepoURL: "https://example.com/r"})
	if uncached.Path != "https://example.com/nowhere#branch:main" {
		t.Errorf("ref of an uncached repository = %+v, want the url as an external link", uncached)
	}
	forge := resolveRefLocation("https://github.com/nobody/repo#commit:0123456789ab", gitmsg.Workspace{RepoURL: "https://example.com/r"})
	if forge.Path != "https://github.com/nobody/repo/commit/0123456789ab" {
		t.Errorf("commit ref of an uncached forge repository = %+v, want the forge commit page", forge)
	}
	list := resolveRefLocation("#list:reading", gitmsg.Workspace{RepoURL: "https://example.com/r"})
	if list.Path != "/social/list" || list.Param("listID") != "reading" || list.Param("owner") != "" {
		t.Errorf("list ref = %+v, want the workspace list", list)
	}
	ownedList := resolveRefLocation("https://example.com/other#list:reading", gitmsg.Workspace{RepoURL: "https://example.com/r"})
	if ownedList.Path != "/social/list/repos" || ownedList.Param("listID") != "reading" || ownedList.Param("owner") != "https://example.com/other" {
		t.Errorf("list ref of another repository = %+v, want the repositories of that repository's list", ownedList)
	}
	file := resolveRefLocation("#file:src/auth.go@main:L42-50", gitmsg.Workspace{RepoURL: "https://example.com/r"})
	if file.Path != "/social/repository/code" || file.Param("url") != "" || file.Param("branch") != "main" || file.Param("path") != "src/auth.go" || file.Param("line") != "42" || file.Param("lineEnd") != "50" {
		t.Errorf("file ref = %+v, want the Code view on main at src/auth.go lines 42-50", file)
	}
	atTag := resolveRefLocation("https://example.com/other#file:README.md@main:v1.0.0", gitmsg.Workspace{RepoURL: "https://example.com/r"})
	if atTag.Param("url") != "https://example.com/other" || atTag.Param("branch") != "v1.0.0" || atTag.Param("path") != "README.md" || atTag.Param("line") != "" {
		t.Errorf("file ref at a tag = %+v, want the Code view of that repository at v1.0.0", atTag)
	}
	code := "beef12345678"
	if err := cache.InsertCommits([]cache.Commit{{
		Hash: code, RepoURL: "https://example.com/r", Branch: "feature/x",
		AuthorName: "T", AuthorEmail: "t@t.com", Message: "a code commit", Timestamp: time.Now(),
	}}); err != nil {
		t.Fatalf("InsertCommits: %v", err)
	}
	post := resolveRefLocation("#commit:"+code, gitmsg.Workspace{RepoURL: "https://example.com/r"})
	wantPost := tuicore.LocDetail("https://example.com/r#commit:" + code + "@feature/x")
	if post.Path != wantPost.Path || post.Param("postID") != wantPost.Param("postID") {
		t.Errorf("cached commit = %+v, want %+v", post, wantPost)
	}
	moved := "d00d12345678"
	for _, branch := range []string{"feature/y", "main"} {
		if err := cache.InsertCommits([]cache.Commit{{
			Hash: moved, RepoURL: "https://example.com/r", Branch: branch,
			AuthorName: "T", AuthorEmail: "t@t.com", Message: "a merged commit", Timestamp: time.Now(),
		}}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
	}
	if err := cache.ExecLocked(func(db *sql.DB) error {
		_, err := db.Exec(`UPDATE core_commits SET stale_since = '2025-10-21T00:00:00Z' WHERE hash = ? AND branch = 'feature/y'`, moved)
		return err
	}); err != nil {
		t.Fatalf("mark the old row stale: %v", err)
	}
	live := resolveRefLocation("#commit:"+moved+"@feature/y", gitmsg.Workspace{RepoURL: "https://example.com/r"})
	wantLive := tuicore.LocDetail("https://example.com/r#commit:" + moved + "@main")
	if live.Path != wantLive.Path || live.Param("postID") != wantLive.Param("postID") {
		t.Errorf("ref with the old branch = %+v, want the live row %+v", live, wantLive)
	}
	shared := "5aed12345678"
	for _, repo := range []string{"https://example.com/fork", "https://example.com/r"} {
		if err := cache.InsertCommits([]cache.Commit{{
			Hash: shared, RepoURL: protocol.RepoID(repo), Branch: "gitmsg/social",
			AuthorName: "T", AuthorEmail: "t@t.com", Message: "a mirrored post", Timestamp: time.Now(),
		}}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
		if err := cache.ExecLocked(func(db *sql.DB) error {
			_, err := db.Exec(`INSERT INTO social_items (repo_url, hash, branch, type) VALUES (?, ?, 'gitmsg/social', 'post')`, repo, shared)
			return err
		}); err != nil {
			t.Fatalf("insert social item: %v", err)
		}
	}
	for ref, repo := range map[string]string{
		"#commit:" + shared:                             "https://example.com/r",
		"https://example.com/fork#commit:" + shared:     "https://example.com/fork",
		"https://example.com/r#commit:" + shared + "@x": "https://example.com/r",
	} {
		got := resolveRefLocation(ref, gitmsg.Workspace{RepoURL: "https://example.com/r"})
		want := tuicore.LocDetail(repo + "#commit:" + shared + "@gitmsg/social")
		if got.Path != want.Path || got.Param("postID") != want.Param("postID") {
			t.Errorf("resolveRefLocation(%s) = %+v, want the item of %s", ref, got, repo)
		}
	}
	miss := resolveRefLocation("#commit:0123456789ab", gitmsg.Workspace{RepoURL: "https://example.com/r"})
	if miss.Path != tuicore.LocCommitDiff("0123456789ab").Path {
		t.Errorf("unknown hash = %+v, want the commit diff view", miss)
	}
	for repo, hash := range map[string]string{"https://example.com/r": "7a9112345678", "https://example.com/other": "7a9212345678"} {
		if err := cache.InsertCommits([]cache.Commit{{Hash: hash, RepoURL: protocol.RepoID(repo), Branch: "gitmsg/release", AuthorName: "T", AuthorEmail: "t@t.com", Message: "a release", Timestamp: time.Now()}}); err != nil {
			t.Fatalf("InsertCommits: %v", err)
		}
		tag := map[string]string{"https://example.com/r": "v2.0.0", "https://example.com/other": "v3.0.0"}[repo]
		if err := release.InsertReleaseItem(release.ReleaseItem{RepoURL: protocol.RepoID(repo), Hash: hash, Branch: "gitmsg/release", Tag: tag}); err != nil {
			t.Fatalf("InsertReleaseItem: %v", err)
		}
	}
	if own := resolveRefLocation("https://example.com/other#tag:v3.0.0", gitmsg.Workspace{RepoURL: "https://example.com/r"}); own.Path != tuicore.LocReleaseDetail("").Path || own.Param("releaseID") != "https://example.com/other#commit:7a9212345678@gitmsg/release" {
		t.Errorf("tag ref of a release of that repository = %+v, want its release", own)
	}
	if other := resolveRefLocation("https://example.com/other#tag:v2.0.0", gitmsg.Workspace{RepoURL: "https://example.com/r"}); other.Path != tuicore.LocCommitDiff("refs/tags/v2.0.0").Path {
		t.Errorf("tag ref of another repository = %+v, want the tag, not the release of the workspace", other)
	}
}

// TestLFSRemotes_lessS3: L sends the LFS objects to the push remotes less the s3 remotes.
func TestLFSRemotes_lessS3(t *testing.T) {
	work := t.TempDir()
	if err := git.Init(work, "main"); err != nil {
		t.Fatalf("init: %v", err)
	}
	for _, remote := range [][2]string{{"origin", t.TempDir()}, {"bucket", "s3://s3.example.com/b/p"}, {"backup", t.TempDir()}} {
		if _, err := git.ExecGit(work, []string{"remote", "add", remote[0], remote[1]}); err != nil {
			t.Fatalf("remote add %s: %v", remote[0], err)
		}
	}
	if err := git.SetConfiguredPushRemotes(work, []string{"bucket", "backup", "origin"}); err != nil {
		t.Fatalf("SetConfiguredPushRemotes: %v", err)
	}
	if got := lfsRemotes(gitmsg.ReadWorkspace(work)); strings.Join(got, " ") != "backup origin" {
		t.Errorf("lfsRemotes() = %v, want [backup origin]", got)
	}
}

// TestLFSPushToast: the toast of L names what it sent, and the objects not sent with the warning tone.
func TestLFSPushToast(t *testing.T) {
	cases := []struct {
		msg  tuicore.LFSPushCompletedMsg
		text string
		tone tuicore.MessageType
	}{
		{tuicore.LFSPushCompletedMsg{Remotes: []string{"origin"}}, "No LFS objects to push", tuicore.MessageTypeSuccess},
		{tuicore.LFSPushCompletedMsg{Remotes: []string{"backup", "origin"}, Objects: 2}, "Pushed 2 LFS objects to backup, origin", tuicore.MessageTypeSuccess},
		{tuicore.LFSPushCompletedMsg{Remotes: []string{"origin"}, Objects: 2, Unsent: 2, Err: "git-lfs is not installed: install it, then push again"}, "2 LFS objects not sent: git-lfs is not installed: install it, then push again", tuicore.MessageTypeWarning},
	}
	for _, c := range cases {
		if text, tone := lfsPushToast(c.msg); text != c.text || tone != c.tone {
			t.Errorf("lfsPushToast(%+v) = %q, %v, want %q, %v", c.msg, text, tone, c.text, c.tone)
		}
	}
}

// TestPushStep_stepWithNoCount: a push step with no count, such as the LFS step, shows its name alone.
func TestPushStep_stepWithNoCount(t *testing.T) {
	m := &Model{}
	if got := m.pushStep(pushProgressMsg{remote: "backup", branch: "LFS objects: sending 2"}); got != "backup LFS objects: sending 2" {
		t.Errorf("pushStep() = %q, want the step with no count", got)
	}
}
