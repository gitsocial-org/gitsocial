// push_url_test.go - One remote with an https fetch URL and an s3 push URL
package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/git"
)

// newSplitRemote returns a workspace whose origin fetches from fetchURL and pushes to an s3 fixture, the fixture and the environment of git.
func newSplitRemote(t *testing.T, fetchURL string) (string, string, *s3Fixture, []string) {
	t.Helper()
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	fixture := &s3Fixture{bucket: "push-bucket", objects: map[string][]byte{}}
	server := httptest.NewServer(fixture)
	t.Cleanup(server.Close)
	env := s3HelperEnv(t, server.URL, os.Environ())
	gitIn(t, dir, env, "remote", "set-url", "origin", fetchURL)
	gitIn(t, dir, env, "remote", "set-url", "--push", "origin", s3FixtureRemote(server.URL, "push-bucket/repo"))
	return dir, cacheDir, fixture, env
}

// TestPush_s3PushURLPublishesTheSite: with an https fetch URL and an s3 push URL, a push with no remote name sends the refs and the site to the bucket, the result names the bucket, and the identity stays the https address.
func TestPush_s3PushURLPublishesTheSite(t *testing.T) {
	dir, cacheDir, fixture, env := newSplitRemote(t, "https://site.example.invalid")
	mustRunCLI(t, dir, cacheDir, "config", "site", "set", "publish", "true")
	if out := mustRunCLI(t, dir, cacheDir, "pm", "issue", "create", "first issue"); !strings.Contains(out, "https://site.example.invalid#commit:") {
		t.Errorf("pm issue create = %q, want a reference with the https identity", out)
	}
	out := pushToBucket(t, dir, env)
	if !strings.Contains(out, "Pushed to origin (s3://") {
		t.Errorf("gitsocial push = %q, want the push URL in its result", out)
	}
	for _, key := range []string{"repo/index.html", "repo/info/refs", "repo/.gitsocial/site/items/pm/manifest.json"} {
		if _, ok := fixture.object(key); !ok {
			t.Errorf("the bucket has no %s after the push\n%s", key, out)
		}
	}
}

// TestPush_reconcilesAfterAnOldFetch: a fetch of older refs moves the tracking ref back, and the next push counts from the bucket, so it counts no commit that the bucket has.
func TestPush_reconcilesAfterAnOldFetch(t *testing.T) {
	stale := t.TempDir()
	runGit(t, stale, "init", "-q", "--bare")
	dir, _, _, env := newSplitRemote(t, stale)
	gitIn(t, dir, env, "push", "-q", stale, "main")
	gitIn(t, dir, env, "commit", "--allow-empty", "-q", "-m", "new work")
	pushToBucket(t, dir, env, "--no-site")
	gitIn(t, dir, env, "fetch", "-q", "origin")
	tip := strings.TrimSpace(gitIn(t, dir, env, "rev-parse", "main"))
	if got := strings.TrimSpace(gitIn(t, dir, env, "rev-parse", "origin/main")); got == tip {
		t.Fatal("precondition: the old fetch did not move the tracking ref back")
	}
	out := pushToBucket(t, dir, env, "--no-site", "--json")
	var result struct {
		Push struct {
			CodeCommits int `json:"codeCommits"`
		} `json:"push"`
	}
	if start := strings.Index(out, "{"); start < 0 || json.Unmarshal([]byte(out[start:]), &result) != nil || result.Push.CodeCommits != 0 {
		t.Errorf("the push after an old fetch = %s, want no code commit", out)
	}
	if got := strings.TrimSpace(gitIn(t, dir, env, "rev-parse", "origin/main")); got != tip {
		t.Errorf("origin/main = %s after the push, want the bucket tip %s", got, tip)
	}
}

// TestCLI_aliasOfAnS3PushURL: a command in a workspace where only the push URL of origin is s3 sets the helper alias, so a plain git push works, and one with no s3 URL sets none.
func TestCLI_aliasOfAnS3PushURL(t *testing.T) {
	for pushURL, want := range map[string]string{"s3://s3.example.invalid/b/r": s3AliasValue, "https://example.invalid/push.git": ""} {
		dir := initCLITestRepo(t)
		runGit(t, dir, "remote", "set-url", "--push", "origin", pushURL)
		mustRunCLI(t, dir, t.TempDir(), "status")
		if got := localAlias(dir); got != want {
			t.Errorf("with the push URL %s the alias is %q, want %q", pushURL, got, want)
		}
	}
}

// TestCLI_credentials_hostOfThePushURL: set and remove of a remote take the host of an s3 push URL before that of the fetch URL, and the host of an s3 fetch URL when the push URL is not s3.
func TestCLI_credentials_hostOfThePushURL(t *testing.T) {
	credentialsConfigHome(t)
	dir, cacheDir := initCLITestRepo(t), t.TempDir()
	for _, row := range [][3]string{
		{"split", "https://example.invalid", "s3://push-host.example.invalid/b/r"},
		{"both", "s3://fetch-host.example.invalid/b/r", "s3://push-host.example.invalid/b/r"},
		{"reader", "s3://push-host.example.invalid/b/r", "https://example.invalid/push.git"},
	} {
		runGit(t, dir, "remote", "add", row[0], row[1])
		runGit(t, dir, "remote", "set-url", "--push", row[0], row[2])
		if _, stderr, code := runInProcessStdin(t, dir, cacheDir, "AKIATESTKEY\nsecret-value\n", "config", "credentials", "set", row[0]); code != 0 {
			t.Fatalf("credentials set %s: exit %d\n%s", row[0], code, stderr)
		}
		if out := mustRunCLI(t, dir, cacheDir, "config", "credentials", "list"); !strings.Contains(out, "push-host.example.invalid") || strings.Contains(out, "fetch-host") {
			t.Errorf("after credentials set %s the list is %q, want push-host.example.invalid alone", row[0], out)
		}
		if _, stderr, code := runInProcess(t, dir, cacheDir, "config", "credentials", "remove", row[0]); code != 0 {
			t.Errorf("credentials remove %s: exit %d\n%s", row[0], code, stderr)
		}
	}
}

// TestCLI_remoteAdd_push: remote add --push keeps the fetch URL as typed, also one that names a bucket, stores the push URL in its s3 form, sets the alias, and refuses an empty push URL, one that is not s3 or an s3 URL with no bucket before it writes.
func TestCLI_remoteAdd_push(t *testing.T) {
	const fetchURL, console = "https://bkt.s3.us-east-1.amazonaws.com/repo", "https://us-east-1.console.aws.amazon.com/s3/buckets/bkt"
	dir := initCLITestRepo(t)
	runGit(t, dir, "remote", "remove", "origin")
	for _, row := range []struct {
		push string
		code int
	}{{"https://example.invalid/push.git", ExitInvalidArgs}, {"", ExitInvalidArgs}, {"s3://", ExitError}} {
		if _, stderr, code := runInProcess(t, dir, t.TempDir(), "remote", "add", fetchURL, "--push", row.push); code != row.code || stderr == "" {
			t.Errorf("remote add --push %s = exit %d, stderr %q, want exit %d and an error", row.push, code, stderr, row.code)
		}
		if got := git.RemoteURL(dir, "origin"); got != "" {
			t.Errorf("a refused --push %s stored the remote %q", row.push, got)
		}
	}
	stdout, stderr, code := runInProcess(t, dir, t.TempDir(), "--json", "remote", "add", fetchURL, "--push", console)
	var added map[string]any
	if code != ExitSuccess || json.Unmarshal([]byte(stdout), &added) != nil || added["push"] != "s3://s3.us-east-1.amazonaws.com/bkt" {
		t.Fatalf("remote add --push = exit %d, stdout %s, stderr %s, want the push URL in its s3 form", code, stdout, stderr)
	}
	if got := git.RemoteURL(dir, "origin"); got != fetchURL {
		t.Errorf("the fetch URL = %q, want %q as typed", got, fetchURL)
	}
	if got := git.PushURL(dir, "origin"); got != added["push"] {
		t.Errorf("the push URL = %q, want %v", got, added["push"])
	}
	if got := localAlias(dir); got != s3AliasValue {
		t.Errorf("the alias = %q, want %q", got, s3AliasValue)
	}
}

// localAlias returns the s3 helper alias of the local config of a repository, "" for none.
func localAlias(dir string) string {
	value, err := git.LocalConfigValue(dir, s3AliasKey)
	if err != nil {
		return ""
	}
	return value
}

// TestMirror_bucketRemoteWithTwoURLs: mirror finds a bucket by the push URL of a second remote, so it adds no second remote for that bucket, and leaves an s3 push URL of origin, which is the forge.
func TestMirror_bucketRemoteWithTwoURLs(t *testing.T) {
	const bucket = "s3://s3.example.invalid/b/r"
	dir := initCLITestRepo(t)
	runGit(t, dir, "remote", "set-url", "--push", "origin", bucket)
	if name, ok := findMatchingS3Remote(dir, bucket); ok {
		t.Errorf("findMatchingS3Remote() = %q, want no match with the push URL of origin", name)
	}
	runGit(t, dir, "remote", "add", "s3", "https://site.example.invalid")
	runGit(t, dir, "remote", "set-url", "--push", "s3", bucket)
	mustRunCLI(t, dir, t.TempDir(), "remote", "default", "s3")
	if name, ok := findMatchingS3Remote(dir, bucket); !ok || name != "s3" {
		t.Errorf("findMatchingS3Remote() = %q, %v, want s3", name, ok)
	}
	if got, want := s3PushRemotes(dir), (mirrorTarget{name: "s3", url: bucket, exists: true}); len(got) != 1 || got[0] != want {
		t.Errorf("s3PushRemotes() = %v, want %v", got, want)
	}
}
