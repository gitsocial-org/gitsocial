// remotes_test.go - Tests for remote repository management
package git

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/protocol"
)

func TestListRemotes(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	ExecGit(dir, []string{"remote", "add", "origin", "https://github.com/user/repo.git"})

	remotes, err := ListRemotes(dir)
	if err != nil {
		t.Fatalf("ListRemotes() error = %v", err)
	}
	if len(remotes) != 1 {
		t.Fatalf("len(remotes) = %d, want 1", len(remotes))
	}
	if remotes[0].Name != "origin" {
		t.Errorf("Name = %q, want origin", remotes[0].Name)
	}
	if remotes[0].URL != "https://github.com/user/repo.git" {
		t.Errorf("URL = %q", remotes[0].URL)
	}
}

func TestListRemotes_noRemotes(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	remotes, err := ListRemotes(dir)
	if err != nil {
		t.Fatalf("ListRemotes() error = %v", err)
	}
	if len(remotes) != 0 {
		t.Errorf("len(remotes) = %d, want 0", len(remotes))
	}
}

func TestListRemotes_multiple(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	ExecGit(dir, []string{"remote", "add", "origin", "https://github.com/user/repo.git"})
	ExecGit(dir, []string{"remote", "add", "upstream", "https://github.com/org/repo.git"})

	remotes, err := ListRemotes(dir)
	if err != nil {
		t.Fatalf("ListRemotes() error = %v", err)
	}
	if len(remotes) != 2 {
		t.Errorf("len(remotes) = %d, want 2", len(remotes))
	}
}

func TestPushRemote_configOverHeuristic(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	// origin is s3, so the heuristic would pick origin. A configured remote
	// must win over that.
	ExecGit(dir, []string{"remote", "add", "origin", "s3://s3.example.com/bucket/repo"})
	ExecGit(dir, []string{"remote", "add", "backup", "s3://s3.example.com/other/repo"})
	ExecGit(dir, []string{"config", "gitsocial.pushRemote", "backup"})

	if got := PushRemote(dir); got != "backup" {
		t.Errorf("PushRemote() = %q, want backup (config overrides heuristic)", got)
	}
}

func TestPushRemote_missingConfiguredFallsBack(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	// Configured name doesn't exist as a remote; must fall through to the
	// heuristic (origin, which is s3 here).
	ExecGit(dir, []string{"remote", "add", "origin", "s3://s3.example.com/bucket/repo"})
	ExecGit(dir, []string{"config", "gitsocial.pushRemote", "ghost"})

	if got := PushRemote(dir); got != "origin" {
		t.Errorf("PushRemote() = %q, want origin (heuristic fallback for missing config)", got)
	}
}

// TestResolvePushRemotes covers every reason the resolver reports.
func TestResolvePushRemotes(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		remotes    [][2]string
		configured []string
		want       []string
		reason     PushResolution
	}{
		{
			name:       "configured names in config order",
			remotes:    [][2]string{{"origin", "https://example.com/repo"}, {"r2", "s3://r2.example.com/b/p"}},
			configured: []string{"r2", "origin"},
			want:       []string{"r2", "origin"},
			reason:     PushConfigured,
		},
		{
			name:    "no s3 remote falls to origin",
			remotes: [][2]string{{"origin", "https://example.com/repo"}},
			want:    []string{"origin"},
			reason:  PushOrigin,
		},
		{
			name:    "an s3 origin wins over another s3 remote",
			remotes: [][2]string{{"origin", "s3://s3.example.com/b/p"}, {"backup", "s3://s3.example.com/o/p"}},
			want:    []string{"origin"},
			reason:  PushOrigin,
		},
		{
			name:    "one s3 remote beside a plain origin",
			remotes: [][2]string{{"origin", "https://example.com/repo"}, {"r2", "s3://r2.example.com/b/p"}},
			want:    []string{"r2"},
			reason:  PushS3,
		},
		{
			name:    "several s3 remotes take the first alphabetically",
			remotes: [][2]string{{"origin", "https://example.com/repo"}, {"r2", "s3://r2.example.com/b/p"}, {"backup", "s3://s3.example.com/b/p"}},
			want:    []string{"backup"},
			reason:  PushAmbiguous,
		},
		{
			name:       "a missing configured name falls to the heuristic",
			remotes:    [][2]string{{"origin", "s3://s3.example.com/b/p"}},
			configured: []string{"ghost"},
			want:       []string{"origin"},
			reason:     PushStale,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := initTestRepo(t)
			for _, r := range tc.remotes {
				ExecGit(dir, []string{"remote", "add", r[0], r[1]})
			}
			if len(tc.configured) > 0 {
				if err := SetConfiguredPushRemotes(dir, tc.configured); err != nil {
					t.Fatalf("SetConfiguredPushRemotes: %v", err)
				}
			}
			got, reason := ResolvePushRemotes(dir)
			if reason != tc.reason {
				t.Errorf("reason = %q, want %q", reason, tc.reason)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("remotes = %v, want %v", got, tc.want)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Errorf("remote %d = %q, want %q", i, got[i], tc.want[i])
				}
			}
		})
	}
}

// TestAppendConfiguredPushRemote checks appending keeps order and never duplicates a name.
func TestAppendConfiguredPushRemote(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	if err := AppendConfiguredPushRemote(dir, "a"); err != nil {
		t.Fatalf("AppendConfiguredPushRemote a: %v", err)
	}
	if err := AppendConfiguredPushRemote(dir, "b"); err != nil {
		t.Fatalf("AppendConfiguredPushRemote b: %v", err)
	}
	got := ConfiguredPushRemotes(dir)
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("ConfiguredPushRemotes() = %v, want [a b]", got)
	}
	if err := AppendConfiguredPushRemote(dir, "a"); err != nil {
		t.Fatalf("AppendConfiguredPushRemote a again: %v", err)
	}
	if got := ConfiguredPushRemotes(dir); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("after re-appending a, ConfiguredPushRemotes() = %v, want [a b]", got)
	}
}

func TestSetConfiguredPushRemotes_multiValued(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	if got := ConfiguredPushRemotes(dir); got != nil {
		t.Errorf("ConfiguredPushRemotes() = %v, want nil when unset", got)
	}
	if err := SetConfiguredPushRemotes(dir, []string{"r2", "s3"}); err != nil {
		t.Fatalf("SetConfiguredPushRemotes: %v", err)
	}
	got := ConfiguredPushRemotes(dir)
	if len(got) != 2 || got[0] != "r2" || got[1] != "s3" {
		t.Fatalf("ConfiguredPushRemotes() = %v, want [r2 s3]", got)
	}
	// Replacing with a shorter list drops the stale trailing values.
	if err := SetConfiguredPushRemotes(dir, []string{"only"}); err != nil {
		t.Fatalf("SetConfiguredPushRemotes replace: %v", err)
	}
	if got := ConfiguredPushRemotes(dir); len(got) != 1 || got[0] != "only" {
		t.Fatalf("after replace, ConfiguredPushRemotes() = %v, want [only]", got)
	}
	// An empty list unsets the key entirely.
	if err := SetConfiguredPushRemotes(dir, nil); err != nil {
		t.Fatalf("SetConfiguredPushRemotes unset: %v", err)
	}
	if got := ConfiguredPushRemotes(dir); got != nil {
		t.Errorf("after unset, ConfiguredPushRemotes() = %v, want nil", got)
	}
}

func TestResolvePushRemotes_configChanges(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	ExecGit(dir, []string{"remote", "add", "origin", "s3://s3.example.com/bucket/repo"})
	ExecGit(dir, []string{"remote", "add", "r2", "s3://r2.example.com/bucket/repo"})
	// No config: falls back to the single-element heuristic.
	if got, _ := ResolvePushRemotes(dir); len(got) != 1 || got[0] != "origin" {
		t.Fatalf("ResolvePushRemotes() unconfigured = %v, want [origin]", got)
	}
	// Configured multi-valued: every existing configured remote, in order.
	if err := SetConfiguredPushRemotes(dir, []string{"r2", "origin"}); err != nil {
		t.Fatalf("SetConfiguredPushRemotes: %v", err)
	}
	if got, _ := ResolvePushRemotes(dir); len(got) != 2 || got[0] != "r2" || got[1] != "origin" {
		t.Fatalf("ResolvePushRemotes() configured = %v, want [r2 origin]", got)
	}
	// A configured name that isn't a real remote is dropped; if none survive, the
	// heuristic single-element fallback stands.
	if err := SetConfiguredPushRemotes(dir, []string{"ghost", "origin"}); err != nil {
		t.Fatalf("SetConfiguredPushRemotes ghost: %v", err)
	}
	if got, _ := ResolvePushRemotes(dir); len(got) != 1 || got[0] != "origin" {
		t.Fatalf("ResolvePushRemotes() with a ghost = %v, want [origin]", got)
	}
}

func TestGetRemoteDefaultBranch_fallback(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	// With no valid remote, should fall back to "main"
	branch := GetRemoteDefaultBranch(dir, "https://invalid.example.com/none.git")
	if branch != "main" {
		t.Errorf("GetRemoteDefaultBranch() = %q, want main (fallback)", branch)
	}
}

func TestFetchRemote_noRemote(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)

	err := FetchRemote(dir, "origin", nil)
	if err == nil {
		t.Error("FetchRemote() should error when remote doesn't exist")
	}
}

func TestFetchRemote_withOptions(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	ExecGit(dir, []string{"remote", "add", "origin", "https://invalid.example.com/repo.git"})

	// Will fail (invalid remote) but tests option building
	err := FetchRemote(dir, "origin", &FetchOptions{
		ShallowSince: "2025-01-01",
		Depth:        10,
		Branch:       "main",
		Jobs:         4,
	})
	if err == nil {
		t.Error("FetchRemote() should error for invalid remote URL")
	}
}

func TestAdvertisesFilter(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, advertisement string
		want                bool
	}{
		{"filter", "000eversion 2\n0027fetch=shallow wait-for-done filter\n0000", true},
		{"no filter", "000eversion 2\n0020fetch=shallow wait-for-done\n0000", false},
		{"filter of another command", "000eversion 2\n0015ls-refs=filter\n0000", false},
		{"a word with filter in it", "0019fetch=shallow nofilter\n", false},
		{"empty", "", false},
	}
	for _, tt := range tests {
		if got := advertisesFilter(tt.advertisement); got != tt.want {
			t.Errorf("%s: advertisesFilter() = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// TestRemoteWriters_addRenameRemove checks that a remote is added, renamed and removed, and the error of each for a name that exists or does not exist.
func TestRemoteWriters_addRenameRemove(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	if err := AddRemote(dir, "origin", "https://example.invalid/a.git"); err != nil || RemoteURL(dir, "origin") != "https://example.invalid/a.git" {
		t.Fatalf("AddRemote() = %v, URL %q", err, RemoteURL(dir, "origin"))
	}
	if err := AddRemote(dir, "origin", "https://user:tok@example.invalid/b.git"); err == nil || err.Error() != "git remote add origin https://example.invalid/b.git: error: remote origin already exists." {
		t.Errorf("AddRemote() of a configured name = %v", err)
	}
	if err := RenameRemote(dir, "origin", "upstream"); err != nil || RemoteURL(dir, "upstream") != "https://example.invalid/a.git" || RemoteURL(dir, "origin") != "" {
		t.Errorf("RenameRemote() = %v, remotes %v", err, RemoteURL(dir, "upstream"))
	}
	if err := RenameRemote(dir, "origin", "other"); err == nil || err.Error() != "git remote rename origin other: error: No such remote: 'origin'" {
		t.Errorf("RenameRemote() of a missing name = %v", err)
	}
	if err := RemoveRemote(dir, "upstream"); err != nil || RemoteURL(dir, "upstream") != "" {
		t.Errorf("RemoveRemote() = %v", err)
	}
	if err := RemoveRemote(dir, "upstream"); err == nil || err.Error() != "git remote remove upstream: error: No such remote: 'upstream'" {
		t.Errorf("RemoveRemote() of a missing name = %v", err)
	}
}

// TestEnsureRemote_addRepointKeep checks that EnsureRemote adds a missing remote, re-points one with another URL and keeps a matching one.
func TestEnsureRemote_addRepointKeep(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	for _, url := range []string{"https://example.invalid/a.git", "https://example.invalid/a.git", "https://example.invalid/b.git"} {
		if err := EnsureRemote(dir, "origin", protocol.Address(url)); err != nil || RemoteURL(dir, "origin") != url {
			t.Errorf("EnsureRemote(%s) = %v, URL %q", url, err, RemoteURL(dir, "origin"))
		}
	}
	if err := EnsureRemote(t.TempDir(), "origin", "https://example.invalid/a.git"); err == nil || !strings.HasPrefix(err.Error(), "add remote origin: git remote add origin https://example.invalid/a.git: fatal: not a git repository") {
		t.Errorf("EnsureRemote() outside a repository = %v", err)
	}
}

// TestEnsureRemote_eachShapeOfARemote checks that EnsureRemote gives each shape of a remote the address, with no error and no write for a remote that has it.
func TestEnsureRemote_eachShapeOfARemote(t *testing.T) {
	const address = "https://example.invalid/want.git"
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "remote.envonly.url")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://example.invalid/env.git")
	for _, c := range []struct {
		name   string
		setup  [][]string
		writes bool
	}{
		{"missing", nil, true},
		{"equal", [][]string{{"remote", "add", "equal", address}}, false},
		{"other", [][]string{{"remote", "add", "other", "https://example.invalid/other.git"}}, true},
		{"fetchonly", [][]string{{"config", "remote.fetchonly.fetch", "+refs/heads/*:refs/remotes/fetchonly/*"}}, true},
		{"empty", [][]string{{"config", "remote.empty.url", ""}}, true},
		{"pushonly", [][]string{{"config", "remote.pushonly.pushurl", "https://example.invalid/push.git"}}, true},
		{"envonly", nil, true},
	} {
		dir := initTestRepo(t)
		for _, args := range c.setup {
			if _, err := ExecGit(dir, args); err != nil {
				t.Fatalf("git %v: %v", args, err)
			}
		}
		var writes [][]string
		restore := SetExecutor(func(ctx context.Context, workdir string, args []string) (*ExecResult, error) {
			if args[0] == "remote" && (args[1] == "add" || args[1] == "set-url") {
				writes = append(writes, args)
			}
			return DefaultExec(ctx, workdir, args)
		})
		err := EnsureRemote(dir, c.name, address)
		restore()
		if err != nil || RemoteURL(dir, c.name) != address || (len(writes) > 0) != c.writes {
			t.Errorf("EnsureRemote(%s) = %v, URL %q, writes %v", c.name, err, RemoteURL(dir, c.name), writes)
		}
	}
}

// TestClone_bloblessAndFull checks that a blobless clone records its filter, that a full clone has none, and the error of a source that does not exist.
func TestClone_bloblessAndFull(t *testing.T) {
	t.Parallel()
	source, work := initTestRepo(t), t.TempDir()
	for dir, blobless := range map[string]bool{"blobless": true, "full": false} {
		if err := Clone(context.Background(), work, "file://"+source, dir, blobless); err != nil {
			t.Fatalf("Clone(%s) error = %v", dir, err)
		}
		if got := GetGitConfig(filepath.Join(work, dir), "remote.origin.partialclonefilter"); (got == "blob:none") != blobless {
			t.Errorf("Clone(%s): partialclonefilter = %q", dir, got)
		}
	}
	missing := filepath.Join(work, "none")
	if err := Clone(context.Background(), work, missing, "c", false); err == nil || err.Error() != "git clone "+missing+" c: fatal: repository '"+missing+"' does not exist" {
		t.Errorf("Clone() of a missing source = %v", err)
	}
}

// TestPushRefspec_stateRefs checks that the refs of a refspec reach the remote, and the error of a remote that is not configured.
func TestPushRefspec_stateRefs(t *testing.T) {
	t.Parallel()
	dir, remote := initTestRepo(t), t.TempDir()
	ExecGit(remote, []string{"init", "--bare"})
	ExecGit(dir, []string{"remote", "add", "origin", remote})
	ExecGit(dir, []string{"update-ref", "refs/gitmsg/core/config", "HEAD"})
	if err := PushRefspec(dir, "origin", "refs/gitmsg/*:refs/gitmsg/*"); err != nil {
		t.Fatalf("PushRefspec() error = %v", err)
	}
	local, _ := ReadRef(dir, "refs/gitmsg/core/config")
	if pushed, err := ReadRef(remote, "refs/gitmsg/core/config"); err != nil || pushed != local {
		t.Errorf("remote refs/gitmsg/core/config = %q, %v, want %q", pushed, err, local)
	}
	if err := PushRefspec(dir, "ghost", "refs/gitmsg/*:refs/gitmsg/*"); err == nil || !strings.HasPrefix(err.Error(), "git push ghost refs/gitmsg/*:refs/gitmsg/*: fatal: 'ghost' does not appear to be a git repository") {
		t.Errorf("PushRefspec() to a missing remote = %v", err)
	}
}

// TestRefTips_patternsInRefOrder checks that the tips are those of the refs under the patterns alone, in the order of the ref names, and the error outside a repository.
func TestRefTips_patternsInRefOrder(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	head, _ := ExecGit(dir, []string{"rev-parse", "HEAD"})
	for _, args := range [][]string{{"tag", "v1"}, {"update-ref", "refs/gitmsg/core/config", "HEAD"}, {"update-ref", "refs/remotes/origin/main", "HEAD"}} {
		ExecGit(dir, args)
	}
	want := "refs/gitmsg/core/config " + head.Stdout + "\nrefs/heads/main " + head.Stdout + "\nrefs/tags/v1 " + head.Stdout
	if got, err := RefTips(dir, "refs/heads", "refs/tags", "refs/gitmsg"); err != nil || got != want {
		t.Errorf("RefTips() = %q, %v, want %q", got, err, want)
	}
	if _, err := RefTips(t.TempDir(), "refs/heads"); err == nil {
		t.Error("RefTips() outside a repository gives no error")
	}
}

// TestRemoteTrackingBranches_namesOfTheRemote checks the names under one remote in the order of the ref names, with HEAD and a name with a slash, none for a remote with no ref, and the error outside a repository.
func TestRemoteTrackingBranches_namesOfTheRemote(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	for _, ref := range []string{"refs/remotes/origin/main", "refs/remotes/origin/feat/x", "refs/remotes/origin-two/other", "refs/remotes/other/main"} {
		ExecGit(dir, []string{"update-ref", ref, "HEAD"})
	}
	ExecGit(dir, []string{"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main"})
	if got, err := RemoteTrackingBranches(dir, "origin"); err != nil || strings.Join(got, ",") != "HEAD,feat/x,main" {
		t.Errorf("RemoteTrackingBranches() = %v, %v, want HEAD, feat/x and main", got, err)
	}
	if got, err := RemoteTrackingBranches(dir, "ghost"); err != nil || len(got) != 0 {
		t.Errorf("RemoteTrackingBranches() of a remote with no ref = %v, %v", got, err)
	}
	if _, err := RemoteTrackingBranches(t.TempDir(), "origin"); err == nil || !strings.HasPrefix(err.Error(), "git for-each-ref --format=%(refname:strip=3) refs/remotes/origin: fatal: not a git repository") {
		t.Errorf("RemoteTrackingBranches() outside a repository = %v", err)
	}
}

// remoteRows gives the names of the remotes of TestRemoteURL_equalsGit that have a url, and the names that have none.
func remoteRows() ([]string, []string) {
	return []string{"plain", "tie", "short", "longer", "pushinsteadof", "pushurl", "two", "emptyfirst", "space", "tab", "dot.name", "x.url", "a.url.b", "Capital", "capital", "user", "envover", "envonly", "inc", "pushrewrite", "pushtwo", "pushmatch", "pushtie", "pushcleared", "pushagain", "bothrules"},
		[]string{"ghost", "pushonly", "emptylast", "empty", "nourl", "envcleared", "CAPITAL", "/abs"}
}

// checkRemotesEqualGit checks that RemoteURL of each name with a url equals git ls-remote --get-url and PushURL the first line of git remote get-url --push --all, that each other name gives "", and that ListRemotes has each name with a url one time, sorted, with those URLs.
func checkRemotesEqualGit(t *testing.T, dir string, withURL, without []string) {
	t.Helper()
	for _, name := range withURL {
		out, err := ExecGit(dir, []string{"ls-remote", "--get-url", name})
		if err != nil || out.Stdout == name {
			t.Fatalf("git ls-remote --get-url %s = %v, %v, want a URL", name, out, err)
		}
		if got := RemoteURL(dir, name); got != out.Stdout {
			t.Errorf("RemoteURL(%s) = %q, git ls-remote --get-url gives %q", name, got, out.Stdout)
		}
		out, err = ExecGit(dir, []string{"remote", "get-url", "--push", "--all", name})
		if err != nil && (strings.Contains(err.Error(), "No such remote") || strings.Contains(err.Error(), "not a git repository")) {
			continue // git refuses get-url for a remote that the local config does not have, and outside a repository
		}
		if err != nil {
			t.Fatalf("git remote get-url --push --all %s: %v", name, err)
		}
		if first, _, _ := strings.Cut(out.Stdout, "\n"); PushURL(dir, name) != first {
			t.Errorf("PushURL(%s) = %q, git remote get-url --push --all gives %q", name, PushURL(dir, name), out.Stdout)
		}
	}
	for _, name := range without {
		if got := RemoteURL(dir, name); got != "" {
			t.Errorf("RemoteURL(%s) = %q, want none", name, got)
		}
		if got := PushURL(dir, name); got != "" {
			t.Errorf("PushURL(%s) = %q, want none", name, got)
		}
	}
	remotes, err := ListRemotes(dir)
	if err != nil {
		t.Fatalf("ListRemotes() error = %v", err)
	}
	names := make([]string, 0, len(remotes))
	for _, r := range remotes {
		names = append(names, r.Name)
		if out, err := ExecGit(dir, []string{"ls-remote", "--get-url", r.Name}); err != nil || r.URL != out.Stdout {
			t.Errorf("ListRemotes() URL of %s = %q, git ls-remote --get-url gives %v, %v", r.Name, r.URL, out, err)
		}
	}
	if want := slices.Sorted(slices.Values(withURL)); !slices.Equal(names, want) {
		t.Errorf("ListRemotes() names = %v, want %v", names, want)
	}
}

// TestRemoteURL_equalsGit holds RemoteURL, PushURL and ListRemotes to the fetch URL and the first push URL of git on each shape of a remote of the local config, an include and the environment, and an empty list with no error for a repository with no remote and a directory that is no repository.
func TestRemoteURL_equalsGit(t *testing.T) {
	for _, dir := range []string{initTestRepo(t), t.TempDir()} {
		if remotes, err := ListRemotes(dir); err != nil || len(remotes) != 0 {
			t.Errorf("ListRemotes(%s) = %v, %v, want an empty list and no error", dir, remotes, err)
		}
	}
	dir := initTestRepo(t)
	included := filepath.Join(t.TempDir(), "included")
	if err := os.WriteFile(included, []byte("[remote \"inc\"]\n\turl = inc:o/r\n[url \"https://inc.example.invalid/\"]\n\tinsteadOf = inc:\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	config, err := os.OpenFile(filepath.Join(dir, ".git", "config"), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, err = config.WriteString("[url \"https://a.example.invalid/\"]\n\tinsteadOf = zzz:\n[url \"https://b.example.invalid/\"]\n\tinsteadOf = tie:\n[url \"https://a.example.invalid/\"]\n\tinsteadOf = tie:\n")
	config.Close()
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"remote", "add", "plain", "https://example.invalid/o/r.git"},
		{"remote", "add", "tie", "tie:o/r"},
		{"config", "url.https://short.example.invalid/.insteadOf", "ex:"},
		{"config", "url.https://long.example.invalid/.insteadOf", "ex:long/"},
		{"remote", "add", "short", "ex:o/r"},
		{"remote", "add", "longer", "ex:long/r"},
		{"config", "url.https://push.example.invalid/.pushInsteadOf", "po:"},
		{"remote", "add", "pushinsteadof", "po:o/r"},
		{"remote", "add", "pushurl", "https://example.invalid/fetch.git"},
		{"config", "remote.pushurl.pushurl", "s3://bucket/push"},
		{"config", "remote.pushonly.pushurl", "s3://bucket/push"},
		{"remote", "add", "two", "https://example.invalid/first.git"},
		{"config", "--add", "remote.two.url", "https://example.invalid/second.git"},
		{"config", "remote.emptyfirst.url", ""},
		{"config", "--add", "remote.emptyfirst.url", "https://example.invalid/after.git"},
		{"remote", "add", "emptylast", "https://example.invalid/before.git"},
		{"config", "--add", "remote.emptylast.url", ""},
		{"config", "remote.empty.url", ""},
		{"config", "remote.nourl.fetch", "+refs/heads/*:refs/remotes/nourl/*"},
		{"remote", "add", "space", "/path with space/repo"},
		{"remote", "add", "tab", "/path\twith tab/repo"},
		{"remote", "add", "dot.name", "https://example.invalid/dot.git"},
		{"remote", "add", "x.url", "https://example.invalid/x.git"},
		{"remote", "add", "a.url.b", "https://example.invalid/a.git"},
		{"remote", "add", "Capital", "https://example.invalid/upper.git"},
		{"remote", "add", "capital", "https://example.invalid/lower.git"},
		{"remote", "add", "user", "https://user:tok@example.invalid/u/r.git"},
		{"remote", "add", "envover", "https://example.invalid/config.git"},
		{"remote", "add", "envcleared", "https://example.invalid/cleared.git"},
		{"config", "remote./abs.url", "https://example.invalid/abs.git"},
		{"config", "include.path", included},
		{"remote", "add", "pushrewrite", "https://example.invalid/fetch.git"},
		{"config", "remote.pushrewrite.pushurl", "ex:o/r"},
		{"remote", "add", "pushtwo", "https://example.invalid/fetch.git"},
		{"config", "remote.pushtwo.pushurl", "s3://bucket/one"},
		{"config", "--add", "remote.pushtwo.pushurl", "s3://bucket/two"},
		{"remote", "add", "pushmatch", "https://example.invalid/first.git"},
		{"config", "--add", "remote.pushmatch.url", "po:o/second"},
		{"config", "url.https://b.push.example.invalid/.pushInsteadOf", "ptie:"},
		{"config", "url.https://a.push.example.invalid/.pushInsteadOf", "ptie:"},
		{"remote", "add", "pushtie", "ptie:o/r"},
		{"remote", "add", "pushcleared", "po:o/r"},
		{"config", "remote.pushcleared.pushurl", "s3://bucket/gone"},
		{"config", "--add", "remote.pushcleared.pushurl", ""},
		{"remote", "add", "pushagain", "po:o/r"},
		{"config", "remote.pushagain.pushurl", ""},
		{"config", "--add", "remote.pushagain.pushurl", "po:o/after"},
		{"config", "url.https://both.example.invalid/.insteadOf", "both:"},
		{"config", "url.s3://bucket/.pushInsteadOf", "both:"},
		{"remote", "add", "bothrules", "both:o/r"},
	} {
		if _, err := ExecGit(dir, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	t.Setenv("GIT_CONFIG_COUNT", "3")
	t.Setenv("GIT_CONFIG_KEY_0", "remote.envonly.url")
	t.Setenv("GIT_CONFIG_VALUE_0", "s3://bucket/env")
	t.Setenv("GIT_CONFIG_KEY_1", "remote.envover.url")
	t.Setenv("GIT_CONFIG_VALUE_1", "https://example.invalid/env.git")
	t.Setenv("GIT_CONFIG_KEY_2", "remote.envcleared.url")
	t.Setenv("GIT_CONFIG_VALUE_2", "")
	withURL, without := remoteRows()
	checkRemotesEqualGit(t, dir, withURL, without)
}

// TestParseRemotes_insteadOfWithNoValue: an insteadOf key with no value, for which git stops, is no rule, so the URL of a remote stays.
func TestParseRemotes_insteadOfWithNoValue(t *testing.T) {
	got := ParseRemotes("url.https://base.example.invalid/.insteadof\x00remote.plain.url\nhttps://example.invalid/o/r.git\x00")
	if want := []Remote{{Name: "plain", URL: "https://example.invalid/o/r.git", PushURL: "https://example.invalid/o/r.git"}}; !slices.Equal(got, want) {
		t.Errorf("ParseRemotes() = %v, want %v", got, want)
	}
}

// TestRemoteURL_equalsGitWithTheGlobalConfig holds RemoteURL and ListRemotes to git ls-remote --get-url for a remote of the global config, the same name in the global and the local config, an insteadOf rule of the global config, and the global remotes of a directory that is no repository.
func TestRemoteURL_equalsGitWithTheGlobalConfig(t *testing.T) {
	global := filepath.Join(t.TempDir(), "global")
	if err := os.WriteFile(global, []byte("[remote \"gonly\"]\n\turl = https://example.invalid/global.git\n[remote \"both\"]\n\turl = https://example.invalid/global-both.git\n[url \"https://g.example.invalid/\"]\n\tinsteadOf = g:\n[remote \"grewrite\"]\n\turl = g:o/r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	restore := SetExecutor(func(ctx context.Context, workdir string, args []string) (*ExecResult, error) {
		return DefaultExec(withCallEnv(ctx, "GIT_CONFIG_GLOBAL="+global), workdir, args)
	})
	defer restore()
	dir := initTestRepo(t)
	for _, args := range [][]string{{"remote", "add", "both", "https://example.invalid/local-both.git"}, {"remote", "add", "lrewrite", "g:x/y"}} {
		if _, err := ExecGit(dir, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	checkRemotesEqualGit(t, dir, []string{"gonly", "both", "grewrite", "lrewrite"}, []string{"ghost"})
	if got := RemoteURL(dir, "both"); got != "https://example.invalid/global-both.git" {
		t.Errorf("RemoteURL(both) = %q, want the value of the global config", got)
	}
	checkRemotesEqualGit(t, t.TempDir(), []string{"gonly", "both", "grewrite"}, []string{"lrewrite"})
}

// bareWithTip makes a bare repository whose branch main has one commit with the subject, and returns its path and the tip.
func bareWithTip(t *testing.T, subject string) (string, string) {
	t.Helper()
	work, bare := initTestRepo(t), filepath.Join(t.TempDir(), "r.git")
	for _, args := range [][]string{{"commit", "--allow-empty", "-q", "-m", subject}, {"clone", "-q", "--bare", work, bare}} {
		if _, err := ExecGit(work, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	tip, err := ExecGit(bare, []string{"rev-parse", "main"})
	if err != nil {
		t.Fatal(err)
	}
	return bare, tip.Stdout
}

// TestPushTarget_noSecondRewrite: a read of the push target reaches the push URL, also when an insteadOf rule turns that URL into the fetch URL, with config pairs of the environment, and a plain read of the URL does not.
func TestPushTarget_noSecondRewrite(t *testing.T) {
	fetch, _ := bareWithTip(t, "fetch side")
	push, pushTip := bareWithTip(t, "push side")
	dir := initTestRepo(t)
	for _, args := range [][]string{
		{"remote", "add", "origin", fetch},
		{"config", "url." + filepath.Dir(push) + "/.pushInsteadOf", filepath.Dir(fetch) + "/"},
		{"config", "url." + filepath.Dir(fetch) + "/.insteadOf", filepath.Dir(push) + "/"},
	} {
		if _, err := ExecGit(dir, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	if got := PushURL(dir, "origin"); got != push {
		t.Fatalf("PushURL() = %q, want %q", got, push)
	}
	if plain, err := ExecGit(dir, []string{"ls-remote", push, "refs/heads/main"}); err != nil || strings.HasPrefix(plain.Stdout, pushTip) {
		t.Fatalf("precondition: git ls-remote of the push URL = %v, %v, want the fetch side", plain, err)
	}
	for _, count := range []string{"", "1"} {
		if count != "" {
			t.Setenv("GIT_CONFIG_COUNT", count)
			t.Setenv("GIT_CONFIG_KEY_0", "user.name")
			t.Setenv("GIT_CONFIG_VALUE_0", "Env")
		}
		if refs, err := ListPushTarget(dir, "origin"); err != nil || !strings.Contains(refs, pushTip+"\trefs/heads/main") {
			t.Errorf("ListPushTarget() with GIT_CONFIG_COUNT %q = %q, %v, want the tip %s of the push side", count, refs, err, pushTip)
		}
		_, env := PushTarget(dir, "origin")
		name, err := ExecGitContext(withCallEnv(context.Background(), env...), dir, []string{"config", "user.name"})
		if err != nil || (name.Stdout == "Env") != (count != "") {
			t.Errorf("user.name with GIT_CONFIG_COUNT %q = %v, %v, want the pair of the environment", count, name, err)
		}
	}
}

// TestPushTarget_oneURLKeepsTheName: a remote with one URL, and a name that is no remote, give the name and no environment.
func TestPushTarget_oneURLKeepsTheName(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	if err := AddRemote(dir, "origin", "https://example.invalid/o/r.git"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"origin", "ghost"} {
		if repository, env := PushTarget(dir, name); repository != name || env != nil {
			t.Errorf("PushTarget(%s) = %q, %v, want the name and no environment", name, repository, env)
		}
	}
}

// TestResolvePushRemotes_s3PushURL: the default push remote and the s3 remotes are found by the push URL, not by the fetch URL.
func TestResolvePushRemotes_s3PushURL(t *testing.T) {
	t.Parallel()
	dir := initTestRepo(t)
	for _, args := range [][]string{
		{"remote", "add", "bucket", "s3://s3.example.invalid/b/other"},
		{"remote", "add", "origin", "https://example.invalid"},
		{"remote", "set-url", "--push", "origin", "s3://s3.example.invalid/b/r"},
		{"remote", "add", "reader", "s3://s3.example.invalid/b/read"},
		{"remote", "set-url", "--push", "reader", "https://example.invalid/push.git"},
	} {
		if _, err := ExecGit(dir, args); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	if names, reason := ResolvePushRemotes(dir); !slices.Equal(names, []string{"origin"}) || reason != PushOrigin {
		t.Errorf("ResolvePushRemotes() = %v, %q, want origin", names, reason)
	}
	if got := S3Remotes(dir); !slices.Equal(got, []string{"bucket", "origin"}) {
		t.Errorf("S3Remotes() = %v, want bucket and origin", got)
	}
}
